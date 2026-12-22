package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestRequirementDocumentBusinessAccessCannotWrite(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"business-1"}})
	repository := &requirementLinkRepo{}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1", BusinessId: sql.NullString{String: "business-1", Valid: true}}}}, TaskArtifactRepo: repository}
	logic := NewLifecycleAPILogic(ctx, service)
	if err := logic.checkRequirementDocumentViewPermission("req-1"); err != nil {
		t.Fatal(err)
	}
	_, err := logic.CreateRequirementArtifactLink("req-1", types.CreateRequirementArtifactLinkRequest{ArtifactType: "FINAL", URL: "https://example.com"})
	if !errors.Is(err, ErrPermDocumentUpload) || repository.calls != 0 {
		t.Fatalf("viewer created link: err=%v calls=%d", err, repository.calls)
	}
	_, err = logic.UploadRequirementArtifact("req-1", types.UploadArtifactRequest{}, nil)
	if !errors.Is(err, ErrPermDocumentUpload) {
		t.Fatalf("upload not rejected by permission: %v", err)
	}
}

func TestRequirementDocumentPermissionResponse(t *testing.T) {
	for _, tc := range []struct {
		name, extra, status   string
		admin, owner, allowed bool
	}{
		{name: "owner", owner: true, allowed: true},
		{name: "participant", extra: `{"lifecycle":{"members":[{"users":["user-1"]}]}}`, allowed: true},
		{name: "super admin", admin: true, allowed: true},
		{name: "business viewer"},
		{name: "completed owner", owner: true, status: "DONE"},
		{name: "terminated admin", admin: true, status: "TERMINATED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &model.Requirements{Id: "req-1", Status: tc.status, Extra: tc.extra, BusinessId: sql.NullString{String: "business-1", Valid: true}, CreatedBy: sql.NullString{String: "user-1", Valid: tc.owner}}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: row}, TaskArtifactsModel: &requirementDocumentArtifactsModel{}}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin, "authorized_business_ids": []string{"business-1"}})
			result, err := NewLifecycleAPILogic(ctx, service).ListRequirementArtifacts("req-1", types.ListRequirementArtifactsQuery{Scope: "requirement"})
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]interface{}
			if err = json.Unmarshal(encoded, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["canUpload"] != tc.allowed {
				t.Fatalf("permission response=%s, want %v", encoded, tc.allowed)
			}
		})
	}
}

func TestRequirementDocumentWatcherCanCreateLink(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	// Watchers are included in requirement_participants; no role exclusion is applied.
	mock.ExpectQuery(`SELECT count\(\*\) FROM "requirement_participants" WHERE requirement_id = \$1 AND user_id = \$2 AND deleted_at IS NULL`).WithArgs("req-1", "watcher").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	repository := &requirementLinkRepo{}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &taskArtifactRequirementsModel{row: &model.Requirements{Id: "req-1"}}}, DefaultDB: db, TaskArtifactRepo: repository}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "watcher")
	_, err = NewLifecycleAPILogic(ctx, service).CreateRequirementArtifactLink("req-1", types.CreateRequirementArtifactLinkRequest{ArtifactType: "FINAL", URL: "https://example.com"})
	if err != nil || repository.calls != 1 {
		t.Fatalf("watcher rejected: %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
