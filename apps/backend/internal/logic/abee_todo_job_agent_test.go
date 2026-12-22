package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestAbeeTodoJobAgentProvidesNonHumanOwnerToLimen(t *testing.T) {
	owner := ""
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Gate-User-Id")
		if !strings.HasPrefix(got, "codrive-abee-todo-job-") {
			http.Error(w, "Missing required header: x-gate-user-id", 401)
			return
		}
		if owner == "" {
			owner = got
		}
		if got != owner || r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("X-Limen-Token") != "platform" {
			t.Error("job owner drift or human credential sent")
		}
		if r.Header.Get("X-Gate-Ai-Source") != "codriver-lark-abee" || r.Header.Get("X-Gate-Trace-Id") == "" || r.Header.Get("X-Gate-Trace-Id") != r.Header.Get("X-Request-Id") {
			t.Error("missing existing Abee source or trace contract")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		calls++
		if strings.HasSuffix(r.URL.Path, "/threads") {
			metadata, _ := body["metadata"].(map[string]any)
			if metadata["source"] != "abee" || metadata["entry"] != "lark" || metadata["create_source"] != "codrive-abee-lark" {
				t.Errorf("thread source contract drift: %v", metadata)
			}
			fmt.Fprint(w, `{"thread_id":"job-thread"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{}\"}]}\n\n")
	}))
	defer server.Close()
	client, err := NewAbeeTodoExtractLimenClient(config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform", TodoExtractExpertKey: "extract"}})
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := scopeAbeeTodoAgent(client, "test", "abee-dev", "run-one")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := scoped.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "frozen evidence"}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected thread and run requests, got %d", calls)
	}
}

type todoJobProbe struct {
	input    larkabee.AskInput
	calls    int
	snapshot []map[string]any
}

func (p *todoJobProbe) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	p.input = in
	p.calls++
	return "{}", p.snapshot, nil
}
func (p *todoJobProbe) UploadFiles(_ context.Context, in larkabee.AskInput, _ []larkabee.UploadFile) ([]map[string]any, error) {
	p.input = in
	p.calls++
	return nil, nil
}

func TestAbeeTodoJobAgentIsolatesRunsAndRejectsCredentialOrToolDrift(t *testing.T) {
	probe := &todoJobProbe{snapshot: []map[string]any{{"type": "ai", "content": "{}"}}}
	agent, err := scopeAbeeTodoAgent(probe, "test", "app-one", "run-one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.UploadFiles(context.Background(), larkabee.AskInput{}, nil); err != nil {
		t.Fatal(err)
	}
	uploadOwner := probe.input.UserID
	if _, _, err := agent.AskWithSnapshot(context.Background(), larkabee.AskInput{}); err != nil || probe.input.UserID != uploadOwner {
		t.Fatal("upload and inference owners differ")
	}
	for _, s := range [][3]string{{"prod", "app-one", "run-one"}, {"test", "app-two", "run-one"}, {"test", "app-one", "run-two"}} {
		other, _ := scopeAbeeTodoAgent(probe, s[0], s[1], s[2])
		if other.owner == agent.owner {
			t.Fatal("job scopes share an owner")
		}
	}
	before := probe.calls
	for _, in := range []larkabee.AskInput{{UserID: "author"}, {SessionToken: "human-session"}} {
		if _, _, err := agent.AskWithSnapshot(context.Background(), in); err == nil {
			t.Fatal("human identity accepted")
		}
		if _, err := agent.UploadFiles(context.Background(), in, nil); err == nil {
			t.Fatal("human upload identity accepted")
		}
	}
	if probe.calls != before {
		t.Fatal("credential-bearing input reached Limen")
	}
	for _, snapshot := range [][]map[string]any{nil, {{"type": "ai", "tool_calls": []any{map[string]any{"id": "write", "name": "codrive.work_item.save"}}}}, {{"type": "tool", "tool_call_id": "unknown"}}} {
		probe.snapshot = snapshot
		if _, _, err := agent.AskWithSnapshot(context.Background(), larkabee.AskInput{}); err == nil {
			t.Fatal("missing or forbidden tool trace accepted")
		}
	}
	for _, s := range [][3]string{{"", "app", "run"}, {"test", "", "run"}, {"test", "app", ""}} {
		if _, err := scopeAbeeTodoAgent(probe, s[0], s[1], s[2]); err == nil {
			t.Fatal("incomplete job scope accepted")
		}
	}
}

func TestAbeeTodoBinaryEvidenceToolsRequireUploadedFiles(t *testing.T) {
	for _, tool := range []string{"bash", "view_media", "mcp__codriver_agent_mcp__codrive_bug_save"} {
		for _, uploaded := range []bool{false, true} {
			raw := &todoJobProbe{snapshot: []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "parse-one", "name": tool, "args": map[string]any{}}}}, {"type": "tool", "tool_call_id": "parse-one", "content": "parsed local resource"}}}
			agent, err := scopeAbeeTodoAgent(raw, "test", "app", "resource-run")
			if err != nil {
				t.Fatal(err)
			}
			input := larkabee.AskInput{}
			if uploaded {
				input.Files = []map[string]any{{"file_id": "uploaded-resource"}}
			}
			_, _, err = agent.AskWithSnapshot(context.Background(), input)
			want := uploaded && (tool == "bash" || tool == "view_media")
			if (err == nil) != want {
				t.Fatalf("tool=%s uploaded=%v acceptance=%v err=%v", tool, uploaded, want, err)
			}
		}
	}
}

func TestAbeeTodoEmptyResourceTurnExplainsParserBoundary(t *testing.T) {
	probe := &todoJobProbe{snapshot: []map[string]any{{"type": "ai", "content": "{}"}}}
	agent, _ := scopeAbeeTodoAgent(probe, "test", "app", "no-resource")
	if _, _, err := agent.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "original frozen evidence"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(probe.input.Prompt, "original frozen evidence") || !strings.Contains(probe.input.Prompt, "本轮没有上传附件") {
		t.Fatal("model was not told why binary tools are unavailable")
	}
}
