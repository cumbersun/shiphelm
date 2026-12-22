package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// limen 的 run 带 on_disconnect=continue，所以「远端可能还在跑」时必须换线程。但反过来，
// 远端明确没有活着的 run 时换线程，等于把这个人在这个群里的聊天记录整段抹掉——2026-09-22
// 实测就是这么失忆的：一轮空回复之后，下一轮 Abee 不记得前面聊过什么。
func askTwice(t *testing.T, handler http.HandlerFunc) (threads int, paths []string) {
	t.Helper()
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.URL.Path == limenAPIPrefix+"/threads" {
			threads++
			fmt.Fprintf(w, `{"thread_id":"thread-%d"}`, threads)
			mu.Unlock()
			return
		}
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		handler(w, r)
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := client.Ask(context.Background(), AskInput{ConversationID: "chat/user", UserID: "u", Prompt: "query"}); err == nil {
			t.Fatalf("turn %d: expected an error from the stub", i+1)
		}
	}
	return threads, paths
}

func TestEmptyReplyKeepsConversationThread(t *testing.T) {
	// 流正常结束、只是没有 assistant 正文：远端那一轮已经结束，聊天记录必须留着。
	threads, paths := askTwice(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[]}\n\n")
	})
	if threads != 1 {
		t.Fatalf("空回复不得丢弃线程，否则下一轮就失忆：created %d threads", threads)
	}
	for _, p := range paths {
		if !strings.Contains(p, "thread-1") {
			t.Fatalf("第二轮应继续用 thread-1，实际打到 %s", p)
		}
	}
}

func TestClientRejectionKeepsConversationThread(t *testing.T) {
	// 4xx 是 limen 明确拒绝，一定没起 run。
	threads, _ := askTwice(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad request", http.StatusBadRequest)
	})
	if threads != 1 {
		t.Fatalf("limen 用 4xx 拒绝时远端没有 run，线程应保留：created %d threads", threads)
	}
}

func TestAbortedStreamDiscardsConversationThread(t *testing.T) {
	// 头已经发出、流中途断掉：远端那一轮还在跑，不能让下一轮和它共用线程。
	threads, _ := askTwice(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	if threads != 2 {
		t.Fatalf("断流那一轮远端仍在跑，必须换线程：created %d threads", threads)
	}
}

func TestRunInFlightSentinelOnlyMarksUncertainFailures(t *testing.T) {
	if errors.Is(ErrEmptyAbeeReply, errRunMayBeInFlight) {
		t.Fatal("空回复不是「可能还在跑」")
	}
}
