package topic

import (
	"reflect"
	"testing"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
)

func TestExtractMentions(t *testing.T) {
	members := []mtopic.RoomMember{
		{AgentID: "pm", DisplayName: "产品经理"},
		{AgentID: "ux", DisplayName: "UX 设计师"},
		{AgentID: "arch", DisplayName: "架构师"},
	}
	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{"中文紧跟无空格", "@产品经理你怎么看？", []string{"pm"}},     // 关键：token 切分会失败，子串匹配命中
		{"@后带空格与标点", "我同意，@架构师 给个方案吧", []string{"arch"}},
		{"多词名去空格", "细节看一下 @UX设计师", []string{"ux"}},
		{"多词名带空格", "细节看一下 @UX 设计师", []string{"ux"}},
		{"无提及", "这块我来收尾，没问题", nil},
		{"有@但非成员", "发我邮箱 a@b.com", nil},
		{"显式优先", "随便写", nil}, // explicit 由下方单独验证
	}
	for _, c := range cases {
		got := extractMentions(c.content, members, nil)
		if c.name == "显式优先" {
			got = extractMentions(c.content, members, []string{"pm"})
			c.want = []string{"pm"}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: extractMentions(%q) = %v, want %v", c.name, c.content, got, c.want)
		}
	}
}

func targets(cs []reactionCandidate) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.target)
	}
	return out
}

func TestSelectReactiveTargets(t *testing.T) {
	depthCap := maxReactionDepth // 3

	t.Run("basic trigger excludes self", func(t *testing.T) {
		cands := []reactionCandidate{
			{target: "pm", sourceID: "m1", sourceAgent: "ux", sourceName: "UX"},
			{target: "ux", sourceID: "m1", sourceAgent: "ux", sourceName: "UX"}, // 自我 @ → 跳过
		}
		picked, st := selectReactiveTargets(cands, mtopic.DiscussionState{}, depthCap)
		if got := targets(picked); len(got) != 1 || got[0] != "pm" {
			t.Fatalf("want [pm], got %v", got)
		}
		if st.ReactiveTurnsUsed != 1 || st.Depth != 1 || st.ReactionsByAgent["pm"] != 1 {
			t.Fatalf("unexpected state: %+v", st)
		}
	})

	t.Run("dedup same (target,source)", func(t *testing.T) {
		cands := []reactionCandidate{
			{target: "pm", sourceID: "m1", sourceAgent: "ux"},
			{target: "pm", sourceID: "m1", sourceAgent: "ux"}, // 同波重复
		}
		picked, _ := selectReactiveTargets(cands, mtopic.DiscussionState{}, depthCap)
		if len(picked) != 1 {
			t.Fatalf("want 1, got %d", len(picked))
		}
		// 已记录的 key 在后续波也不再触发。
		st := mtopic.DiscussionState{ReactiveTurnsUsed: 1, Depth: 1, ReactionsByAgent: map[string]int{"pm": 1}, TriggeredKeys: []string{"pm|m1"}}
		again, _ := selectReactiveTargets([]reactionCandidate{{target: "pm", sourceID: "m1", sourceAgent: "ux"}}, st, depthCap)
		if len(again) != 0 {
			t.Fatalf("want 0 on repeat key, got %d", len(again))
		}
	})

	t.Run("per-agent cap (2)", func(t *testing.T) {
		st := mtopic.DiscussionState{ReactiveTurnsUsed: 2, Depth: 1, ReactionsByAgent: map[string]int{"pm": maxReactionsPerAgent}}
		picked, _ := selectReactiveTargets([]reactionCandidate{{target: "pm", sourceID: "m9", sourceAgent: "ux"}}, st, depthCap)
		if len(picked) != 0 {
			t.Fatalf("want 0 when pm at cap, got %d", len(picked))
		}
	})

	t.Run("total cap (6)", func(t *testing.T) {
		st := mtopic.DiscussionState{ReactiveTurnsUsed: maxReactiveTurns - 1, Depth: 2}
		cands := []reactionCandidate{
			{target: "a", sourceID: "m1", sourceAgent: "z"},
			{target: "b", sourceID: "m1", sourceAgent: "z"}, // 超出总额，应被截断
		}
		picked, st2 := selectReactiveTargets(cands, st, depthCap)
		if len(picked) != 1 {
			t.Fatalf("want 1 (total cap), got %d", len(picked))
		}
		if st2.ReactiveTurnsUsed != maxReactiveTurns {
			t.Fatalf("want used=%d, got %d", maxReactiveTurns, st2.ReactiveTurnsUsed)
		}
	})

	t.Run("depth cap stops wave", func(t *testing.T) {
		st := mtopic.DiscussionState{ReactiveTurnsUsed: 2, Depth: depthCap}
		picked, _ := selectReactiveTargets([]reactionCandidate{{target: "pm", sourceID: "m1", sourceAgent: "ux"}}, st, depthCap)
		if len(picked) != 0 {
			t.Fatalf("want 0 at depth cap, got %d", len(picked))
		}
	})

	t.Run("does not mutate caller state", func(t *testing.T) {
		orig := mtopic.DiscussionState{ReactiveTurnsUsed: 1, Depth: 1, ReactionsByAgent: map[string]int{"pm": 1}, TriggeredKeys: []string{"pm|m0"}}
		_, _ = selectReactiveTargets([]reactionCandidate{{target: "pm", sourceID: "m1", sourceAgent: "ux"}}, orig, depthCap)
		if orig.ReactiveTurnsUsed != 1 || orig.Depth != 1 || orig.ReactionsByAgent["pm"] != 1 || len(orig.TriggeredKeys) != 1 {
			t.Fatalf("caller state mutated: %+v", orig)
		}
	})
}
