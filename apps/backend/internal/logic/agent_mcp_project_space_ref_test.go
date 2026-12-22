package logic

import "testing"

// 2026-09-02 test 实测：库里 697 个项目有 3 个 space_id 为 NULL，
// 当时无条件构造 AgentObjectRef{ID: ""}，撞上 MCP 侧 stableObjectRef 的 min(1)，
// 整个 project.list 响应被判非法、工具返回 INTERNAL_ERROR 彻底不可用。
// 没有归属空间就如实给 null，别用空 id 的壳子冒充一个对象。
func TestAgentProjectSpaceRefReturnsNilForBlankSpace(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		if ref := agentProjectSpaceRef(blank, "任何名字"); ref != nil {
			t.Fatalf("blank space id %q must map to nil, got %+v", blank, ref)
		}
	}
}

func TestAgentProjectSpaceRefKeepsRealSpace(t *testing.T) {
	ref := agentProjectSpaceRef("  space-1  ", "  测试空间  ")
	if ref == nil {
		t.Fatal("a real space must not be dropped")
	}
	if ref.ID != "space-1" || ref.Name != "测试空间" {
		t.Fatalf("ref=%+v want trimmed id/name", ref)
	}
}
