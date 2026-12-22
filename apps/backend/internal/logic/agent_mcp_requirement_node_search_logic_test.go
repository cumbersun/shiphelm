package logic

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const agentRequirementNodeTestAssignee = "11111111-1111-4111-8111-111111111111"

func TestNormalizeAgentRequirementNodeSearchRequest(t *testing.T) {
	normalized, err := normalizeAgentRequirementNodeSearchRequest(&types.AgentRequirementNodeSearchRequest{
		AssigneeUserID: " 11111111-1111-4111-8111-111111111111 ",
		RoleKeys:       []string{" pd ", "PD"},
		Statuses:       []string{" pending ", "IN_PROGRESS", "blocked"},
		NodeCode:       " P3 ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.AssigneeUserID != agentRequirementNodeTestAssignee ||
		!reflect.DeepEqual(normalized.RoleKeys, []string{"PD"}) ||
		!reflect.DeepEqual(normalized.Statuses, []string{"pending", "in_progress", "blocked"}) ||
		normalized.NodeCode != "P3" || normalized.Page != 1 || normalized.PageSize != 20 {
		t.Fatalf("normalized=%+v", normalized)
	}

	defaults, err := normalizeAgentRequirementNodeSearchRequest(&types.AgentRequirementNodeSearchRequest{AssigneeUserID: agentRequirementNodeTestAssignee})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(defaults.Statuses, []string{"pending", "in_progress", "blocked"}) {
		t.Fatalf("default statuses=%v", defaults.Statuses)
	}
}

func TestNormalizeAgentRequirementNodeSearchRejectsInvalidAndTerminalFilters(t *testing.T) {
	for name, request := range map[string]*types.AgentRequirementNodeSearchRequest{
		"missing_assignee": {},
		"invalid_assignee": {AssigneeUserID: "user-1"},
		"completed":        {AssigneeUserID: agentRequirementNodeTestAssignee, Statuses: []string{"completed"}},
		"skipped":          {AssigneeUserID: agentRequirementNodeTestAssignee, Statuses: []string{"skipped"}},
		"cancelled":        {AssigneeUserID: agentRequirementNodeTestAssignee, Statuses: []string{"cancelled"}},
		"empty_roles":      {AssigneeUserID: agentRequirementNodeTestAssignee, RoleKeys: []string{}},
		"empty_statuses":   {AssigneeUserID: agentRequirementNodeTestAssignee, Statuses: []string{}},
		"page_size":        {AssigneeUserID: agentRequirementNodeTestAssignee, PageSize: 51},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := normalizeAgentRequirementNodeSearchRequest(request)
			if !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestRequirementNodeLogicalStatusDerivesBlockedWithoutBroadeningPending(t *testing.T) {
	for _, required := range []string{
		"wi.requirement_node_id = rn.id::text",
		"wi.status)) = 'blocked'",
		"THEN 'blocked'",
		"rn.status)) = 'active' THEN 'in_progress'",
	} {
		if !strings.Contains(agentRequirementNodeLogicalStatusExpression, required) {
			t.Fatalf("logical status expression missing %q: %s", required, agentRequirementNodeLogicalStatusExpression)
		}
	}
}

func TestRequirementNodeOwnershipRequiresCurrentUsersNonTerminalWorkItem(t *testing.T) {
	for _, required := range []string{
		"FROM work_items wi",
		"wi.requirement_node_id = rn.id::text",
		"wi.assignee_user_id = ?",
		"wi.work_item_type <> 'bug'",
		"wi.deleted_at IS NULL",
		"lower(trim(wi.status)) NOT IN ('completed', 'skipped')",
	} {
		if !strings.Contains(agentRequirementNodeOwnershipExpression, required) {
			t.Fatalf("ownership expression missing %q: %s", required, agentRequirementNodeOwnershipExpression)
		}
	}
	for _, forbidden := range []string{"rn.assignee_user_id", "requirement_node_members", "requirement_participants"} {
		if strings.Contains(agentRequirementNodeOwnershipExpression, forbidden) {
			t.Fatalf("ownership expression must not use %q: %s", forbidden, agentRequirementNodeOwnershipExpression)
		}
	}
}

func TestSearchVisibleAgentRequirementNodesAppliesFiltersAndMapsProjection(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	req := &normalizedAgentRequirementNodeSearchRequest{
		AssigneeUserID: agentRequirementNodeTestAssignee,
		RoleKeys:       []string{"PD"}, Statuses: []string{"pending", "in_progress", "blocked"},
		NodeCode: "P3", Page: 1, PageSize: 20,
	}
	now := time.Date(2026, 7, 22, 8, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirement_nodes AS rn.*JOIN requirements req.*JOIN roles ro.*FROM work_items wi.*wi\.assignee_user_id.*CASE`).
		WithArgs(agentRequirementNodeTestAssignee, "done", "completed", "skipped", "cancelled", "terminated", "DONE", "TERMINATED", "COMPLETED", "CANCELLED", "SKIPPED", "pending", "in_progress", "blocked", "PD", "P3", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)SELECT rn\.id, rn\.requirement_id, req\.requirement_no.*FROM requirement_nodes AS rn.*ORDER BY rn\.planned_end_at ASC NULLS LAST`).
		WithArgs(agentRequirementNodeTestAssignee, "done", "completed", "skipped", "cancelled", "terminated", "DONE", "TERMINATED", "COMPLETED", "CANCELLED", "SKIPPED", "pending", "in_progress", "blocked", "PD", "P3", sqlmock.AnyArg(), 20).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "requirement_no", "requirement_title", "node_code", "title", "logical_status", "role_key",
			"planned_start_at", "planned_end_at", "started_at", "updated_at",
		}).AddRow(
			"node-1", "req-1", "REQ-1", "支付需求", "P3", "需求文档生成", "blocked", "PD",
			nil, now.Add(24*time.Hour), now, now,
		))

	result, err := searchVisibleAgentRequirementNodes(gormDB, req, []string{"req-1", "req-2"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].ID != "node-1" || result.Items[0].Status != "blocked" ||
		result.Items[0].RoleKey != "PD" || result.Items[0].Requirement.ID != "req-1" || result.Items[0].RequirementNo != "REQ-1" ||
		result.Items[0].AssigneeUserID != agentRequirementNodeTestAssignee || result.Items[0].PlannedStartAt != nil || result.Items[0].PlannedEndAt == nil {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindAgentRequirementNodeCandidateRequirementIDsUsesNodeFiltersBeforeVisibility(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	req := &normalizedAgentRequirementNodeSearchRequest{
		AssigneeUserID: agentRequirementNodeTestAssignee,
		RoleKeys:       []string{"PD"}, Statuses: []string{"pending", "in_progress", "blocked"},
		NodeCode: "P3", Page: 1, PageSize: 20,
	}
	mock.ExpectQuery(`(?is)SELECT DISTINCT rn\.requirement_id FROM requirement_nodes AS rn.*FROM work_items wi.*wi\.assignee_user_id.*upper\(trim\(ro\.role_key\)\).*rn\.node_code`).
		WithArgs(agentRequirementNodeTestAssignee, "done", "completed", "skipped", "cancelled", "terminated", "DONE", "TERMINATED", "COMPLETED", "CANCELLED", "SKIPPED", "pending", "in_progress", "blocked", "PD", "P3").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-1").AddRow("req-2"))

	ids, err := findAgentRequirementNodeCandidateRequirementIDs(gormDB, req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []string{"req-1", "req-2"}) {
		t.Fatalf("ids=%v", ids)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
