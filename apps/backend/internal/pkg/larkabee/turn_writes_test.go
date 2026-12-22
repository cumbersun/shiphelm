package larkabee

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubTurnWrites struct {
	writes []TurnWrite
	err    error
	calls  int
	gotID  string
}

func (s *stubTurnWrites) WritesForTurn(_ context.Context, turnID string) ([]TurnWrite, error) {
	s.calls++
	s.gotID = turnID
	return s.writes, s.err
}

func TestRenderTurnWriteLinksIsEmptyWithoutWrites(t *testing.T) {
	// 没写东西就什么都不加，不要留一个"本轮改动：无"的尾巴。
	if got := renderTurnWriteLinks(nil, "https://codrive.example"); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestRenderTurnWriteLinksUsesNumberTitleAndURL(t *testing.T) {
	got := renderTurnWriteLinks([]TurnWrite{
		{ObjectType: "REQUIREMENT", ObjectID: "r1", Number: "REQ-1", Title: "支付重构", URL: "/project-space/requirements/r1"},
	}, "https://codrive.example/")
	if !strings.Contains(got, "REQ-1 支付重构") {
		t.Fatalf("got %q, want number and title", got)
	}
	// 基址末尾的斜杠要被裁掉，不能拼出 example//project-space。
	if !strings.Contains(got, "https://codrive.example/project-space/requirements/r1") {
		t.Fatalf("got %q, want a joined absolute URL", got)
	}
}

func TestRenderTurnWriteLinksFallsBackWhenNoBaseURL(t *testing.T) {
	// 宁可少给一个链接，也不要拼一个打不开的。
	got := renderTurnWriteLinks([]TurnWrite{
		{ObjectType: "BUG", Number: "BUG-9", URL: "/bugs/9"},
	}, "")
	if strings.Contains(got, "http") {
		t.Fatalf("got %q, want no fabricated URL", got)
	}
	if !strings.Contains(got, "BUG-9") {
		t.Fatalf("got %q, want the number still listed", got)
	}
}

func TestRenderTurnWriteLinksCapsAndCounts(t *testing.T) {
	// 批量建单动辄二三十条，全列出来会把真正的答复埋掉。
	writes := make([]TurnWrite, 0, 12)
	for i := 0; i < 12; i++ {
		writes = append(writes, TurnWrite{ObjectType: "BUG", ObjectID: string(rune('a' + i)), Number: "BUG-" + string(rune('a'+i))})
	}
	got := renderTurnWriteLinks(writes, "https://codrive.example")
	if strings.Count(got, "· ") != maxLinkedWritesInReply {
		t.Fatalf("got %q, want exactly %d lines", got, maxLinkedWritesInReply)
	}
	if !strings.Contains(got, "共 12 条") {
		t.Fatalf("got %q, want the total count", got)
	}
}

func TestTurnWriteLinksNeedsAnchorAndLookup(t *testing.T) {
	stub := &stubTurnWrites{writes: []TurnWrite{{Number: "REQ-1", URL: "/r/1"}}}

	// 没接 lookup：不查、不附。
	bare := &Worker{}
	if got := bare.turnWriteLinks(WithTurnContext(context.Background(), TurnContext{TurnID: "t1"})); got != "" {
		t.Fatalf("got %q, want empty without a lookup", got)
	}

	// 接了 lookup 但 ctx 里没锚点：不该白查一次库。
	worker := &Worker{turnWrites: stub, boardBaseURL: "https://codrive.example"}
	if got := worker.turnWriteLinks(context.Background()); got != "" {
		t.Fatalf("got %q, want empty without a turn anchor", got)
	}
	if stub.calls != 0 {
		t.Fatalf("lookup called %d times without an anchor, want 0", stub.calls)
	}

	// 两者都有：按锚点查，并渲染出来。
	got := worker.turnWriteLinks(WithTurnContext(context.Background(), TurnContext{TurnID: "turn-1"}))
	if stub.gotID != "turn-1" {
		t.Fatalf("lookup got %q, want turn-1", stub.gotID)
	}
	if !strings.Contains(got, "REQ-1") {
		t.Fatalf("got %q, want the write listed", got)
	}
}

func TestTurnWriteLinksDegradesOnLookupError(t *testing.T) {
	// 查库失败不能把用户真正要的答复也搭进去。
	stub := &stubTurnWrites{err: errors.New("db down")}
	worker := &Worker{turnWrites: stub, boardBaseURL: "https://codrive.example"}
	if got := worker.turnWriteLinks(WithTurnContext(context.Background(), TurnContext{TurnID: "turn-1"})); got != "" {
		t.Fatalf("got %q, want empty on lookup failure", got)
	}
}

// ctxRecordingTurnWrites 记录它**实际收到**的 ctx。
// 上面那个 stubTurnWrites 把 ctx 丢掉了（`_ context.Context`），正因如此它
// 对 2026-09-25 那个真 bug 完全无感——单测传的 ctx 从来不会被取消。
type ctxRecordingTurnWrites struct {
	writes      []TurnWrite
	gotErr      error
	hadDeadline bool
	gotTurn     TurnContext
}

func (c *ctxRecordingTurnWrites) WritesForTurn(ctx context.Context, _ string) ([]TurnWrite, error) {
	c.gotErr = ctx.Err()
	_, c.hadDeadline = ctx.Deadline()
	c.gotTurn = TurnContextFrom(ctx)
	if err := ctx.Err(); err != nil {
		// 真实的数据库驱动就是这么做的：ctx 已取消就直接报错，SQL 白发一趟。
		return nil, err
	}
	return c.writes, nil
}

// 回捞绝不能沿用那一轮的 queryCtx。
//
// 2026-09-25 test 端到端抓到的真 bug：Lark 里建出 REQ-3706，audit_logs 锚点齐全、
// 同一条 SQL 手动跑能查到，但回复末尾稳定没有链接。日志里是
// `lark_abee_turn_writes_failed` + `error=context canceled`——走到回捞这一步时
// 答复已经生成完，queryCtx 已经取消，SQL 发出去又被掐断。
// 回复本身看起来完全正常，所以只看聊天窗口是发现不了的。
func TestTurnWriteLinksSurvivesACancelledQueryContext(t *testing.T) {
	stub := &ctxRecordingTurnWrites{writes: []TurnWrite{
		{ObjectType: "REQUIREMENT", ObjectID: "e1c25259", Number: "REQ-3706", Title: "REQ5209验证L1", URL: "/project-space/requirements/e1c25259"},
	}}
	worker := &Worker{turnWrites: stub, boardBaseURL: "https://codrive.example"}

	turn := TurnContext{TurnID: "turn-cancelled", MessageID: "om_x", ChatID: "oc_y"}
	queryCtx, cancel := context.WithCancel(WithTurnContext(context.Background(), turn))
	cancel() // 答复已生成完 —— 线上就是这个状态

	got := worker.turnWriteLinks(queryCtx)

	if stub.gotErr != nil {
		t.Fatalf("回捞收到了已取消的 ctx（%v）——正是线上那条 context canceled 的成因", stub.gotErr)
	}
	if !stub.hadDeadline {
		t.Fatal("回捞的 ctx 必须带超时：它是锦上添花，不能无限期拖住回复")
	}
	if stub.gotTurn.TurnID != turn.TurnID {
		t.Fatalf("回捞 ctx 丢了本轮锚点：got %q, want %q——失败日志就对不上这一轮了", stub.gotTurn.TurnID, turn.TurnID)
	}
	if !strings.Contains(got, "REQ-3706") {
		t.Fatalf("got %q, want 链接照常附上（queryCtx 取消不该影响回捞）", got)
	}
}

// 回复里的链接必须是 **markdown 锚链接**，不是裸 URL。
//
// 2026-09-25 线上截图暴露的问题：模型自己写的「打开需求」是锚链接，
// 而我们附的「本轮改动」是一长串裸地址糊在那里——靠 Lark 自动识别才变蓝，
// 又长又难读。Lark 两条渲染路径（卡片 tag=markdown、兜底消息 tag=md）都吃
// markdown，出 [文字](地址) 就能渲染成富文本。
func TestRenderTurnWriteLinksEmitsMarkdownAnchors(t *testing.T) {
	got := renderTurnWriteLinks([]TurnWrite{
		{ObjectType: "REQUIREMENT", ObjectID: "r1", Number: "REQ-1", Title: "支付重构", URL: "/project-space/requirements/r1"},
	}, "https://codrive.example/")

	want := "· [REQ-1 支付重构](https://codrive.example/project-space/requirements/r1)"
	if !strings.Contains(got, want) {
		t.Fatalf("got %q,\nwant markdown anchor %q", got, want)
	}
	// 裸地址不能再出现在锚点之外（"](" 之后的那次不算）。
	if strings.Contains(strings.ReplaceAll(got, want, ""), "https://") {
		t.Fatalf("got %q, want no bare URL outside the anchor", got)
	}
}

// 标题里的 ] 会把锚文本提前截断，把后半段地址漏成明文。
func TestRenderTurnWriteLinksEscapesBracketsInTitle(t *testing.T) {
	got := renderTurnWriteLinks([]TurnWrite{
		{ObjectType: "BUG", ObjectID: "b1", Number: "BUG-1", Title: "[紧急] 支付失败", URL: "/project-space/bugs/b1"},
	}, "https://codrive.example")

	if !strings.Contains(got, `\[紧急\]`) {
		t.Fatalf("got %q, want brackets escaped in the anchor text", got)
	}
	// 锚点结构必须完整：转义之后 ]( 只应出现一次。
	if n := strings.Count(got, "]("); n != 1 {
		t.Fatalf("got %q, want exactly one intact anchor, found %d", got, n)
	}
}

// 工具已经给了绝对地址时不要再拼基址，否则会出 https://base/https://…
func TestRenderTurnWriteLinksKeepsAbsoluteToolURL(t *testing.T) {
	got := renderTurnWriteLinks([]TurnWrite{
		{ObjectType: "REQUIREMENT", ObjectID: "r1", Number: "REQ-2", URL: "https://other.example/x?spaceId=s1"},
	}, "https://codrive.example")

	if !strings.Contains(got, "(https://other.example/x?spaceId=s1)") {
		t.Fatalf("got %q, want the absolute tool URL used as-is", got)
	}
	if strings.Contains(got, "codrive.example/https") {
		t.Fatalf("got %q, want no double-prefixed URL", got)
	}
}
