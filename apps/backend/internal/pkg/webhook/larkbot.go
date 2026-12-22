package webhook

import (
	"fmt"
	"net/url"
	"strings"
)

// PresetLarkBot 是「输出格式 = Lark 群消息」。
//
// 2026-09-15 C′：D21 把 Lark 接入场景整个删掉了，方向是对的——**过滤该由消费者用代码做**。
// 但删过头了：连"推给人"这条路一起没了。实测证明，平台原样发通用信封给 Lark 群机器人，
// Lark 回 `HTTP 200` + `{"code":19002,"msg":"params error, msg_type need"}`，
// 消息一条都进不去群，而我们只看状态码，会把它记成「已送达」。
//
// C′ 保留 D21 的内核（平台只管推、不替你过滤），只承认一件事：
// **推给程序和推给人，需要不同的包装**。格式是包装，不是过滤。
const PresetLarkBot = "lark-bot"

// IsLarkBotURL 判断这个地址是不是 Lark / 飞书的群机器人 webhook。
//
// 用来在用户粘贴地址时**自动认出**格式，而不是让他先懂"什么叫输出格式"再做选择题
// （D22：新建只要名字和地址）。认出来之后界面会明说，不偷偷替用户做决定。
//
// 只认官方两个域名下的自定义机器人路径；认不出一律当原始 JSON——
// 猜错格式的代价是消息发不出去，所以宁可不认。
func IsLarkBotURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	switch host {
	case "open.larksuite.com", "open.feishu.cn":
	default:
		return false
	}
	return strings.Contains(parsed.EscapedPath(), "/open-apis/bot/v2/hook/")
}

// TransformLarkBot 把通用信封变成一条 Lark 群消息。
//
// 用富文本（post）而不是卡片：卡片在部分客户端会回 9499 不支持；post 是 Lark 自定义机器人
// 的基础消息类型之一，兼容面与 text 一致，但**能把链接渲染成一句可点的文字**——
// 这正是 text 做不到的那一件事：text 里的地址只能原样摊开一长串，
// 群里看到的是 `https://gate-codriver-test…/requirements/9bb0b5ca-…?spaceId=…`，
// 既占三行又看不出点进去是什么（2026-09-18 群里实测形态）。
//
// 万一 post 报文有问题，不会静默丢：Lark 回 code 19002，JudgeBody 会判成「没收下」
// 并写进投递记录（见 acceptance.go 的 BodyVerdict）。
//
// 每个字段都可能缺：信封的 payload 是 nexus_outbox 的原样透传，
// 不同事件类型字段完全不同（需求用 name、工作项用 title、评论用 content）。
// 取不到就整行不出现，绝不输出"标题：<nil>"这种东西。
func TransformLarkBot(env CodriveEnvelope, webBaseURL string) (map[string]any, error) {
	lines := make([]string, 0, 4)

	headline := "【" + LabelForEvent(env.EventType) + "】"
	if title := larkTitleOf(env); title != "" {
		headline += title
	}
	lines = append(lines, headline)

	// 改了什么：扇出已按字段性质渲染好（状态从→到、描述只说有修改、人员写增删），
	// 直接贴；超过 8 行只贴前 8 行——群消息不是变更日志。没有的老信封退回状态行。
	if len(env.ChangeLines) > 0 {
		limit := len(env.ChangeLines)
		if limit > 8 {
			limit = 8
		}
		lines = append(lines, env.ChangeLines[:limit]...)
		if len(env.ChangeLines) > 8 {
			lines = append(lines, fmt.Sprintf("…还有 %d 项变更", len(env.ChangeLines)-8))
		}
	} else if line := larkStatusLine(env); line != "" {
		lines = append(lines, line)
	}
	if actor := strings.TrimSpace(jsonString(env.Actor, "name")); actor != "" {
		lines = append(lines, "操作人："+actor)
	}
	link := larkObjectURL(env, webBaseURL)

	if len(lines) == 0 || strings.TrimSpace(strings.Join(lines, "")) == "" {
		// 兜底：宁可发一条"有事发生但说不清"，也不要发一条空消息被 Lark 拒掉。
		lines = []string{"【Codrive】收到一条事件：" + strings.TrimSpace(env.EventType)}
	}

	// 第一行当标题（Lark 在 post 里会把它加粗独占一行），其余每行一个段落。
	title := lines[0]
	paragraphs := make([]any, 0, len(lines))
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		paragraphs = append(paragraphs, []any{map[string]any{"tag": "text", "text": line}})
	}
	if link != "" {
		// 「打开」是动词提示，留成普通文字；只有对象名本身是蓝色可点的那一段。
		// 一个段落里可以混排 tag，Lark 会把 text 段按正文色渲染、a 段渲染成链接。
		paragraphs = append(paragraphs, []any{
			map[string]any{"tag": "text", "text": larkLinkPrefix},
			map[string]any{"tag": "a", "text": larkLinkLabel(env), "href": link},
		})
	}
	if len(paragraphs) == 0 {
		// post 的 content 不能为空数组，给一个空文本段占位。
		paragraphs = append(paragraphs, []any{map[string]any{"tag": "text", "text": ""}})
	}

	return map[string]any{
		"msg_type": "post",
		"content": map[string]any{
			"post": map[string]any{
				"zh_cn": map[string]any{
					"title":   title,
					"content": paragraphs,
				},
			},
		},
	}, nil
}

// larkLinkPrefix 是链接前面那句动词提示。它是普通文字，不进 <a>：
// 2026-09-19 Jory 在群里指出「打开」两个字也跟着变蓝了——蓝色应该只标"点进去是哪个对象"，
// 把动词也染蓝会让人以为它是对象名的一部分。
const larkLinkPrefix = "打开 "

// larkLinkLabel 是那段蓝色可点文字要写什么。
//
// 写对象本身（"REQ-3453 Lark 渠道联调验证"）而不是"点击查看"：群里一眼能认出点进去是哪个，
// 转发出去也还看得懂。认不出对象就退回一句通用文案，但绝不把地址本身当文字——
// 那等于没改。
func larkLinkLabel(env CodriveEnvelope) string {
	if title := strings.TrimSpace(larkTitleOf(env)); title != "" {
		if runes := []rune(title); len(runes) > 40 {
			title = string(runes[:40]) + "…"
		}
		return title
	}
	return "详情页"
}

// larkTitleOf 按对象类型找那个"人认得出它是谁"的字段。
// 顺序是实测出来的：工作项/任务用 title，需求用 name，评论只有 content。
func larkTitleOf(env CodriveEnvelope) string {
	// 增强后的信封有规范化的 object.no / object.title，优先用；老信封退回 payload 键。
	if t := strings.TrimSpace(jsonString(env.Object, "title")); t != "" {
		if no := strings.TrimSpace(jsonString(env.Object, "no")); no != "" {
			return no + " " + t
		}
		return t
	}
	for _, key := range []string{"title", "name"} {
		if v := strings.TrimSpace(jsonString(env.Payload, key)); v != "" {
			return v
		}
	}
	// 评论正文可能很长，且可能是富文本；截断并压成一行。
	if content := strings.TrimSpace(jsonString(env.Payload, "content")); content != "" {
		flat := strings.Join(strings.Fields(content), " ")
		if runes := []rune(flat); len(runes) > 60 {
			return string(runes[:60]) + "…"
		}
		return flat
	}
	return ""
}

// StatusLabelFunc 把状态原值翻成人话。由 logic 层在启动时注入（真源是平台的枚举定义），
// 这个包不自己维护一张表——2026-09-15 那张手抄表漏了 reopened/suspended，群里中英文混杂。
// 认不出返回空串，调用方原样透出原值，不编。
type StatusLabelFunc func(objectType, value string) string

var statusLabeler StatusLabelFunc

// SetStatusLabeler 注入状态翻译。进程级只写一次。
func SetStatusLabeler(fn StatusLabelFunc) { statusLabeler = fn }

func larkStatusText(objectType, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if statusLabeler != nil {
		if label := strings.TrimSpace(statusLabeler(objectType, trimmed)); label != "" {
			return label
		}
	}
	return trimmed
}

// larkStatusLine 状态那一行：有 changes.status 就写"从 → 到"，否则只写当前状态。
// 看到"状态变了"却不知道从哪变来，等于没说。
func larkStatusLine(env CodriveEnvelope) string {
	objectType := strings.TrimSpace(jsonString(env.Object, "type"))
	if env.Changes != nil {
		if change, ok := env.Changes["status"].(map[string]any); ok {
			from := strings.TrimSpace(jsonString(change, "from"))
			to := strings.TrimSpace(jsonString(change, "to"))
			if from != "" && to != "" {
				fromText := jsonString(change, "from_label")
				if fromText == "" {
					fromText = larkStatusText(objectType, from)
				}
				toText := jsonString(change, "to_label")
				if toText == "" {
					toText = larkStatusText(objectType, to)
				}
				return "状态：" + fromText + " → " + toText
			}
		}
	}
	if label := strings.TrimSpace(jsonString(env.Object, "status_label")); label != "" {
		return "状态：" + label
	}
	if status := larkStatusText(objectType, jsonString(env.Payload, "status")); status != "" {
		return "状态：" + status
	}
	return ""
}

// larkObjectURL 拼一个点得开的详情页地址。
//
// **优先用信封里已经算好的 object.url**。扇出时 userWebhookObjectURL 已按对象类型分别
// 拼过：Bug 去 /project-space/bugs/{id}、需求去 /project-space/requirements/{id}、
// 项目去 /project-space/projects/{id}，工作项/节点/任务沿归属链回落到需求或 Bug。
// 这里自己再推一遍只会推出更差的结果——2026-09-19 群里实测：建一条独立 Bug，
// scope 里没有 requirementId，旧逻辑直接给空串，那条可点文字压根不出现，
// 「链接渲染成文字」这件事在最常见的 Bug 事件上等于没做。
//
// 只认以 webBaseURL 打头的绝对地址：object.url 虽由我们自己在服务端拼，
// 但信封整体是 nexus_outbox 的透传，不该让任何一条 payload 有机会把任意 href 塞进群消息。
// 认不下来就退回按 requirementId 推（老信封没有 object.url）。
//
// webBaseURL 没配就整行不出现：一个相对路径贴进群里没人点得开。
func larkObjectURL(env CodriveEnvelope, webBaseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(webBaseURL), "/")
	if base == "" {
		return ""
	}
	if enriched := strings.TrimSpace(jsonString(env.Object, "url")); enriched != "" {
		if enriched == base || strings.HasPrefix(enriched, base+"/") {
			return enriched
		}
	}
	requirementID := strings.TrimSpace(jsonString(env.Scope, "requirementId"))
	if requirementID == "" && strings.TrimSpace(jsonString(env.Object, "type")) == "requirement" {
		requirementID = strings.TrimSpace(jsonString(env.Object, "id"))
	}
	if requirementID == "" {
		return ""
	}
	path := "/project-space/requirements/" + url.PathEscape(requirementID)
	if spaceID := strings.TrimSpace(jsonString(env.Scope, "spaceId")); spaceID != "" {
		path += "?spaceId=" + url.QueryEscape(spaceID)
	}
	return base + path
}

// jsonString 从信封里那些 map[string]any 取字符串，取不到给空。
// 信封来自外部系统，字段有无、类型都不保证，绝不能直接断言。
func jsonString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return ""
	}
}
