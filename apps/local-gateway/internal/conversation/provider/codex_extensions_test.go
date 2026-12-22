package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type extensionWriter struct{ bytes.Buffer }

func (*extensionWriter) Close() error { return nil }

var _ io.WriteCloser = (*extensionWriter)(nil)

func TestCodexExtensionNotifications(t *testing.T) {
	for _, tc := range []struct {
		method string
		params map[string]any
	}{
		{"turn/plan/updated", map[string]any{"plan": []any{map[string]any{"step": "Read", "status": "inProgress"}}}},
		{"item/plan/delta", map[string]any{"itemId": "p", "delta": "Draft plan"}},
		{"item/completed", map[string]any{"item": map[string]any{"id": "p", "type": "plan", "text": "Final plan"}}},
		{"item/started", map[string]any{"item": map[string]any{"id": "c", "type": "collabAgentToolCall", "tool": "spawnAgent", "status": "inProgress", "receiverThreadIds": []any{"child"}}}},
		{"item/completed", map[string]any{"item": map[string]any{"id": "i", "type": "imageGeneration", "status": "completed", "savedPath": "/workspace/image.png"}}},
	} {
		t.Run(tc.method+"/"+firstCodexString(tc.params, "itemId"), func(t *testing.T) {
			sink := &collectingSink{}
			state := &processState{threadID: "thread", turnID: "turn"}
			r := RunResult{}
			last, final := "", ""
			known, done, err := handleCodexNotification(context.Background(), sink, state, tc.method, tc.params, &r, &last, &final)
			if err != nil || !known || done {
				t.Fatalf("known=%v done=%v err=%v", known, done, err)
			}
			if len(sink.events) != 1 || sink.events[0].Name != "codex.extension" {
				t.Fatalf("missing display event: %+v", sink.events)
			}
		})
	}
}
func TestCodexUserInputRequest(t *testing.T) {
	writer := &extensionWriter{}
	state := &processState{stdin: writer, threadID: "thread", turnID: "turn"}
	calls := 0
	input := RunInput{RequestInteraction: func(_ context.Context, kind string, details map[string]any) (InteractionResponse, error) {
		calls++
		if kind != "codex/request_user_input" {
			t.Errorf("kind=%s", kind)
		}
		return InteractionResponse{Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"0"}}}}, nil
	}}
	raw := map[string]any{"id": "question", "method": "item/tool/requestUserInput", "params": map[string]any{"threadId": "thread", "turnId": "turn", "itemId": "item", "isBlocking": true, "questions": []any{map[string]any{"id": "q", "header": "Choice", "question": "Continue?", "options": []any{map[string]any{"label": "Continue", "description": "Run checks"}}}}}}
	if err := handleCodexApprovalRequest(context.Background(), input, nil, state, raw); err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	_ = json.Unmarshal(writer.Bytes(), &reply)
	if calls != 1 || reply["error"] != nil {
		t.Fatalf("missing interaction: %s", writer.String())
	}
	answer := reply["result"].(map[string]any)["answers"].(map[string]any)["q"].(map[string]any)["answers"].([]any)
	if len(answer) != 1 || answer[0] != "Continue" {
		t.Fatalf("wire answer must use labels: %s", writer.String())
	}
}

func TestCodexInputLifecycleAndSecretAudit(t *testing.T) {
	for _, mode := range []string{"text", "skip", "cancel", "stale", "stopped"} {
		t.Run(mode, func(t *testing.T) {
			writer := &extensionWriter{}
			state := &processState{stdin: writer, threadID: "t", turnID: "r"}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			params := map[string]any{"threadId": "t", "turnId": "r", "itemId": "i", "isBlocking": false, "questions": []any{map[string]any{"id": "q", "header": "Secret", "question": "Token", "isSecret": true, "options": nil}}}
			calls := 0
			input := RunInput{RequestInteraction: func(c context.Context, kind string, details map[string]any) (InteractionResponse, error) {
				calls++
				_, normalized, err := parseCursorExtension(kind, details)
				if err != nil || normalized["isBlocking"] != false {
					t.Fatalf("normalization lost blocking flag: %v %v", normalized, err)
				}
				response := InteractionResponse{Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", Text: "private-token"}}}
				audit := InteractionAuditResponse(kind, details, response)
				if audit.Answers[0].Text != "[已隐藏]" || response.Answers[0].Text != "private-token" {
					t.Fatal("secret audit leaked or mutated native response")
				}
				if mode == "cancel" {
					cancel()
				}
				if mode == "skip" {
					response = InteractionResponse{Outcome: "skipped"}
				}
				return response, nil
			}}
			if mode == "stale" {
				params["turnId"] = "old"
			}
			if mode == "stopped" {
				state.codexStopped.Store(true)
			}
			_ = codexUserInput(ctx, input, state, map[string]any{"id": 9, "params": params})
			switch mode {
			case "cancel", "stopped":
				if writer.Len() != 0 {
					t.Fatalf("late response: %s", writer.String())
				}
			case "stale":
				if calls != 0 || !bytes.Contains(writer.Bytes(), []byte("-32602")) {
					t.Fatalf("stale request accepted: %s", writer.String())
				}
			case "skip":
				if !bytes.Contains(writer.Bytes(), []byte(`"answers":{}`)) {
					t.Fatal(writer.String())
				}
			case "text":
				if !bytes.Contains(writer.Bytes(), []byte(`"answers":["private-token"]`)) {
					t.Fatal(writer.String())
				}
			}
		})
	}
}

func TestCodexImageStorage(t *testing.T) {
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aS1sAAAAASUVORK5CYII="
	workspace := t.TempDir()
	path, err := saveCodexGeneratedImage(workspace, png)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if again, err := saveCodexGeneratedImage(workspace, png); err != nil || again != path {
		t.Fatal("image is not deduplicated", err)
	}
	if _, err = saveCodexGeneratedImage(workspace, "bm90IGFuIGltYWdl"); err == nil {
		t.Fatal("accepted non-image")
	}
	escaped := t.TempDir()
	if err = os.Symlink(t.TempDir(), filepath.Join(escaped, ".codrive-generated-images")); err != nil {
		t.Fatal(err)
	}
	if _, err = saveCodexGeneratedImage(escaped, png); err == nil {
		t.Fatal("followed directory outside workspace")
	}
	sink := &collectingSink{}
	_, err = codexExtensionNotification(context.Background(), sink, &processState{workspace: workspace}, "item/completed", map[string]any{"item": map[string]any{"id": "img", "type": "imageGeneration", "status": "completed", "result": png}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(sink.events)
	if bytes.Contains(data, []byte(png)) || !bytes.Contains(data, []byte("savedPath")) {
		t.Fatal("image must use a scoped path, not event bytes")
	}
}

func TestCodexUserInputAppServerRoundTrip(t *testing.T) {
	for _, scenario := range []string{"input-answer", "input-resolved"} {
		t.Run(scenario, func(t *testing.T) {
			adapter := newCodexAdapter(codexHelperFactory(scenario))
			called := make(chan struct{}, 1)
			cancelled := make(chan struct{}, 1)
			input := RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hello", RequestInteraction: func(ctx context.Context, _ string, _ map[string]any) (InteractionResponse, error) {
				called <- struct{}{}
				if scenario == "input-resolved" {
					<-ctx.Done()
					cancelled <- struct{}{}
					return InteractionResponse{}, ctx.Err()
				}
				return InteractionResponse{Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"0"}}}}, nil
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			handle, err := adapter.Start(ctx, input, &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			result := <-handle.Done
			if result.Err != nil || result.FinalText != "final answer" {
				t.Fatalf("result=%+v", result)
			}
			select {
			case <-called:
			default:
				t.Fatal("missing native input request")
			}
			if scenario == "input-resolved" {
				select {
				case <-cancelled:
				default:
					t.Fatal("server resolution did not cancel interaction")
				}
			}
		})
	}
}
