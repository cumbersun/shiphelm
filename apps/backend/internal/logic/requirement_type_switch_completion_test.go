package logic

import (
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
)

// The preview is the public projection of the same plan execution consumes.
func TestTypeSwitchPreviewCompletesRemainingTasks(t *testing.T) {
	for _, tc := range []struct {
		name, status, nodeStatus, want string
		noTask, pendingExtra, generate bool
	}{
		{name: "PD acceptance removed", status: "completed", nodeStatus: "active", want: "done"},
		{name: "pending node", status: "completed", nodeStatus: "pending", want: "done"},
		{name: "unfinished ordinary task", status: "in_progress", nodeStatus: "active", want: "active"},
		{name: "manual pending task", status: "completed", nodeStatus: "active", pendingExtra: true, want: "active"},
		{name: "zero ordinary tasks", nodeStatus: "active", noTask: true, want: "active"},
		{name: "new pending rule task", nodeStatus: "active", noTask: true, generate: true, want: "active"},
		{name: "skipped stays skipped", status: "completed", nodeStatus: "skipped", want: "skipped"},
		{name: "terminated stays terminated", status: "completed", nodeStatus: "terminated", want: "terminated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := typeSwitchTemplate{ID: "quick", Name: "快速优化", Type: requirementTypeQuick, Nodes: []typeSwitchTemplateNode{
				tsTemplateNode("TEST", 1, "test_new", "测试验证", "QC", tsRule("qc", "测试验证", "QC", "delivery", "")),
			}}
			state := typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick, Nodes: []typeSwitchNode{
				{ID: "test", PhaseCode: "TEST", NodeCode: "test_old", Title: "测试验证", Status: tc.nodeStatus},
			}, Tasks: []typeSwitchTask{
				{ID: "pd", NodeID: "test", Title: "PD验收", RoleKey: "PD", Status: "pending"},
				{ID: "review", NodeID: "test", WorkItemType: "review", Status: "pending"},
				{ID: "history", NodeID: "test", RoleKey: "QC", Status: "pending", Archived: true},
			}}
			// This archived acceptance remains hidden; an ordinary archived task
			// would be restored by the existing switch policy and must block.
			state.Tasks[2].RoleKey = "PD"
			if !tc.noTask {
				state.Tasks = append(state.Tasks, typeSwitchTask{ID: "qc", NodeID: "test", Title: "测试验证", RoleKey: "QC", RuleKey: "qc", TaskKind: "delivery", Status: tc.status})
			}
			if tc.pendingExtra {
				state.Tasks = append(state.Tasks, typeSwitchTask{ID: "manual", NodeID: "test", Title: "手动补测", RoleKey: "QC", Status: "pending"})
			}
			if tc.generate {
				state.Participants = []typeSwitchParticipant{{RoleKey: "QC"}}
			}
			plan, err := buildTypeSwitchPlan(state, target)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := buildTypeSwitchPreview(nil, &typeSwitchPrepared{row: &typeSwitchRequirement{}, from: &typeSwitchTemplate{}, to: &target, state: state, plan: plan})
			if err != nil {
				t.Fatal(err)
			}
			if got := preview.Nodes[0].ToStatus; got != tc.want {
				t.Fatalf("preview status = %s, want %s", got, tc.want)
			}
			if plan.Nodes[0].ToStatus != tc.nodeStatus {
				t.Fatal("migration must leave the completion transition to the executor")
			}
		})
	}
}

func TestTypeSwitchCompletionChangesPlanVersion(t *testing.T) {
	state := typeSwitchState{CurrentType: requirementTypeProduct, TargetType: requirementTypeQuick,
		Nodes: []typeSwitchNode{{ID: "test", Title: "测试验证", Status: "active"}},
		Tasks: []typeSwitchTask{{ID: "qc", NodeID: "test", RoleKey: "QC", Status: "pending"}},
	}
	target := typeSwitchTemplate{Type: requirementTypeQuick, Nodes: []typeSwitchTemplateNode{tsTemplateNode("TEST", 1, "test", "测试验证", "QC")}}
	before, err := buildTypeSwitchPlan(state, target)
	if err != nil {
		t.Fatal(err)
	}
	state.Tasks[0].Status = "completed"
	after, err := buildTypeSwitchPlan(state, target)
	if err != nil {
		t.Fatal(err)
	}
	if typeSwitchPlanVersion("same-source", "quick", before) == typeSwitchPlanVersion("same-source", "quick", after) {
		t.Fatal("changed completion eligibility must expire the preview even if source version did not change")
	}
}

func TestTypeSwitchCompletionRestoredTasks(t *testing.T) {
	for _, status := range []string{"completed", "pending"} {
		t.Run(status, func(t *testing.T) {
			state := typeSwitchState{CurrentType: requirementTypeQuick, TargetType: requirementTypeProduct,
				Nodes: []typeSwitchNode{{ID: "design", Title: "需求设计", Status: "active", History: true}},
				Tasks: []typeSwitchTask{{ID: "pd", NodeID: "design", RoleKey: "PD", Status: status, Archived: true}},
			}
			target := typeSwitchTemplate{Type: requirementTypeProduct, Nodes: []typeSwitchTemplateNode{tsTemplateNode("RESEARCH", 1, "design", "需求设计", "PD")}}
			plan, err := buildTypeSwitchPlan(state, target)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(plan.AutoCompleteNodeKeys) > 0; got != (status == "completed") {
				t.Fatalf("restored task status %s: candidates=%v", status, plan.AutoCompleteNodeKeys)
			}
		})
	}
}

func TestTypeSwitchCompletionPropagatesReadFailure(t *testing.T) {
	for _, stage := range []string{"nodes", "roles", "review", "visible node"} {
		t.Run(stage, func(t *testing.T) {
			l, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			failure := errors.New("fixture " + stage + " unavailable")
			if stage == "visible node" {
				mock.ExpectQuery(`SELECT extra, current_visible_node_id FROM requirements`).WillReturnError(failure)
				if _, err := refreshCurrentVisibleNodeInTx(l.ctx, l.svcCtx, "req-1"); !errors.Is(err, failure) {
					t.Fatalf("projection read error was swallowed: %v", err)
				}
			} else {
				query := mock.ExpectQuery(`SELECT rn.node_code, rn.role_id, rn.default_task_rules, rn.skip_task_generation, rn.status`)
				if stage == "nodes" {
					query.WillReturnError(failure)
				} else {
					roleID := ""
					if stage == "roles" {
						roleID = "role-pd"
					}
					query.WillReturnRows(sqlmock.NewRows([]string{"node_code", "role_id", "skip_task_generation", "status"}).AddRow("start", roleID, true, "done"))
					if stage == "roles" {
						mock.ExpectQuery(`SELECT id, role_key FROM "roles"`).WillReturnError(failure)
					} else {
						mock.ExpectQuery(`SELECT COUNT\(\*\) FROM work_items`).WillReturnError(failure)
					}
				}
				extra := lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{"start": {Status: types.LifecycleCardStatusDone}}}
				if done, err := l.autoCompleteRequirementWhenAllCardsDoneInTx("req-1", &model.Requirements{Status: "ACTIVE"}, extra); done || !errors.Is(err, failure) {
					t.Fatalf("completion read error was swallowed: done=%v err=%v", done, err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
