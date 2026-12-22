package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newRequirementReviewHotfixTestDB(t *testing.T) (*svc.ServiceContext, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	return &svc.ServiceContext{DefaultDB: db}, mock, func() { _ = sqlDB.Close() }
}

func TestRefreshCurrentVisibleNodeKeepsBlockingReviewParentOutsideEnabledRoles(t *testing.T) {
	svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	extra := `{"lifecycle":{"enabledRoleKeys":["DEV"]}}`

	mock.ExpectQuery(`(?is)select extra, current_visible_node_id from requirements where id = \$1`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"extra", "current_visible_node_id"}).AddRow(extra, nil))
	mock.ExpectQuery(`(?is)select rn.id as node_id.*from requirement_nodes rn.*order by rp.phase_order asc`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"node_id", "node_code", "status", "role_key", "phase_order", "sort_order"}).
			AddRow("node-start", "start_1", "done", "PD", 1, 1).
			AddRow("node-dev", "dev_1", "done", "DEV", 2, 1))
	mock.ExpectQuery(`(?is)select distinct wi.requirement_node_id.*from work_items wi`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_node_id"}).AddRow("node-start"))
	mock.ExpectExec(`(?is)update requirements set current_visible_node_id = \$1.*where id = \$2`).
		WithArgs("node-start", "req-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if got := refreshCurrentVisibleNode(context.Background(), svcCtx, "req-1"); got != "node-start" {
		t.Fatalf("visible node = %q, want blocking review parent node-start", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewConfirmationFinalizerCastsUpdatedByToUUID(t *testing.T) {
	svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	confirmedAt := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`

	mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
	mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).AddRow("completed", "DEV"))
	mock.ExpectQuery(`(?is)select count\(\*\).*from work_items.*reviewType`).
		WithArgs("req-1", review.TypeRequirementQuality).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`(?is)update requirements.*set status = 'DONE'.*updated_by = NULLIF\(\$3, ''\)::uuid`).
		WithArgs(confirmedAt, confirmedAt, "actor-1", "req-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
	if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, "actor-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
