package logic

import (
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// 其它节点都完成后，最后一个非必需节点（常见 UI）被 skipped，或该角色已不在 enabledRoleKeys 里，
// 需求应判定为可完成。原先跳过卡片/改成员不会跑自动完成，status 会一直停在 ACTIVE。
func TestEnabledRequirementNodesAllClosedAfterSkippingLastUINode(t *testing.T) {
	t.Parallel()

	roleKeyByRoleID := map[string]string{
		"role-pd":  "PD",
		"role-dev": "DEV",
		"role-ui":  "UI",
	}
	active := map[string]bool{"PD": true, "DEV": true, "UI": true}

	nodes := []requirementNodeCloseRow{
		{NodeCode: "PRD", RoleID: "role-pd", Status: "done"},
		{NodeCode: "DEV", RoleID: "role-dev", Status: "done"},
		{NodeCode: "UI_DESIGN", RoleID: "role-ui", Status: "active"},
	}

	allDone, _, nonDone := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if allDone {
		t.Fatal("UI node still in progress, requirement must not auto-complete")
	}
	if len(nonDone) != 1 || nonDone[0] != "UI_DESIGN(active)" {
		t.Fatalf("nonDone = %v, want [UI_DESIGN(active)]", nonDone)
	}

	nodes[2].Status = "skipped"
	allDone, checked, nonDone := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if !allDone {
		t.Fatalf("skipping the last remaining UI node should complete the requirement, checked=%v nonDone=%v", checked, nonDone)
	}
	if len(nonDone) != 0 {
		t.Fatalf("nonDone = %v, want empty", nonDone)
	}
}

func TestEnabledRequirementNodesAllClosedIgnoresDisabledUIRole(t *testing.T) {
	t.Parallel()

	roleKeyByRoleID := map[string]string{
		"role-pd": "PD",
		"role-ui": "UI",
	}
	active := map[string]bool{"PD": true}

	nodes := []requirementNodeCloseRow{
		{NodeCode: "PRD", RoleID: "role-pd", Status: "done"},
		{NodeCode: "UI_DESIGN", RoleID: "role-ui", Status: "active"},
	}

	allDone, _, _ := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if !allDone {
		t.Fatal("disabled UI role must not block requirement completion")
	}
}

// 回归：节点自身角色（QC）未启用，但 default_task_rules 里有 PD 角色，
// PD 启用 → 测试验证节点可见 → 必须完成/跳过才能算需求自动完成。
// 之前只按节点自身 role_id 判定，QC 未启用就直接跳过 → 需求会被提前 DONE。
func TestRuleDrivenNodeStillBlocksCompletionWhenOwnRoleDisabled(t *testing.T) {
	t.Parallel()

	const (
		rolePD  = "11111111-1111-4111-8111-111111111111"
		rolePMO = "22222222-2222-4222-8222-222222222222"
		roleQC  = "33333333-3333-4333-8333-333333333333"
	)
	roleKeyByRoleID := map[string]string{
		rolePD:  "PD",
		rolePMO: "PMO",
		roleQC:  "QC",
	}
	active := map[string]bool{"PD": true, "PMO": true}

	// 测试验证节点：自身角色 QC + 默认任务规则里带 PD 验收/UI 验收（这里简化为 PD）。
	nodes := []requirementNodeCloseRow{
		{NodeCode: "PRD", RoleID: rolePD, Status: "done"},
		{NodeCode: "REVIEW", RoleID: rolePD, Status: "done"},
		{NodeCode: "SCHEDULING", RoleID: rolePMO, Status: "done"},
		{NodeCode: "TEST", RoleID: roleQC,
			DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"r1","title":"PD验收","roleId":"` + rolePD + `","taskKind":"operation"}]`, Valid: true},
			Status:           "pending",
		},
	}

	allDone, _, nonDone := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if allDone {
		t.Fatal("rule-driven visible node still pending must block requirement completion")
	}
	if len(nonDone) != 1 || nonDone[0] != "TEST(pending)" {
		t.Fatalf("nonDone = %v, want [TEST(pending)]", nonDone)
	}

	nodes[3].Status = "done"
	allDone, checked, nonDone := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if !allDone {
		t.Fatalf("once the rule-driven node is done, requirement must auto-complete: checked=%v nonDone=%v", checked, nonDone)
	}
}

// 节点同时带规则角色，且这些规则角色也都未启用 → 仍然不可见 → 不计入完成。
func TestRuleDrivenNodeHiddenWhenAllRuleRolesDisabled(t *testing.T) {
	t.Parallel()

	const (
		rolePD  = "11111111-1111-4111-8111-111111111111"
		rolePMO = "22222222-2222-4222-8222-222222222222"
		roleQC  = "33333333-3333-4333-8333-333333333333"
	)
	roleKeyByRoleID := map[string]string{
		rolePD:  "PD",
		rolePMO: "PMO",
		roleQC:  "QC",
	}
	active := map[string]bool{"PMO": true} // 只启用了 PMO

	nodes := []requirementNodeCloseRow{
		{NodeCode: "SCHEDULING", RoleID: rolePMO, Status: "done"},
		{NodeCode: "TEST", RoleID: roleQC,
			DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"r1","title":"PD验收","roleId":"` + rolePD + `","taskKind":"operation"}]`, Valid: true},
			Status:           "pending",
		},
	}

	allDone, _, nonDone := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if !allDone {
		t.Fatalf("TEST node must be hidden when neither its own role nor any rule role is active, nonDone=%v", nonDone)
	}
}

// skip_task_generation=true 的节点不依赖任何角色，恒视为可见 → 必须 done/skipped 才算完成。
func TestSkipTaskGenerationNodeAlwaysCountsAsVisible(t *testing.T) {
	t.Parallel()

	roleKeyByRoleID := map[string]string{"role-pd": "PD"}
	active := map[string]bool{"PD": true}

	nodes := []requirementNodeCloseRow{
		{NodeCode: "START", RoleID: "role-pd", SkipTaskGeneration: true, Status: "done"},
		{NodeCode: "PRD", RoleID: "role-pd", Status: "active"},
	}
	allDone, _, _ := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if allDone {
		t.Fatal("PRD is still active, requirement must not auto-complete")
	}
}

// 节点角色在角色目录里查不到 key → 按规则 4（算不出归属就不展示）跳过。
func TestNodeWithUnresolvableRoleIsTreatedAsHidden(t *testing.T) {
	t.Parallel()

	roleKeyByRoleID := map[string]string{"role-pd": "PD"} // role-deleted 不在表里
	active := map[string]bool{"PD": true}

	nodes := []requirementNodeCloseRow{
		{NodeCode: "PRD", RoleID: "role-pd", Status: "done"},
		{NodeCode: "GHOST", RoleID: "role-deleted", Status: "pending"},
	}
	allDone, _, _ := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, active)
	if !allDone {
		t.Fatal("node whose role cannot be resolved must not block completion")
	}
}

func TestIsRequirementUserUUIDRejectsFallbackActor(t *testing.T) {
	t.Parallel()

	if isRequirementUserUUID("u-pm") {
		t.Fatal("demo fallback actor must not be written to UUID columns")
	}
	if isRequirementUserUUID("user-pm") {
		t.Fatal("user key must not be written to UUID columns")
	}
	if !isRequirementUserUUID("3590bca0-d288-4297-bf2c-85af88de8ea5") {
		t.Fatal("valid UUID actor should be accepted")
	}
}

// 回归：completeRequirementCardState（完成卡片/成员分片/节点完成的共同收口）用的
// allVisibleRequirementCardsCompleted 必须与 autoCompleteRequirementWhenAllCardsDone、
// 流程图共用同一份可见性口径：节点自身角色 ∪ default_task_rules 角色，
// skip_task_generation 恒可见。之前只认节点自身 role_id，会把"自身角色未启用、
// 仅靠规则角色带出"的节点（如 测试验证）判成不可见 → 需求被提前 DONE。
func TestVisibleRequirementCardsCompletedByNodeVisibilityAlignsWithFlow(t *testing.T) {
	t.Parallel()

	const (
		rolePD = "11111111-1111-4111-8111-111111111111"
		roleQC = "33333333-3333-4333-8333-333333333333"
		roleUI = "44444444-4444-4444-8444-444444444444"
	)
	roleKeyByRoleID := map[string]string{rolePD: "PD", roleQC: "QC", roleUI: "UI"}
	active := map[string]bool{"PD": true} // 只启用了 PD

	nodes := []*model.RequirementNodes{
		{NodeCode: "PRD", RoleId: rolePD},
		// 测试验证：自身角色 QC 未启用，靠 default_task_rules 里的 PD 规则带出 → 可见。
		{NodeCode: "TEST", RoleId: roleQC,
			DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"r1","title":"PD验收","roleId":"` + rolePD + `","taskKind":"operation"}]`, Valid: true}},
		// UI 未启用 → 不可见。
		{NodeCode: "UI_DESIGN", RoleId: roleUI},
		// 换不到 role_key → 按规则 4 不可见。
		{NodeCode: "GHOST", RoleId: "role-deleted"},
		// skip_task_generation 恒可见。
		{NodeCode: "START", RoleId: roleQC, SkipTaskGeneration: true},
	}
	extra := lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{
		"PRD":       {Status: types.LifecycleCardStatusDone},
		"TEST":      {Status: types.LifecycleCardStatusActive},
		"UI_DESIGN": {Status: types.LifecycleCardStatusActive},
		"GHOST":     {Status: types.LifecycleCardStatusActive},
		"START":     {Status: types.LifecycleCardStatusDone},
	}}

	// 规则角色带出的 TEST 还在进行中 → 不能提前 DONE。
	if visibleRequirementCardsCompletedByNodeVisibility(extra, nodes, roleKeyByRoleID, active) {
		t.Fatal("rule-driven visible node still active must block requirement completion")
	}

	// TEST 完成后：UI/GHOST 不可见不计入 → 可以 DONE。
	extra.Cards["TEST"] = types.LifecycleCardState{Status: types.LifecycleCardStatusDone}
	if !visibleRequirementCardsCompletedByNodeVisibility(extra, nodes, roleKeyByRoleID, active) {
		t.Fatal("once the rule-driven node is done the requirement should complete")
	}

	// skip_task_generation 节点恒可见：它没完成就阻塞。
	extra.Cards["START"] = types.LifecycleCardState{Status: types.LifecycleCardStatusActive}
	if visibleRequirementCardsCompletedByNodeVisibility(extra, nodes, roleKeyByRoleID, active) {
		t.Fatal("skip_task_generation node is always visible and must block completion while active")
	}
}