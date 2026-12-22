package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestDailyReadOnlyClientsCancelDisconnectedRuns(t *testing.T) {
	for _, kind := range []string{"editor", "summary", "verify", "ordinary", "ordinary-text", "interactive"} {
		t.Run(kind, func(t *testing.T) {
			runs := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"isolated"}`)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				runs++
				expected := "cancel"
				if kind == "interactive" {
					expected = "continue"
				}
				if body["on_disconnect"] != expected {
					t.Errorf("read-only job must stop remote run on disconnect; got %v", body["on_disconnect"])
				}
				fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
			}))
			defer s.Close()
			var c config.Config
			c.Limen.BaseURL = s.URL
			c.Limen.AssistantID = "abee"
			c.Limen.Token = "test"
			c.Limen.DailySummaryEditorExpertKey = "editor"
			c.Limen.DailySummaryExpertKey = "summary"
			c.Limen.DailyVerifyExpertKey = "verify"
			c.Limen.DailySummaryOrdinaryExpertKey = "ordinary"
			c.Limen.DailySummaryOrdinaryTextExpertKey = "ordinary-text"
			var client *larkabee.ServerClient
			var err error
			switch kind {
			case "interactive":
				client, err = larkabee.NewServerClient(larkabee.ServerClientConfig{BaseURL: s.URL, AssistantID: "abee"}, nil)
			case "editor":
				client, err = NewAbeeDailyEditorLimenClient(c)
			case "summary":
				client, err = NewAbeeDailySummaryLimenClient(c)
			case "verify":
				client, err = NewAbeeDailyVerifyLimenClient(c)
			default:
				var ordinary *abeeDailyOrdinarySummaryLimenClient
				ordinary, err = NewAbeeDailyOrdinarySummaryLimenClient(c)
				if err == nil {
					client = ordinary.server
					if kind == "ordinary-text" {
						client = ordinary.textServer
					}
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = client.Ask(context.Background(), larkabee.AskInput{Prompt: "read only", UserID: "test-owner", SessionToken: "test-session"}); err != nil {
				t.Fatal(err)
			}
			if runs != 1 {
				t.Fatalf("runs=%d", runs)
			}
		})
	}
}
