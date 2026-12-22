package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

// hotfix/20260904-abee-assistant-isolation：助手 id 改由 Nacos 下发，前端不再烤构建参数。

func TestAbeeConfigReturnsAssistantIDFromNacos(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		Limen: config.LimenConf{AssistantID: "  5951b911-e602-4103-912a-db1f56669554  ", DebugToken: "must-not-leak"},
	}}
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(svcCtx).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"assistant_id":"5951b911-e602-4103-912a-db1f56669554"`) {
		t.Fatalf("assistant_id 未按 Nacos 值（去首尾空白）下发: %s", body)
	}
	// 这是登录用户可达的接口，任何密钥都不能顺带带出去。
	if strings.Contains(body, "must-not-leak") {
		t.Fatalf("DebugToken 泄漏到响应: %s", body)
	}
}

func TestAbeeConfigUnconfiguredDegradesToEmptyNot5xx(t *testing.T) {
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(&svc.ServiceContext{}).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))

	// 配置缺失退化成空串，让前端退回旧行为并打 error；不能用 5xx 把整条对话链路打死。
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"assistant_id":""`) {
		t.Fatalf("未配置时应下发空串: %s", rec.Body.String())
	}
}

func TestAbeeConfigRequiresLogin(t *testing.T) {
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(&svc.ServiceContext{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/abee/config", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401，实际 status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// ---- 旧会话历史兼容（2026-09-07）：LegacyAssistantIDs 下发 ----

func TestAbeeConfigLegacyAssistantIDsNormalized(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{Limen: config.LimenConf{
		AssistantID: "5951b911-e602-4103-912a-db1f56669554",
		// 混入空白项、纯空白、重复项，以及与当前助手重复的一项——都该被清掉。
		LegacyAssistantIDs: []string{
			"  6a503f29-fd64-4d42-9324-91d3a33b4ed4  ",
			"",
			"   ",
			"6a503f29-fd64-4d42-9324-91d3a33b4ed4",
			"5951b911-e602-4103-912a-db1f56669554",
			"ec9ab534-bcb2-4f4d-9a0e-9f7804733f88",
		},
	}}}
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(svcCtx).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	want := `"legacy_assistant_ids":["6a503f29-fd64-4d42-9324-91d3a33b4ed4","ec9ab534-bcb2-4f4d-9a0e-9f7804733f88"]`
	if !strings.Contains(body, want) {
		t.Fatalf("legacy 列表未按去空白/去重/剔除当前助手的口径下发\n want 含: %s\n got: %s", want, body)
	}
}

// 未配置时必须是 []，不能是 null——前端直接 .map，不该在每个调用点各写一次判空。
func TestAbeeConfigLegacyAssistantIDsEmptyIsArrayNotNull(t *testing.T) {
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(&svc.ServiceContext{}).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))

	body := rec.Body.String()
	if !strings.Contains(body, `"legacy_assistant_ids":[]`) {
		t.Fatalf("未配置时应下发空数组而非 null: %s", body)
	}
}

func TestAbeeWebUsesIsolatedAssistantConfig(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		Limen: config.LimenConf{
			AssistantID: "lark-assistant",
			Token:       "fixture-lark-token",
			Web: &config.LimenWebConf{
				BaseURL: "https://ish.example.invalid", AssistantID: "web-assistant",
				Token: "fixture-web-token", LegacyAssistantIDs: []string{"web-legacy"},
			},
		},
	}}
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(svcCtx).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "web-assistant") || !strings.Contains(body, "web-legacy") ||
		strings.Contains(body, "lark-assistant") || strings.Contains(body, "fixture-web-token") {
		t.Fatalf("incorrect web configuration or leaked private config; HTTP %d", rec.Code)
	}
}
