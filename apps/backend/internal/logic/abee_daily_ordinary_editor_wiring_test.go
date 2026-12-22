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

func TestAbeeOrdinaryWorkerClientsIncludeConfiguredEditor(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("X-Gate-User-Id") != "scoped-editor" {
			t.Error("ordinary editor borrowed a human session")
		}
		switch r.URL.Path {
		case "/limen/api/v1/threads":
			fmt.Fprint(w, `{"thread_id":"review"}`)
		case "/limen/api/v1/threads/review/runs/stream":
			var body struct {
				Config struct {
					Configurable struct {
						Experts []string `json:"expert_mode"`
					} `json:"configurable"`
				} `json:"config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if len(body.Config.Configurable.Experts) == 1 {
				seen = body.Config.Configurable.Experts[0]
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"reviewed\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform", DailySummaryOrdinaryExpertKey: "ordinary", DailySummaryEditorExpertKey: "daily_editor"}}
	_, editor, err := newAbeeDailyOrdinaryWorkerClients(conf)
	if err != nil || editor == nil {
		t.Fatalf("configured ordinary worker lost editor: %v", err)
	}
	answer, _, err := editor.AskWithSnapshot(context.Background(), larkabee.AskInput{UserID: "scoped-editor", Prompt: "review_mode=editorial_revision"})
	if err != nil || answer != "reviewed" || seen != "daily_editor" {
		t.Fatalf("ordinary review request: answer=%q expert=%q error=%v", answer, seen, err)
	}
	conf.Limen.DailySummaryEditorExpertKey = ""
	_, editor, err = newAbeeDailyOrdinaryWorkerClients(conf)
	if err != nil || editor != nil {
		t.Fatal("empty editor key must preserve the legacy ordinary pipeline")
	}
}
