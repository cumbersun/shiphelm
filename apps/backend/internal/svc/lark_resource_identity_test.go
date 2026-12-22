package svc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestLarkMCPResourcesUseOnlyConfiguredAbeeIdentity(t *testing.T) {
	for _, app := range []string{"abee-dev-fixture", "abee-prod-fixture"} {
		t.Run(app, func(t *testing.T) {
			tokenCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/open-apis/auth/v3/tenant_access_token/internal":
					tokenCalls++
					var body struct {
						AppID     string `json:"app_id"`
						AppSecret string `json:"app_secret"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					if body.AppID != app || body.AppSecret != "fixture-secret" {
						t.Error("resource lookup selected an app outside LarkAbee")
					}
					_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"abee-token","expire":7200}`))
				case "/open-apis/wiki/v2/spaces/get_node":
					if r.Header.Get("Authorization") != "Bearer abee-token" {
						t.Error("Wiki lookup did not use Abee token")
					}
					_, _ = w.Write([]byte(`{"code":0,"data":{"node":{"obj_type":"docx","obj_token":"doc-fixture"}}}`))
				case "/open-apis/docx/v1/documents/doc-fixture/blocks":
					_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"has_more":false}}`))
				default:
					t.Error("unexpected resource endpoint")
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			for _, generalEnabled := range []bool{true, false} {
				c := config.Config{LarkAbee: config.LarkAbeeConf{Enabled: true, AppID: app, AppSecret: "fixture-secret", OpenBaseURL: server.URL}, LarkOpenAPI: config.LarkOpenAPIConf{Enabled: generalEnabled, BaseURL: server.URL, AppIDMcp: "legacy-mcp-app", AppSecretMcp: "legacy-secret"}}
				s := &ServiceContext{}
				s.initLarkOpenAPIClients(c)
				if s.LarkMcpOpenAPIClient == nil {
					t.Fatal("Abee resource lookup must not depend on general LarkOpenAPI.Enabled")
				}
				_, err := s.LarkMcpOpenAPIClient.GetWikiNode(context.Background(), larkopenapi.GetWikiNodeParams{Token: "wiki-fixture"})
				if err != nil {
					t.Fatal(err)
				}
				_, err = s.LarkMcpOpenAPIClient.ListDocumentBlocks(context.Background(), larkopenapi.ListDocumentBlocksParams{DocumentID: "doc-fixture"})
				if err != nil {
					t.Fatal(err)
				}
			}
			if tokenCalls != 2 {
				t.Fatalf("unexpected token acquisition count: %d", tokenCalls)
			}
		})
	}
}

func TestLarkMCPResourcesNeverFallBackToLegacyApp(t *testing.T) {
	for _, abee := range []config.LarkAbeeConf{{}, {Enabled: true, OpenBaseURL: "https://example.invalid"}} {
		s := &ServiceContext{}
		s.initLarkOpenAPIClients(config.Config{LarkAbee: abee, LarkOpenAPI: config.LarkOpenAPIConf{Enabled: true, BaseURL: "https://example.invalid", AppID: "general-app", AppSecret: "general-secret", AppIDMcp: "legacy-app", AppSecretMcp: "legacy-secret"}})
		if s.LarkMcpOpenAPIClient != nil && s.LarkMcpOpenAPIClient.Ready() {
			t.Fatal("disabled or incomplete Abee config must not silently select another app")
		}
		if s.LarkOpenAPIClient == nil || !s.LarkOpenAPIClient.Ready() {
			t.Fatal("unrelated general Lark client changed")
		}
	}
}

func TestLarkDocumentAndAbeeIdentitiesRemainIndependent(t *testing.T) {
	for _, abeeEnabled := range []bool{false, true} {
		for _, docEnabled := range []bool{false, true} {
			calls := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					var body struct {
						AppID string `json:"app_id"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					calls[body.AppID]++
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "tenant_access_token": body.AppID, "expire": 7200})
					return
				}
				if r.URL.Path != "/open-apis/wiki/v2/spaces/get_node" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				_, _ = w.Write([]byte(`{"code":0,"data":{"node":{"obj_type":"docx","obj_token":"fixture"}}}`))
			}))
			c := config.Config{LarkAbee: config.LarkAbeeConf{Enabled: abeeEnabled, AppID: "abee-fixture", AppSecret: "fixture", OpenBaseURL: server.URL}, LarkDocumentOpenAPI: config.LarkOpenAPIConf{Enabled: docEnabled, AppID: "document-fixture", AppSecret: "fixture", BaseURL: server.URL}}
			s := &ServiceContext{}
			s.initLarkOpenAPIClients(c)
			for _, check := range []struct {
				client  *larkopenapi.Client
				enabled bool
				app     string
			}{{s.LarkDocumentOpenAPIClient, docEnabled, "document-fixture"}, {s.LarkMcpOpenAPIClient, abeeEnabled, "abee-fixture"}} {
				if !check.enabled {
					if check.client != nil {
						t.Error("disabled identity initialized")
					}
					continue
				}
				if check.client == nil {
					t.Errorf("enabled identity missing: %s", check.app)
					continue
				}
				if _, err := check.client.GetWikiNode(context.Background(), larkopenapi.GetWikiNodeParams{Token: "fixture"}); err != nil {
					t.Error(err)
				}
				if calls[check.app] != 1 {
					t.Errorf("wrong identity used for %s", check.app)
				}
			}
			if s.LarkMcpOpenAPIClient != s.LarkAbeeOpenAPIClient {
				t.Error("MCP must retain Abee identity")
			}
			server.Close()
		}
	}
}
