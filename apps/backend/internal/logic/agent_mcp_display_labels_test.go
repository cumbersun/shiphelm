package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type agentBugTitleRequirementsModel struct {
	model.RequirementsModel
	rows    []*model.Requirements
	calls   int
	lastIDs []string
}

func (m *agentBugTitleRequirementsModel) FindByIDs(_ context.Context, ids []string) ([]*model.Requirements, error) {
	m.calls++
	m.lastIDs = append([]string(nil), ids...)
	return m.rows, nil
}

func TestAgentMCPDisplayLabels(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "requirement status", got: agentRequirementStatusLabel("in_progress"), want: "进行中"},
		{name: "bug status", got: agentBugStatusLabel("handling"), want: "处理中"},
		{name: "bug severity", got: agentBugSeverityLabel("critical"), want: "严重 P1"},
		{name: "bug type", got: agentBugTypeLabel("functional"), want: "功能逻辑问题"},
		{name: "new bug type", got: agentBugTypeLabel("edge_case"), want: "异常边界问题"},
		{name: "legacy render bug type", got: agentBugTypeLabel("render"), want: "UI问题"},
		{name: "legacy data bug type", got: agentBugTypeLabel("data"), want: "数据问题"},
		{name: "unknown enum", got: agentBugTypeLabel("custom"), want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.got != test.want {
				t.Fatalf("label=%q want=%q", test.got, test.want)
			}
		})
	}
}

func TestToAgentBugListItemIncludesDisplayLabels(t *testing.T) {
	got := toAgentBugListItem(types.BugListItemData{
		Id: "bug-1", BugNo: "BUG-1", Title: "登录失败",
		Status: "handling", Severity: "critical", BugType: "functional",
	})
	if got.StatusLabel != "处理中" || got.SeverityLabel != "严重 P1" || got.BugTypeLabel != "功能逻辑问题" {
		t.Fatalf("item=%+v", got)
	}
}

func TestEnrichAgentBugRequirementTitlesUsesOneBatch(t *testing.T) {
	requirements := &agentBugTitleRequirementsModel{rows: []*model.Requirements{
		{Id: "req-1", Title: "支付链路重构"},
		{Id: "req-2", Title: "创刊二期"},
	}}
	logic := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: requirements,
	}})
	items := []types.AgentBugListItem{
		{ID: "bug-1", RequirementID: "req-1"},
		{ID: "bug-2", RequirementID: "req-1"},
		{ID: "bug-3", RequirementID: "req-2"},
		{ID: "bug-4"},
	}

	if err := logic.enrichAgentBugRequirementTitles(items); err != nil {
		t.Fatal(err)
	}
	if requirements.calls != 1 || strings.Join(requirements.lastIDs, ",") != "req-1,req-2" {
		t.Fatalf("batch calls=%d ids=%v", requirements.calls, requirements.lastIDs)
	}
	if items[0].RequirementTitle != "支付链路重构" || items[1].RequirementTitle != "支付链路重构" || items[2].RequirementTitle != "创刊二期" {
		t.Fatalf("items=%+v", items)
	}
}
