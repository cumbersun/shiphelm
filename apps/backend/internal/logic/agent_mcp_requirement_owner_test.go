package logic

import (
	"database/sql/driver"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRequirementUpdateOwnerValidationAcceptsExistingNonProjectUser(t *testing.T) {
	now := time.Date(2026, 7, 15, 1, 5, 0, 123, time.UTC)
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentRequirementOwnerUserLookup(mock, agentRequirementOwnerUserRowsAt(now, "ACTIVE"))

	err := logic.validateAgentRequirementOwner(&model.Requirements{
		Id: "req-1", ProjectId: nullableAgentAuditString("project-1"), UpdatedAt: now,
	}, "owner-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementUpdateOwnerExecutionAllowsInactiveUserAfterRequirementLock(t *testing.T) {
	now := time.Date(2026, 7, 15, 1, 10, 0, 123, time.UTC)
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentRequirementOwnerRequirementLock(mock, now)
	expectAgentRequirementOwnerUserLock(mock, agentRequirementOwnerUserRowsAt(now, "INACTIVE"))
	owner := "owner-1"
	row, err := logic.prepareAgentRequirementUpdateExecution(agentRequirementUpdateArguments{
		RequirementID: "req-1", Patch: types.AgentRequirementPatch{OwnerUserID: &owner},
	})
	if err != nil || row == nil {
		t.Fatalf("row=%+v err=%v", row, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementUpdateOwnerExecutionRejectsMissingUserAfterRequirementLock(t *testing.T) {
	now := time.Date(2026, 7, 15, 1, 15, 0, 123, time.UTC)
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentRequirementOwnerRequirementLock(mock, now)
	expectAgentRequirementOwnerUserLock(mock, agentRequirementOwnerUserRows())
	owner := "owner-1"
	_, err := logic.prepareAgentRequirementUpdateExecution(agentRequirementUpdateArguments{
		RequirementID: "req-1", Patch: types.AgentRequirementPatch{OwnerUserID: &owner},
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementUpdateOwnerExecutionAcceptsLockedStateAndEmptyClear(t *testing.T) {
	now := time.Date(2026, 7, 15, 1, 20, 0, 123, time.UTC)
	t.Run("assign existing platform user", func(t *testing.T) {
		logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
		defer closeDB()
		expectAgentRequirementOwnerRequirementLock(mock, now)
		expectAgentRequirementOwnerUserLock(mock, agentRequirementOwnerUserRowsAt(now, "ACTIVE"))
		owner := "owner-1"
		row, err := logic.prepareAgentRequirementUpdateExecution(agentRequirementUpdateArguments{
			RequirementID: "req-1", Patch: types.AgentRequirementPatch{OwnerUserID: &owner},
		})
		if err != nil || row == nil || row.Id != "req-1" {
			t.Fatalf("row=%+v err=%v", row, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("clear owner without user locks", func(t *testing.T) {
		logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
		defer closeDB()
		expectAgentRequirementOwnerRequirementLock(mock, now)
		empty := ""
		row, err := logic.prepareAgentRequirementUpdateExecution(agentRequirementUpdateArguments{
			RequirementID: "req-1", Patch: types.AgentRequirementPatch{OwnerUserID: &empty},
		})
		if err != nil || row == nil {
			t.Fatalf("row=%+v err=%v", row, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func expectAgentRequirementOwnerUserLookup(mock sqlmock.Sqlmock, rows *sqlmock.Rows) {
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id = \$1 limit 1`).
		WithArgs("owner-1").WillReturnRows(rows)
}

func expectAgentRequirementOwnerUserLock(mock sqlmock.Sqlmock, rows *sqlmock.Rows) {
	mock.ExpectQuery(`(?is)select \* from "users" where .*id = \$1.*deleted_at is null.*order by id asc.*for share`).
		WithArgs("owner-1").WillReturnRows(rows)
}

func expectAgentRequirementOwnerRequirementLock(mock sqlmock.Sqlmock, now time.Time) {
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentRequirementOwnerRequirementRows(now))
}

func expectAgentRequirementOwnerRequirementRead(mock sqlmock.Sqlmock, now time.Time) {
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentRequirementOwnerRequirementRows(now))
}

func expectAgentRequirementOwnerFailedAudit(mock sqlmock.Sqlmock, actionID string) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "actor-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "failed", actionID: actionID}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
}

func agentRequirementOwnerUserRows(values ...driver.Value) *sqlmock.Rows {
	columns := strings.Split("id,user_key,username,avatar_url,department,status,last_login_at,created_at,updated_at,created_by,updated_by,deleted_at,extra", ",")
	rows := sqlmock.NewRows(columns)
	if len(values) > 0 {
		rows.AddRow(values...)
	}
	return rows
}

func agentRequirementOwnerUserRowsAt(now time.Time, status string) *sqlmock.Rows {
	return agentRequirementOwnerUserRows("owner-1", "owner-1", "Owner", nil, nil, status, nil, now, now, nil, nil, nil, "{}")
}

func agentRequirementOwnerRequirementRows(now time.Time) *sqlmock.Rows {
	columns := strings.Split("id,requirement_no,project_id,pm_user_id,proposer_user_id,title,description,priority,status,current_phase_code,current_visible_node_id,expected_release_at,released_date,released_at,fe_expected_release_date,app_expected_release_date,server_expected_release_date,started_at,completed_at,terminated_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,template_id,template_name_snapshot,template_version_snapshot,business_id,lead_business_id,is_urgent,requires_translation,requirement_type,source_type,proposed_at,parent_requirement_id,terminate_reason,iteration_id,summary,info_review_client_types,info_review_complexity,info_review_requirement_type,info_review_sites", ",")
	values := make([]driver.Value, len(columns))
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = "req-1"
		case "requirement_no":
			values[index] = "REQ-1"
		case "project_id":
			values[index] = "project-1"
		case "title", "description":
			values[index] = "value"
		case "priority":
			values[index] = "P1"
		case "status":
			values[index] = "ACTIVE"
		case "current_phase_code":
			values[index] = "START"
		case "created_at", "updated_at":
			values[index] = now
		case "extra":
			values[index] = "{}"
		case "is_urgent", "requires_translation":
			values[index] = false
		case "requirement_type", "source_type":
			values[index] = "PRODUCT"
		default:
			values[index] = nil
		}
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}
