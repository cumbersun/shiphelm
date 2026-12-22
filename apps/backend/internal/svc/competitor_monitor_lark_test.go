package svc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/config"
)

func TestCompetitorMonitorSendsAndRepliesWithDedicatedLarkApp(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			if body["app_id"] != "cli_competitor" || body["app_secret"] != "competitor-secret" {
				t.Error("token request used the wrong app")
			}
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"competitor-token","expire":7200}`)
		case "/open-apis/im/v1/messages":
			if r.Header.Get("Authorization") != "Bearer competitor-token" || body["receive_id"] != "oc_competitor" {
				t.Error("summary used the wrong token or chat")
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_summary"}}`)
		case "/open-apis/im/v1/messages/om_summary/reply":
			if r.Header.Get("Authorization") != "Bearer competitor-token" || body["reply_in_thread"] != true {
				t.Error("detail used the wrong token or reply scope")
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_detail"}}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	c := config.Config{
		CompetitorMonitor: competitormonitor.Config{Lark: &competitormonitor.LarkApp{
			AppID: "cli_competitor", AppSecret: "competitor-secret", BaseURL: api.URL,
		}},
		LarkOpenAPI: config.LarkOpenAPIConf{
			Enabled: true, AppID: "cli_global", AppSecret: "global-secret",
		},
		LarkCallback: config.LarkCallbackConf{VerificationToken: "global-token", EncryptKey: "global-key"},
	}
	s := &ServiceContext{Config: c}
	s.initLarkOpenAPIClients(c)
	s.initCompetitorMonitor()
	if s.CompetitorMonitor.Messenger == s.LarkOpenAPIClient {
		t.Fatal("dedicated app reused the global client")
	}

	reloaded := c
	reloaded.CompetitorMonitor.Lark = nil
	s.SetLiveConfig(&reloaded)
	snapshot := s.CompetitorMonitor.Config()
	if snapshot.AppID != "cli_competitor" || snapshot.VerificationToken != "" || snapshot.EncryptKey != "" {
		t.Fatal("callback credentials did not stay bound to the startup app")
	}
	sender := s.CompetitorMonitor.Messenger
	ctx := context.Background()
	const card = `{"elements":[]}`
	if id, err := sender.SendMessageWithUUID(ctx, "oc_competitor", "chat_id", "interactive", card, "summary-intent"); err != nil || id != "om_summary" {
		t.Fatalf("unexpected summary result %q: %v", id, err)
	}
	if id, err := sender.ReplyCardWithUUID(ctx, "om_summary", card, "detail-intent"); err != nil || id != "om_detail" {
		t.Fatalf("unexpected detail result %q: %v", id, err)
	}
}

func TestCompetitorMonitorWithoutDedicatedAppUsesGlobalLark(t *testing.T) {
	c := config.Config{
		LarkOpenAPI: config.LarkOpenAPIConf{
			Enabled: true, AppID: "cli_global", AppSecret: "global-secret",
		},
		LarkCallback: config.LarkCallbackConf{VerificationToken: "global-token", EncryptKey: "global-key"},
	}
	s := &ServiceContext{Config: c}
	s.initLarkOpenAPIClients(c)
	s.initCompetitorMonitor()
	callback := s.CompetitorMonitor.Config()
	if s.CompetitorMonitor.Messenger != s.LarkOpenAPIClient || callback.AppID != "cli_global" ||
		callback.VerificationToken != "global-token" || callback.EncryptKey != "global-key" {
		t.Fatal("legacy sender or HTTP callback configuration changed")
	}
}
