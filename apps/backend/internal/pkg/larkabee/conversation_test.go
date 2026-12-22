package larkabee

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConversationReusesThreadAndResetsWithoutCallingAgent(t *testing.T) {
	var threads int
	var runs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			threads++
			fmt.Fprintf(w, `{"thread_id":"thread-%d"}`, threads)
			return
		}
		runs = append(runs, r.URL.Path)
		var body map[string]any
		decodeJSON(t, r, &body)
		messages := body["input"].(map[string]any)["messages"].([]any)
		if len(messages) != 1 {
			t.Errorf("must send only the new turn, got %d messages", len(messages))
		}
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"answer\"}]}\n\n")
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	client.conversations.now = func() time.Time { return now }
	service := NewService(client, ServiceConfig{})
	message := Message{ConversationID: "chat-1/lark-user-1", UserID: "user-1", Content: "查询需求"}
	ask := func() {
		t.Helper()
		if _, err := service.ReplyFor(context.Background(), message); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	message.Content = "只看进行中的"
	ask()
	if threads != 1 || len(runs) != 2 || runs[0] != runs[1] {
		t.Fatalf("context not reused: threads=%d runs=%v", threads, runs)
	}
	message.Content = "新对话"
	reply, err := service.ReplyFor(context.Background(), message)
	if err != nil || !strings.Contains(reply, "新对话") || len(runs) != 2 {
		t.Fatalf("reset must be local: reply=%q err=%v runs=%v", reply, err, runs)
	}
	message.Content = "查询需求"
	ask()
	if threads != 2 {
		t.Fatalf("reset did not create fresh thread: %d", threads)
	}
	now = now.Add(31 * time.Minute)
	ask()
	if threads != 3 {
		t.Fatalf("idle conversation not expired: %d", threads)
	}
	message.UserID = "user-2"
	ask()
	message.ConversationID = "chat-2/lark-user-1"
	ask()
	if threads != 5 {
		t.Fatalf("users/chats must be isolated: %d", threads)
	}
}

func TestConversationDiscardsThreadAfterUncertainRun(t *testing.T) {
	threads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			threads++
			fmt.Fprintf(w, `{"thread_id":"thread-%d"}`, threads)
			return
		}
		http.Error(w, "failed", http.StatusBadGateway)
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := client.Ask(context.Background(), AskInput{ConversationID: "chat/user", UserID: "u", Prompt: "query"}); err == nil {
			t.Fatal("expected run error")
		}
	}
	if threads != 2 {
		t.Fatalf("uncertain upstream run must not share the next thread: %d", threads)
	}
}
