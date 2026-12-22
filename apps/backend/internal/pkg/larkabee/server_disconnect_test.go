package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDisposableRunCancellationReleasesConnectionAndNextRun(t *testing.T) {
	entered, disconnected := make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"test"}`)
			return
		}
		var body map[string]any
		decodeJSON(t, r, &body)
		if body["on_disconnect"] != "cancel" {
			t.Error("missing cancellation policy")
		}
		prompt := body["input"].(map[string]any)["messages"].([]any)[0].(map[string]any)["content"]
		w.Header().Set("Content-Type", "text/event-stream")
		if prompt == "next" {
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
			return
		}
		fmt.Fprint(w, "event: metadata\ndata: {\"run_id\":\"slow\"}\n\n")
		w.(http.Flusher).Flush()
		close(entered)
		select {
		case <-r.Context().Done():
			close(disconnected)
		case <-time.After(3 * time.Second):
			t.Error("cancelled stream stayed connected")
		}
	}))
	defer s.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: s.URL, AssistantID: "abee", CancelOnDisconnect: true}, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := client.Ask(ctx, AskInput{Prompt: "slow"}); done <- err }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("run not entered")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("caller stuck")
	}
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("connection not released")
	}
	nextCtx, nextCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer nextCancel()
	if reply, err := client.Ask(nextCtx, AskInput{Prompt: "next"}); err != nil || reply != "ok" {
		t.Fatalf("next reply=%q err=%v", reply, err)
	}
}

func TestDisposableBudgetStopsStreamAndNextRunStillWorks(t *testing.T) {
	disconnected := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"test"}`)
			return
		}
		var body map[string]any
		decodeJSON(t, r, &body)
		if body["on_disconnect"] != "cancel" {
			t.Error("budget requires remote cancellation")
		}
		prompt := body["input"].(map[string]any)["messages"].([]any)[0].(map[string]any)["content"]
		w.Header().Set("Content-Type", "text/event-stream")
		if prompt == "next" {
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
			return
		}
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"id\":\"a\",\"type\":\"ai\",\"tool_calls\":[{\"id\":\"t1\"}]},{\"id\":\"b\",\"type\":\"ai\",\"tool_calls\":[{\"id\":\"t2\"}]}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(disconnected)
		case <-time.After(3 * time.Second):
			t.Error("budget failed to disconnect")
		}
	}))
	defer upstream.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: upstream.URL, AssistantID: "abee", CancelOnDisconnect: true, RunBudget: RunBudget{MaxModelCalls: 1}}, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := client.AskWithSnapshot(ctx, AskInput{Prompt: "loop"}); !errors.Is(err, ErrRunBudgetExceeded) {
		t.Fatalf("budget lost: %v", err)
	}
	select {
	case <-disconnected:
	case <-ctx.Done():
		t.Fatal("stream did not close")
	}
	if reply, _, err := client.AskWithSnapshot(ctx, AskInput{Prompt: "next"}); err != nil || reply != "ok" {
		t.Fatal(reply, err)
	}
}
