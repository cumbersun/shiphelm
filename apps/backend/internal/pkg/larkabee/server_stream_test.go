package larkabee

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStreamDiagnosticsAreCorrelatedAndExcludeContent(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	d := newStreamDiagnostics("request-1", "thread-1", TurnContext{
		TurnID: "request-1", MessageID: "om_msg-1", ChatID: "oc_chat-1",
	})
	d.event("messages")
	d.event("messages")
	d.event("unknown-private-event")
	d.answer("private-answer")
	d.answer("private-answer-2")
	d.finish(nil)
	got := output.String()
	// REQ-5209 / 2.1：诊断行必须同时带 Lark 侧坐标与 limen 侧 trace_id，
	// 否则"拿着群里那条消息去找这一轮"仍然走不通——这正是 2026-09-24 生产失败查不动的原因。
	for _, want := range []string{
		`"request_id":"request-1"`, `"thread_id":"thread-1"`,
		`"trace_id":"request-1"`, `"message_id":"om_msg-1"`, `"chat_id":"oc_chat-1"`,
		`"stage":"first_answer"`, `"messages":2`, `"other":1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "private") || strings.Count(got, `"stage":"first_answer"`) != 1 {
		t.Fatalf("sensitive or duplicate diagnostic: %s", got)
	}
}

type streamRoundTripFunc func(*http.Request) (*http.Response, error)

func (f streamRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestServerClientDefaultHTTPDoesNotDeadlineStream(t *testing.T) {
	client, err := NewServerClient(ServerClientConfig{BaseURL: "http://limen.test", AssistantID: "a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = streamRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, limited := r.Context().Deadline(); limited {
			t.Error("HTTP client imposed a stream deadline")
		}
		body := sse("values", `{"messages":[{"type":"ai","content":"answer"}]}`)
		if r.URL.Path == "/limen/api/v1/threads" {
			body = `{"thread_id":"t"}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	reply, err := client.AskStream(context.Background(), AskInput{Prompt: "query"}, func(string) {})
	if err != nil || reply != "answer" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestServerStreamOpenConnectionFinishesOnDoneOrCancellation(t *testing.T) {
	for _, completed := range []bool{false, true} {
		t.Run(fmt.Sprint(completed), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"t"}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, sse("values", `{"messages":[{"id":"a","type":"ai","content":"answer"}]}`))
				if completed {
					fmt.Fprint(w, sse("", "[DONE]"))
				}
				w.(http.Flusher).Flush()
				<-r.Context().Done() // Do not close the response at run completion.
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // Test safety bound only.
			defer cancel()
			reply, err := client.AskStream(ctx, AskInput{Prompt: "query"}, func(string) {
				if !completed {
					cancel()
				}
			})
			if reply != "answer" || (completed && err != nil) || (!completed && !errors.Is(err, context.Canceled)) {
				t.Fatalf("completed=%t reply=%q err=%v", completed, reply, err)
			}
		})
	}
}

func TestServerClientStreamPublishesBeforeResponseClosesAndKeepsIdentity(t *testing.T) {
	for _, valuesOnly := range []bool{false, true} {
		t.Run(fmt.Sprint(valuesOnly), func(t *testing.T) {
			release := make(chan struct{})
			runs := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Limen-Codrive-Token") != "fake-lark-token" || r.Header.Get("X-Gate-User-Id") != "u" || r.Header.Get("Cookie") != "" {
					t.Error("identity changed")
				}
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"thread"}`)
					return
				}
				runs++
				var body struct {
					StreamMode []string `json:"stream_mode"`
				}
				json.NewDecoder(r.Body).Decode(&body)
				if !reflect.DeepEqual(body.StreamMode, []string{"messages-tuple", "values"}) {
					t.Errorf("modes=%v", body.StreamMode)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if valuesOnly {
					fmt.Fprint(w, sse("values", `{"messages":[{"type":"ai","content":"early"}]}`))
				} else {
					fmt.Fprint(w, sse("messages", `[{"id":"a","type":"AIMessageChunk","content":"early"},{}]`))
				}
				w.(http.Flusher).Flush()
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				fmt.Fprint(w, sse("values", `{"messages":[{"id":"a","type":"ai","content":"final"}]}`))
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a", AccessToken: "fake-lark-token"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			updates := make(chan string, 4)
			done := make(chan error, 1)
			go func() {
				reply, err := client.AskStream(ctx, AskInput{Prompt: "query", UserID: "u", ConversationID: "c"}, func(text string) { updates <- text })
				if err == nil && reply != "final" {
					err = fmt.Errorf("unexpected final %q", reply)
				}
				done <- err
			}()
			if got := receive(t, updates); got != "early" {
				t.Fatalf("early=%q", got)
			}
			close(release)
			if err := receive(t, done); err != nil {
				t.Fatal(err)
			}
			if runs != 1 {
				t.Fatalf("run executed %d times", runs)
			}
		})
	}
}

func TestServerClientNonStreamingRequestRetainsValuesMode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limen/api/v1/threads" {
			fmt.Fprint(w, `{"thread_id":"t"}`)
			return
		}
		var body struct {
			StreamMode []string `json:"stream_mode"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if !reflect.DeepEqual(body.StreamMode, []string{"values"}) {
			t.Errorf("legacy mode changed: %v", body.StreamMode)
		}
		fmt.Fprint(w, sse("values", `{"messages":[{"type":"ai","content":"answer"}]}`))
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.Ask(context.Background(), AskInput{Prompt: "query"})
	if err != nil || !strings.Contains(reply, "answer") {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}
