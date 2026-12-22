package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestNewAbeeDailySummaryLimenClientRequiresDedicatedExpertKey(t *testing.T) {
	if _, err := NewAbeeDailySummaryLimenClient(config.Config{Limen: config.LimenConf{BaseURL: "https://limen.example", AssistantID: "assistant"}}); err == nil {
		t.Fatal("daily summary must not inherit the interactive Abee expert")
	}
	client, err := NewAbeeDailySummaryLimenClient(config.Config{Limen: config.LimenConf{BaseURL: "https://limen.example", AssistantID: "assistant", DailySummaryExpertKey: "abee_daily_summary", Token: "limen-token"}})
	if err != nil || client == nil {
		t.Fatalf("client=%v err=%v", client, err)
	}
}

func TestNewAbeeDailySummaryLimenClientRequiresDelegatedIdentity(t *testing.T) {
	var gotCodriveToken, gotPlatformToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCodriveToken = r.Header.Get("X-Limen-Codrive-Token")
		gotPlatformToken = r.Header.Get("X-Limen-Token")
		if r.URL.Path == "/limen/api/v1/threads" {
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
			return
		}
		if r.URL.Path == "/limen/api/v1/threads/thread-1/runs/stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `event: values
data: {"messages":[{"type":"ai","content":"summary"}]}

`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client, err := NewAbeeDailySummaryLimenClient(config.Config{Limen: config.LimenConf{
		BaseURL: server.URL, AssistantID: "assistant", DailySummaryExpertKey: "codrive_abee_daily_summary",
		LarkDebugToken: "lark-worker-identity", Token: "limen-platform-token",
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Ask(context.Background(), larkabee.AskInput{Prompt: "summarize"})
	if !errors.Is(err, larkabee.ErrUserSessionRequired) {
		t.Fatalf("missing delegated identity must be rejected, got %v", err)
	}
	_, err = client.Ask(context.Background(), larkabee.AskInput{Prompt: "summarize", UserID: "summary-actor", SessionToken: "delegated-summary-actor"})
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if gotCodriveToken != "delegated-summary-actor" || gotPlatformToken != "limen-platform-token" {
		t.Fatalf("request must use delegated summary actor and platform token")
	}
}

func TestNewAbeeDailyVerifyLimenClientRequiresAuthorSession(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{
		BaseURL: server.URL, AssistantID: "assistant", DailyVerifyExpertKey: "abee_daily_verify",
		LarkDebugToken: "shared-debug-identity", Token: "limen-platform-token",
	}}
	client, err := NewAbeeDailyVerifyLimenClient(conf)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.AskWithSnapshot(context.Background(), larkabee.AskInput{UserID: "author-1", Prompt: "verify"})
	if !errors.Is(err, larkabee.ErrUserSessionRequired) {
		t.Fatalf("missing author session error = %v", err)
	}
	if requests != 0 {
		t.Fatalf("missing author session sent %d requests", requests)
	}
}

func TestNewAbeeDailyVerifyLimenClientForwardsOnlyDelegatedAuthorIdentity(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("X-Limen-Codrive-Token") != "delegated-author" || r.Header.Get("X-Gate-User-Id") != "author-1" || r.Header.Get("X-Limen-Token") != "platform-token" {
			t.Fatalf("wrong request identity or platform token")
		}
		switch r.URL.Path {
		case "/limen/api/v1/threads":
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
		case "/limen/api/v1/threads/thread-1/runs/stream":
			var body struct {
				Config struct {
					Configurable struct {
						ExpertMode []string `json:"expert_mode"`
					} `json:"configurable"`
				} `json:"config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Config.Configurable.ExpertMode) != 1 || body.Config.Configurable.ExpertMode[0] != "codrive_abee_daily_verify" {
				t.Fatalf("wrong expert mode: %+v err=%v", body, err)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"tool_calls\":[{\"id\":\"call-1\",\"name\":\"mcp__codriver_agent_mcp__codrive_entity_resolve\",\"args\":{\"query\":\"REQ-5237\"}}]},{\"type\":\"tool\",\"tool_call_id\":\"call-1\",\"content\":\"{\\\"id\\\":\\\"req-uuid\\\"}\"},{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewAbeeDailyVerifyLimenClient(config.Config{Limen: config.LimenConf{
		BaseURL: server.URL, AssistantID: "assistant", DailyVerifyExpertKey: "codrive_abee_daily_verify", Token: "platform-token",
	}})
	if err != nil {
		t.Fatal(err)
	}
	answer, snapshot, err := client.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "verify", UserID: "author-1", SessionToken: "delegated-author"})
	if err != nil || answer != "ok" || len(snapshot) != 3 {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("got %d Limen requests, want thread and run", requests)
	}
}

func TestAbeeDailyOrdinaryRoutesTextAndFilesToScopedExperts(t *testing.T) {
	for _, tc := range []struct {
		name, textKey, want string
		files               bool
	}{
		{"text narrowed", "ordinary_text", "ordinary_text", false},
		{"files retain tools", "ordinary_text", "ordinary_files", true},
		{"legacy config", "", "ordinary_files", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("X-Gate-User-Id") != "scoped-job" {
					t.Error("ordinary identity changed")
				}
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"thread"}`)
					return
				}
				if r.URL.Path == "/limen/api/v1/threads/thread/runs/stream" {
					var body struct {
						Config struct {
							Configurable struct {
								Expert []string `json:"expert_mode"`
							} `json:"configurable"`
						} `json:"config"`
					}
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
						t.Error(e)
					}
					if len(body.Config.Configurable.Expert) > 0 {
						seen = body.Config.Configurable.Expert[0]
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
					return
				}
				http.NotFound(w, r)
			}))
			defer server.Close()
			client, e := NewAbeeDailyOrdinarySummaryLimenClient(config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform", DailySummaryOrdinaryExpertKey: "ordinary_files", DailySummaryOrdinaryTextExpertKey: tc.textKey}})
			if e != nil {
				t.Fatal(e)
			}
			joined := time.Now().Add(-time.Hour)
			scoped, e := client.ForJob(repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: "chat", GroupScope: "unbound", MembershipGeneration: 1, MembershipJoinedAt: &joined, RunKind: "daily"})
			if e != nil {
				t.Fatal(e)
			}
			client = scoped.(*abeeDailyOrdinarySummaryLimenClient)
			client.owner = "scoped-job"
			in := larkabee.AskInput{Prompt: "summarize"}
			if tc.files {
				in.Files = []map[string]any{{"file_id": "uploaded"}}
			}
			if _, _, e = client.AskWithSnapshot(context.Background(), in); e != nil {
				t.Fatal(e)
			}
			if seen != tc.want {
				t.Fatalf("expert=%s want=%s", seen, tc.want)
			}
		})
	}
}
