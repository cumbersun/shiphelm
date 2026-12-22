package handler

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestComponentsPullWithoutUserCountsClientError(t *testing.T) {
	before := gatewayPullCount(t, "4xx")

	req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-1/components?platform=cursor&version=0.4.2", nil)
	rec := httptest.NewRecorder()
	GetInnerTaskComponentsHandler(&svc.ServiceContext{}).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if got := gatewayPullCount(t, "4xx") - before; got != 1 {
		t.Fatalf("4xx component pulls = %v, want 1", got)
	}
}

func TestComponentsPullRoleLookupDoesNotChangeResponse(t *testing.T) {
	before := gatewayRoleCount(t, "BE")
	roles := &blockingUserRoles{
		rows:    []model.UserActiveRoleRow{{RoleKey: "BE"}},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	req := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-1/components?platform=cursor&version=0.4.2", nil), map[string]string{"task_id": "task-1"})
	req.Header.Set("X-User-Id", "user-1")
	rec := httptest.NewRecorder()

	GetInnerTaskComponentsHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{UserRolesModel: roles}}).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "database not configured") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	select {
	case <-roles.entered:
	case <-time.After(time.Second):
		t.Fatal("role lookup did not start")
	}
	if got := gatewayRoleCount(t, "BE") - before; got != 0 {
		t.Fatalf("role recorded before lookup finished: %v", got)
	}
	close(roles.release)
	deadline := time.Now().Add(2 * time.Second)
	for gatewayRoleCount(t, "BE") < before+1 {
		if time.Now().After(deadline) {
			t.Fatalf("BE pull roles = %v, want %v", gatewayRoleCount(t, "BE"), before+1)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type blockingUserRoles struct {
	rows    []model.UserActiveRoleRow
	entered chan struct{}
	release chan struct{}
}

func (s *blockingUserRoles) Insert(context.Context, *model.UserRoles) (sql.Result, error) {
	return nil, context.Canceled
}

func (s *blockingUserRoles) FindActiveRoleIDsByUserID(context.Context, string) ([]string, error) {
	return nil, context.Canceled
}

func (s *blockingUserRoles) FindActiveRoleListByUserID(context.Context, string) ([]model.UserActiveRoleRow, error) {
	close(s.entered)
	<-s.release
	return s.rows, nil
}

func (s *blockingUserRoles) ReplaceActiveRoleByUserID(context.Context, string, string) error {
	return context.Canceled
}

func gatewayRoleCount(t *testing.T, roleKey string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	var total float64
	for _, family := range families {
		if family.GetName() != "aicp_gateway_pull_roles_total" {
			continue
		}
		for _, metric := range family.Metric {
			for _, item := range metric.GetLabel() {
				if item.GetName() == "role_key" && item.GetValue() == roleKey {
					total += metric.GetCounter().GetValue()
				}
			}
		}
	}
	return total
}

func gatewayPullCount(t *testing.T, result string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	var total float64
	for _, family := range families {
		if family.GetName() != "aicp_gateway_pulls_total" {
			continue
		}
		for _, metric := range family.Metric {
			for _, item := range metric.GetLabel() {
				if item.GetName() == "result" && item.GetValue() == result {
					total += metric.GetCounter().GetValue()
				}
			}
		}
	}
	return total
}
