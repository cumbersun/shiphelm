package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/limenproxy"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestWebLimenTokenIgnoresLarkToken(t *testing.T) {
	for _, tt := range []struct{ name, debug, cookieName, cookie, want string }{
		{"debug priority", "web-debug", "", "web-session", "web-debug"},
		{"default cookie", "", "", "web-session", "web-session"},
		{"custom cookie", "", "aicp_token_test", "test-session", "test-session"},
		{"missing session", "", "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var loaded struct{ Limen config.LimenConf }
			if err := conf.LoadFromYamlBytes([]byte(fmt.Sprintf("Limen:\n  DebugToken: %q\n  LarkDebugToken: lark-private-token\n", tt.debug)), &loaded); err != nil {
				t.Fatal(err)
			}
			svcCtx := &svc.ServiceContext{Config: config.Config{Limen: loaded.Limen, Auth: config.AuthConfig{CookieName: tt.cookieName}}}
			req := authenticatedRequest(http.MethodGet, "/api/abee/config")
			if tt.cookie != "" {
				name := tt.cookieName
				if name == "" {
					name = "aicp_token"
				}
				req.AddCookie(&http.Cookie{Name: name, Value: tt.cookie})
			}
			// 2026-09-18 c224fd451 把 resolveLimenToken 搬成了
			// limenproxy.ResolveCodriveToken，这个调用点没跟着改，handler 包的
			// 测试从那天起就编译不过——包里所有守卫（含本文件的令牌隔离）
			// 因此一直没在跑。这里补上调用点，不改被测行为。
			got := limenproxy.ResolveCodriveToken(req, svcCtx.Config.Limen.DebugToken, svcCtx.Config.Auth.CookieName)
			if got != tt.want {
				t.Fatal("Web token selection changed")
			}
			rec := httptest.NewRecorder()
			GetAbeeConfigHandler(svcCtx).ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "lark-private-token") {
				t.Fatal("Abee config response failed or exposed Lark token")
			}
		})
	}
}
