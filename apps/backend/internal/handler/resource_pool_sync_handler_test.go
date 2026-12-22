package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type latestSyncRunTestUsersModel struct {
	model.UsersModel
	user *model.Users
}

func (m latestSyncRunTestUsersModel) FindOne(context.Context, string) (*model.Users, error) {
	return m.user, nil
}

func TestResourcePoolLatestSyncRunHandlerReturnsLastCompletedRun(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	userID := uuid.NewString()
	completedAt := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT .*FROM "resource_pool_sync_runs".*completed_at IS NOT NULL AND status = \$1.*ORDER BY completed_at DESC, created_at DESC`).
		WithArgs(string(repo.ResourcePoolSyncStatusSucceeded), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "trigger", "status", "started_at", "completed_at", "added_count", "removed_count", "error_code", "error_message", "snapshot_hash", "created_at"}).
			AddRow(uuid.New(), "manual", "succeeded", completedAt.Add(-time.Minute), completedAt, 2, 1, nil, nil, "hash", completedAt.Add(-time.Minute)))

	svcCtx := &svc.ServiceContext{
		Config:      config.Config{ResourcePoolSync: config.ResourcePoolSyncConf{HRPMOUserIDs: []string{userID}}},
		ModelStores: svc.ModelStores{UsersModel: latestSyncRunTestUsersModel{user: &model.Users{Id: userID}}},
	}
	svcCtx.ResourcePoolSyncRunsRepo = repo.NewResourcePoolSyncRunRepository(db)
	request := httptest.NewRequest(http.MethodGet, "/api/resource-pool/sync-runs/latest", nil)
	request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, userID))
	response := httptest.NewRecorder()

	ResourcePoolLatestSyncRunHandler(svcCtx)(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Code int                       `json:"code"`
		Data *repo.ResourcePoolSyncRun `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Code != http.StatusOK || payload.Data == nil || payload.Data.CompletedAt == nil || !payload.Data.CompletedAt.Equal(completedAt) {
		t.Fatalf("latest sync response = %+v", payload)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
