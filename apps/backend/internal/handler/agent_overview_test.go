package handler

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestAgentOverviewExtraRoundTrip(t *testing.T) {
	overview := &types.SkillOverview{
		OneLineOverview: "识别需求规则与缺口",
		RequiredInputs:  []string{"需求文档"},
		ExpectedOutputs: []string{"评审清单"},
	}
	extra, err := encodeAgentExtra("", overview)
	if err != nil {
		t.Fatal(err)
	}
	got := agentOverviewFromExtra(extra)
	if got == nil || got.OneLineOverview != overview.OneLineOverview || got.RequiredInputs[0] != "需求文档" || got.ExpectedOutputs[0] != "评审清单" {
		t.Fatalf("unexpected overview round trip: %#v", got)
	}
}

func TestAgentOverviewExtraPreservesPlatformLink(t *testing.T) {
	overview := &types.SkillOverview{OneLineOverview: "平台概览", RequiredInputs: []string{"输入"}, ExpectedOutputs: []string{"输出"}}
	extra, err := encodeAgentExtra(`{"platformAgentId":"platform-1"}`, overview)
	if err != nil {
		t.Fatal(err)
	}
	if got := linkedPlatformAgentID(extra); got != "platform-1" {
		t.Fatalf("platform link lost: %q", got)
	}
	if got := agentOverviewFromExtra(extra); got == nil || got.OneLineOverview != "平台概览" {
		t.Fatalf("overview missing: %#v", got)
	}
}

func TestAgentDTOExposesPersistedOverview(t *testing.T) {
	overview := &types.SkillOverview{OneLineOverview: "动态概览", RequiredInputs: []string{"项目背景"}}
	extra, err := encodeAgentExtra("", overview)
	if err != nil {
		t.Fatal(err)
	}
	dto := toAgentDTO(agentRow{ID: "agent-1", ScopeType: "PRIVATE", Extra: extra}, agentOwner{Name: "测试用户"})
	if dto.Overview == nil || dto.Overview.RequiredInputs[0] != "项目背景" {
		t.Fatalf("dto overview missing: %#v", dto.Overview)
	}
}
