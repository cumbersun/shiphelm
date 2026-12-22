package logic

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMembersToRoleUserMapIgnoresWatchersAndMergesParticipants(t *testing.T) {
	participant := types.CreateLifecycleProjectMemberRoleGroup{RoleKey: "PD", Users: []string{"pd-1"}}
	watcher := types.CreateLifecycleProjectMemberRoleGroup{RoleKey: "PD", MemberType: " WATCHER ", Users: []string{"watcher"}}
	for _, groups := range [][]types.CreateLifecycleProjectMemberRoleGroup{
		{participant, watcher}, {watcher, participant},
		{participant, watcher, {RoleKey: " pd ", MemberType: "OWNER", Users: []string{"pd-1", " pd-2 ", ""}}},
	} {
		got := membersToRoleUserMap(groups)
		want := []string{"pd-1"}
		if len(groups) == 3 {
			want = append(want, "pd-2")
		}
		if !reflect.DeepEqual(got["PD"], want) {
			t.Errorf("groups=%+v got=%v want=%v", groups, got["PD"], want)
		}
	}
	if got := membersToRoleUserMap([]types.CreateLifecycleProjectMemberRoleGroup{watcher}); len(got) != 0 {
		t.Fatalf("watcher became task member: %v", got)
	}
}

func TestMembersDeltaReadsInstanceTaskRules(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	mock.ExpectQuery("SELECT .*default_task_rules.*FROM requirement_nodes").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "default_task_rules"}))
	mock.ExpectQuery("SELECT rn.id as node_id").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"node_id"}))
	if err := l.syncTasksFromMembersDelta("req", nil, []types.CreateLifecycleProjectMemberRoleGroup{}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMembersDeltaPropagatesRuleSnapshotFailure(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	mock.ExpectQuery("SELECT .*default_task_rules.*FROM requirement_nodes").WithArgs("req").WillReturnError(fmt.Errorf("snapshot unavailable"))
	if err := l.syncTasksFromMembersDelta("req", nil, nil); err == nil || !strings.Contains(err.Error(), "snapshot unavailable") {
		t.Fatalf("got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSyncRuleTasksFromMembersDeltaReviewCreatesSingleWorkItemForFirstPD(t *testing.T) {
	roleID := "11111111-1111-4111-8111-111111111111"
	rules := `[{"ruleKey":"review","title":"需求外审","roleId":"` + roleID + `","taskKind":"operation","taskSubType":"review"}]`
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()

	const (
		requirementID = "req-1"
		nodeID        = "node-1"
	)

	mock.ExpectQuery(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}).
			AddRow(nodeID, "review", "需求外审", "pending", false, rules))
	mock.ExpectQuery(`SELECT role_key FROM roles`).
		WithArgs(roleID).
		WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("PD"))
	mock.ExpectQuery(`SELECT COUNT\(\*\).*work_items.*source_task_rule_key`).
		WithArgs(requirementID, nodeID, "review").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	expectRuleTaskCreationCheck(mock, requirementID, nodeID, "review", "", 0)
	mock.ExpectQuery(`INSERT INTO work_items\(id,requirement_id,requirement_node_id,work_item_type,title,assignee_user_id,status,extra,created_at,updated_at,task_kind,task_sub_type,source_task_rule_key,release_tag\)`).
		WithArgs(sqlmock.AnyArg(), requirementID, nodeID, "需求外审", "pd-1", sqlmock.AnyArg(), sqlmock.AnyArg(), "operation", "review", "review", nil).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("wi-review-1"))

	err := l.syncRuleTasksFromMembersDelta(requirementID, nil, []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "PD", Users: []string{"pd-1", "pd-2"},
	}})
	if err != nil {
		t.Fatalf("syncRuleTasksFromMembersDelta: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expected single review insert for first PD: %v", err)
	}
}

func TestSyncRuleTasksFromMembersDeltaReviewSkipsWhenOneAlreadyExists(t *testing.T) {
	roleID := "11111111-1111-4111-8111-111111111111"
	rules := `[{"ruleKey":"review","title":"需求外审","roleId":"` + roleID + `","taskKind":"operation","taskSubType":"review"}]`
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()

	const (
		requirementID = "req-1"
		nodeID        = "node-1"
	)

	mock.ExpectQuery(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}).
			AddRow(nodeID, "review", "需求外审", "pending", false, rules))
	mock.ExpectQuery(`SELECT role_key FROM roles`).
		WithArgs(roleID).
		WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("PD"))
	mock.ExpectQuery(`SELECT id,status FROM work_items`).
		WithArgs(requirementID, nodeID, "review", "pd-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}))
	mock.ExpectQuery(`SELECT COUNT\(\*\).*work_items.*source_task_rule_key`).
		WithArgs(requirementID, nodeID, "review").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	err := l.syncRuleTasksFromMembersDelta(requirementID,
		[]types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{"pd-1", "pd-2"}}},
		[]types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{"pd-2", "pd-3"}}},
	)
	if err != nil {
		t.Fatalf("syncRuleTasksFromMembersDelta: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("must not insert another review work item: %v", err)
	}
}

func TestSyncRuleTasksFromMembersDeltaSetsReleaseTagFromNodeTitle(t *testing.T) {
	roleID := "11111111-1111-4111-8111-111111111111"
	rules := `[{"ruleKey":"release","title":"发布","roleId":"` + roleID + `","taskKind":"operation","taskSubType":"release"}]`

	tests := []struct {
		name       string
		nodeTitle  string
		releaseTag any
	}{
		{name: "release node recommends from node title not rule title", nodeTitle: "生产发布", releaseTag: "FE"},
		{name: "non-release node leaves tag null", nodeTitle: "需求开发", releaseTag: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()
			l.svcCtx.Config = *testReleaseTagConfig()
			l.svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "FE"}}}

			const (
				requirementID = "req-1"
				nodeID        = "node-1"
				userID        = "user-fe"
			)

			mock.ExpectQuery(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes`).
				WithArgs(requirementID).
				WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}).
					AddRow(nodeID, "acceptance_1", tt.nodeTitle, "pending", false, rules))
			mock.ExpectQuery(`SELECT role_key FROM roles`).
				WithArgs(roleID).
				WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("DEV"))
			expectRuleTaskCreationCheck(mock, requirementID, nodeID, "release", userID, 0)
			mock.ExpectQuery(`INSERT INTO work_items\(id,requirement_id,requirement_node_id,work_item_type,title,assignee_user_id,status,extra,created_at,updated_at,task_kind,task_sub_type,source_task_rule_key,release_tag\)`).
				WithArgs(sqlmock.AnyArg(), requirementID, nodeID, "发布", userID, sqlmock.AnyArg(), sqlmock.AnyArg(), "operation", "release", "release", tt.releaseTag).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("wi-1"))

			err := l.syncRuleTasksFromMembersDelta(requirementID, nil, []types.CreateLifecycleProjectMemberRoleGroup{{
				RoleKey: "DEV", Users: []string{userID},
			}})
			if err != nil {
				t.Fatalf("syncRuleTasksFromMembersDelta: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("insert expectations: %v", err)
			}
		})
	}
}

func expectRuleTaskCreationCheck(mock sqlmock.Sqlmock, requirementID, nodeID, ruleKey, userID string, count int) {
	mock.ExpectExec(`SELECT id FROM requirement_nodes WHERE id = \$1 FOR UPDATE`).WithArgs(nodeID).WillReturnResult(sqlmock.NewResult(0, 1))
	query := mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items" WHERE \(?requirement_id = \$1 AND requirement_node_id = \$2 AND source_task_rule_key = \$3`)
	if userID == "" {
		query.WithArgs(requirementID, nodeID, ruleKey)
	} else {
		query.WithArgs(requirementID, nodeID, ruleKey, userID)
	}
	query.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
}

func TestInsertRuleGeneratedWorkItemPropagatesDatabaseFailures(t *testing.T) {
	for _, stage := range []string{"lock", "lookup", "insert"} {
		t.Run(stage, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()
			failure := fmt.Errorf("%s unavailable", stage)
			lock := mock.ExpectExec(`SELECT id FROM requirement_nodes WHERE id = \$1 FOR UPDATE`).WithArgs("node")
			if stage == "lock" {
				lock.WillReturnError(failure)
			} else {
				lock.WillReturnResult(sqlmock.NewResult(0, 1))
				lookup := mock.ExpectQuery(`SELECT count\(\*\) FROM "work_items"`).WithArgs("req", "node", "pd-accept", "pd")
				if stage == "lookup" {
					lookup.WillReturnError(failure)
				} else {
					lookup.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
					mock.ExpectQuery(`INSERT INTO work_items`).WillReturnError(failure)
				}
			}
			err := l.insertRuleGeneratedWorkItem("req", "node", "test_1", "测试验证", templaterules.Rule{RuleKey: "pd-accept", Title: "PD验收"}, "pd")
			if err == nil || !strings.Contains(err.Error(), failure.Error()) {
				t.Fatalf("got %v want %v", err, failure)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
