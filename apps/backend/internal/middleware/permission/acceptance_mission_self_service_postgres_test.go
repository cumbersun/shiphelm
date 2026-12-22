package permission

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPublishedAcceptanceMissionReachesDomainWithoutPermissionGroupPostgres(t *testing.T) {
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
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	var mission string
	if err := tx.Raw(`SELECT m.id FROM missions m JOIN mission_acceptance_records a ON a.mission_id=m.id WHERE m.deleted_at IS NULL LIMIT 1`).Scan(&mission).Error; err != nil || mission == "" {
		t.Fatal("published acceptance fixture missing", err)
	}
	service := &svc.ServiceContext{DefaultDB: tx}
	service.UserGroupMembersModel = apiPermissionNoUserGroups{}
	validator := NewAPIPermissionValidator(service)
	artifact := uuid.NewString()
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/missions/" + mission},
		{http.MethodPatch, "/api/missions/" + mission},
		{http.MethodGet, "/api/missions/" + mission + "/acceptance"},
		{http.MethodPut, "/api/missions/" + mission + "/acceptance/result"},
		{http.MethodGet, "/api/missions/" + mission + "/acceptance/history"},
		{http.MethodGet, "/api/missions/" + mission + "/artifacts"},
		{http.MethodGet, "/api/missions/" + mission + "/artifacts/" + artifact + "/content"},
		{http.MethodPost, "/api/missions/" + mission + "/artifacts"},
		{http.MethodPost, "/api/missions/" + mission + "/artifacts/links"},
		{http.MethodPatch, "/api/missions/" + mission + "/artifacts/" + artifact},
		{http.MethodDelete, "/api/missions/" + mission + "/artifacts/" + artifact},
		{http.MethodGet, "/api/agent/missions/" + mission},
		{http.MethodPost, "/api/agent/missions/" + mission + "/acceptance/result"},
		{http.MethodPost, "/api/agent/missions/" + mission + "/acceptance/actions"},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			allowed, err := validator.Validate(context.Background(), httptest.NewRequest(route.method, route.path, nil), "assigned-reviewer", &ValidatorContext{Data: map[string]interface{}{}})
			if err != nil || !allowed {
				t.Fatalf("published review must reach its domain authorization: %v %v", allowed, err)
			}
		})
	}
	for _, kind := range []string{"normal", "acceptance"} {
		id := uuid.NewString()
		if err := tx.Exec(`INSERT INTO missions(id,task_type,status) VALUES (?,?,'pending')`, id, kind).Error; err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"", "/artifacts"} {
			for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodPost} {
				allowed, err := validator.Validate(context.Background(), httptest.NewRequest(method, "/api/missions/"+id+suffix, nil), "no-groups", &ValidatorContext{Data: map[string]interface{}{}})
				if err != nil || allowed {
					t.Fatalf("normal or unpublished task gained permission: %s %s %v %v", kind, method, allowed, err)
				}
			}
		}
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/missions/" + mission + "/artifacts/" + artifact},
		{http.MethodPost, "/api/missions/" + mission + "/artifacts/" + artifact + "/content"},
		{http.MethodGet, "/api/missions/" + mission + "/artifacts/invalid/content"},
		{http.MethodPut, "/api/missions/" + mission + "/artifacts"},
		{http.MethodPatch, "/api/missions/" + mission + "/artifacts/links"},
		{http.MethodDelete, "/api/missions/" + mission + "/artifacts/" + uuid.Nil.String()},
		{http.MethodPatch, "/api/missions/" + mission + "/artifacts/not-an-id"},
		{http.MethodDelete, "/api/missions/" + mission + "/artifacts/" + artifact + "/extra"},
		{http.MethodPost, "/api/missions"},
		{http.MethodDelete, "/api/missions/" + mission},
		{http.MethodPost, "/api/missions/" + mission + "/tasks"},
		{http.MethodPost, "/api/missions/" + mission + "/acceptance/result"},
		{http.MethodPatch, "/api/missions/" + mission + "/acceptance/history"},
		{http.MethodPut, "/api/agent/missions/" + mission + "/acceptance/result"},
	} {
		allowed, err := validator.Validate(context.Background(), httptest.NewRequest(route.method, route.path, nil), "no-groups", &ValidatorContext{Data: map[string]interface{}{}})
		if err != nil || allowed {
			t.Fatalf("unregistered operation gained permission: %s %s %v %v", route.method, route.path, allowed, err)
		}
	}
	if err := tx.Exec(`UPDATE missions SET deleted_at=clock_timestamp() WHERE id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{mission, uuid.NewString()} {
		for _, suffix := range []string{"", "/artifacts", "/artifacts/links", "/artifacts/" + artifact} {
			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete} {
				allowed, err := validator.Validate(context.Background(), httptest.NewRequest(method, "/api/missions/"+id+suffix, nil), "no-groups", &ValidatorContext{Data: map[string]interface{}{}})
				if err != nil || allowed {
					t.Fatalf("deleted or missing task delegated: %s %s %v %v", method, suffix, allowed, err)
				}
			}
		}
	}
	if err := tx.Exec(`UPDATE missions SET deleted_at=NULL WHERE id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("database failure is not an empty lookup", func(t *testing.T) {
		rollback := errors.New("restore failed dependency")
		err := tx.Transaction(func(broken *gorm.DB) error {
			if err := broken.Exec(`ALTER TABLE mission_acceptance_records RENAME TO acceptance_gate_unavailable`).Error; err != nil {
				return err
			}
			allowed, lookupErr := publishedAcceptanceMissionRequest(context.Background(), &svc.ServiceContext{DefaultDB: broken}, "/api/missions/"+mission, http.MethodGet)
			if lookupErr == nil || allowed {
				t.Errorf("database failure was swallowed: %v %v", allowed, lookupErr)
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
	})
}
