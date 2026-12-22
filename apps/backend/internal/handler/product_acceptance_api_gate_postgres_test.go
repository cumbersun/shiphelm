package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceGateNoGroups struct{ model.UserGroupMembersModel }

type acceptanceChainUsers struct {
	model.UsersModel
	failure error
	calls   atomic.Int32
}

func (s *acceptanceChainUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	s.calls.Add(1)
	if s.failure != nil {
		return nil, s.failure
	}
	return &model.Users{Id: id, Username: "test reviewer", Status: "ACTIVE"}, nil
}

type acceptanceChainRoles struct {
	model.RoleAssignmentsModel
	failure error
	calls   atomic.Int32
}

func (s *acceptanceChainRoles) IsSystemAdmin(context.Context, string) (bool, error) {
	s.calls.Add(1)
	return false, s.failure
}

type acceptanceChainBusiness struct {
	repo.BusinessScopeRepo
	failure error
	calls   atomic.Int32
}

func (s *acceptanceChainBusiness) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	s.calls.Add(1)
	return nil, s.failure
}
func (*acceptanceChainBusiness) GetSpaceIDsByBusinessIDs(context.Context, []string) ([]string, error) {
	return nil, nil
}
func (*acceptanceChainBusiness) GetDefaultSpaceIDs(context.Context) ([]string, error) {
	return nil, nil
}

func (acceptanceGateNoGroups) FindUserGroupIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (acceptanceGateNoGroups) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return nil, nil
}

type acceptanceGateOutbox struct{ repo.ActivityOutboxRepository }

func (acceptanceGateOutbox) CreateInTx(ctx context.Context, tx *gorm.DB, input repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	return repo.ActivityOutboxRecord{}, tx.WithContext(ctx).Exec(`INSERT INTO acceptance_gate_events(payload) VALUES (?::jsonb)`, string(input.EventPayload)).Error
}

func TestAcceptanceAPIGateAndResultHandlerPostgres(t *testing.T) {
	testAcceptancePermissionHandler(t, false)
}

func TestAcceptancePermissionChainAndResultHandlerPostgres(t *testing.T) {
	testAcceptancePermissionHandler(t, true)
}

func testAcceptancePermissionHandler(t *testing.T, fullChain bool) {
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
	scenarios := []string{"current reviewer", "outsider", "former reviewer", "PMO cannot replace reviewer result"}
	if fullChain {
		scenarios = append(scenarios, "no principal", "identity failure", "role failure", "business failure")
	}
	for _, scenario := range scenarios {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			if err := tx.Exec(`CREATE TEMP TABLE acceptance_gate_events(payload jsonb) ON COMMIT DROP`).Error; err != nil {
				t.Fatal(err)
			}
			if fullChain {
				if err := tx.Exec(`ALTER TABLE roles ADD COLUMN IF NOT EXISTS category text`).Error; err != nil {
					t.Fatal(err)
				}
			}
			var record productacceptance.Record
			if err := tx.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
				t.Fatal(err)
			}
			service := &svc.ServiceContext{DefaultDB: tx, ActivityOutboxRepo: acceptanceGateOutbox{}}
			service.MissionsModel = model.NewMissionModel(tx)
			service.UserGroupMembersModel = acceptanceGateNoGroups{}
			actor := record.ReviewerID
			switch scenario {
			case "outsider":
				actor = uuid.NewString()
			case "former reviewer":
				if err := tx.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, uuid.NewString(), record.MissionID).Error; err != nil {
					t.Fatal(err)
				}
			case "PMO cannot replace reviewer result":
				actor = uuid.NewString()
				service.Config.ProductAcceptanceReview.PMOUserID = actor
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
			users, roles, business := &acceptanceChainUsers{}, &acceptanceChainRoles{}, &acceptanceChainBusiness{}
			if fullChain {
				service.UsersModel, service.RoleAssignmentsModel, service.BusinessScopeRepo = users, roles, business
				switch scenario {
				case "no principal":
					ctx = context.Background()
				case "identity failure":
					users.failure = errors.New("private identity dependency failure")
				case "role failure":
					roles.failure = errors.New("private role dependency failure")
				case "business failure":
					business.failure = errors.New("private business dependency failure")
				}
			}
			path := "/api/missions/" + record.MissionID + "/acceptance/result"
			body := fmt.Sprintf(`{"result":"passed","expectedVersion":%d,"idempotencyKey":"%s"}`, record.ResultVersion, uuid.NewString())
			request := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body)).WithContext(ctx)
			request.Header.Set("Content-Type", "application/json")
			request = pathvar.WithVars(request, map[string]string{"id": record.MissionID})
			response := httptest.NewRecorder()
			handlerReached := false
			next := func(w http.ResponseWriter, r *http.Request) {
				handlerReached = true
				SaveMissionAcceptanceResultHandler(service)(w, r)
			}
			if fullChain {
				middleware.NewPermissionMiddleware(service)(next)(response, request)
			} else {
				allowed, err := permission.NewAPIPermissionValidator(service).Validate(ctx, request, actor, &permission.ValidatorContext{Data: map[string]interface{}{}})
				if err != nil || !allowed {
					t.Fatalf("published task blocked before domain authorization: %v %v", allowed, err)
				}
				next(response, request)
			}
			want := http.StatusForbidden
			if scenario == "current reviewer" {
				want = http.StatusOK
			}
			if scenario == "no principal" {
				want = http.StatusUnauthorized
			} else if strings.HasSuffix(scenario, " failure") {
				want = http.StatusInternalServerError
			}
			if response.Code != want {
				t.Fatalf("domain status %d want %d: %s", response.Code, want, response.Body.String())
			}
			if fullChain {
				blockedBeforeHandler := scenario == "no principal" || strings.HasSuffix(scenario, " failure")
				if handlerReached == blockedBeforeHandler {
					t.Fatal("permission chain reached/skipped handler at the wrong boundary")
				}
				if strings.HasSuffix(scenario, " failure") && strings.Contains(response.Body.String(), "private ") {
					t.Fatal("private dependency error exposed in response")
				}
				switch scenario {
				case "no principal":
					if users.calls.Load() != 0 || roles.calls.Load() != 0 || business.calls.Load() != 0 {
						t.Fatal("unauthenticated request reached validators")
					}
				case "identity failure":
					if users.calls.Load() == 0 || roles.calls.Load() != 0 || business.calls.Load() != 0 {
						t.Fatal("identity failure did not stop the chain")
					}
				case "role failure":
					if users.calls.Load() == 0 || roles.calls.Load() == 0 || business.calls.Load() != 0 {
						t.Fatal("role failure did not stop the chain")
					}
				default:
					if users.calls.Load() == 0 || roles.calls.Load() == 0 || business.calls.Load() == 0 {
						t.Fatal("production permission validators were bypassed")
					}
				}
			}
			var after productacceptance.Record
			if err := tx.Where("mission_id=?", record.MissionID).Take(&after).Error; err != nil {
				t.Fatal(err)
			}
			var events int64
			if err := tx.Table("acceptance_gate_events").Count(&events).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "current reviewer" {
				if after.Result == nil || *after.Result != productacceptance.Passed || after.ResultVersion != record.ResultVersion+1 || events == 0 {
					t.Fatalf("valid result was not persisted with events: %+v %d", after, events)
				}
			} else if after.ResultVersion != record.ResultVersion || events != 0 {
				t.Fatalf("unauthorized domain mutation: version %d events %d", after.ResultVersion, events)
			}
		})
	}
}
