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

func TestAbeeTodoLimenClientsRequireSeparateExpertKeys(t *testing.T) {
	conf := config.Config{Limen: config.LimenConf{BaseURL: "https://limen.example", AssistantID: "assistant"}}
	if _, err := NewAbeeTodoExtractLimenClient(conf); err == nil {
		t.Fatal("extract inherited interactive expert")
	}
	if _, err := NewAbeeTodoReviewLimenClient(conf); err == nil {
		t.Fatal("review inherited interactive expert")
	}
}

func TestAbeeTodoLimenClientsUsePlatformOnlyWithoutUserImpersonation(t *testing.T) {
	wantExpert := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Limen-Token") != "platform-token" || r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("X-Gate-User-Id") != "" {
			t.Errorf("unexpected user identity in TODO expert request")
		}
		switch r.URL.Path {
		case "/limen/api/v1/threads":
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
		case "/limen/api/v1/threads/thread-1/runs/stream":
			var body struct {
				OnDisconnect string `json:"on_disconnect"`
				Config       struct {
					Configurable struct {
						ExpertMode []string `json:"expert_mode"`
					} `json:"configurable"`
				} `json:"config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Config.Configurable.ExpertMode) != 1 || body.Config.Configurable.ExpertMode[0] != wantExpert {
				t.Errorf("wrong expert: %+v %v", body, err)
			}
			if body.OnDisconnect != "cancel" {
				t.Errorf("disposable TODO leaves remote running: %q", body.OnDisconnect)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{}\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform-token", TodoExtractExpertKey: "extract-key", TodoReviewExpertKey: "review-key"}}
	for _, test := range []struct {
		key       string
		newClient func(config.Config) (*larkabee.ServerClient, error)
	}{{"extract-key", NewAbeeTodoExtractLimenClient}, {"review-key", NewAbeeTodoReviewLimenClient}} {
		wantExpert = test.key
		client, err := test.newClient(conf)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := client.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "contract test"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAbeeAdditionalExpertConstructorsReleaseSandbox(t *testing.T) {
	for _, key := range []string{"codrive_abee_todo_extract", "codrive_abee_todo_review", "codrive_abee_lark_todo_query", "codrive_abee_daily_ordinary_summary"} {
		t.Run(key, func(t *testing.T) {
			calls := 0
			sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body struct {
					Session struct {
						UserID   string `json:"user_id"`
						ThreadID string `json:"thread_id"`
					} `json:"session"`
					Force bool `json:"force"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Session.UserID != "run-owner" || body.Session.ThreadID != "thread" || body.Force {
					t.Errorf("unsafe cleanup: %+v", body)
				}
				w.Write([]byte(`{"code":0,"data":{"status":"deleted"}}`))
			}))
			defer sandbox.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/limen/api/v1/threads":
					fmt.Fprint(w, `{"thread_id":"thread"}`)
				case "/limen/api/v1/threads/thread/runs/stream":
					fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"done\"}]}\n\n")
				default:
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			conf := config.Config{Limen: config.LimenConf{BaseURL: upstream.URL, SandboxBaseURL: sandbox.URL, AssistantID: "a", Token: "platform", TodoExtractExpertKey: key, TodoReviewExpertKey: key, DailySummaryOrdinaryExpertKey: key}}
			var client *larkabee.ServerClient
			var err error
			switch key {
			case "codrive_abee_todo_extract":
				client, err = NewAbeeTodoExtractLimenClient(conf)
			case "codrive_abee_todo_review":
				client, err = NewAbeeTodoReviewLimenClient(conf)
			case "codrive_abee_lark_todo_query":
				client, err = newAbeeTodoLimenClient(conf, key)
			default:
				var ordinary *abeeDailyOrdinarySummaryLimenClient
				ordinary, err = NewAbeeDailyOrdinarySummaryLimenClient(conf)
				if err == nil {
					client = ordinary.server
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			answer, err := client.Ask(context.Background(), larkabee.AskInput{UserID: "run-owner", Prompt: "contract"})
			if err != nil || answer != "done" || calls != 1 {
				t.Fatalf("answer=%q err=%v cleanup=%d", answer, err, calls)
			}
		})
	}
}

func TestTodoTextExpertCannotExposeMediaTools(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limen/api/v1/threads" {
			fmt.Fprint(w, `{"thread_id":"text-test"}`)
			return
		}
		var body struct {
			Config struct {
				Configurable struct {
					ExpertMode []string `json:"expert_mode"`
				} `json:"configurable"`
			} `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		got = body.Config.Configurable.ExpertMode[0]
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{}\"}]}\n\n")
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "a", Token: "t", TodoExtractExpertKey: "media", TodoExtractTextExpertKey: "text"}}
	client, err := NewAbeeTodoExtractLimenClient(conf)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		files []map[string]any
		want  string
	}{{nil, "text"}, {[]map[string]any{{"id": "f"}}, "media"}} {
		_, _, err = client.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "p", Files: tc.files})
		if err != nil || got != tc.want {
			t.Fatalf("expert=%s want=%s err=%v", got, tc.want, err)
		}
	}
}

func TestAbeeTodoThinkingSwitchReachesOnlyExtractAndReviewExperts(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		var got map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/limen/api/v1/threads":
				fmt.Fprint(w, `{"thread_id":"thread-1"}`)
			case "/limen/api/v1/threads/thread-1/runs/stream":
				var body struct {
					Config struct {
						Configurable map[string]any `json:"configurable"`
					} `json:"config"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode run: %v", err)
				}
				got = body.Config.Configurable
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{}\"}]}\n\n")
			default:
				http.NotFound(w, r)
			}
		}))
		conf := config.Config{
			Limen:    config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform-token", TodoExtractExpertKey: "extract-key", TodoExtractTextExpertKey: "extract-text-key", TodoReviewExpertKey: "review-key", TodoReviewTextExpertKey: "review-text-key"},
			LarkAbee: config.LarkAbeeConf{TodoThinkingDisabled: disabled},
		}
		for _, test := range []struct {
			name      string
			newClient func(config.Config) (*larkabee.ServerClient, error)
			want      bool
		}{
			{"extract", NewAbeeTodoExtractLimenClient, disabled},
			{"review", NewAbeeTodoReviewLimenClient, disabled},
			{"other-dedicated-expert", func(c config.Config) (*larkabee.ServerClient, error) { return newAbeeTodoLimenClient(c, "query-key") }, false},
		} {
			for _, files := range [][]map[string]any{nil, {{"file_id": "fid-1"}}} {
				got = nil
				client, err := test.newClient(conf)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := client.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "contract test", Files: files}); err != nil {
					t.Fatal(err)
				}
				value, present := got["thinking_enabled"]
				if test.want != present || (present && value != false) {
					t.Fatalf("disabled=%v %s files=%d: thinking_enabled=%#v present=%v", disabled, test.name, len(files), value, present)
				}
			}
		}
		server.Close()
	}
}
