package logic

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAgentRequirementUpdateRejectsVersionConflictBeforeMutation(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	conn := sqladapter.ModelConn(sqlx.NewSqlConnFromDB(db))
	svcCtx := &svc.ServiceContext{DefaultDB: gormDB}
	svcCtx.ModelStores = svc.NewModelStores(conn, gormDB)

	columns := strings.Split("id,requirement_no,project_id,pm_user_id,proposer_user_id,title,description,priority,status,current_phase_code,current_visible_node_id,expected_release_at,released_date,released_at,fe_expected_release_date,app_expected_release_date,server_expected_release_date,started_at,completed_at,terminated_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,template_id,template_name_snapshot,template_version_snapshot,business_id,lead_business_id,is_urgent,requires_translation,requirement_type,source_type,proposed_at,parent_requirement_id,terminate_reason,iteration_id,summary,info_review_client_types,info_review_complexity,info_review_requirement_type,info_review_sites", ",")
	now := time.Date(2026, 7, 14, 10, 0, 0, 123456000, time.UTC)
	values := make([]driver.Value, len(columns))
	for i, field := range columns {
		switch field {
		case "id":
			values[i] = "req-1"
		case "requirement_no":
			values[i] = "REQ-1"
		case "title":
			values[i] = "Title"
		case "description":
			values[i] = "Description"
		case "priority":
			values[i] = "P1"
		case "status":
			values[i] = "ACTIVE"
		case "current_phase_code":
			values[i] = "START"
		case "created_at", "updated_at":
			values[i] = now
		case "extra":
			values[i] = "{}"
		case "is_urgent", "requires_translation":
			values[i] = false
		case "requirement_type", "source_type":
			values[i] = "PRODUCT"
		default:
			values[i] = nil
		}
	}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`select ` + strings.Join(columns, ",") + ` from "public"."requirements" where id = $1 and deleted_at is null for update`)).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
	mock.ExpectRollback()

	priority := "P2"
	_, _, _, err = NewLifecycleAPILogic(context.Background(), svcCtx).
		PatchRequirementWithExpectedVersion("req-1", "stale-version", &types.LifecyclePatchRequirementRequest{Priority: &priority})
	if !errors.Is(err, ErrObjectVersionConflict) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureAgentRequirementExpectedVersion(t *testing.T) {
	updatedAt := time.Date(2026, 7, 28, 1, 2, 3, 456789000, time.UTC)
	if err := ensureAgentRequirementExpectedVersion(updatedAt, updatedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("matching version rejected: %v", err)
	}
	if err := ensureAgentRequirementExpectedVersion(updatedAt, "2026-07-28T01:02:03Z"); !errors.Is(err, ErrObjectVersionConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
}
