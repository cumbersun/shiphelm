package logic

import (
	"context"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceDocumentWritesUseOrdinaryTaskPermissionPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated acceptance fixture missing")
	}
	tx := db.Begin()
	defer tx.Rollback()
	var record productacceptance.Record
	if err := tx.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	var business string
	if err := tx.Table("mission_business").Select("business_id").Where("mission_id=?", record.MissionID).Scan(&business).Error; err != nil {
		t.Fatal(err)
	}
	pmo, reader := uuid.NewString(), uuid.NewString()
	if err := tx.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, pmo, reader).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, user, status string
		admin, allowed     bool
	}{
		{"reviewer", record.ReviewerID, "pending", false, true},
		{"pmo", pmo, "in_progress", false, true},
		{"admin", reader, "pending", true, true},
		{"business reader", reader, "pending", false, true},
		{"completed reviewer", record.ReviewerID, "completed", false, false},
		{"canceled admin", reader, "canceled", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tx.Exec(`UPDATE missions SET status=? WHERE id=?`, tc.status, record.MissionID).Error; err != nil {
				t.Fatal(err)
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.user)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin, "authorized_business_ids": []string{business}, "authorized_space_ids": []string{}})
			repository := &requirementLinkRepo{}
			bindings := &fakeArtifactOwnerBindingStore{}
			service := &svc.ServiceContext{DefaultDB: tx, TaskArtifactRepo: repository, StorageClient: uploadTestStorageClient{}, Config: config.Config{ProductAcceptanceReview: config.ProductAcceptanceReviewConf{PMOUserID: pmo}}}
			service.MissionsModel = model.NewMissionModel(tx)
			service.ArtifactOwnerBindingModel = bindings
			artifactService := NewMissionArtifactService(ctx, service)
			capability, err := NewMissionService(ctx, service).Acceptance(record.MissionID)
			if err != nil || capability.CanManageDocuments != tc.allowed {
				t.Fatalf("document capability mismatch: %+v %v", capability, err)
			}
			_, err = artifactService.CreateLink(record.MissionID, types.CreateMissionArtifactLinkRequest{Title: "复核记录", URL: "https://example.test/review", ArtifactType: "FINAL"})
			if !tc.allowed {
				if !errors.Is(err, ErrMissionPermissionDenied) || repository.calls != 0 || len(bindings.ensureCalls) != 0 {
					t.Fatalf("readonly viewer wrote task documents: error=%v calls=%d", err, repository.calls)
				}
				if _, err := artifactService.Upload(record.MissionID, types.UploadArtifactRequest{}, nil); !errors.Is(err, ErrMissionPermissionDenied) {
					t.Fatalf("upload bypass: %v", err)
				}
				if _, err := artifactService.Patch(record.MissionID, "unknown", types.PatchArtifactRequest{Content: "changed"}); !errors.Is(err, ErrMissionPermissionDenied) {
					t.Fatalf("patch bypass: %v", err)
				}
				if err := artifactService.Delete(record.MissionID, "unknown"); !errors.Is(err, ErrMissionPermissionDenied) {
					t.Fatalf("delete bypass: %v", err)
				}
			} else if err != nil || repository.calls != 1 || len(bindings.ensureCalls) != 0 {
				t.Fatalf("authorized manual document unavailable: %v", err)
			}
			// The execution-task path must enforce the same current Mission
			// authorization as the human document endpoint.
			agentRepository := &fakeMissionArtifactRepo{record: repo.ArtifactRecord{ID: "agent-doc", TaskID: "agent-task", Format: "markdown", ObjectKey: "original-object"}}
			service.TaskArtifactRepo = agentRepository
			service.TaskOwnerBindingModel = &fakeTaskOwnerBindingStore{byTaskID: map[string]*model.TaskOwnerBinding{"agent-task": {OwnerType: "mission", OwnerID: record.MissionID}}, exists: map[string]bool{"agent-task:mission:" + record.MissionID: true}}
			_, err = NewTaskArtifactLogic(ctx, service).PatchContent("agent-task", "agent-doc", types.PatchArtifactRequest{Content: "new content", Format: "markdown"})
			if tc.allowed {
				if err != nil || !agentRepository.replaceCalled {
					t.Fatalf("authorized task artifact edit failed: %v", err)
				}
			} else if !errors.Is(err, ErrMissionPermissionDenied) || agentRepository.replaceCalled {
				t.Fatalf("task artifact alias bypassed Mission permission: %v replaced=%v", err, agentRepository.replaceCalled)
			}
			agentRepository.record.TaskID = ""
			service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{byArtifact: map[string]*model.ArtifactOwnerBinding{"agent-doc": {OwnerType: "mission", OwnerID: record.MissionID}}, exists: map[string]bool{"agent-doc:mission:" + record.MissionID: true}}
			for _, write := range []string{"patch", "overwrite"} {
				agentRepository.replaceCalled = false
				if write == "patch" {
					_, err = NewTaskArtifactLogic(ctx, service).PatchContent("", "agent-doc", types.PatchArtifactRequest{Content: "new", Format: "markdown"})
				} else {
					_, err = NewTaskArtifactLogic(ctx, service).UploadWithRefs(types.UploadArtifactRequest{ArtifactID: "agent-doc", Format: "markdown", ArtifactType: "FINAL"}, newMultipartFileHeader(t, "review.md", "new"))
				}
				if tc.allowed {
					if err != nil || !agentRepository.replaceCalled {
						t.Fatalf("authorized direct Mission artifact %s failed: %v", write, err)
					}
				} else if !errors.Is(err, ErrMissionPermissionDenied) || agentRepository.replaceCalled {
					t.Fatalf("direct Mission artifact %s bypassed permission: %v", write, err)
				}
			}
		})
	}
}
