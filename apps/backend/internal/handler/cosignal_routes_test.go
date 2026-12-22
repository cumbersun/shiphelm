package handler

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/servicesign"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCosignalServiceRoutesOnlyOnSignedInner(t *testing.T) {
	private := make([]byte, 32)
	_, _ = rand.Read(private)

	var cfg rest.RestConf
	if err := conf.LoadFromJsonBytes([]byte(`{"Name":"route-test","Port":12345}`), &cfg); err != nil {
		t.Fatal(err)
	}
	outer := rest.MustNewServer(cfg)
	defer outer.Stop()
	inner := rest.MustNewServer(cfg)
	defer inner.Stop()
	cache := miniredis.RunT(t)
	sc := &svc.ServiceContext{Config: config.Config{Cosignal: config.CosignalConf{OAuthIssuer: "http://localhost:5173", ServiceSecret: base64.StdEncoding.EncodeToString(private)}}, DefaultDB: &gorm.DB{}, Redis: redis.New(cache.Addr())}
	t.Setenv("COSIGNAL_OAUTH_ISSUER", "https://ignored.example.com")
	t.Setenv("COSIGNAL_SERVICE_SECRET", "ignored-invalid-env")
	if got := cosignalOAuthHTTP(sc).Service.SessionTTLSeconds; got != 0 {
		t.Fatalf("default ttl=%d", got)
	}
	registerCosignalOAuth(outer, sc, func(next http.HandlerFunc) http.HandlerFunc { return next })
	registerCosignalInner(inner, sc)
	if len(outer.Routes()) != 5 || len(inner.Routes()) != 9 {
		t.Fatalf("outer=%d inner=%d", len(outer.Routes()), len(inner.Routes()))
	}
	for _, r := range inner.Routes() {
		w := httptest.NewRecorder()
		r.Handler(w, httptest.NewRequest(r.Method, r.Path, nil))
		if w.Code != 401 {
			t.Fatalf("unsigned %s: %d", r.Path, w.Code)
		}
	}
	for _, route := range inner.Routes() {
		if route.Path != "/internal/v1/cosignal/oauth/token" {
			continue
		}
		body := "grant_type=invalid"
		req := httptest.NewRequest("POST", route.Path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := servicesign.Sign(req, []byte(body), private, time.Now()); err != nil {
			t.Fatal(err)
		}
		headers := req.Header.Clone()
		w := httptest.NewRecorder()
		route.Handler(w, req)
		if w.Code != 400 {
			t.Fatalf("signed request never reached OAuth handler: %d", w.Code)
		}
		replay := httptest.NewRequest("POST", route.Path, strings.NewReader(body))
		replay.Header = headers
		w = httptest.NewRecorder()
		route.Handler(w, replay)
		if w.Code != 409 {
			t.Fatalf("Redis replay accepted: %d", w.Code)
		}
	}

}

func TestCosignalYAMLOAuthSettings(t *testing.T) {
	t.Setenv("COSIGNAL_OAUTH_ISSUER", "https://ignored.example.com")
	sc := &svc.ServiceContext{DefaultDB: &gorm.DB{}}
	if cosignalOAuthHTTP(sc) != nil {
		t.Fatal("empty YAML issuer must disable authorization even with legacy env")
	}
	for _, ttl := range []int64{0, 120} {
		raw := fmt.Sprintf("Name: test\nPort: 8080\nInner:\n  Name: inner\n  Port: 8081\nCosignal:\n  OAuthIssuer: https://codrive.example.com\n  AuthSessionTTLSeconds: %d\n", ttl)
		if err := conf.LoadFromYamlBytes([]byte(raw), &sc.Config); err != nil {
			t.Fatal(err)
		}
		h := cosignalOAuthHTTP(sc)
		if h == nil || h.Service.SessionTTLSeconds != ttl {
			t.Fatal("YAML TTL did not reach authorization service")
		}
	}
}
