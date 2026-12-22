package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestCursorExtensionsHelper(t *testing.T) {
	if os.Getenv("CURSOR_EXT_TEST") != "1" {
		return
	}
	write := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	scan := bufio.NewScanner(os.Stdin)
	method := os.Getenv("CURSOR_EXT_METHOD")
	for scan.Scan() {
		var m map[string]any
		_ = json.Unmarshal(scan.Bytes(), &m)
		result := map[string]any{}
		switch m["method"] {
		case "initialize":
			result["protocolVersion"] = 1
		case "session/new":
			result["sessionId"] = "session-1"
		case "session/prompt":
			params := map[string]any{"toolCallId": "tool-1", "description": "Explore project", "filePath": "/workspace/image.png", "name": "Implementation plan", "plan": "Read then implement", "merge": false, "todos": []any{map[string]any{"id": "todo-1", "content": "Read", "status": "pending"}}, "questions": []any{map[string]any{"id": "q1", "prompt": "Choose", "options": []any{map[string]any{"id": "a", "label": "A"}}, "allowMultiple": false}}}
			request := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
			if os.Getenv("CURSOR_EXT_NOTIFICATION") != "1" {
				request["id"] = "extension-1"
			}
			write(request)
			if request["id"] != nil {
				continue
			}
			write(map[string]any{"id": 5, "result": map[string]any{"stopReason": "end_turn"}})
			continue
		case nil:
			if m["error"] != nil {
				os.Exit(143)
			}
			b, _ := json.Marshal(m["result"])
			write(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "session-1", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"text": string(b)}}}})
			write(map[string]any{"id": 5, "result": map[string]any{"stopReason": "end_turn"}})
			continue
		case "session/cancel":
			write(map[string]any{"id": 5, "result": map[string]any{"stopReason": "cancelled"}})
			continue
		}
		write(map[string]any{"id": m["id"], "result": result})
	}
	os.Exit(0)
}
func extensionAdapter(method string, notification bool) *cursorAdapter {
	return newCursorAdapter(func(RunInput) (Invocation, []string, error) {
		flag := "0"
		if notification {
			flag = "1"
		}
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestCursorExtensionsHelper$"}}, []string{"CURSOR_EXT_TEST=1", "CURSOR_EXT_METHOD=" + method, "CURSOR_EXT_NOTIFICATION=" + flag}, nil
	})
}
func TestCursorProgressExtensions(t *testing.T) {
	for _, method := range []string{"cursor/update_todos", "cursor/task", "cursor/generate_image"} {
		for _, notification := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/notification=%v", method, notification), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				sink := &collectingSink{}
				h, err := extensionAdapter(method, notification).Start(ctx, RunInput{Workspace: t.TempDir()}, sink)
				if err != nil {
					t.Fatal(err)
				}
				r := <-h.Done
				if r.Err != nil || !r.CompletionConfirmed {
					t.Fatalf("extension interrupted run: %+v", r)
				}
				if !notification {
					var reply struct {
						Outcome map[string]any `json:"outcome"`
					}
					if err := json.Unmarshal([]byte(r.FinalText), &reply); err != nil {
						t.Fatal(err)
					}
					expected := map[string]string{"cursor/update_todos": "accepted", "cursor/task": "completed", "cursor/generate_image": "generated"}[method]
					if reply.Outcome["outcome"] != expected {
						t.Fatalf("wrong extension response: %s", r.FinalText)
					}
				}
				found := false
				for _, e := range sink.events {
					if e.Name == "cursor.extension" {
						found = true
					}
				}
				if !found {
					t.Fatal("extension was not persisted for presentation")
				}
			})
		}
	}
}

func TestCursorInteractiveExtensions(t *testing.T) {
	for _, tc := range []struct{ method, outcome string }{
		{"cursor/ask_question", "answered"}, {"cursor/ask_question", "skipped"}, {"cursor/ask_question", "cancelled"},
		{"cursor/create_plan", "accepted"}, {"cursor/create_plan", "rejected"}, {"cursor/create_plan", "cancelled"},
	} {
		t.Run(tc.method+"/"+tc.outcome, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			calls := 0
			in := RunInput{Workspace: t.TempDir(), RequestInteraction: func(_ context.Context, kind string, details map[string]any) (InteractionResponse, error) {
				calls++
				if kind != tc.method || details["toolCallId"] != "tool-1" {
					t.Error("lost interaction")
				}
				r := InteractionResponse{Outcome: tc.outcome}
				if tc.outcome == "answered" {
					r.Answers = []CursorAnswer{{QuestionID: "q1", SelectedOptionIDs: []string{"a"}}}
				}
				return r, nil
			}}
			h, err := extensionAdapter(tc.method, false).Start(ctx, in, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err != nil || calls != 1 {
				t.Fatalf("result=%+v calls=%d", r, calls)
			}
			var reply struct {
				Outcome InteractionResponse `json:"outcome"`
			}
			if json.Unmarshal([]byte(r.FinalText), &reply) != nil || reply.Outcome.Outcome != tc.outcome {
				t.Fatalf("wrong response: %s", r.FinalText)
			}
		})
	}
}
func TestCursorInteractionBrokerValidation(t *testing.T) {
	b := NewApprovalBroker()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	details := map[string]any{"toolCallId": "t", "questions": []any{map[string]any{"id": "q", "prompt": "Choose", "options": []any{map[string]any{"id": "a", "label": "A"}, map[string]any{"id": "b", "label": "B"}}}}}
	done := make(chan InteractionResponse, 1)
	go func() { r, _ := b.RequestInteraction(ctx, "run", "cursor/ask_question", details); done <- r }()
	var rows []ApprovalRequest
	for i := 0; i < 100; i++ {
		rows = b.Pending("run")
		if len(rows) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(rows) != 1 {
		t.Fatal("missing question")
	}
	id := rows[0].ID
	if b.Decide("run", id, true) == nil {
		t.Fatal("boolean permission granted question")
	}
	for _, response := range []InteractionResponse{{Outcome: "accepted"}, {Outcome: "answered"}, {Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"foreign"}}}}, {Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"a", "b"}}}}} {
		if b.DecideInteraction("run", id, response) == nil {
			t.Fatal("invalid response accepted")
		}
	}
	valid := InteractionResponse{Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"a"}}}}
	if b.DecideInteraction("other", id, valid) == nil {
		t.Fatal("foreign run accepted")
	}
	if err := b.DecideInteraction("run", id, valid); err != nil {
		t.Fatal(err)
	}
	if (<-done).Outcome != "answered" {
		t.Fatal("answer lost")
	}
	if b.DecideInteraction("run", id, valid) == nil {
		t.Fatal("duplicate answer accepted")
	}
}

func TestCursorInteractionStopCancelsPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	pending := make(chan struct{})
	a := extensionAdapter("cursor/create_plan", false)
	h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), RequestInteraction: func(ctx context.Context, _ string, _ map[string]any) (InteractionResponse, error) {
		close(pending)
		<-ctx.Done()
		return InteractionResponse{Outcome: "accepted"}, nil
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := a.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.CompletionConfirmed || r.FinalText != "" {
		t.Fatalf("late plan approval executed: %+v", r)
	}
}
func TestCursorExtensionValidation(t *testing.T) {
	for _, params := range []map[string]any{
		{"toolCallId": "t", "questions": []any{}},
		{"toolCallId": "t", "questions": []any{map[string]any{"id": "q", "prompt": "choose", "options": []any{map[string]any{"id": "a", "label": "A"}, map[string]any{"id": "a", "label": "duplicate"}}}}},
	} {
		if _, _, err := parseCursorExtension("cursor/ask_question", params); err == nil {
			t.Fatal("invalid question accepted")
		}
	}
	details := map[string]any{"toolCallId": "t", "questions": []any{map[string]any{"id": "q", "prompt": "choose", "allowMultiple": true, "options": []any{map[string]any{"id": "a", "label": "A"}, map[string]any{"id": "b", "label": "B"}}}}}
	response := InteractionResponse{Outcome: "answered", Answers: []CursorAnswer{{QuestionID: "q", SelectedOptionIDs: []string{"a", "b"}}}}
	if err := validateInteractionResponse("cursor/ask_question", details, response); err != nil {
		t.Fatal(err)
	}
	response.Answers[0].SelectedOptionIDs = []string{"a", "a"}
	if validateInteractionResponse("cursor/ask_question", details, response) == nil {
		t.Fatal("duplicate selection accepted")
	}
	if validateInteractionResponse("cursor/request_permission", details, InteractionResponse{Outcome: "accepted"}) == nil {
		t.Fatal("interaction granted tool permission")
	}
}
func TestCursorInteractionBrokerCancellation(t *testing.T) {
	b := NewApprovalBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := b.RequestInteraction(ctx, "run", "cursor/create_plan", map[string]any{"toolCallId": "t", "plan": "Verify changes"})
		done <- err
	}()
	var rows []ApprovalRequest
	for i := 0; i < 100; i++ {
		rows = b.Pending("run")
		if len(rows) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(rows) != 1 {
		t.Fatal("missing plan")
	}
	cancel()
	if b.DecideInteraction("run", rows[0].ID, InteractionResponse{Outcome: "accepted"}) == nil {
		t.Fatal("cancelled run accepted plan")
	}
	if <-done == nil {
		t.Fatal("missing cancellation")
	}
}
