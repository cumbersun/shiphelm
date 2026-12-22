package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInformationReviewEndpointRejectsQualityReviewWorkItem(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer database.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: database}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	mock.ExpectQuery(`(?s)SELECT requirement_id,.*FROM work_items`).
		WithArgs("quality-work-item").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id", "assignee_user_id", "review_type"}).
			AddRow("requirement-1", "user-1", review.TypeRequirementQuality))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	_, err = NewRequirementReviewLogic(ctx, &svc.ServiceContext{DefaultDB: gormDB}).Get("quality-work-item")
	assertReviewTypeMismatch(t, err)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestQualityReviewEndpointRejectsInformationReviewWorkItem(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer database.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: database}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	mock.ExpectQuery(`(?s)SELECT id, requirement_id, requirement_node_id, source_work_item_id, status,.*FROM work_items`).
		WithArgs("info-work-item").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "source_work_item_id", "status", "review_type"}).
			AddRow("info-work-item", "requirement-1", "node-1", nil, "pending", review.TypeRequirementInfo))

	logicLayer := &RequirementQualityReviewLogic{
		ctx:    context.Background(),
		svcCtx: &svc.ServiceContext{DefaultDB: gormDB},
		store:  &review.QualityMongoStore{},
	}
	_, err = logicLayer.Get("info-work-item")
	assertReviewTypeMismatch(t, err)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func assertReviewTypeMismatch(t *testing.T, err error) {
	t.Helper()
	typed, ok := review.IsReviewError(err)
	if !ok || typed.HTTPStatus != 409 || typed.Code != "REVIEW_TYPE_MISMATCH" {
		t.Fatalf("error = %#v, want 409 REVIEW_TYPE_MISMATCH", err)
	}
}
