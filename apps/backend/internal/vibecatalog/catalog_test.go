package vibecatalog

import "testing"

func TestBuildItemsFiltersAndMapsVibeRows(t *testing.T) {
	t.Parallel()

	rows := []Row{
		{
			ID:            "1",
			SkillKey:      "tool-cursor-ui-craft-plugin",
			Name:          "Tool-Cursor-ui-craft-plugin",
			DisplayName:   "Cursor UI Craft",
			Status:        "ACTIVE",
			ToolType:      "Tool",
			FunctionGroup: "UI",
			StageLabel:    "UI设计/研发",
			Extra:         `{"vibe_catalog":true,"owner":"azra-ds","business":"通用","project_examples":"Gate Router","one_line_capability":"快速产出 web 端项目","advantages":"可视化插件调样式","disadvantages":"组件库仍需完善"}`,
		},
		{
			ID:            "2",
			SkillKey:      "non-vibe-skill",
			Name:          "ordinary-skill",
			Status:        "ACTIVE",
			ToolType:      "Skills",
			FunctionGroup: "FE",
			StageLabel:    "研发",
			Extra:         `{"owner":"someone"}`,
		},
		{
			ID:            "3",
			SkillKey:      "inactive-vibe-skill",
			Name:          "inactive-vibe-skill",
			Status:        "INACTIVE",
			ToolType:      "Skills",
			FunctionGroup: "FE",
			StageLabel:    "研发",
			Extra:         `{"vibe_catalog":true}`,
		},
	}

	items, err := BuildItems(rows)
	if err != nil {
		t.Fatalf("BuildItems error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}

	got := items[0]
	if got.Owner != "azra-ds" {
		t.Fatalf("owner = %q, want azra-ds", got.Owner)
	}
	if got.ProjectExamples != "Gate Router" {
		t.Fatalf("projectExamples = %q, want Gate Router", got.ProjectExamples)
	}
	if got.OneLineCapability != "快速产出 web 端项目" {
		t.Fatalf("oneLineCapability = %q", got.OneLineCapability)
	}
}

func TestBuildLandscapeAggregatesByConfiguredOrder(t *testing.T) {
	t.Parallel()

	items := []Item{
		{
			ID:                "1",
			Name:              "Tool-Cursor-ui-craft-plugin",
			ToolType:          "Tool",
			FunctionGroup:     "UI",
			StageLabel:        "UI设计/研发",
			OneLineCapability: "快速产出 web 端项目",
		},
		{
			ID:                "2",
			Name:              "Agent-FE-ray-dev-pipeline",
			ToolType:          "Agent",
			FunctionGroup:     "FE",
			StageLabel:        "研发",
			OneLineCapability: "研发流水线",
		},
		{
			ID:                "3",
			Name:              "Rule-FE-fomox-dev-consistency",
			ToolType:          "Rule",
			FunctionGroup:     "FE",
			StageLabel:        "研发",
			OneLineCapability: "研发约束",
		},
		{
			ID:                "4",
			Name:              "MCP-Context7-doc-query",
			ToolType:          "MCP",
			FunctionGroup:     "WBE",
			StageLabel:        "研发",
			OneLineCapability: "官方文档查询",
		},
	}

	got := BuildLandscape(items)

	if got.Summary.Total != 4 {
		t.Fatalf("summary.total = %d, want 4", got.Summary.Total)
	}
	if got.Summary.AgentSkillRuleCount != 2 {
		t.Fatalf("summary.agentSkillRuleCount = %d, want 2", got.Summary.AgentSkillRuleCount)
	}
	if got.Summary.ToolPlatformMcpCount != 2 {
		t.Fatalf("summary.toolPlatformMcpCount = %d, want 2", got.Summary.ToolPlatformMcpCount)
	}

	if len(got.GroupsByFunction) != 3 {
		t.Fatalf("len(groupsByFunction) = %d, want 3", len(got.GroupsByFunction))
	}
	if got.GroupsByFunction[0].Key != "UI" {
		t.Fatalf("first function key = %q, want UI", got.GroupsByFunction[0].Key)
	}
	if got.GroupsByFunction[1].Key != "FE" {
		t.Fatalf("second function key = %q, want FE", got.GroupsByFunction[1].Key)
	}

	if len(got.GroupsByType) != 4 {
		t.Fatalf("len(groupsByType) = %d, want 4", len(got.GroupsByType))
	}
	if got.GroupsByType[0].Key != "Agent" {
		t.Fatalf("first type key = %q, want Agent", got.GroupsByType[0].Key)
	}
	if got.GroupsByType[1].Key != "MCP" {
		t.Fatalf("second type key = %q, want MCP", got.GroupsByType[1].Key)
	}
	if got.GroupsByStage[0].Key != "UI设计/研发" {
		t.Fatalf("first stage key = %q, want UI设计/研发", got.GroupsByStage[0].Key)
	}
}
