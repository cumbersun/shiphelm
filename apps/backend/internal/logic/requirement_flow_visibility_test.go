package logic

import (
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// 这些用例逐条对齐原前端 flowVisibility.ts 的行为，是"规则下沉后两端不漂移"的看门测试。
// 改动判定规则时，这里和前端的预期必须一起改——或者更好：只改这里，前端读 Visible 字段。

func TestBuildRequirementActiveRoleKeysUnionsAllThreeSources(t *testing.T) {
	t.Parallel()

	active := BuildRequirementActiveRoleKeys(
		[]string{" pd ", "QA"}, // 大小写与空格都要归一化
		[]types.LifecycleProjectRoleGroup{
			{RoleKey: "FE", Users: []types.LifecycleProjectRoleUser{{UserID: "u-1"}}},
			{RoleKey: "BE", Users: []types.LifecycleProjectRoleUser{{}}}, // 空角色槽，不算活跃
		},
		map[string][]string{
			"UI":  {"张三"},
			"OPS": {"-", " "}, // 占位符不算人
		},
	)

	for _, want := range []string{"PD", "QA", "FE", "UI"} {
		if !active[want] {
			t.Fatalf("角色 %s 应当活跃，实际 active=%v", want, active)
		}
	}
	for _, notWant := range []string{"BE", "OPS"} {
		if active[notWant] {
			t.Fatalf("角色 %s 不该活跃（没有真实用户），实际 active=%v", notWant, active)
		}
	}
}

func TestBuildRequirementActiveRoleKeysIgnoresWatchers(t *testing.T) {
	active := BuildRequirementActiveRoleKeys(nil, []types.LifecycleProjectRoleGroup{
		{RoleKey: "QC", MemberType: "WATCHER", Users: []types.LifecycleProjectRoleUser{{UserID: "watcher"}}},
	}, nil)
	if active["QC"] {
		t.Fatalf("watcher role must not activate a node: %v", active)
	}
}

func TestShouldShowFlowCardByRoleKeys(t *testing.T) {
	t.Parallel()

	active := map[string]bool{"PD": true}

	// 规则 1：skipTaskGeneration 恒可见，哪怕角色对不上。
	if !ShouldShowFlowCardByRoleKeys(true, []string{"NOBODY"}, active) {
		t.Fatal("skipTaskGeneration 的卡片必须恒可见")
	}
	// 规则 4：没有角色的卡片不可见。
	if ShouldShowFlowCardByRoleKeys(false, nil, active) {
		t.Fatal("没有角色归属的卡片不该可见")
	}
	if ShouldShowFlowCardByRoleKeys(false, []string{"", "   "}, active) {
		t.Fatal("角色全为空白的卡片不该可见")
	}
	// 规则 5：有交集才可见，且比较前要归一化。
	if !ShouldShowFlowCardByRoleKeys(false, []string{" pd "}, active) {
		t.Fatal("角色 key 应当在归一化后匹配上")
	}
	if ShouldShowFlowCardByRoleKeys(false, []string{"QA"}, active) {
		t.Fatal("未启用角色的卡片不该可见")
	}
}

// 回归：REQ-1861 那种"只启用 PD验收 和 收益评估"的需求，实施阶段的节点必须被判为不可见，
// 否则 Abee 会把卡点算到一个这条需求上根本不存在的节点上。
func TestDisabledImplementationNodesAreHiddenForAcceptanceOnlyRequirement(t *testing.T) {
	t.Parallel()

	active := BuildRequirementActiveRoleKeys([]string{"PD", "BA"}, nil, nil)

	roleKeyByRoleID := map[string]string{"role-dev": "DEV"}
	implementationCard := types.LifecyclePhaseCard{
		NodeCode: "V1",
		Title:    "技术架构预研",
		Roles:    []types.CardRole{{RoleID: "role-dev"}}, // 只有 roleId，需要经目录换 key
	}
	if ShouldShowRequirementFlowCard(implementationCard, active, roleKeyByRoleID) {
		t.Fatal("未启用的实施节点必须不可见")
	}

	acceptanceCard := types.LifecyclePhaseCard{
		NodeCode: "P3",
		Title:    "PD验收",
		Roles:    []types.CardRole{{RoleKey: "PD"}},
	}
	if !ShouldShowRequirementFlowCard(acceptanceCard, active, roleKeyByRoleID) {
		t.Fatal("已启用的验收节点必须可见")
	}
}

func TestParseEnabledRoleKeysFromExtraJSONIsFaultTolerant(t *testing.T) {
	t.Parallel()

	got := parseEnabledRoleKeysFromExtraJSON(`{"lifecycle":{"enabledRoleKeys":["PD","QA"]}}`)
	if len(got) != 2 || got[0] != "PD" || got[1] != "QA" {
		t.Fatalf("正常 extra 应解析出两个角色，实际 %v", got)
	}
	// 脏数据一律降级成空，不能让读接口整个报错。
	for _, raw := range []string{"", "   ", "not json", `{"lifecycle":"broken"}`, `{}`} {
		if got := parseEnabledRoleKeysFromExtraJSON(raw); len(got) != 0 {
			t.Fatalf("脏 extra %q 应降级为空，实际 %v", raw, got)
		}
	}
}

func TestRequirementNodeRoleIDsDedupes(t *testing.T) {
	t.Parallel()

	rows := []*model.RequirementNodes{
		{RoleId: "r-1"}, {RoleId: " r-1 "}, {RoleId: "r-2"},
		{RoleId: "", DefaultTaskRules: sql.NullString{String: `[{"ruleKey":"qc","title":"验收","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation"}]`, Valid: true}}, nil,
	}
	got := requirementNodeRoleIDs(rows)
	if len(got) != 3 || got[0] != "r-1" || got[1] != "r-2" || got[2] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("节点所属角色和任务规则角色都应保留且去重，实际 %v", got)
	}
}

// T38 补漏的看门测试：nodes[] 必须与 cards 走同一份可见性规则——
// 未启用角色的节点不进 payload，skipTaskGeneration 的节点恒可见，
// 换不到 role_key 的节点按规则 4 判不可见（不静默放行）。
func TestNodesVisibilityUsesSharedRule(t *testing.T) {
	t.Parallel()

	active := map[string]bool{"PD": true}
	roleKeyByID := map[string]string{"r-pd": "PD", "r-ui": "UI"}

	show := func(skip bool, roleID string) bool {
		return ShouldShowFlowCardByRoleKeys(skip, []string{roleKeyByID[roleID]}, active)
	}
	if !show(false, "r-pd") {
		t.Fatal("启用角色的节点必须可见")
	}
	if show(false, "r-ui") {
		t.Fatal("未启用角色的节点必须被过滤")
	}
	if !show(true, "r-ui") {
		t.Fatal("skipTaskGeneration 节点恒可见")
	}
	if show(false, "r-unknown") {
		t.Fatal("换不到 role_key 的节点应判不可见")
	}
}
