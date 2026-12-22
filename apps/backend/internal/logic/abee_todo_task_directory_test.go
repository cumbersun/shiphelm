package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Exercise the real HTTP client boundary, not an asker that accepts no owner.
func TestTaskDirectoryDiscoveryScopesOwnerAndRejectsTools(t *testing.T) {
	for _, forbidden := range []bool{false, true} {
		t.Run(fmt.Sprint(forbidden), func(t *testing.T) {
			owners := map[string]bool{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				owner := r.Header.Get("X-Gate-User-Id")
				if !strings.HasPrefix(owner, "codrive-abee-todo-job-") {
					http.Error(w, "Missing required header: x-gate-user-id", 401)
					return
				}
				owners[owner] = true
				if r.Header.Get("X-Limen-Codrive-Token") != "" {
					t.Error("discovery impersonated human")
				}
				if strings.HasSuffix(r.URL.Path, "/threads") {
					fmt.Fprint(w, `{"thread_id":"lookup"}`)
					return
				}
				reply := map[string]any{"type": "ai", "content": `{"source_handles":[],"reason":"no unique target"}`}
				messages := []any{reply}
				if forbidden {
					messages = []any{map[string]any{"type": "ai", "tool_calls": []map[string]any{{"id": "call", "name": "bash", "args": map[string]any{"command": "echo unsafe"}}}}, reply}
				}
				raw, _ := json.Marshal(map[string]any{"messages": messages})
				fmt.Fprintf(w, "event: values\ndata: %s\n\n", raw)
			}))
			defer server.Close()
			client, err := NewAbeeTodoExtractLimenClient(config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "a", Token: "platform", TodoExtractExpertKey: "extract"}})
			if err != nil {
				t.Fatal(err)
			}
			start, end := todoEvidenceWindow()
			follow := todoEvidenceMessage("om_follow", "同一会议补充地点")
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_follow": {follow}}}}
			store := &todoRecentContextFake{rows: []repo.AbeeTodoRecentTaskSource{{SourceMessageID: "om_old", SourceVersion: "version", ActionsJSON: `[{"action":"约会"}]`}}}
			failures, _ := json.Marshal(map[string]string{"om_follow": "TASK_CONTEXT_LOOKUP_REQUIRED"})
			scope := repo.AbeeTodoResourceRetry{ID: "retry-one", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: start, WindowEnd: end, FailedSources: failures, AttemptCount: 2}
			_, _, err = discoverAbeeTodoTaskContext(context.Background(), store, &abeeTodoRunStoreFake{}, reader, client, scope, 200)
			if forbidden {
				if err == nil || !strings.Contains(err.Error(), "trace rejected") {
					t.Fatalf("forbidden tool not rejected: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if len(owners) != 1 {
				t.Fatalf("missing/non-isolated owner: %v", owners)
			}
		})
	}
}

func TestTaskDirectorySelectsOriginalBeyondTwentyWithoutReadingUnrelatedSources(t *testing.T) {
	start, end := todoEvidenceWindow()
	original := todoEvidenceMessage("om_125", "我约一场灰度复盘会议")
	original.CreateTime = timeStringMillis(start.Add(-3600000000000))
	version, _ := abeeTodoMessageVersion(original)
	f := &todoRecentContextFake{}
	for n := 0; n < 130; n++ {
		f.rows = append(f.rows, repo.AbeeTodoRecentTaskSource{SourceMessageID: fmt.Sprintf("om_%03d", n), SourceVersion: version, ActionsJSON: `[{"action":"核对会议"}]`})
	}
	follow := todoEvidenceMessage("om_follow", "刚约的灰度复盘会议，地点改线上")
	// Nonselected originals deliberately do not exist: no reads may reach them.
	reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_125": {original}, "om_follow": {follow}}}}
	failed, _ := json.Marshal(map[string]string{"om_follow": "TASK_CONTEXT_LOOKUP_REQUIRED"})
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "debug", DebugRunID: "campaign", MembershipGeneration: 3, WindowStart: start, WindowEnd: end, FailedSources: failed}
	selector := &abeeTodoAgentFake{reply: `{"source_handles":["om_125"],"reason":"同一灰度复盘会议，需要核原文"}`}
	got, dir, err := discoverAbeeTodoTaskContext(context.Background(), f, &abeeTodoRunStoreFake{}, reader, selector, scope, 200)
	if err != nil || len(got) != 1 || got[0].MessageID != "om_125" || len(dir) != 130 {
		t.Fatalf("directory result: originals=%d directory=%d error=%v", len(got), len(dir), err)
	}
	f.more = true
	selector.prompt = ""
	if _, _, err = discoverAbeeTodoTaskContext(context.Background(), f, &abeeTodoRunStoreFake{}, reader, selector, scope, 200); err == nil || selector.prompt != "" {
		t.Fatal("incomplete directory became business clarification or model call")
	}
}
func TestTaskDirectorySelectionContract(t *testing.T) {
	directory := map[string]repo.AbeeTodoRecentTaskSource{"om_a": {SourceMessageID: "om_a"}, "om_b": {SourceMessageID: "om_b"}}
	for _, raw := range []string{`{"source_handles":["om_a"],"reason":"原文待核"}`, "```json\n" + `{"source_handles":[],"reason":"无法唯一对应"}` + "\n```", `{"source_handles":["om_a","om_b"],"reason":"需比较两个同名会议原文"}`} {
		if _, err := parseAbeeTodoContextSelection(raw, directory); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{`{"source_handles":["om_other"],"reason":"猜测"}`, `{"source_handles":["om_a","om_a"],"reason":"重复"}`, `{"source_handles":[],"reason":"歧义","task_updates":[]}`, `{"source_handles":[],"reason":"歧义"} {}`, `{"source_handles":null,"reason":"歧义"}`} {
		if _, err := parseAbeeTodoContextSelection(raw, directory); err == nil {
			t.Fatal("accepted invalid selection", raw)
		}
	}
}
