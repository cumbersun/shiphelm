package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type nimbusAuthUsers struct {
	byKey map[string]*model.Users
}

func (m nimbusAuthUsers) FindOneByUserKey(_ context.Context, userKey string) (*model.Users, error) {
	if row := m.byKey[userKey]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func (m nimbusAuthUsers) FindOneByUserKeyFold(_ context.Context, userKey string) (*model.Users, error) {
	for key, row := range m.byKey {
		if strings.EqualFold(key, userKey) {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}

func nimbusAuthSvc(token string) *svc.ServiceContext {
	return &svc.ServiceContext{
		Config: config.Config{NimbusIntegration: config.NimbusIntegrationConf{
			Enabled: true,
			Inbound: config.NimbusInboundConf{Token: token},
		}},
	}
}

func TestNimbusServiceAuthRejectsMissingAndWrongBearer(t *testing.T) {
	handler := NewNimbusServiceAuthMiddleware(nimbusAuthSvc("nimbus-inbound"))(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements", nil)
	response := httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing bearer status=%d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements", nil)
	request.Header.Set("Authorization", "Bearer wrong")
	response = httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer status=%d", response.Code)
	}
}

func TestNimbusQueryAuthBindsUserKeyAfterBearer(t *testing.T) {
	users := nimbusAuthUsers{byKey: map[string]*model.Users{
		"rock": {Id: "user-1", UserKey: "rock"},
	}}
	var gotUserID string
	handler := nimbusQueryAuth(nimbusAuthSvc("nimbus-inbound"), users)(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, _ = r.Context().Value(ctxkey.UserIDKey).(string)
		w.WriteHeader(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements", nil)
	request.Header.Set("Authorization", "Bearer nimbus-inbound")
	response := httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing user key status=%d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements", nil)
	request.Header.Set("Authorization", "Bearer nimbus-inbound")
	request.Header.Set("X-User-Key", "unknown")
	response = httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unknown user key status=%d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements", nil)
	request.Header.Set("Authorization", "Bearer nimbus-inbound")
	request.Header.Set("X-User-Key", "rock")
	response = httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusNoContent || gotUserID != "user-1" {
		t.Fatalf("status=%d userID=%q", response.Code, gotUserID)
	}
}

func TestNimbusQueryAuthMatchesUserKeyIgnoringCase(t *testing.T) {
	users := nimbusAuthUsers{byKey: map[string]*model.Users{
		"Hankin-BE": {Id: "user-hankin", UserKey: "Hankin-BE"},
	}}
	var gotUserID string
	handler := nimbusQueryAuth(nimbusAuthSvc("nimbus-inbound"), users)(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, _ = r.Context().Value(ctxkey.UserIDKey).(string)
		w.WriteHeader(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements?keyword=REQ-12387", nil)
	request.Header.Set("Authorization", "Bearer nimbus-inbound")
	request.Header.Set("X-User-Key", "Hankin-be")
	response := httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusNoContent || gotUserID != "user-hankin" {
		t.Fatalf("status=%d userID=%q body=%s", response.Code, gotUserID, response.Body.String())
	}
}
