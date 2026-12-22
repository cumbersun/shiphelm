package larkabee

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 回复里附上本轮创建/修改对象的链接（REQ-5209 / 2.4）。
//
// 为什么由代码拼而不是让模型拼：模型拿不到真实 URL 时会**编一个**——编出来的链接
// 看着像真的，点开是 404。同一族问题在图片上已经出现过（T16 加白名单就是为了挡编造的
// <img src>）。链接必须来自我方的客观记录。
//
// 记录来源是 audit_logs：每次 agent 写操作都在写事务里同步插一行，带
// context->>'turnId'（本轮锚点）与 context->'result'（工具返回的原样快照，里面已经有
// url 与编号）。所以这里**不自己拼 URL**——直接取工具当初返回给模型的那个，
// 两边永远一致，前端路由改了也不会漂。

// escapeMarkdownText 转义链接文字里的 markdown 元字符。
// 标题是用户/模型写的，出现 `]` 会把锚文本提前截断、后面的地址漏成明文；
// 反斜杠要先转，否则会把后面补的转义符又吃掉。
func escapeMarkdownText(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)
	return r.Replace(s)
}

// escapeMarkdownURL 处理地址里的括号——标题式的 URL 很少见，但对象标题可能被
// 拼进 query，一个 `)` 就能把链接截断。
func escapeMarkdownURL(s string) string {
	r := strings.NewReplacer("(", "%28", ")", "%29", " ", "%20")
	return r.Replace(s)
}

// turnWriteLookupTimeout 是回捞本轮写记录的超时。
// 这一步发生在答复已经生成之后，属于锦上添花，绝不能让它拖住回复的发出。
const turnWriteLookupTimeout = 5 * time.Second

// TurnWrite 是本轮里一次成功的写操作。
type TurnWrite struct {
	// ObjectType 形如 REQUIREMENT / BUG / PROJECT / WORK_ITEM，直接来自审计行。
	ObjectType string
	ObjectID   string
	// Number 是给人看的编号（REQ-1234 / BUG-567）；取不到时为空。
	Number string
	Title  string
	// URL 是工具当初返回的相对路径，展示时再补前端基址。
	URL string
}

// TurnWriteLookup 按本轮锚点回捞写操作。
//
// 定义在本包、由 logic 侧实现并注入，理由与 SessionIssuer / LarkMessageLookup 一致：
// larkabee 不反向依赖 logic 包（会循环），也让单测能塞一个假实现。
type TurnWriteLookup interface {
	// WritesForTurn 只返回**成功**且能定位到对象的写操作，按发生顺序。
	// 查不到返回空切片而不是错误——没写东西是正常情况，不是故障。
	//
	// 只按 turnID 查、不再按 actor 过滤：turnID 是我方每轮现生成的随机 UUID，
	// 天然唯一且外部猜不到；而用户同一时刻在网页上的操作根本不带这个值，
	// 所以"同一时间窗里网页上另建的那条不该算进本轮回复"是这个键天然保证的，
	// 不需要再叠一层 actor 条件（叠了反而要在 worker 层多做一次身份反查）。
	WritesForTurn(ctx context.Context, turnID string) ([]TurnWrite, error)
}

// maxLinkedWritesInReply 一条回复里最多列几条链接。
//
// 批量建单动辄二三十条，全列出来会把回复刷成一堵墙，真正的答复反而被埋掉。
// 超出的只报总数，让用户自己去列表页看。
const maxLinkedWritesInReply = 5

// renderTurnWriteLinks 把本轮写操作渲染成追加在回复末尾的一段。
//
// 空输入返回空串：没写东西就什么都不加，不要留一个"本轮改动：无"的尾巴。
func renderTurnWriteLinks(writes []TurnWrite, baseURL string) string {
	if len(writes) == 0 {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")

	var lines []string
	for _, write := range writes {
		if len(lines) >= maxLinkedWritesInReply {
			break
		}
		label := strings.TrimSpace(write.Number)
		if title := strings.TrimSpace(write.Title); title != "" {
			if label == "" {
				label = title
			} else {
				label = label + " " + title
			}
		}
		if label == "" {
			// 编号与标题都取不到时退回对象类型，至少让人知道动了什么。
			label = strings.TrimSpace(write.ObjectType)
		}
		if label == "" {
			continue
		}
		route := strings.TrimSpace(write.URL)
		if route == "" {
			// 没有可点的地址就只列名字——宁可少给一个链接，也不要拼一个打不开的。
			lines = append(lines, "· "+escapeMarkdownText(label))
			continue
		}
		target := route
		if !strings.HasPrefix(strings.ToLower(route), "http://") && !strings.HasPrefix(strings.ToLower(route), "https://") {
			if base == "" {
				// 相对路径又没有基址，拼出来点不开。
				lines = append(lines, "· "+escapeMarkdownText(label))
				continue
			}
			target = base + route
		}
		// Markdown 锚链接：Lark 两条渲染路径（卡片的 tag=markdown、兜底消息的 tag=md）
		// 都吃 markdown，所以这里出 [文字](地址) 才会渲染成富文本链接。
		// 之前出的是裸 URL，靠 Lark 自动识别才变蓝，一长串地址糊在回复里很难看。
		lines = append(lines, "· ["+escapeMarkdownText(label)+"]("+escapeMarkdownURL(target)+")")
	}
	if len(lines) == 0 {
		return ""
	}

	var builder strings.Builder
	builder.WriteString("\n\n本轮改动：\n")
	builder.WriteString(strings.Join(lines, "\n"))
	if len(writes) > len(lines) {
		builder.WriteString(fmt.Sprintf("\n…共 %d 条，其余请到列表页查看。", len(writes)))
	}
	return builder.String()
}

// turnWriteLinks 回捞本轮写操作并渲染成可追加的一段。
//
// 整条路径都是**尽力而为**：没接 lookup、没有锚点、查库失败、查不到记录——
// 任何一步不成立都返回空串，让回复原样发出去。链接是锦上添花，不能因为它拿不到
// 就把用户真正要的答复也搭进去。
func (w *Worker) turnWriteLinks(ctx context.Context) string {
	if w == nil || w.turnWrites == nil {
		return ""
	}
	turn := TurnContextFrom(ctx)
	turnID := strings.TrimSpace(turn.TurnID)
	if turnID == "" {
		return ""
	}
	// **不能拿传进来的 ctx 去查库。**
	// 走到这一步时本轮答复已经生成完，那个 ctx 往往已经被取消，查询必然失败。
	// 2026-09-25 test 端到端实测：Lark 建出 REQ-3706，audit_logs 里锚点齐全、
	// 同一条 SQL 手动跑能查到，但回复末尾稳定没有链接；日志里是
	// `lark_abee_turn_writes_failed` + `error=context canceled`，SQL 发出去了又被掐断。
	// 单测发现不了——单测传的 ctx 不会被取消。
	// 同文件的 finishReply 早就踩过同一个坑（"A timeout/cancellation must still be able
	// to replace the loading placeholder"），这里沿用同样的处理：另起一个带超时的 ctx，
	// 但把 TurnContext 带过去，失败日志仍然对得上这一轮。
	lookupCtx, cancel := context.WithTimeout(
		WithTurnContext(context.Background(), turn), turnWriteLookupTimeout)
	defer cancel()
	writes, err := w.turnWrites.WritesForTurn(lookupCtx, turnID)
	if err != nil {
		// 打日志但不影响回复：带上本轮坐标，事后能查是哪一轮没附上链接。
		logTurnEvent(lookupCtx, "lark_abee_turn_writes_failed", map[string]any{"error": err})
		return ""
	}
	return renderTurnWriteLinks(writes, w.boardBaseURL)
}
