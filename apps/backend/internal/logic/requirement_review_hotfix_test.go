package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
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
	actorUUID := "11111111-1111-4111-8111-111111111111"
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
		WithArgs(confirmedAt, confirmedAt, actorUUID, "req-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
	if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
		t.Fatal(err)
	}
	if !logic.lastFinalizerOutcome.completed || logic.lastFinalizerOutcome.previousStatus != "ACTIVE" {
		t.Fatalf("unexpected finalizer outcome: %+v", logic.lastFinalizerOutcome)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewConfirmationFinalizerSanitizesNonUUIDActor(t *testing.T) {
	for _, actorID := range []string{"actor-1", "u-pm", ""} {
		t.Run("actor="+actorID, func(t *testing.T) {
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
				WithArgs(confirmedAt, confirmedAt, "", "req-1").
				WillReturnResult(sqlmock.NewResult(0, 1))

			logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
			if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorID); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReviewConfirmationFinalizerNegativeCases(t *testing.T) {
	confirmedAt := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	actorUUID := "11111111-1111-4111-8111-111111111111"

	t.Run("partial_nodes_completed_does_not_complete", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["PD","DEV"],"members":[],"cards":{}}}`
		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
		mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).
				AddRow("done", "PD").
				AddRow("active", "DEV"))

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
			t.Fatal(err)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("partial completion must not mark finalizer completed: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("no_real_enabled_nodes_does_not_complete", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`
		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
		mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).AddRow("done", "UI"))

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
			t.Fatal(err)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("no enabled real nodes must not mark finalizer completed: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("zero_nodes_does_not_complete", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`
		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
		mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}))

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
			t.Fatal(err)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("zero nodes must not mark finalizer completed: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("terminated_requirement_returns_conflict", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`
		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("TERMINATED", extra))

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID)
		typed, ok := review.IsReviewError(err)
		if !ok || typed.HTTPStatus != 409 || typed.Code != "REQUIREMENT_TERMINATED" {
			t.Fatalf("err = %v, want 409 REQUIREMENT_TERMINATED", err)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("terminated requirement must not mark finalizer completed: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("already_done_requirement_skips_duplicate_update", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`
		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("DONE", extra))

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		if err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
			t.Fatal(err)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("already-DONE requirement must not record new completion: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("sql_update_error_propagates_for_tx_rollback", func(t *testing.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
		defer closeDB()
		extra := `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{}}}`
		dbErr := errors.New("simulated update failure")

		mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
		mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
			WithArgs("req-1").
			WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).AddRow("done", "DEV"))
		mock.ExpectQuery(`(?is)select count\(\*\).*from work_items.*reviewType`).
			WithArgs("req-1", review.TypeRequirementQuality).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectExec(`(?is)update requirements.*set status = 'DONE'.*updated_by = NULLIF\(\$3, ''\)::uuid`).
			WithArgs(confirmedAt, confirmedAt, actorUUID, "req-1").
			WillReturnError(dbErr)

		logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
		err := logic.finalizeRequirementAfterReviewInTx(context.Background(), svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID)
		if !errors.Is(err, dbErr) {
			t.Fatalf("err = %v, want %v", err, dbErr)
		}
		if logic.lastFinalizerOutcome.completed {
			t.Fatalf("failed SQL update must not mark finalizer completed: %+v", logic.lastFinalizerOutcome)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

type finalizerStubRequirementsModel struct {
	model.RequirementsModel
	row         *model.Requirements
	updateCalls int
}

func (m *finalizerStubRequirementsModel) FindOne(_ context.Context, _ string) (*model.Requirements, error) {
	return m.row, nil
}

func (m *finalizerStubRequirementsModel) Update(_ context.Context, _ *model.Requirements) error {
	m.updateCalls++
	return nil
}

func TestReviewConfirmationFinalizerPostConfirmEmitsEventsWithoutDoubleUpdate(t *testing.T) {
	svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	confirmedAt := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	actorUUID := "11111111-1111-4111-8111-111111111111"
	reqModel := &finalizerStubRequirementsModel{
		row: &model.Requirements{
			Id:          "req-1",
			Title:       "测试需求",
			Status:      "DONE",
			Extra:       `{"lifecycle":{"enabledRoleKeys":["DEV"],"members":[],"cards":{"dev_1":{"status":"done"}}}}`,
			CompletedAt: sql.NullTime{Time: confirmedAt, Valid: true},
			UpdatedAt:   confirmedAt.Add(time.Second),
			UpdatedBy:   sql.NullString{String: actorUUID, Valid: true},
		},
	}
	svcCtx.RequirementsModel = reqModel

	mock.ExpectQuery(`(?is)select t\.code\s+from requirement_tags rt`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"code"}))
	mock.ExpectExec(`(?is)insert into collaboration_completion_events`).
		WithArgs(
			sqlmock.AnyArg(), "req-1", "req-1", "req-1:"+confirmedAt.Format(time.RFC3339Nano),
			"", "", "", "", "", sqlmock.AnyArg(), "ACTIVE", sqlmock.AnyArg(), actorUUID, confirmedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	logic := &RequirementReviewLogic{
		ctx:    context.Background(),
		svcCtx: svcCtx,
		lastFinalizerOutcome: reviewFinalizerOutcome{
			requirementID:  "req-1",
			previousStatus: "ACTIVE",
			completed:      true,
		},
	}
	if err := logic.finalizePostConfirmCompletion("req-1", "设计中", actorUUID); err != nil {
		t.Fatal(err)
	}
	if reqModel.updateCalls != 0 {
		t.Fatalf("RequirementsModel.Update called %d times, want 0 (no duplicate DONE write)", reqModel.updateCalls)
	}
	if logic.lastFinalizerOutcome.completed {
		t.Fatal("lastFinalizerOutcome should be cleared after post-confirm event emission")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
