package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestUserMeHandlerReturnsCoreUserPayloadWithoutRemovedEnterpriseFlags(t *testing.T) {
	showMenu := false
	sc := &svc.ServiceContext{
		Config: config.Config{
			Auth: config.AuthConfig{
				DisableMiddleware: true,
				HookUserId:        "local-test-user",
			},
			FeatureFlags: config.FeatureFlagsConf{
				ShowMcpSkillMenu: &showMenu,
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "local-test-user"))
	rec := httptest.NewRecorder()

	UserMeHandler(sc)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if envelope.Data["userId"] != "local-test-user" {
		t.Fatalf("userId=%v want local-test-user", envelope.Data["userId"])
	}
	if envelope.Data["username"] != "Local Dev" {
		t.Fatalf("username=%v want Local Dev", envelope.Data["username"])
	}
	features, ok := envelope.Data["features"].(map[string]any)
	if !ok {
		t.Fatalf("features missing or wrong type: %#v", envelope.Data["features"])
	}
	if len(features) != 1 {
		t.Fatalf("unexpected feature keys: %#v", features)
	}
	if got, exists := features["mcpSkillConfig"]; !exists || got != false {
		t.Fatalf("features.mcpSkillConfig=%v (exists=%v) want false", got, exists)
	}
}
