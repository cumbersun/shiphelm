package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/conf"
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

type abeeConfigEnvelope struct {
	Data struct {
		Limen struct {
			Enabled            bool     `json:"enabled"`
			AssistantID        string   `json:"assistant_id"`
			LegacyAssistantIDs []string `json:"legacy_assistant_ids"`
		} `json:"limen"`
	} `json:"data"`
}

func decodeAbeeConfig(t *testing.T, body string) abeeConfigEnvelope {
	t.Helper()
	var env abeeConfigEnvelope
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("unmarshal /api/abee/config response: %v; body=%s", err, body)
	}
	return env
}

func TestAbeeConfigOSSDefaultDisabledAndProxyUnavailable(t *testing.T) {
	var ossCfg config.Config
	if err := conf.Load(filepath.Join("..", "..", "etc", "shiphelm-oss.yaml"), &ossCfg, conf.UseEnv()); err != nil {
		t.Fatalf("load shiphelm-oss.yaml: %v", err)
	}
	svcCtx := &svc.ServiceContext{Config: ossCfg}

	cfgRec := httptest.NewRecorder()
	GetAbeeConfigHandler(svcCtx).ServeHTTP(cfgRec, authenticatedRequest(http.MethodGet, "/api/abee/config"))
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", cfgRec.Code, cfgRec.Body.String())
	}
	if !strings.Contains(cfgRec.Body.String(), `"enabled":false`) {
		t.Fatalf("OSS default must explicitly serialize enabled=false: %s", cfgRec.Body.String())
	}
	env := decodeAbeeConfig(t, cfgRec.Body.String())
	if env.Data.Limen.Enabled || env.Data.Limen.AssistantID != "" || len(env.Data.Limen.LegacyAssistantIDs) != 0 {
		t.Fatalf("unexpected OSS default config: %+v", env.Data.Limen)
	}

	proxyRec := httptest.NewRecorder()
	proxyReq := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
	proxyReq = proxyReq.WithContext(context.WithValue(proxyReq.Context(), ctxkey.UserIDKey, "user-1"))
	LimenProxyHandler(svcCtx).ServeHTTP(proxyRec, proxyReq)
	if proxyRec.Code != http.StatusServiceUnavailable || !strings.Contains(proxyRec.Body.String(), "LIMEN_UNAVAILABLE") {
		t.Fatalf("OSS default proxy should return 503 LIMEN_UNAVAILABLE, got %d body=%s", proxyRec.Code, proxyRec.Body.String())
	}
}

func TestAbeeConfigEnabledMatchesProxyReadiness(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()

	cases := []struct {
		name              string
		limen             config.LimenConf
		wantEnabled       bool
		wantAssistantID   string
		wantProxyAccepted bool
	}{
		{
			name:        "empty config",
			limen:       config.LimenConf{},
			wantEnabled: false,
		},
		{
			name:            "assistant id without base url",
			limen:           config.LimenConf{AssistantID: "asst-only"},
			wantEnabled:     false,
			wantAssistantID: "asst-only",
		},
		{
			name:        "whitespace base url",
			limen:       config.LimenConf{BaseURL: "   "},
			wantEnabled: false,
		},
		{
			name:        "slash only base url",
			limen:       config.LimenConf{BaseURL: "///"},
			wantEnabled: false,
		},
		{
			name:        "malformed base url",
			limen:       config.LimenConf{BaseURL: "://bad"},
			wantEnabled: false,
		},
		{
			name:        "schemeless base url",
			limen:       config.LimenConf{BaseURL: "limen.example.invalid"},
			wantEnabled: false,
		},
		{
			name:        "hostless base url",
			limen:       config.LimenConf{BaseURL: "https://"},
			wantEnabled: false,
		},
		{
			name:        "unsupported scheme base url",
			limen:       config.LimenConf{BaseURL: "ftp://limen.example.invalid"},
			wantEnabled: false,
		},
		{
			name:              "top level valid base url without assistant id",
			limen:             config.LimenConf{BaseURL: upstream.URL + "/", DebugToken: "fixture-debug"},
			wantEnabled:       true,
			wantAssistantID:   "",
			wantProxyAccepted: true,
		},
		{
			name: "web config missing token does not fall back to top level",
			limen: config.LimenConf{
				BaseURL: upstream.URL,
				Token:   "fixture-top-token",
				Web: &config.LimenWebConf{
					BaseURL:     upstream.URL,
					AssistantID: "web-asst",
					Token:       "   ",
				},
			},
			wantEnabled:     false,
			wantAssistantID: "web-asst",
		},
		{
			name: "web config missing assistant id",
			limen: config.LimenConf{
				BaseURL: upstream.URL,
				Web: &config.LimenWebConf{
					BaseURL:     upstream.URL,
					AssistantID: "",
					Token:       "fixture-web-token",
				},
			},
			wantEnabled: false,
		},
		{
			name: "web config invalid base url",
			limen: config.LimenConf{
				BaseURL: upstream.URL,
				Web: &config.LimenWebConf{
					BaseURL:     "not-a-url",
					AssistantID: "web-asst",
					Token:       "fixture-web-token",
				},
			},
			wantEnabled:     false,
			wantAssistantID: "web-asst",
		},
		{
			name: "web config complete",
			limen: config.LimenConf{
				BaseURL:        "http://127.0.0.1:9",
				SandboxBaseURL: "https://sandbox.example.invalid",
				Token:          "fixture-lark-token",
				DebugToken:     "fixture-debug-session",
				LarkDebugToken: "fixture-lark-debug",
				Web: &config.LimenWebConf{
					BaseURL:     upstream.URL,
					AssistantID: "web-asst",
					Token:       "fixture-web-token",
				},
			},
			wantEnabled:       true,
			wantAssistantID:   "web-asst",
			wantProxyAccepted: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beforeHits := upstreamHits.Load()
			svcCtx := &svc.ServiceContext{Config: config.Config{Limen: tc.limen}}

			cfgRec := httptest.NewRecorder()
			GetAbeeConfigHandler(svcCtx).ServeHTTP(cfgRec, authenticatedRequest(http.MethodGet, "/api/abee/config"))
			if cfgRec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", cfgRec.Code, cfgRec.Body.String())
			}
			// 仅探测配置，严禁向任何上游地址发起出站请求。
			if upstreamHits.Load() != beforeHits {
				t.Fatalf("GET /api/abee/config must not probe upstream, got %d requests", upstreamHits.Load()-beforeHits)
			}
			body := cfgRec.Body.String()
			for _, secret := range []string{
				upstream.URL,
				"sandbox.example.invalid",
				"fixture-top-token",
				"fixture-lark-token",
				"fixture-web-token",
				"fixture-debug-session",
				"fixture-debug",
				"fixture-lark-debug",
			} {
				if strings.Contains(body, secret) {
					t.Fatalf("GET /api/abee/config leaked upstream URL or secret %q: %s", secret, body)
				}
			}

			env := decodeAbeeConfig(t, body)
			if env.Data.Limen.Enabled != tc.wantEnabled {
				t.Fatalf("enabled=%v want=%v body=%s", env.Data.Limen.Enabled, tc.wantEnabled, body)
			}
			if env.Data.Limen.AssistantID != tc.wantAssistantID {
				t.Fatalf("assistant_id=%q want=%q", env.Data.Limen.AssistantID, tc.wantAssistantID)
			}

			proxyRec := httptest.NewRecorder()
			proxyReq := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
			proxyReq = proxyReq.WithContext(context.WithValue(proxyReq.Context(), ctxkey.UserIDKey, "user-1"))
			LimenProxyHandler(svcCtx).ServeHTTP(proxyRec, proxyReq)
			if tc.wantProxyAccepted {
				if proxyRec.Code != http.StatusNoContent {
					t.Fatalf("expected proxy to forward when enabled=true, got %d body=%s", proxyRec.Code, proxyRec.Body.String())
				}
			} else {
				if proxyRec.Code != http.StatusServiceUnavailable || !strings.Contains(proxyRec.Body.String(), "LIMEN_UNAVAILABLE") {
					t.Fatalf("expected 503 LIMEN_UNAVAILABLE when enabled=false, got %d body=%s", proxyRec.Code, proxyRec.Body.String())
				}
			}
		})
	}
}

func TestAbeeConfigAndProxyStayConsistentAcrossLiveReload(t *testing.T) {
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Upstream", "A")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstreamA.Close()

	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Upstream", "B")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstreamB.Close()

	svcCtx := &svc.ServiceContext{}
	configHandler := GetAbeeConfigHandler(svcCtx)
	proxyHandler := LimenProxyHandler(svcCtx)

	checkConfig := func(wantEnabled bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		configHandler.ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))
		if rec.Code != http.StatusOK {
			t.Fatalf("config status=%d body=%s", rec.Code, rec.Body.String())
		}
		env := decodeAbeeConfig(t, rec.Body.String())
		if env.Data.Limen.Enabled != wantEnabled {
			t.Fatalf("config enabled=%v want=%v body=%s", env.Data.Limen.Enabled, wantEnabled, rec.Body.String())
		}
	}
	callProxy := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		proxyHandler.ServeHTTP(rec, req)
		return rec
	}

	// 1. 初始未配置：两者均不可用。
	checkConfig(false)
	if rec := callProxy(); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("initial proxy status=%d want=503", rec.Code)
	}

	// 2. 热更新到有效配置 A：配置接口返回 enabled=true，同一个代理实例转发到 A。
	svcCtx.SetLiveConfig(&config.Config{
		Limen: config.LimenConf{BaseURL: upstreamA.URL, DebugToken: "fixture-debug"},
	})
	checkConfig(true)
	if rec := callProxy(); rec.Code != http.StatusNoContent || rec.Header().Get("X-Test-Upstream") != "A" {
		t.Fatalf("reload A proxy status=%d upstream=%q", rec.Code, rec.Header().Get("X-Test-Upstream"))
	}

	// 3. 热更新到不完整 Web 配置：配置接口立即回退 enabled=false，代理立即返回 503。
	svcCtx.SetLiveConfig(&config.Config{
		Limen: config.LimenConf{
			BaseURL: upstreamA.URL,
			Web:     &config.LimenWebConf{BaseURL: upstreamA.URL, AssistantID: "web-asst", Token: ""},
		},
	})
	checkConfig(false)
	if rec := callProxy(); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "LIMEN_UNAVAILABLE") {
		t.Fatalf("reload incomplete proxy status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. 热更新到有效配置 B：配置接口返回 enabled=true，代理切换到 B。
	svcCtx.SetLiveConfig(&config.Config{
		Limen: config.LimenConf{
			DebugToken: "fixture-debug",
			Web: &config.LimenWebConf{
				BaseURL:     upstreamB.URL,
				AssistantID: "web-asst-b",
				Token:       "fixture-web-token-b",
			},
		},
	})
	checkConfig(true)
	if rec := callProxy(); rec.Code != http.StatusOK || rec.Header().Get("X-Test-Upstream") != "B" {
		t.Fatalf("reload B proxy status=%d upstream=%q", rec.Code, rec.Header().Get("X-Test-Upstream"))
	}
}

func TestAbeeConfigHandlesNilServiceContext(t *testing.T) {
	rec := httptest.NewRecorder()
	GetAbeeConfigHandler(nil).ServeHTTP(rec, authenticatedRequest(http.MethodGet, "/api/abee/config"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	env := decodeAbeeConfig(t, rec.Body.String())
	if env.Data.Limen.Enabled || env.Data.Limen.AssistantID != "" || len(env.Data.Limen.LegacyAssistantIDs) != 0 {
		t.Fatalf("unexpected nil svcCtx config: %+v", env.Data.Limen)
	}
}
