package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

// GA-1887：Abee 代理要把 Nacos 里的业务令牌以 X-Limen-Token 带给 limen，
// 且客户端自带的同名头必须被剥掉——令牌只能来自配置，不能由浏览器冒充别的业务。
func TestLimenProxyInjectsBusinessTokenAndStripsClientToken(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	run := func(configured string) http.Header {
		svcCtx := &svc.ServiceContext{Config: config.Config{}}
		svcCtx.Config.Limen.BaseURL = upstream.URL
		svcCtx.Config.Limen.Token = configured
		svcCtx.Config.Limen.DebugToken = "debug-session" // 免走 cookie
		req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads/t1/runs/stream", nil)
		req.Header.Set("X-Limen-Token", "forged-by-client")
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		LimenProxyHandler(svcCtx).ServeHTTP(httptest.NewRecorder(), req)
		return got
	}

	if h := run("sk-limen-codrive-abee-test"); h.Get("X-Limen-Token") != "sk-limen-codrive-abee-test" {
		t.Fatalf("配置了令牌时上游应收到它，得到 %q", h.Get("X-Limen-Token"))
	}
	if h := run(""); h.Get("X-Limen-Token") != "" {
		t.Fatalf("没配令牌时不能把客户端自带的透传上去，得到 %q", h.Get("X-Limen-Token"))
	}
}

func TestLimenWebProxyKeepsSeparateUpstreamAndToken(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Limen-Token") != "fixture-web-token" || r.Header.Get("X-Gate-User-Id") != "user-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer web.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
	req.Header.Set("X-Limen-Token", "forged-by-client")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	svcCtx := &svc.ServiceContext{Config: config.Config{
		Limen: config.LimenConf{
			BaseURL: "http://127.0.0.1:9", Token: "fixture-lark-token", DebugToken: "fixture-user-session",
			Web: &config.LimenWebConf{BaseURL: web.URL, Token: "fixture-web-token", AssistantID: "web-assistant"},
		},
	}}
	LimenProxyHandler(svcCtx).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("web request did not use the dedicated upstream: HTTP %d", rec.Code)
	}
}
