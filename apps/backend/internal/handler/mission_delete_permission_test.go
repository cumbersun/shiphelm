package handler

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/glebarez/sqlite"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

func TestDeleteMissionHandlerForbidsNonCreator(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Mission{}); err != nil {
		t.Fatal(err)
	}
	const missionID = "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f"
	if err := db.Create(&model.Mission{
		ID:        missionID,
		SpaceID:   "3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99",
		Title:     "他人任务",
		Priority:  "P2",
		Status:    "pending",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	}).Error; err != nil {
		t.Fatal(err)
	}

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-2")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"biz-shared"},
	})
	req := httptest.NewRequest(http.MethodDelete, "/api/missions/"+missionID, nil)
	req = pathvar.WithVars(req.WithContext(ctx), map[string]string{"id": missionID})
	rec := httptest.NewRecorder()
	DeleteMissionHandler(&svc.ServiceContext{
		ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)},
	}).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
