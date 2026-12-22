package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/redis/redistest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceAuthUsers struct{ user auth.AuthUser }

func (s *acceptanceAuthUsers) FindBySSOUsername(_ context.Context, name string) (*auth.AuthUser, error) {
	if name == s.user.SSOUsername {
		return &s.user, nil
	}
	return nil, auth.ErrUserNotFound
}
func (s *acceptanceAuthUsers) FindOne(_ context.Context, id string) (*auth.AuthUser, error) {
	if id == s.user.ID {
		return &s.user, nil
	}
	return nil, auth.ErrUserNotFound
}
func (*acceptanceAuthUsers) Create(context.Context, string) (*auth.AuthUser, error) {
	return nil, fmt.Errorf("test authentication must not create users")
}
func (*acceptanceAuthUsers) TouchLastAuthAt(context.Context, string) error { return nil }

func TestAcceptanceJWTSessionPermissionAndResultHandlerPostgres(t *testing.T) {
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
	for _, scenario := range []string{"bearer", "cookie", "missing token with user header", "wrong signature", "expired token", "unknown session", "revoked session", "identity spoof"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			if err := tx.Exec(`ALTER TABLE roles ADD COLUMN IF NOT EXISTS category text;CREATE TEMP TABLE acceptance_gate_events(payload jsonb) ON COMMIT DROP`).Error; err != nil {
				t.Fatal(err)
			}
			var record productacceptance.Record
			role := "owner"
			if scenario == "cookie" {
				role = "leader"
			}
			if err := tx.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role=?", role).Take(&record).Error; err != nil {
				t.Fatal(err)
			}
			const subject = "acceptance-auth-test"
			jwtConfig := auth.JWTConfig{Issuer: "acceptance-auth-test", HmacSecret: "acceptance-auth-test-only-secret"}
			center := auth.NewAuthCenter(redistest.CreateRedis(t), "acceptance-test/"+uuid.NewString(), auth.CoreConfig{JWT: jwtConfig, TTLSeconds: 3600}, &acceptanceAuthUsers{user: auth.AuthUser{ID: record.ReviewerID, SSOUsername: subject, Status: "ACTIVE"}})
			token, err := center.LoginDelegated(context.Background(), subject, "acceptance-test", 5*time.Minute)
			if err != nil {
				t.Fatal("test session issuance failed", err)
			}
			_, sessionID, _, err := center.VerifyToken(context.Background(), token)
			if err != nil {
				t.Fatal("test session verification failed", err)
			}
			service := &svc.ServiceContext{DefaultDB: tx, AuthCenter: center, ActivityOutboxRepo: acceptanceGateOutbox{}}
			service.MissionsModel = model.NewMissionModel(tx)
			users, roles, business := &acceptanceChainUsers{}, &acceptanceChainRoles{}, &acceptanceChainBusiness{}
			service.UsersModel, service.RoleAssignmentsModel, service.BusinessScopeRepo = users, roles, business
			service.UserGroupMembersModel = acceptanceGateNoGroups{}
			body := fmt.Sprintf(`{"result":"passed","expectedVersion":%d,"idempotencyKey":"%s"}`, record.ResultVersion, uuid.NewString())
			request := httptest.NewRequest(http.MethodPut, "/api/missions/"+record.MissionID+"/acceptance/result", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request = pathvar.WithVars(request, map[string]string{"id": record.MissionID})
			switch scenario {
			case "missing token with user header":
				request.Header.Set("X-User-Id", record.ReviewerID)
				token = ""
			case "wrong signature":
				wrong := jwtConfig
				wrong.HmacSecret = "different-test-only-secret"
				token, err = auth.NewJwtManager(wrong).GenerateJWT(subject, sessionID, time.Minute)
			case "expired token":
				token, err = auth.NewJwtManager(jwtConfig).GenerateJWT(subject, sessionID, -time.Minute)
			case "unknown session":
				token, err = auth.NewJwtManager(jwtConfig).GenerateJWT(subject, uuid.NewString(), time.Minute)
			case "revoked session":
				err = center.Logout(context.Background(), subject, sessionID)
			case "identity spoof":
				request.Header.Set("X-User-Id", uuid.NewString())
			}
			if err != nil {
				t.Fatal("test credential preparation failed", err)
			}
			if scenario == "cookie" {
				request.AddCookie(&http.Cookie{Name: "aicp_token", Value: token})
			} else if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			reached := false
			next := func(w http.ResponseWriter, r *http.Request) {
				reached = true
				SaveMissionAcceptanceResultHandler(service)(w, r)
			}
			response := httptest.NewRecorder()
			middleware.NewAuthMiddleware(service)(middleware.NewPermissionMiddleware(service)(next))(response, request)
			valid := scenario == "bearer" || scenario == "cookie"
			want := http.StatusUnauthorized
			if valid {
				want = http.StatusOK
			} else if scenario == "identity spoof" {
				want = http.StatusForbidden
			}
			if response.Code != want || reached != valid {
				t.Fatalf("authentication boundary: status=%d reached=%v want=%d/%v", response.Code, reached, want, valid)
			}
			if valid {
				if users.calls.Load() < 2 || roles.calls.Load() == 0 || business.calls.Load() == 0 {
					t.Fatal("auth/permission validators were bypassed")
				}
			} else if roles.calls.Load() != 0 || business.calls.Load() != 0 {
				t.Fatal("invalid authentication reached permission chain")
			}
			var after productacceptance.Record
			if err := tx.Where("mission_id=?", record.MissionID).Take(&after).Error; err != nil {
				t.Fatal(err)
			}
			var events int64
			if err := tx.Table("acceptance_gate_events").Count(&events).Error; err != nil {
				t.Fatal(err)
			}
			if valid {
				if after.ResultVersion != record.ResultVersion+1 || events == 0 {
					t.Fatal("authenticated result was not persisted")
				}
			} else if after.ResultVersion != record.ResultVersion || events != 0 {
				t.Fatal("invalid authentication changed result or events")
			}
		})
	}
}
