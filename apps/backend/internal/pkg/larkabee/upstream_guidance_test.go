package larkabee

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCheckedGuidanceOnlyAcceptsShortPlainChinese(t *testing.T) {
	if got := checkedGuidance("当前排队的人较多，请稍后再发。", "wait"); got.Reason == "" || got.Action != "wait" {
		t.Fatalf("valid guidance dropped: %+v", got)
	}
	for _, reason := range []string{"", "internal error", "详情见 https://x.test/a", "<b>中文</b>", "第一行\n第二行", strings.Repeat("字", maxGuidanceRunes+1)} {
		if got := checkedGuidance(reason, "wait"); got.Reason != "" {
			t.Fatalf("reason %q accepted", reason)
		}
	}
	if got := checkedGuidance("中文", "drop_table"); got.Action != "" {
		t.Fatalf("unknown action accepted: %+v", got)
	}
}

func TestFailureReplyExplainsRejectionAndUnfinishedRun(t *testing.T) {
	rejected := fmt.Errorf("%w: %w", errTurnRejected, &LimenHTTPError{Status: 429, Code: "QUEUE_FULL", Guidance: upstreamGuidance{Reason: "排队的人较多，请稍后再发。"}})
	if got := failureReply(rejected); !strings.Contains(got, "没有开始处理") || !strings.Contains(got, "排队的人较多") {
		t.Fatalf("reply = %q", got)
	}
	later := &LimenHTTPError{Status: 429, Guidance: upstreamGuidance{Reason: "排队的人较多。"}}
	if got := failureReply(later); got != "" {
		t.Fatalf("a later rejection must not claim that nothing started: %q", got)
	}
	unfinished := newAbeeStreamUpstreamError(`{"error":"EXECUTION_FAILED","run_id":"r","reason":"这一轮处理没有完成，可以再发一次。","action":"resend"}`)
	if got := failureReply(unfinished); !strings.Contains(got, "没有处理完") || !strings.Contains(got, "核对执行结果") {
		t.Fatalf("reply = %q", got)
	}
	if strings.Contains(unfinished.Error(), "这一轮") {
		t.Fatalf("guidance must stay out of logs: %v", unfinished)
	}
	if got := failureReply(errors.New("x")); got != "" {
		t.Fatalf("reply = %q", got)
	}
}

type uploadAsker struct {
	asked  *AskInput
	upload func([]UploadFile) ([]map[string]any, error)
}

func (a *uploadAsker) Ask(_ context.Context, input AskInput) (string, error) {
	a.asked = &input
	return "ok", nil
}

func (a *uploadAsker) UploadFiles(_ context.Context, _ AskInput, files []UploadFile) ([]map[string]any, error) {
	return a.upload(files)
}

func TestOneRejectedFileKeepsTheOthers(t *testing.T) {
	asker := &uploadAsker{upload: func(files []UploadFile) ([]map[string]any, error) {
		for _, f := range files {
			if f.Name == "bad.pdf" {
				return nil, fmt.Errorf("upload to limen: %w", &LimenHTTPError{Status: 422, Code: "PDF_UNREADABLE", Guidance: upstreamGuidance{Reason: "这份 PDF 已损坏。"}})
			}
		}
		out := make([]map[string]any, 0, len(files))
		for _, f := range files {
			out = append(out, map[string]any{"file_id": f.Name})
		}
		return out, nil
	}}
	reply, err := NewService(asker, ServiceConfig{}).ReplyFor(context.Background(), Message{Content: "看一下", UserID: "u", Files: []UploadFile{{Name: "a.txt"}, {Name: "bad.pdf"}, {Name: "b.txt"}}})
	if err != nil || reply != "ok" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if len(asker.asked.Files) != 2 || asker.asked.Files[0]["file_id"] != "a.txt" || asker.asked.Files[1]["file_id"] != "b.txt" {
		t.Fatalf("files = %v", asker.asked.Files)
	}
	if !strings.Contains(asker.asked.Prompt, "bad.pdf") || !strings.Contains(asker.asked.Prompt, "已损坏") {
		t.Fatalf("prompt misses the reason: %s", asker.asked.Prompt)
	}
}

func TestOnlyUnreadableAttachmentsGetTheReasonWithoutAskingTheModel(t *testing.T) {
	asker := &uploadAsker{upload: func([]UploadFile) ([]map[string]any, error) { return nil, &LimenHTTPError{Status: 413} }}
	service := NewService(asker, ServiceConfig{})
	for name, message := range map[string]Message{
		"upload rejected":  {UserID: "u", Files: []UploadFile{{Name: "big.pdf"}}},
		"download refused": {UserID: "u", AttachmentsFailed: 1, AttachmentIssues: []string{"暂不支持这种格式"}},
	} {
		reply, err := service.ReplyFor(context.Background(), message)
		if err != nil || !strings.Contains(reply, "没能读取") {
			t.Fatalf("%s: reply=%q err=%v", name, reply, err)
		}
	}
	if asker.asked != nil {
		t.Fatal("the model must not be asked about nothing")
	}
}

// guidanceServer 先按 rejections 依次拒绝 run，之后正常回答。
func guidanceServer(t *testing.T, rejections ...string) (*ServerClient, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	threads, runs := &atomic.Int32{}, &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if strings.HasSuffix(r.URL.Path, "/threads") {
			fmt.Fprintf(w, `{"thread_id":"thread-%d"}`, threads.Add(1))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/runs/stream") {
			if n := int(runs.Add(1)); n <= len(rejections) {
				status := http.StatusConflict
				if strings.Contains(rejections[n-1], "QUEUE_FULL") {
					status = http.StatusTooManyRequests
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, rejections[n-1])
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"q\"},{\"type\":\"ai\",\"content\":\"answered\"}]}\n\nevent: end\ndata: null\n\n")
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client, threads, runs
}

func TestQueueRejectionKeepsThreadAndPendingConfirmation(t *testing.T) {
	client, threads, _ := guidanceServer(t, `{"error":"QUEUE_FULL","reason":"当前排队的人较多，请稍后再发。","action":"wait"}`)
	key := conversationKey{"c", "u"}
	entry, release, err := client.conversations.acquire(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	entry.threadID = "old-thread"
	client.conversations.setPending(key, &PendingInterrupt{Kind: PendingConfirmation})
	release()
	_, err = client.Ask(context.Background(), AskInput{ConversationID: "c", UserID: "u", Prompt: "确认"})
	if got := failureReply(err); !strings.Contains(got, "排队的人较多") {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	if pending := client.conversations.pendingForResolved(context.Background(), key); pending == nil {
		t.Fatal("a rejected turn must keep the confirmation ticket")
	}
	if threads.Load() != 0 {
		t.Fatal("a busy rejection must not drop the thread")
	}
}

func TestDeadThreadIsReplacedAndTheMessageAnsweredOnce(t *testing.T) {
	client, threads, runs := guidanceServer(t, `{"error":"THREAD_ASSET_VERSION_CONFLICT","reason":"请新开一个会话。","action":"new_thread"}`)
	reply, err := client.Ask(context.Background(), AskInput{ConversationID: "c", UserID: "u", Prompt: "你好"})
	if err != nil || reply != "answered" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if threads.Load() != 2 || runs.Load() != 2 {
		t.Fatalf("threads=%d runs=%d", threads.Load(), runs.Load())
	}
}

func TestApprovedTurnIsNotResentOnAFreshThread(t *testing.T) {
	client, _, runs := guidanceServer(t, `{"error":"THREAD_RECOVERY_REQUIRED","reason":"请新开一个会话。","action":"new_thread"}`)
	_, err := client.Ask(context.Background(), AskInput{ConversationID: "c", UserID: "u", Prompt: "确认", Approvals: []ConfirmationTicket{{Tool: "t", ConfirmToken: "x"}}})
	if err == nil || runs.Load() != 1 {
		t.Fatalf("err=%v runs=%d", err, runs.Load())
	}
}
