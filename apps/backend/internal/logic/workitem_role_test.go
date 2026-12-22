package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

const (
	roleOwnershipPD    = "11111111-1111-4111-8111-111111111111"
	roleOwnershipUI    = "22222222-2222-4222-8222-222222222222"
	roleOwnershipRules = `[{"ruleKey":"pd","title":"产品设计","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery"},{"ruleKey":"ui","title":"UI设计","roleId":"22222222-2222-4222-8222-222222222222","taskKind":"delivery"}]`
)

type roleOwnershipNodes struct {
	model.RequirementNodesModel
	node *model.RequirementNodes
}

func (s roleOwnershipNodes) FindOne(_ context.Context, id string) (*model.RequirementNodes, error) {
	if id != s.node.Id {
		return nil, model.ErrNotFound
	}
	return s.node, nil
}

func (s roleOwnershipNodes) FindByIDs(_ context.Context, ids []string) ([]*model.RequirementNodes, error) {
	if !slices.Contains(ids, s.node.Id) {
		return nil, model.ErrNotFound
	}
	return []*model.RequirementNodes{s.node}, nil
}

type roleOwnershipRequirements struct {
	model.RequirementsModel
}

func (roleOwnershipRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: "req-1", Title: "Shared design"}, nil
}

func (roleOwnershipRequirements) FindByIDs(context.Context, []string) ([]*model.Requirements, error) {
	return []*model.Requirements{{Id: "req-1", Title: "Shared design"}}, nil
}

type roleOwnershipRoles struct {
	model.RolesModel
	batchIDs []string
	reads    int
	err      error
}

func (s *roleOwnershipRoles) FindOne(_ context.Context, id string) (*model.Roles, error) {
	s.reads++
	return s.role(id)
}

func (s *roleOwnershipRoles) FindByIDs(_ context.Context, ids []string) ([]*model.Roles, error) {
	s.batchIDs = append([]string(nil), ids...)
	rows := make([]*model.Roles, 0, len(ids))
	for _, id := range ids {
		role, err := s.role(id)
		if err != nil {
			return nil, err
		}
		rows = append(rows, role)
	}
	return rows, nil
}

func (s *roleOwnershipRoles) role(id string) (*model.Roles, error) {
	if s.err != nil {
		return nil, s.err
	}
	switch id {
	case roleOwnershipPD:
		return &model.Roles{Id: id, RoleKey: "PD"}, nil
	case roleOwnershipUI:
		return &model.Roles{Id: id, RoleKey: "UI"}, nil
	default:
		return nil, model.ErrNotFound
	}
}

func roleOwnershipService(rules string) (*WorkItemService, *roleOwnershipRoles) {
	roles := &roleOwnershipRoles{}
	node := &model.RequirementNodes{
		Id: "shared-design", RequirementId: "req-1", NodeCode: "design", Title: "需求设计", RoleId: roleOwnershipPD,
		DefaultTaskRules: sql.NullString{String: rules, Valid: rules != ""},
	}
	sc := &svc.ServiceContext{}
	sc.RequirementNodesModel = roleOwnershipNodes{node: node}
	sc.RequirementsModel = roleOwnershipRequirements{}
	sc.RolesModel = roles
	return NewWorkItemService(context.Background(), sc), roles
}

func TestWorkItemRoleResponseContract(t *testing.T) {
	for _, tc := range []struct {
		name, ruleKey, rules, want string
	}{
		{"UI rule on PD owned node", "ui", roleOwnershipRules, "UI"},
		{"PD rule", "pd", roleOwnershipRules, "PD"},
		{"manual task on shared node", "", roleOwnershipRules, "PD"},
		{"legacy task", "", "", "PD"},
		{"missing rule never becomes node owner", "missing", roleOwnershipRules, ""},
		{"invalid rules never become node owner", "ui", `{`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, _ := roleOwnershipService(tc.rules)
			wi := &model.WorkItems{Id: "wi-1", RequirementId: "req-1", RequirementNodeId: "shared-design", WorkItemType: "requirement", Status: "completed",
				SourceTaskRuleKey: sql.NullString{String: tc.ruleKey, Valid: tc.ruleKey != ""}}
			detail, err := service.toResponse(wi, roleOwnershipPD, "req-1")
			if err != nil {
				t.Fatal(err)
			}
			list, err := service.toListItem(wi, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, response := range []any{detail, list} {
				raw, err := json.Marshal(response)
				if err != nil {
					t.Fatal(err)
				}
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil {
					t.Fatal(err)
				}
				if payload["roleKey"] != tc.want {
					t.Errorf("%T roleKey=%v, want %q", response, payload["roleKey"], tc.want)
				}
			}
		})
	}
}

func TestWorkItemRoleBatchCacheIncludesTaskRuleRoles(t *testing.T) {
	service, roles := roleOwnershipService(roleOwnershipRules)
	wi := &model.WorkItems{Id: "wi-ui", RequirementId: "req-1", RequirementNodeId: "shared-design", WorkItemType: "requirement", Status: "completed",
		SourceTaskRuleKey: sql.NullString{String: "ui", Valid: true}}
	cache, err := service.buildWorkItemListCache([]*model.WorkItems{wi})
	if err != nil {
		t.Fatal(err)
	}
	item, err := service.toListItem(wi, cache)
	if err != nil {
		t.Fatal(err)
	}
	if item.RoleKey != "UI" || !slices.Contains(roles.batchIDs, roleOwnershipUI) || roles.reads != 0 {
		t.Fatalf("role=%q batchIDs=%v single reads=%d; want cached UI role", item.RoleKey, roles.batchIDs, roles.reads)
	}
}

func TestWorkItemRoleLookupFailureDoesNotUseAnotherRole(t *testing.T) {
	service, roles := roleOwnershipService(roleOwnershipRules)
	roles.err = errors.New("role store unavailable")
	wi := &model.WorkItems{Id: "wi-ui", RequirementId: "req-1", RequirementNodeId: "shared-design", WorkItemType: "requirement", Status: "completed",
		SourceTaskRuleKey: sql.NullString{String: "ui", Valid: true}}
	item, err := service.toListItem(wi, nil)
	if err != nil || item.RoleKey != "" {
		t.Fatalf("role lookup failed: item=%+v err=%v", item, err)
	}
	if _, err := service.buildWorkItemListCache([]*model.WorkItems{wi}); !errors.Is(err, roles.err) {
		t.Fatalf("batch lookup error=%v, want %v", err, roles.err)
	}
}

func TestWorkItemRoleRemovalIsolatedOnSharedNode(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		artifacts    int
		blocked      bool
	}{
		{"UI without artifacts can be removed", "pending", 0, false},
		{"UI final artifact blocks removal", "pending", 1, true},
		{"completed UI task blocks removal", "completed", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			mock.ExpectQuery(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes`).WithArgs("req-1").
				WillReturnRows(sqlmock.NewRows([]string{"id", "node_code", "title", "status", "skip_task_generation", "default_task_rules"}).
					AddRow("shared-design", "design", "需求设计", "active", false, roleOwnershipRules))
			mock.ExpectQuery(`SELECT role_key FROM roles`).WithArgs(roleOwnershipPD).
				WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("PD"))
			mock.ExpectQuery(`SELECT role_key FROM roles`).WithArgs(roleOwnershipUI).
				WillReturnRows(sqlmock.NewRows([]string{"role_key"}).AddRow("UI"))
			// One person has both roles: only the UI rule's task may be touched.
			mock.ExpectQuery(`SELECT id,status FROM work_items`).WithArgs("req-1", "shared-design", "ui", "same-user").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("wi-ui", tc.status))
			if tc.status != "completed" {
				mock.ExpectQuery(`SELECT COUNT\(\*\) FROM task_artifacts`).WithArgs("wi-ui").
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.artifacts))
			}
			if !tc.blocked {
				mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirement_assets`).WithArgs("wi-ui").
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				mock.ExpectExec(`UPDATE work_items SET deleted_at = .* WHERE id =`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "wi-ui").
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			members := []types.CreateLifecycleProjectMemberRoleGroup{
				{RoleKey: "PD", Users: []string{"same-user"}},
				{RoleKey: "UI", Users: []string{"same-user"}},
			}
			err := logic.syncRuleTasksFromMembersDelta("req-1", members, members[:1])
			if (err != nil) != tc.blocked {
				t.Fatalf("removal error=%v, want blocked=%v", err, tc.blocked)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
