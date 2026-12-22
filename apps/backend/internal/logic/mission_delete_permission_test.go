package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestDeleteMissionOnlyAllowsCreatorAdminOrSpaceAdmin(t *testing.T) {
	db := newMissionDeleteDB(t)
	missions := model.NewMissionModel(db)
	const (
		missionID = "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f"
		spaceID   = "3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99"
	)
	if err := db.Create(&model.Mission{
		ID:        missionID,
		SpaceID:   spaceID,
		Title:     "他人任务",
		Priority:  "P2",
		Status:    "pending",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	}).Error; err != nil {
		t.Fatal(err)
	}

	viewer := newMissionDeleteService(t, db, "user-2", map[string]interface{}{
		"authorized_business_ids": []string{"biz-shared"},
		"authorized_space_ids":    []string{spaceID},
	})
	if err := viewer.Delete(missionID); !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatalf("business viewer: got %v", err)
	}
	if _, err := missions.FindOne(context.Background(), missionID); err != nil {
		t.Fatalf("mission deleted by viewer: %v", err)
	}

	unscoped := newMissionDeleteService(t, db, "user-2", nil)
	if err := unscoped.Delete(missionID); !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatalf("unscoped: got %v", err)
	}

	otherAdmin := newMissionDeleteService(t, db, "user-2", map[string]interface{}{
		"managed_space_ids": []string{"space-other"},
	})
	if err := otherAdmin.Delete(missionID); !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatalf("other space admin: got %v", err)
	}

	creator := newMissionDeleteService(t, db, "user-1", map[string]interface{}{
		"authorized_business_ids": []string{"biz-other"},
	})
	if err := creator.Delete(missionID); err != nil {
		t.Fatalf("creator: %v", err)
	}
	if _, err := missions.FindOne(context.Background(), missionID); !errors.Is(err, model.ErrMissionNotFound) {
		t.Fatalf("creator delete result: %v", err)
	}

	adminMission := "11111111-1111-1111-1111-111111111111"
	spaceAdminMission := "22222222-2222-2222-2222-222222222222"
	for _, id := range []string{adminMission, spaceAdminMission} {
		if err := db.Create(&model.Mission{
			ID: id, SpaceID: spaceID, Title: id, Priority: "P2", Status: "pending",
			CreatedBy: sql.NullString{String: "user-1", Valid: true},
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := newMissionDeleteService(t, db, "user-2", map[string]interface{}{"is_system_admin": true})
	if err := admin.Delete(adminMission); err != nil {
		t.Fatalf("system admin: %v", err)
	}
	spaceAdmin := newMissionDeleteService(t, db, "user-2", map[string]interface{}{
		"managed_space_ids": []string{spaceID},
	})
	if err := spaceAdmin.Delete(spaceAdminMission); err != nil {
		t.Fatalf("space admin: %v", err)
	}

	missing := newMissionDeleteService(t, db, "user-1", nil)
	if err := missing.Delete("33333333-3333-3333-3333-333333333333"); !errors.Is(err, model.ErrMissionNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func newMissionDeleteDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Mission{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newMissionDeleteService(t *testing.T, db *gorm.DB, userID string, permissions map[string]interface{}) *MissionService {
	t.Helper()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
	if permissions != nil {
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissions)
	}
	return NewMissionService(ctx, &svc.ServiceContext{
		ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)},
	})
}
