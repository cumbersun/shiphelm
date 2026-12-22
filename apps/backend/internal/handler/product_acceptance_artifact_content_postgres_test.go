package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceContentRepo struct {
	repo.TaskArtifactRepository
	record   repo.ArtifactRecord
	failure  error
	inactive bool
}

func (s *acceptanceContentRepo) Find(context.Context, string) (repo.ArtifactRecord, error) {
	return s.record, s.failure
}

func (s *acceptanceContentRepo) ListByIDs(_ context.Context, _ []string) ([]repo.ArtifactRecord, error) {
	if s.failure != nil {
		return nil, s.failure
	}
	if s.inactive {
		return nil, nil
	}
	return []repo.ArtifactRecord{s.record}, nil
}

type acceptanceContentStorage struct {
	storage.Client
	calls   int
	failure error
}

func (s *acceptanceContentStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.calls++
	if key != "review/body.md" {
		return nil, errors.New("wrong object key")
	}
	return []byte("# review bytes"), s.failure
}

func TestAcceptanceMissionArtifactContentPostgres(t *testing.T) {
	testAcceptanceArtifactContent(t, false)
}

func TestAcceptanceMissionArtifactGenericContentPostgres(t *testing.T) {
	testAcceptanceArtifactContent(t, true)
}

func testAcceptanceArtifactContent(t *testing.T, generic bool) {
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
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("isolated fixture missing", err)
	}
	for _, scenario := range []string{"reviewer human", "reviewer execution", "completed reader", "PMO", "outsider", "former reviewer", "wrong mission", "unbound", "deleted binding", "binding dependency", "storage dependency", "repository dependency", "missing artifact", "invalid artifact", "conflicting bindings", "execution binding dependency", "missing task binding model", "deleted artifact"} {
		if generic && (scenario == "invalid artifact" || scenario == "missing task binding model") {
			continue
		}
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			if err := tx.Exec(`ALTER TABLE roles ADD COLUMN IF NOT EXISTS category text`).Error; err != nil {
				t.Fatal(err)
			}
			var record productacceptance.Record
			if err := tx.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
				t.Fatal(err)
			}
			artifact, task := uuid.NewString(), uuid.NewString()
			repository := &acceptanceContentRepo{record: repo.ArtifactRecord{ID: artifact, FileName: "review.md", Format: "markdown", MimeType: "text/markdown", ObjectKey: "review/body.md"}}
			object := &acceptanceContentStorage{}
			service := &svc.ServiceContext{DefaultDB: tx, TaskArtifactRepo: repository, StorageClient: object}
			service.MissionsModel = model.NewMissionModel(tx)
			service.UserGroupMembersModel = acceptanceGateNoGroups{}
			service.UsersModel = &acceptanceChainUsers{}
			service.RoleAssignmentsModel = &acceptanceChainRoles{}
			service.BusinessScopeRepo = &acceptanceChainBusiness{}
			service.ArtifactOwnerBindingModel = model.NewArtifactOwnerBindingModel(tx)
			service.TaskOwnerBindingModel = model.NewTaskOwnerBindingModel(tx)
			// Dedicated Mission reads must not inherit the generic visibility kill switch.
			disabled := false
			service.Config.Artifact.EnforceContentVisibility = &disabled
			actor := record.ReviewerID
			boundMission := record.MissionID
			want := http.StatusOK
			wantReads := 1
			switch scenario {
			case "outsider":
				actor = uuid.NewString()
				want = http.StatusForbidden
				wantReads = 0
			case "former reviewer":
				actor = uuid.NewString()
				want = http.StatusForbidden
				wantReads = 0
			case "PMO":
				actor = uuid.NewString()
				service.Config.ProductAcceptanceReview.PMOUserID = actor
			case "completed reader":
				if err := tx.Exec(`UPDATE missions SET status='completed' WHERE id=?`, record.MissionID).Error; err != nil {
					t.Fatal(err)
				}
			case "wrong mission":
				boundMission = uuid.NewString()
				want = http.StatusForbidden
				wantReads = 0
			case "unbound", "deleted binding", "conflicting bindings":
				want = http.StatusForbidden
				wantReads = 0
			case "binding dependency", "repository dependency", "execution binding dependency", "missing task binding model":
				want = http.StatusInternalServerError
				wantReads = 0
			case "storage dependency":
				object.failure = errors.New("private storage failure")
				want = http.StatusInternalServerError
			case "deleted artifact":
				repository.inactive = true
				want = http.StatusNotFound
				wantReads = 0
			case "missing artifact":
				repository.failure = repo.ErrTaskNotFound
				want = http.StatusNotFound
				wantReads = 0
			case "invalid artifact":
				artifact = "not-a-uuid"
				want = http.StatusBadRequest
				wantReads = 0
			}
			if scenario == "reviewer execution" || scenario == "execution binding dependency" {
				repository.record.TaskID = task
				if err := service.TaskOwnerBindingModel.EnsureOwner(context.Background(), task, "mission", record.MissionID, record.ReviewerID); err != nil {
					t.Fatal(err)
				}
			} else if scenario != "unbound" && scenario != "invalid artifact" {
				if err := service.ArtifactOwnerBindingModel.EnsureOwner(context.Background(), artifact, "mission", boundMission, record.ReviewerID); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing task binding model" {
				repository.record.TaskID = task
				service.TaskOwnerBindingModel = nil
			}
			if scenario == "conflicting bindings" {
				repository.record.TaskID = task
				if err := service.TaskOwnerBindingModel.EnsureOwner(context.Background(), task, "mission", uuid.NewString(), record.ReviewerID); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "execution binding dependency" {
				if err := tx.Exec(`ALTER TABLE task_owner_bindings RENAME TO content_tasks_unavailable`).Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "former reviewer" {
				// The old assignee has been removed, as in the production transfer transaction.
				actor = record.ReviewerID
				if err := tx.Exec(`DELETE FROM mission_members WHERE mission_id=? AND user_id=?`, record.MissionID, actor).Error; err != nil {
					t.Fatal(err)
				}
				if err := tx.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, uuid.NewString(), record.MissionID).Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "deleted binding" {
				if err := tx.Exec(`UPDATE artifacts_owner_bindings SET deleted_at=clock_timestamp() WHERE artifact_id=?`, artifact).Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "binding dependency" {
				if err := tx.Exec(`ALTER TABLE artifacts_owner_bindings RENAME TO content_binding_unavailable`).Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "repository dependency" {
				repository.failure = errors.New("private repository failure")
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
			request := httptest.NewRequest(http.MethodGet, "/api/missions/"+record.MissionID+"/artifacts/"+artifact+"/content", nil).WithContext(ctx)
			request = pathvar.WithVars(request, map[string]string{"id": record.MissionID, "artifactId": artifact})
			response := httptest.NewRecorder()
			if generic {
				if scenario == "missing artifact" {
					want = http.StatusInternalServerError
				}
				if scenario == "deleted artifact" {
					want = http.StatusForbidden
				}
				request = httptest.NewRequest(http.MethodGet, "/api/artifacts/"+artifact+"/content", nil).WithContext(ctx)
				GetArtifactContentOuterHandler(service)(response, request)
			} else if scenario == "invalid artifact" {
				GetMissionArtifactContentHandler(service)(response, request)
			} else {
				middleware.NewPermissionMiddleware(service)(GetMissionArtifactContentHandler(service))(response, request)
			}
			if response.Code != want || object.calls != wantReads {
				t.Fatalf("status=%d reads=%d want=%d/%d body=%s", response.Code, object.calls, want, wantReads, response.Body.String())
			}
			if want == http.StatusOK && (response.Body.String() != "# review bytes" || !generic && (response.Header().Get("Cache-Control") != "private, no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox"))) {
				t.Fatal("content or private cache contract lost")
			}
			if want != http.StatusOK && (strings.Contains(response.Body.String(), "review bytes") || strings.Contains(response.Body.String(), "private ")) {
				t.Fatal("failure leaked content or dependency detail")
			}
		})
	}
}
