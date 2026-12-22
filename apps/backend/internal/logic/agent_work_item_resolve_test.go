package logic

import (
	"testing"
)

// ⑦ entity.resolve 认 WI- 编号。
//
// 这条缺陷最容易"只修一半"：SQL 的 WHERE 是**预筛闸门**，Go 侧的 tier 是二次过滤。
// 只改一处，现象都是"改了等于没改"。所以两处各有一条测试：
//   - 这里测 tier（Go 侧）；
//   - work_items_model_test.go 里测 WHERE 的 SQL 形状。

func TestAgentWorkItemMatchTier(t *testing.T) {
	const (
		id    = "9f1d1d18-0000-4000-8000-000000000001"
		no    = "WI-38838"
		title = "需求开发"
		state = "in_progress"
	)
	cases := []struct {
		name  string
		query string
		want  agentMatchTier
	}{
		{"稳定 ID 精确命中", id, agentMatchExactID},
		{"编号精确命中", "WI-38838", agentMatchExactNumber},
		{"编号大小写不敏感", "wi-38838", agentMatchExactNumber},
		{"只给数字也按编号命中", "38838", agentMatchExactNumber},
		{"标题精确命中", title, agentMatchExactName},
		{"标题子串", "需求", agentMatchSubstring},
		{"状态子串", "progress", agentMatchSubstring},
		{"完全不相干", "毫不相干的内容", agentMatchNone},
		{"空查询", "", agentMatchNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := agentWorkItemMatchTier(tc.query, id, no, title, state)
			if got != tc.want {
				t.Fatalf("agentWorkItemMatchTier(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

// TestAgentWorkItemNumberOutranksTitle 编号精确命中必须压过"标题恰好同名"。
//
// finalizeAgentEntityResolution 只保留最高 tier 的候选。
// 如果编号命中给的是 agentMatchExactName，那么当另一条工作项的标题恰好
// 叫 "WI-38838" 时，两者同级 → 返回 ambiguous → 模型回头问用户"你说的是哪一个"，
// 而用户明明给的就是唯一编号。
func TestAgentWorkItemNumberOutranksTitle(t *testing.T) {
	byNumber := agentWorkItemMatchTier("WI-38838", "id-1", "WI-38838", "随便什么标题", "")
	byTitle := agentWorkItemMatchTier("WI-38838", "id-2", "WI-99999", "WI-38838", "")
	if byNumber <= byTitle {
		t.Fatalf("编号精确命中(%v)必须高于标题同名(%v)，否则唯一命中会退化成 ambiguous", byNumber, byTitle)
	}
}

// TestAgentWorkItemMatchTierHandlesEmptyNo 编号为空的存量数据不能误命中。
// REQ-3774 遗留的 9 条 work_item_no 为 NULL 的行就属于这种。
func TestAgentWorkItemMatchTierHandlesEmptyNo(t *testing.T) {
	if got := agentWorkItemMatchTier("WI-38838", "id-1", "", "标题", ""); got != agentMatchNone {
		t.Fatalf("编号为空时不应命中编号，实际 %v", got)
	}
	// 但标题仍然该正常工作。
	if got := agentWorkItemMatchTier("标题", "id-1", "", "标题", ""); got != agentMatchExactName {
		t.Fatalf("编号为空不该影响标题匹配，实际 %v", got)
	}
}
