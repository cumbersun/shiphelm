package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/model"
)

func TestRollbackActivitySourcePrefersPreRollbackVisibleNode(t *testing.T) {
	target := &model.RequirementNodes{Id: "scheduling", RequirementPhaseId: "phase-scheduling", SortOrder: 1, Title: "评估排期"}
	testNode := &model.RequirementNodes{Id: "test", RequirementPhaseId: "phase-test", SortOrder: 1, Title: "测试验证"}
	phaseOrder := map[string]int64{"phase-scheduling": 4, "phase-test": 6}

	id, fallback := rollbackActivitySource("pre-release", target, []*model.RequirementNodes{testNode}, phaseOrder)
	if id != "pre-release" || fallback != "" {
		t.Fatalf("source=(%q, %q), want pre-rollback visible node", id, fallback)
	}
}

func TestRollbackActivitySourceFallsBackToLastCompletedDownstream(t *testing.T) {
	target := &model.RequirementNodes{Id: "scheduling", RequirementPhaseId: "phase-scheduling", SortOrder: 1, Title: "评估排期"}
	testNode := &model.RequirementNodes{Id: "test", RequirementPhaseId: "phase-test", SortOrder: 1, Title: "测试验证"}
	phaseOrder := map[string]int64{"phase-scheduling": 4, "phase-test": 6}

	id, fallback := rollbackActivitySource("", target, []*model.RequirementNodes{testNode}, phaseOrder)
	if id != "test" || fallback != "测试验证" {
		t.Fatalf("source=(%q, %q), want completed downstream fallback", id, fallback)
	}
}
