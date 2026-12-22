package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCosignalLatestProxy(t *testing.T) {
	var downloaded bool
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			t.Error("missing server credential")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/packages"):
			if r.URL.Query().Get("package_name") != "cosignal-desktop-test" {
				t.Error("wrong environment")
			}
			w.Header().Set("X-Next-Page", "")
			w.Write([]byte(`[{"name":"cosignal-desktop-test","version":"1.1.0"},{"name":"cosignal-desktop-test","version":"1.0.0"}]`))
		case strings.Contains(r.URL.Path, "/1.1.0/"):
			http.NotFound(w, r)
		case strings.HasSuffix(r.URL.Path, "release.json"):
			json.NewEncoder(w).Encode(map[string]any{"version": "1.0.0", "environment": "test", "platform": "darwin-arm64", "name": "CosignalTest", "scheme": "cosignal-test", "fileName": "Cosignal-test-1.0.0-darwin-arm64.dmg", "sha256": strings.Repeat("a", 64), "url": "https://untrusted.example/ignore", "minimumSupportedVersion": "0.9.0"})
		default:
			downloaded = true
			if r.Header.Get("Range") != "bytes=0-2" {
				t.Error("range missing")
			}
			w.Header().Set("Content-Range", "bytes 0-2/10")
			w.WriteHeader(206)
			w.Write([]byte("dmg"))
		}
	}))
	defer upstream.Close()
	source := cosignalReleaseSource{host: upstream.URL, project: "123", environment: "test", token: "secret", identity: cosignalAppConfig{Name: "CosignalTest", Scheme: "cosignal-test"}}
	h := cosignalReleaseHandler(func() (cosignalReleaseSource, error) { return source, nil }, upstream.Client(), true)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/cosignal/releases/download", nil)
	req.Header.Set("Range", "bytes=0-2")
	h(rec, req)
	if rec.Code != 206 || rec.Body.String() != "dmg" || !downloaded {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	cosignalReleaseHandler(func() (cosignalReleaseSource, error) { return source, nil }, upstream.Client(), false)(rec, httptest.NewRequest("GET", "/api/cosignal/releases/latest", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"minimumSupportedVersion":"0.9.0"`) || strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "untrusted") || !strings.Contains(rec.Body.String(), "/api/cosignal/releases/download") {
		t.Fatalf("bad manifest %s", rec.Body.String())
	}
	// Desktop requests use the same release but must remain on the no-SSO inner path.
	rec = httptest.NewRecorder()
	cosignalReleaseHandler(func() (cosignalReleaseSource, error) { return source, nil }, upstream.Client(), false)(rec, httptest.NewRequest("GET", "/internal/v1/cosignal/releases/latest?env=test", nil))
	var innerManifest map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &innerManifest); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || innerManifest["url"] != "/internal/v1/cosignal/releases/download" || innerManifest["minimumSupportedVersion"] != "0.9.0" {
		t.Fatalf("bad inner manifest %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/internal/v1/cosignal/releases/download?env=test", nil)
	req.Header.Set("Range", "bytes=0-2")
	h(rec, req)
	if rec.Code != 206 || rec.Body.String() != "dmg" || rec.Header().Get("Content-Range") != "bytes 0-2/10" {
		t.Fatalf("bad inner download %d %s", rec.Code, rec.Body.String())
	}

}

func TestCosignalReleaseFailuresAndIsolation(t *testing.T) {
	for _, mode := range []string{"missing", "wrong-environment", "wrong-scheme", "wrong-file", "upstream-error", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/packages") {
					if mode == "missing" {
						w.Write([]byte(`[]`))
						return
					}
					if mode == "upstream-error" {
						w.WriteHeader(401)
						w.Write([]byte("secret backend error"))
						return
					}
					if mode == "redirect" {
						http.Redirect(w, r, "https://untrusted.example", 302)
						return
					}
					w.Write([]byte(`[{"name":"cosignal-desktop-test","version":"1.0.0"}]`))
					return
				}
				m := cosignalReleaseManifest{Version: "1.0.0", Environment: "test", Platform: "darwin-arm64", Scheme: "cosignal-test", FileName: "Cosignal-test-1.0.0-darwin-arm64.dmg", SHA256: strings.Repeat("a", 64)}
				if mode == "wrong-environment" {
					m.Environment = "prod"
				}
				if mode == "wrong-scheme" {
					m.Scheme = "cosignal"
				}
				if mode == "wrong-file" {
					m.FileName = "../../outside.dmg"
				}
				json.NewEncoder(w).Encode(m)
			}))
			defer server.Close()
			client := server.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			load := func() (cosignalReleaseSource, error) {
				return cosignalReleaseSource{host: server.URL, project: "123", environment: "test", token: "secret", identity: cosignalAppConfig{Scheme: "cosignal-test"}}, nil
			}
			rec := httptest.NewRecorder()
			cosignalReleaseHandler(load, client, true)(rec, httptest.NewRequest("GET", "/download", nil))
			if rec.Code != 503 || strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			cosignalReleaseHandler(load, client, true)(rec, httptest.NewRequest("GET", "/download?env=prod", nil))
			if rec.Code != 400 {
				t.Fatal("cross environment download allowed")
			}
		})
	}
}

func TestCosignalReleaseEnvironmentConfiguration(t *testing.T) {
	t.Setenv("COSIGNAL_RELEASE_ENV", "ignored")
	cfg := config.CosignalConf{AppName: "Cosignal", AppProtocol: "custom-protocol", Release: config.CosignalReleaseConf{GitLabHost: "https://git.example.com", GitLabProjectID: "group/project", GitLabToken: "secret"}}
	for _, env := range []string{"dev", "test", "pre", "prod"} {
		cfg.Release.Env = env
		source, err := readCosignalReleaseSource(cfg)
		if err != nil {
			t.Fatal(err)
		}
		expected := "cosignal-desktop-" + env
		if env == "prod" {
			expected = "cosignal-desktop"
		}
		if source.packageName() != expected {
			t.Fatal("incorrect package")
		}
	}
	cfg.Release.Env = "typo"
	if _, err := readCosignalReleaseSource(cfg); err == nil {
		t.Fatal("invalid environment accepted")
	}
}

func TestCosignalReleaseRenamedInstallers(t *testing.T) {
	for _, tc := range []struct {
		env, scheme, file string
		ok                bool
	}{
		{"test", "cosignal-experience", "CoSignal-Experience-1.0.0-darwin-arm64.dmg", true},
		{"pre", "cosignal-preview", "CoSignal-Preview-1.0.0-darwin-arm64.dmg", true},
		{"test", "cosignal-test", "Cosignal-test-1.0.0-darwin-arm64.dmg", true},
		{"pre", "cosignal-pre", "Cosignal-pre-1.0.0-darwin-arm64.dmg", true},
		{"test", "cosignal-experience", "CoSignal-Preview-1.0.0-darwin-arm64.dmg", false},
		{"pre", "cosignal-preview", "CoSignal-Experience-1.0.0-darwin-arm64.dmg", false},
		{"test", "cosignal-experience", "CoSignal-Experience-2.0.0-darwin-arm64.dmg", false},
		{"pre", "cosignal-preview", "CoSignal-Preview-1.0.0-darwin-x64.dmg", false},
		{"test", "cosignal-experience", "../CoSignal-Experience-1.0.0-darwin-arm64.dmg", false},
	} {
		t.Run(tc.env+"/"+tc.file, func(t *testing.T) {
			artifactRequests := 0
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("PRIVATE-TOKEN") != "secret" {
					t.Error("missing credential")
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/packages"):
					json.NewEncoder(w).Encode([]map[string]string{{"name": "cosignal-desktop-" + tc.env, "version": "1.0.0"}})
				case strings.HasSuffix(r.URL.Path, "/release.json"):
					json.NewEncoder(w).Encode(cosignalReleaseManifest{Version: "1.0.0", Environment: tc.env, Platform: "darwin-arm64", Name: "Installer name", Scheme: tc.scheme, FileName: tc.file, SHA256: strings.Repeat("a", 64)})
				default:
					artifactRequests++
					if r.URL.Path != "/api/v4/projects/123/packages/generic/cosignal-desktop-"+tc.env+"/1.0.0/"+tc.file {
						t.Error("incorrect artifact path", r.URL.Path)
					}
					w.Write([]byte("dmg"))
				}
			}))
			defer upstream.Close()
			source := cosignalReleaseSource{host: upstream.URL, project: "123", environment: tc.env, token: "secret", identity: cosignalAppConfig{Name: "Custom display name", Scheme: tc.scheme}}
			rec := httptest.NewRecorder()
			cosignalReleaseHandler(func() (cosignalReleaseSource, error) { return source, nil }, upstream.Client(), true)(rec, httptest.NewRequest("GET", "/download", nil))
			if tc.ok {
				if rec.Code != 200 || rec.Body.String() != "dmg" || artifactRequests != 1 || rec.Header().Get("Content-Disposition") != "attachment; filename=\""+tc.file+"\"" {
					t.Fatalf("download failed: %d %s", rec.Code, rec.Body.String())
				}
			} else if rec.Code != 503 || artifactRequests != 0 {
				t.Fatalf("invalid artifact accepted: %d", rec.Code)
			}
		})
	}
}
