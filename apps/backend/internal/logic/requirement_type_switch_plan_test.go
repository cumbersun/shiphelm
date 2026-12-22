package logic

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

func TestTypeSwitchCurrentPhaseCodeKeepsPreviousWhenUnmatched(t *testing.T) {
	if got := typeSwitchCurrentPhaseCode("implement", "START"); got != "IMPLEMENT" {
		t.Fatalf("matched phase = %q", got)
	}
	if got := typeSwitchCurrentPhaseCode("", "start"); got != "START" {
		t.Fatalf("unmatched phase must keep the previous code, got %q", got)
	}
}

func TestCanSwitchRequirementStatus(t *testing.T) {
	for _, status := range []string{"DONE", "TERMINATED", "COMPLETED", "CANCELLED", "ARCHIVED", " done "} {
		if canSwitchRequirementStatus(status) {
			t.Fatalf("status %q must be rejected", status)
		}
	}
	if !canSwitchRequirementStatus("ACTIVE") {
		t.Fatal("active requirement must be switchable")
	}
}

func tsRule(key, title, role, kind, subType string) typeSwitchRule {
	return typeSwitchRule{RuleKey: key, Title: title, RoleKey: role, RoleCategory: role, TaskKind: kind, TaskSubType: subType}
}

func tsTemplateNode(phase string, phaseOrder int, code, title, role string, rules ...typeSwitchRule) typeSwitchTemplateNode {
	return typeSwitchTemplateNode{PhaseCode: phase, PhaseOrder: phaseOrder, NodeCode: code, Title: title, RoleKey: role, RoleCategory: role, SortOrder: 1, Rules: rules}
}

func regularTemplateForTest() typeSwitchTemplate {
	return typeSwitchTemplate{ID: "tpl-regular", Name: "常规需求", Type: requirementTypeProduct, Version: 1, Nodes: []typeSwitchTemplateNode{
		tsTemplateNode("START", 1, "start_1", "新建", "PD"),
		tsTemplateNode("RESEARCH", 2, "research_1", "需求设计", "PD", tsRule("research_1", "产品方案设计", "PD", "delivery", ""), tsRule("research_2", "UI设计", "UI", "delivery", "")),
		tsTemplateNode("REVIEW", 3, "review_1", "需求外审", "PD", tsRule("review_1", "需求外审", "PD", "operation", "review")),
		tsTemplateNode("SCHEDULING", 4, "scheduling_1", "评估排期", "PMO", tsRule("scheduling_1", "评估排期", "PMO", "operation", "default")),
		tsTemplateNode("IMPLEMENT", 5, "implement_1", "开发联调", "DEV", tsRule("implement_1", "开发联调", "DEV", "delivery", "")),
		tsTemplateNode("TEST", 6, "test_1", "测试验证", "QC",
			tsRule("test_1", "测试验证", "QC", "delivery", ""), tsRule("test_2", "PD验收", "PD", "operation", "default"),
			tsRule("test_3", "UI验收", "UI", "operation", "default"), tsRule("sec_1", "SEC验证", "SEC", "delivery", "")),
		tsTemplateNode("PRE_RELEASE", 7, "pre_release_1", "预发验证", "PD", tsRule("pre_1", "PD预发验收", "PD", "delivery", "")),
		tsTemplateNode("RELEASE", 8, "release_1", "生产发布", "DEV",
			tsRule("release_1", "发布", "DEV", "operation", "release"), tsRule("release_2", "线上验收", "QC", "operation", "release"),
			tsRule("release_pd", "PD生产验收", "PD", "delivery", "")),
	}}
}

func quickTemplateForTest() typeSwitchTemplate {
	return typeSwitchTemplate{ID: "tpl-quick", Name: "快速优化", Type: requirementTypeQuick, Version: 1, Nodes: []typeSwitchTemplateNode{
		tsTemplateNode("START", 1, "start_1", "新建", "PD"),
		tsTemplateNode("IMPLEMENT", 2, "implement_1", "开发联调", "DEV", tsRule("implement_1", "开发联调", "DEV", "delivery", "")),
		tsTemplateNode("TEST", 3, "test_1", "测试验证", "QC", tsRule("test_1", "测试验证", "QC", "delivery", "")),
		tsTemplateNode("RELEASE", 4, "release_1", "生产发布", "DEV",
			tsRule("release_1", "发布", "DEV", "operation", "default"), tsRule("release_2", "线上验收", "QC", "operation", "default")),
	}}
}

// regularNodesForTest materialises the regular template as requirement nodes.
// Nodes before currentCode are done, currentCode is active and later nodes pending.
func regularNodesForTest(currentCode string) []typeSwitchNode {
	tpl := regularTemplateForTest()
	nodes := make([]typeSwitchNode, 0, len(tpl.Nodes))
	status := "done"
	for _, n := range tpl.Nodes {
		if n.NodeCode == currentCode {
			status = "active"
		}
		nodes = append(nodes, typeSwitchNode{ID: "node-" + n.NodeCode, PhaseCode: n.PhaseCode, NodeCode: n.NodeCode, Title: n.Title, Status: status, RoleKey: n.RoleKey, RoleCategory: n.RoleCategory, Rules: n.Rules})
		if status == "active" {
			status = "pending"
		}
	}
	return nodes
}

func participantsForTest() []typeSwitchParticipant {
	return []typeSwitchParticipant{
		{ID: "p-pm", UserID: "u-pm", RoleKey: "PMO", RoleCategory: "PM", MemberType: "PARTICIPANT"},
		{ID: "p-pd", UserID: "u-pd", RoleKey: "PD", RoleCategory: "PD", MemberType: "PARTICIPANT"},
		{ID: "p-ui", UserID: "u-ui", RoleKey: "UI", RoleCategory: "UI", MemberType: "PARTICIPANT"},
		{ID: "p-be", UserID: "u-be", RoleKey: "BE", RoleCategory: "DEV", MemberType: "PARTICIPANT"},
		{ID: "p-qc", UserID: "u-qc", RoleKey: "QC", RoleCategory: "QC", MemberType: "PARTICIPANT"},
		{ID: "p-sec", UserID: "u-sec", RoleKey: "SEC", RoleCategory: "SEC", MemberType: "PARTICIPANT"},
		{ID: "p-watch", UserID: "u-watch", RoleKey: "UI", RoleCategory: "UI", MemberType: "WATCHER"},
	}
}

func planNodeActions(plan typeSwitchPlan) map[string]string {
	out := map[string]string{}
	for _, n := range plan.Nodes {
		out[n.Key] = n.Action + ":" + n.ToStatus
	}
	return out
}

func sortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func TestTypeSwitchPlanNoopAndUnsupported(t *testing.T) {
	plan, err := buildTypeSwitchPlan(typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeProduct}, regularTemplateForTest())
	if err != nil || !plan.Noop || len(plan.Nodes) != 0 {
		t.Fatalf("same type must be a strict no-op, plan=%+v err=%v", plan, err)
	}
	if _, err := buildTypeSwitchPlan(typeSwitchState{CurrentType: "REVIEW", TargetType: requirementTypeQuick}, quickTemplateForTest()); err == nil {
		t.Fatal("unsupported current type must be rejected")
	}
	if _, err := buildTypeSwitchPlan(typeSwitchState{CurrentType: requirementTypeProduct, TargetType: "REVIEW"}, quickTemplateForTest()); err == nil {
		t.Fatal("unsupported target type must be rejected")
	}
}

func TestTypeSwitchPlanAllowsNonStandardPhases(t *testing.T) {
	target := typeSwitchTemplate{ID: "tpl-custom", Name: "常规需求", Type: requirementTypeProduct, Nodes: []typeSwitchTemplateNode{
		tsTemplateNode("DESIGN", 1, "design_1", "需求发布", "DEV"),
	}}
	state := typeSwitchState{CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "n1", Nodes: []typeSwitchNode{
		{ID: "n1", PhaseCode: "DESIGN", NodeCode: "old_design", Title: "需求发布", Status: "active", RoleKey: "DEV"},
	}}
	plan, err := buildTypeSwitchPlan(state, target)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Nodes[0].Action != typeSwitchActionKeep || plan.Nodes[0].NodeID != "n1" || plan.TargetCurrentNodeKey != "DESIGN:design_1" {
		t.Fatalf("same title must be kept across phase codes: %+v", plan.Nodes)
	}
}

func TestTypeSwitchPlanRejectsDuplicateTitles(t *testing.T) {
	target := quickTemplateForTest()
	target.Nodes[1].Title = "新建"
	state := typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, Nodes: regularNodesForTest("start_1")}
	if _, err := buildTypeSwitchPlan(state, target); err == nil {
		t.Fatal("duplicate target titles must reject the switch")
	}
	state.Nodes = append(state.Nodes, typeSwitchNode{ID: "dup", PhaseCode: "IMPLEMENT", NodeCode: "implement_2", Title: "开发联调", Status: "pending"})
	if _, err := buildTypeSwitchPlan(state, quickTemplateForTest()); err == nil {
		t.Fatal("duplicate active titles must reject the switch")
	}
}

func TestTypeSwitchPlanRegularToQuickNodesAndPosition(t *testing.T) {
	cases := []struct {
		current, targetCurrent string
	}{
		{"start_1", "START:start_1"},
		{"research_1", ""},
		{"review_1", ""},
		{"scheduling_1", ""},
		{"implement_1", "IMPLEMENT:implement_1"},
		{"test_1", "TEST:test_1"},
		{"pre_release_1", ""},
		{"release_1", "RELEASE:release_1"},
	}
	for _, tc := range cases {
		t.Run(tc.current, func(t *testing.T) {
			state := typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-" + tc.current, Nodes: regularNodesForTest(tc.current), Participants: participantsForTest()}
			plan, err := buildTypeSwitchPlan(state, quickTemplateForTest())
			if err != nil {
				t.Fatal(err)
			}
			if plan.TargetCurrentNodeKey != tc.targetCurrent || plan.ReopenTargetCurrent {
				t.Fatalf("target current=%s reopen=%v, want %s without reopening nodes", plan.TargetCurrentNodeKey, plan.ReopenTargetCurrent, tc.targetCurrent)
			}
			actions := planNodeActions(plan)
			for _, key := range []string{"RESEARCH:research_1", "REVIEW:review_1", "SCHEDULING:scheduling_1", "PRE_RELEASE:pre_release_1"} {
				if got := actions[key]; len(got) < 7 || got[:7] != "archive" {
					t.Fatalf("%s must be archived, got %q", key, got)
				}
			}
			for _, key := range []string{"START:start_1", "IMPLEMENT:implement_1", "TEST:test_1", "RELEASE:release_1"} {
				if got := actions[key]; len(got) < 4 || got[:4] != "keep" {
					t.Fatalf("%s must keep its node id, got %q", key, got)
				}
			}
			for _, n := range plan.Nodes {
				if n.Action == "keep" && n.NodeID != "node-"+n.Target.NodeCode {
					t.Fatalf("kept node must reuse the original id: %+v", n)
				}
				if n.Action == "keep" && n.ToStatus != n.FromStatus {
					t.Fatalf("node selection must not change node status: %+v", n)
				}
			}
		})
	}
}

func TestTypeSwitchPlanRegularToQuickTasks(t *testing.T) {
	state := typeSwitchState{
		CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-test_1",
		Nodes:        regularNodesForTest("test_1"),
		Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-design", NodeID: "node-research_1", Title: "产品方案设计", Status: "completed", RuleKey: "research_1", RoleKey: "PD", RoleCategory: "PD", TaskKind: "delivery"},
			{ID: "t-review", NodeID: "node-start_1", Title: "需求信息审查", Status: "in_progress", WorkItemType: "review", ReviewType: "REQUIREMENT_INFO_REVIEW", RoleKey: "PD", RoleCategory: "PD"},
			{ID: "t-qc", NodeID: "node-test_1", Title: "测试验证", Status: "in_progress", RuleKey: "test_1", RoleKey: "QC", RoleCategory: "QC", TaskKind: "delivery"},
			{ID: "t-pd-accept", NodeID: "node-test_1", Title: "PD验收", Status: "completed", RuleKey: "test_2", RoleKey: "PD", RoleCategory: "PD", TaskKind: "operation", TaskSubType: "default"},
			{ID: "t-ui-accept", NodeID: "node-test_1", Title: "UI验收", Status: "pending", RuleKey: "test_3", RoleKey: "UI", RoleCategory: "UI", TaskKind: "operation", TaskSubType: "default"},
			{ID: "t-sec", NodeID: "node-test_1", Title: "SEC验证", Status: "pending", RuleKey: "sec_1", RoleKey: "SEC", RoleCategory: "SEC", TaskKind: "delivery"},
			{ID: "t-manual", NodeID: "node-test_1", Title: "手动补测", Status: "pending", RoleKey: "QC", RoleCategory: "QC"},
			{ID: "t-release", NodeID: "node-release_1", Title: "发布", Status: "pending", RuleKey: "release_1", RoleKey: "DEV", RoleCategory: "DEV", TaskKind: "operation", TaskSubType: "release"},
			{ID: "t-release-pd", NodeID: "node-release_1", Title: "PD生产验收", Status: "pending", RuleKey: "release_pd", RoleKey: "PD", RoleCategory: "PD", TaskKind: "delivery"},
		},
	}
	plan, err := buildTypeSwitchPlan(state, quickTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	wantArchived := []string{"t-design", "t-pd-accept", "t-release-pd", "t-review", "t-sec", "t-ui-accept"}
	if got := sortedStrings(plan.ArchiveTaskIDs); !reflect.DeepEqual(got, wantArchived) {
		t.Fatalf("archived tasks = %v, want %v", got, wantArchived)
	}
	if len(plan.RuleKeyChanges) != 0 {
		t.Fatalf("matching rule keys must stay unchanged: %v", plan.RuleKeyChanges)
	}
	// 快速优化的 release_1/release_2 规则 taskSubType=default 与常规需求的 release 不同，
	// 旧任务保留但不覆盖新规则，应为两者各生成一个新任务。
	gotGen := map[string]bool{}
	for _, g := range plan.Generate {
		gotGen[g.Rule.RuleKey] = true
	}
	if len(plan.Generate) != 2 || !gotGen["release_1"] || !gotGen["release_2"] {
		t.Fatalf("quick flow should generate release_1 and release_2 with default subtype: %+v", plan.Generate)
	}
}

func TestTypeSwitchPlanDoesNotDuplicateExistingStartTask(t *testing.T) {
	quick := quickTemplateForTest()
	quick.Nodes[0].SkipTaskGeneration = false
	quick.Nodes[0].Rules = []typeSwitchRule{tsRule("start_new", "新建", "PD", "operation", "default")}
	nodes := regularNodesForTest("start_1")
	state := typeSwitchState{
		CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-start_1",
		Nodes: nodes, Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-start", NodeID: "node-start_1", Title: "新建", Status: "pending", RoleKey: "PD", RoleCategory: "PD"},
		},
	}
	plan, err := buildTypeSwitchPlan(state, quick)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range plan.Generate {
		if g.NodeKey == "START:start_1" {
			t.Fatalf("existing 新建 task must cover the template rule, generated %+v", plan.Generate)
		}
	}

	state.Tasks[0].RuleKey = ""
	state.Tasks[0].TaskKind = "operation"
	state.Tasks[0].TaskSubType = "default"
	plan, err = buildTypeSwitchPlan(state, quick)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range plan.Generate {
		if g.Rule.RuleKey == "start_new" {
			t.Fatalf("same title, role and subtype must not be created again, generated %+v", plan.Generate)
		}
	}
}

func TestTypeSwitchPlanQuickRestoresOpenInfoReview(t *testing.T) {
	nodes := quickNodesForTest("implement_1")
	nodes = append(nodes, typeSwitchNode{ID: "node-research_1", PhaseCode: "RESEARCH", NodeCode: "research_1", Title: "需求设计", Status: "done", History: true})
	state := typeSwitchState{
		CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-implement_1",
		Nodes: nodes, Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-info", NodeID: "node-start_1", Title: "需求信息审查", Status: "in_progress", WorkItemType: "review", ReviewType: "REQUIREMENT_INFO_REVIEW", Archived: true},
			{ID: "t-quality", NodeID: "node-research_1", Title: "需求质量审查", Status: "pending", WorkItemType: "review", ReviewType: "REQUIREMENT_QUALITY_REVIEW", Archived: true},
		},
	}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedStrings(plan.RestoreTaskIDs); !reflect.DeepEqual(got, []string{"t-info", "t-quality"}) {
		t.Fatalf("switch-archived tasks on returning nodes must be restored, got %v", got)
	}
	if plan.CreateInfoReview {
		t.Fatal("restored info review must not be created again")
	}
}

func TestTypeSwitchPlanWorkflowSkipsLegacyReviews(t *testing.T) {
	target := regularTemplateForTest()
	for i := range target.Nodes {
		for j := range target.Nodes[i].Rules {
			if target.Nodes[i].Rules[j].RuleKey == "implement_1" || target.Nodes[i].Rules[j].RuleKey == "research_1" {
				target.Nodes[i].Rules[j].WorkflowID = "11111111-1111-4111-8111-111111111111"
				target.Nodes[i].Rules[j].WorkflowPublicationID = "22222222-2222-4222-8222-222222222222"
				target.Nodes[i].Rules[j].PublicationVersion = 3
			}
		}
	}
	state := typeSwitchState{
		CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-implement_1",
		Nodes:        append(quickNodesForTest("implement_1"), typeSwitchNode{ID: "node-research_1", PhaseCode: "RESEARCH", NodeCode: "research_1", Title: "需求设计", Status: "done", History: true}),
		Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-info", NodeID: "node-start_1", Title: "需求信息审查", Status: "in_progress", WorkItemType: "review", ReviewType: "REQUIREMENT_INFO_REVIEW", Archived: true},
			{ID: "t-source", NodeID: "node-research_1", Title: "产品方案设计", Status: "pending", RuleKey: "research_1", RoleKey: "PD", RoleCategory: "PD", TaskKind: "delivery", Archived: true},
			{ID: "t-ui-source", NodeID: "node-research_1", Title: "UI设计", Status: "pending", RuleKey: "research_2", RoleKey: "UI", RoleCategory: "UI", TaskKind: "delivery", Archived: true},
			{ID: "t-quality", NodeID: "node-research_1", Title: "质量审查 · 产品方案设计", Status: "pending", WorkItemType: "review", ReviewType: "REQUIREMENT_QUALITY_REVIEW", SourceWorkItemID: "t-source", Archived: true},
			{ID: "t-quality-ui", NodeID: "node-research_1", Title: "质量审查 · UI设计", Status: "pending", WorkItemType: "review", ReviewType: "REQUIREMENT_QUALITY_REVIEW", SourceWorkItemID: "t-ui-source", Archived: true},
		},
	}
	plan, err := buildTypeSwitchPlan(state, target)
	if err != nil {
		t.Fatal(err)
	}
	if plan.CreateInfoReview {
		t.Fatal("a requirement with a pinned workflow must not create the legacy info review")
	}
	restored := map[string]bool{}
	for _, id := range plan.RestoreTaskIDs {
		restored[id] = true
	}
	if restored["t-info"] || restored["t-quality"] {
		t.Fatalf("workflow-backed legacy reviews must stay archived, restored %v", plan.RestoreTaskIDs)
	}
	if !restored["t-quality-ui"] || !restored["t-source"] {
		t.Fatalf("reviews whose source rule has no publication stay with that rule, restored %v", plan.RestoreTaskIDs)
	}
	for _, g := range plan.Generate {
		if g.Rule.RuleKey != "implement_1" {
			continue
		}
		got := typeSwitchTemplateRule(g.Rule)
		if got.WorkflowPublicationID != "22222222-2222-4222-8222-222222222222" || got.WorkflowID == "" {
			t.Fatalf("generated task lost the pinned workflow: %+v", got)
		}
	}
}

func TestTypeSwitchPlanQuickToProductCreatesMissingInfoReview(t *testing.T) {
	state := typeSwitchState{
		CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-implement_1",
		Nodes: quickNodesForTest("implement_1"), Participants: participantsForTest(),
	}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	if !plan.CreateInfoReview {
		t.Fatal("a quick requirement without an info review must create one when switching to product")
	}
	if len(plan.RestoreTaskIDs) != 0 {
		t.Fatalf("nothing to restore: %v", plan.RestoreTaskIDs)
	}
}

func TestTypeSwitchPlanRegularToQuickArchivesEveryAcceptanceTask(t *testing.T) {
	state := typeSwitchState{
		CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-test_1",
		Nodes: regularNodesForTest("test_1"), Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-pd-standard", NodeID: "node-test_1", Title: "PD验收", Status: "pending", RuleKey: "test_2", RoleKey: "PD", RoleCategory: "PD", TaskKind: "operation"},
			{ID: "t-pd-manual", NodeID: "node-test_1", Title: "PD验收（手动）", Status: "pending", RoleKey: "PD", RoleCategory: "PD", TaskKind: "operation"},
			{ID: "t-ui-manual", NodeID: "node-test_1", Title: "UI验收（手动）", Status: "pending", RoleKey: "UI", RoleCategory: "UI", TaskKind: "operation"},
			{ID: "t-pd-production-manual", NodeID: "node-release_1", Title: "PD线上验收（手动）", Status: "pending", RoleKey: "PD", RoleCategory: "PD", TaskKind: "delivery"},
			{ID: "t-online-qc", NodeID: "node-release_1", Title: "线上验收", Status: "pending", RuleKey: "release_2", RoleKey: "QC", RoleCategory: "QC", TaskKind: "operation", TaskSubType: "release"},
			{ID: "t-security", NodeID: "node-test_1", Title: "测试安全验收任务", Status: "pending", RoleKey: "QC", RoleCategory: "QC", TaskKind: "delivery"},
		},
	}
	plan, err := buildTypeSwitchPlan(state, quickTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	wantArchived := []string{"t-pd-manual", "t-pd-production-manual", "t-pd-standard", "t-ui-manual"}
	if got := sortedStrings(plan.ArchiveTaskIDs); !reflect.DeepEqual(got, wantArchived) {
		t.Fatalf("all PD/UI acceptance tasks must be archived, got %v want %v", got, wantArchived)
	}
}

func TestTypeSwitchPlanRegularToQuickFillsMissingStandardTasks(t *testing.T) {
	state := typeSwitchState{
		CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-test_1",
		Nodes: regularNodesForTest("test_1"), Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-qc", NodeID: "node-test_1", Title: "测试验证", Status: "in_progress", RuleKey: "test_1", RoleKey: "QC", RoleCategory: "QC", TaskKind: "delivery"},
			{ID: "t-release-qc", NodeID: "node-release_1", Title: "线上验收", Status: "pending", RuleKey: "release_2", RoleKey: "QC", RoleCategory: "QC", TaskKind: "operation", TaskSubType: "release"},
		},
	}
	plan, err := buildTypeSwitchPlan(state, quickTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, g := range plan.Generate {
		got[g.NodeKey+"/"+g.Rule.RuleKey] = true
	}
	// implement_1 is already done, so its task must not be recreated; the
	// pending release node misses both quick standard tasks and gets them.
	want := map[string]bool{"RELEASE:release_1/release_1": true, "RELEASE:release_1/release_2": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("missing quick standard tasks must be generated once, got %v want %v", got, want)
	}
}

func TestTypeSwitchPlanRewritesMismatchedRuleKeys(t *testing.T) {
	quick := quickTemplateForTest()
	quick.Nodes[3].Rules[0].RuleKey = "quick_release"
	state := typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, CurrentNodeID: "node-release_1", Nodes: regularNodesForTest("release_1"), Participants: participantsForTest(),
		Tasks: []typeSwitchTask{
			{ID: "t-release", NodeID: "node-release_1", Title: "发布", Status: "pending", RuleKey: "release_1", RoleKey: "DEV", RoleCategory: "DEV", TaskKind: "operation", TaskSubType: "release"},
			{ID: "t-orphan", NodeID: "node-implement_1", Title: "开发联调", Status: "completed", RuleKey: "legacy", RoleKey: "DEV", RoleCategory: "DEV", TaskKind: "operation"},
		}}
	plan, err := buildTypeSwitchPlan(state, quick)
	if err != nil {
		t.Fatal(err)
	}
	if plan.RuleKeyChanges["t-release"] != "quick_release" {
		t.Fatalf("rule key must follow the same role and task kind: %v", plan.RuleKeyChanges)
	}
	if v, ok := plan.RuleKeyChanges["t-orphan"]; !ok || v != "" {
		t.Fatalf("unmatched rule key must be cleared so the node role applies: %v", plan.RuleKeyChanges)
	}
}

func quickNodesForTest(currentCode string) []typeSwitchNode {
	tpl := quickTemplateForTest()
	nodes := make([]typeSwitchNode, 0, len(tpl.Nodes))
	status := "done"
	for _, n := range tpl.Nodes {
		if n.NodeCode == currentCode {
			status = "active"
		}
		nodes = append(nodes, typeSwitchNode{ID: "node-" + n.NodeCode, PhaseCode: n.PhaseCode, NodeCode: n.NodeCode, Title: n.Title, Status: status, RoleKey: n.RoleKey, RoleCategory: n.RoleCategory, Rules: n.Rules})
		if status == "active" {
			status = "pending"
		}
	}
	return nodes
}

func TestTypeSwitchPlanQuickToRegularFirstTime(t *testing.T) {
	participants := []typeSwitchParticipant{
		{ID: "p-pm", UserID: "u-pm", RoleKey: "PMO", RoleCategory: "PM", MemberType: "PARTICIPANT"},
		{ID: "p-pd", UserID: "u-pd", RoleKey: "PD", RoleCategory: "PD", MemberType: "PARTICIPANT"},
		{ID: "p-dev", UserID: "u-dev", RoleKey: "DEV", RoleCategory: "DEV", MemberType: "PARTICIPANT"},
		{ID: "p-qc", UserID: "u-qc", RoleKey: "QC", RoleCategory: "QC", MemberType: "PARTICIPANT"},
	}
	state := typeSwitchState{CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-implement_1", Nodes: quickNodesForTest("implement_1"), Participants: participants}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"START:start_1": "keep:done", "RESEARCH:research_1": "create:pending", "REVIEW:review_1": "create:pending",
		"SCHEDULING:scheduling_1": "create:pending", "IMPLEMENT:implement_1": "keep:active", "TEST:test_1": "keep:pending",
		"PRE_RELEASE:pre_release_1": "create:pending", "RELEASE:release_1": "keep:pending",
	}
	if got := planNodeActions(plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("node actions = %v, want %v", got, want)
	}
	if plan.TargetCurrentNodeKey != "IMPLEMENT:implement_1" || plan.ReopenTargetCurrent {
		t.Fatalf("current node must stay on implement: %+v", plan)
	}
	gen := map[string]bool{}
	for _, g := range plan.Generate {
		gen[g.NodeKey+"/"+g.Rule.RuleKey] = true
	}
	for _, key := range []string{"RESEARCH:research_1/research_1", "REVIEW:review_1/review_1", "SCHEDULING:scheduling_1/scheduling_1", "IMPLEMENT:implement_1/implement_1", "TEST:test_1/test_1", "TEST:test_1/test_2", "PRE_RELEASE:pre_release_1/pre_1", "RELEASE:release_1/release_1", "RELEASE:release_1/release_2", "RELEASE:release_1/release_pd"} {
		if !gen[key] {
			t.Fatalf("missing generated rule %s in %v", key, gen)
		}
	}
	for _, key := range []string{"TEST:test_1/test_3", "RESEARCH:research_1/research_2", "TEST:test_1/sec_1"} {
		if gen[key] {
			t.Fatalf("roles without members must not be generated: %s in %v", key, gen)
		}
	}
}

func TestTypeSwitchPlanQuickToRegularKeepsExistingAcceptance(t *testing.T) {
	nodes := quickNodesForTest("test_1")
	state := typeSwitchState{
		CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-test_1", Nodes: nodes,
		Participants: []typeSwitchParticipant{
			{ID: "p-pd", UserID: "u-pd", RoleKey: "PD", RoleCategory: "PD", MemberType: "PARTICIPANT"},
			{ID: "p-ui", UserID: "u-ui", RoleKey: "UI", RoleCategory: "UI", MemberType: "PARTICIPANT"},
		},
		Tasks: []typeSwitchTask{
			{ID: "t-pd-manual", NodeID: "node-test_1", Title: "PD验收", Status: "pending", RoleKey: "PD", RoleCategory: "PD", TaskKind: "operation"},
			{ID: "t-ui-accept", NodeID: "node-test_1", Title: "UI验收", Status: "pending", RuleKey: "test_3", RoleKey: "UI", RoleCategory: "UI", TaskKind: "operation", TaskSubType: "default"},
		},
	}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range plan.Generate {
		if g.NodeKey == "TEST:test_1" && (g.Rule.RuleKey == "test_2" || g.Rule.RuleKey == "test_3") {
			t.Fatalf("an existing acceptance task must not be created again: %+v", g)
		}
		if g.NodeKey == "RELEASE:release_1" && g.Rule.RuleKey == "release_pd" {
			return
		}
	}
	t.Fatal("PD acceptance on the shared release node must still be created when none exists")
}

func TestTypeSwitchPlanQuickToRegularRestoresHistory(t *testing.T) {
	nodes := quickNodesForTest("test_1")
	nodes = append(nodes,
		typeSwitchNode{ID: "node-research_1", PhaseCode: "RESEARCH", NodeCode: "research_1", Title: "需求设计", Status: "done", RoleKey: "PD", RoleCategory: "PD", History: true},
		typeSwitchNode{ID: "node-pre_release_1", PhaseCode: "PRE_RELEASE", NodeCode: "pre_release_1", Title: "预发验证", Status: "pending", RoleKey: "PD", RoleCategory: "PD", History: true},
	)
	state := typeSwitchState{
		CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-test_1", Nodes: nodes,
		Participants: []typeSwitchParticipant{
			{ID: "p-pd", UserID: "u-pd", RoleKey: "PD", RoleCategory: "PD", MemberType: "PARTICIPANT"},
			{ID: "p-qc", UserID: "u-qc", RoleKey: "QC", RoleCategory: "QC", MemberType: "PARTICIPANT"},
			{ID: "p-ui", UserID: "u-ui", RoleKey: "UI", RoleCategory: "UI", MemberType: "PARTICIPANT"},
		},
		Tasks: []typeSwitchTask{
			{ID: "t-design-done", NodeID: "node-research_1", Title: "产品方案设计", Status: "completed", RuleKey: "research_1", RoleKey: "PD", RoleCategory: "PD", TaskKind: "delivery", Archived: true},
			{ID: "t-ui-open", NodeID: "node-research_1", Title: "UI设计", Status: "in_progress", RuleKey: "research_2", RoleKey: "UI", RoleCategory: "UI", TaskKind: "delivery", Archived: true},
			{ID: "t-pd-accept", NodeID: "node-test_1", Title: "PD验收", Status: "completed", RuleKey: "test_2", RoleKey: "PD", RoleCategory: "PD", TaskKind: "operation", TaskSubType: "default", Archived: true},
			{ID: "t-ui-accept", NodeID: "node-test_1", Title: "UI验收", Status: "pending", RuleKey: "test_3", RoleKey: "UI", RoleCategory: "UI", TaskKind: "operation", TaskSubType: "default", Archived: true},
		},
	}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	actions := planNodeActions(plan)
	if actions["RESEARCH:research_1"] != "restore:done" || actions["PRE_RELEASE:pre_release_1"] != "restore:pending" {
		t.Fatalf("history nodes must be restored: %v", actions)
	}
	if actions["REVIEW:review_1"] != "create:pending" {
		t.Fatalf("new nodes stay pending: %v", actions)
	}
	if got := sortedStrings(plan.RestoreTaskIDs); !reflect.DeepEqual(got, []string{"t-design-done", "t-pd-accept", "t-ui-accept", "t-ui-open"}) {
		t.Fatalf("every switch-archived task on a returning node is restored, got %v", got)
	}
	for _, g := range plan.Generate {
		if g.NodeKey == "TEST:test_1" && g.Rule.RuleKey == "test_2" {
			t.Fatal("a restored completed task already covers its rule and must not be generated again")
		}
	}
	for _, n := range plan.Nodes {
		if n.Key == "RESEARCH:research_1" && n.NodeID != "node-research_1" {
			t.Fatalf("restored node must reuse the history node id: %+v", n)
		}
	}
}

func TestTypeSwitchPlanNodesWithoutMembersStayPending(t *testing.T) {
	// 缺成员的新节点保持 pending，不因阶段位置标成 skipped。
	state := typeSwitchState{CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct, CurrentNodeID: "node-start_1", Nodes: quickNodesForTest("start_1"),
		Participants: []typeSwitchParticipant{{ID: "p-qc", UserID: "u-qc", RoleKey: "QC", RoleCategory: "QC", MemberType: "PARTICIPANT"}}}
	plan, err := buildTypeSwitchPlan(state, regularTemplateForTest())
	if err != nil {
		t.Fatal(err)
	}
	actions := planNodeActions(plan)
	for _, key := range []string{"RESEARCH:research_1", "SCHEDULING:scheduling_1", "REVIEW:review_1"} {
		if actions[key] != "create:pending" {
			t.Fatalf("node without members must stay pending, got %s for %s (all=%v)", actions[key], key, actions)
		}
	}
}

func TestTypeSwitchPlanVersionIgnoresMapOrderAndTracksChanges(t *testing.T) {
	plan := typeSwitchPlan{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, ArchiveTaskIDs: []string{"b", "a"},
		RuleKeyChanges: map[string]string{"t1": "k1", "t2": "k2", "t3": "k3"}}
	base := typeSwitchPlanVersion("v1", "tpl", plan)
	for i := 0; i < 20; i++ {
		if got := typeSwitchPlanVersion("v1", "tpl", plan); got != base {
			t.Fatal("plan version must be deterministic")
		}
	}
	if typeSwitchPlanVersion("v2", "tpl", plan) == base {
		t.Fatal("source version change must change plan version")
	}
	plan.ArchiveTaskIDs = append(plan.ArchiveTaskIDs, "c")
	if typeSwitchPlanVersion("v1", "tpl", plan) == base {
		t.Fatal("archive set change must change plan version")
	}
}

func TestRequirementTypeChangedActivityIsVisibleWithSentence(t *testing.T) {
	if !activityEventVisibleForTimeline("requirement", requirementTypeChangedEvent) {
		t.Fatal("type change event must be visible on requirement timeline")
	}
	if !activityFieldVisibleForTimeline("requirement", "type") {
		t.Fatal("type field must be visible on requirement timeline")
	}
	sentence := buildActivitySentence("requirement", requirementTypeChangedEvent, &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{Field: "type", Label: "类型", OldValue: "新产品需求", NewValue: "快速优化需求"}},
	})
	if sentence == nil || sentence.Template != ActivitySentenceFromTo || sentence.Verb != "将需求类型从" || sentence.Connector != "变更为" {
		t.Fatalf("unexpected sentence %+v", sentence)
	}
}

func TestBuildRequirementTypeChangedActivityEventRendersSummaryFromDetail(t *testing.T) {
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	detailTarget := map[string]any{"batchId": "batch-1"}
	cmd := buildRequirementTypeChangedActivityEvent(
		"req-1",
		ActivityEventActorInput{Type: activityActorUser, UserID: "user-1"},
		now,
		context.Background(),
		"op-1",
		"batch-1",
		"常规需求",
		"快速优化",
		"需要快速上线",
		detailTarget,
	)
	if cmd.Summary != "" {
		t.Fatalf("non-aggregate events must not set Summary, got %q", cmd.Summary)
	}
	if cmd.EventType != requirementTypeChangedEvent {
		t.Fatalf("event type = %q, want %q", cmd.EventType, requirementTypeChangedEvent)
	}
	if cmd.DedupeKey == "" {
		t.Fatal("dedupe key must be generated")
	}

	store := &activityEventTestStore{sequence: 42}
	service := newActivityEventService(activityEventTestUsers{user: &model.Users{
		Id: "user-1", Username: "张三",
	}}, store)
	service.now = func() time.Time { return now }
	if err := service.CreateActivityEvent(context.Background(), cmd); err != nil {
		t.Fatalf("CreateActivityEvent() error = %v", err)
	}
	if got, want := store.document.Summary, "将需求类型从「常规需求」变更为「快速优化」"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	if store.document.Detail == nil || store.document.Detail.Sentence == nil {
		t.Fatal("expected persisted sentence snapshot")
	}
	if store.document.Detail.Sentence.Template != ActivitySentenceFromTo || store.document.Detail.Sentence.Verb != "将需求类型从" {
		t.Fatalf("sentence = %#v", store.document.Detail.Sentence)
	}
	if store.document.Reason != "需要快速上线" {
		t.Fatalf("reason = %q", store.document.Reason)
	}
}
