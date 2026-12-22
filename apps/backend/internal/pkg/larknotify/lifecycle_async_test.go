package larknotify

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func TestSendLifecyclePushAsync_NilConfig(t *testing.T) {
	t.Parallel()
	SendLifecyclePushAsync(context.Background(), nil, LifecyclePush{PostTitle: "x"}, nil)
}

func TestSendLifecyclePushAsync_Disabled(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.LarkNotify = config.LarkNotifyConf{
		Enabled:  false,
		WebHooks: map[string]string{SceneRequirementLifecycle: srv.URL},
	}
	SendLifecyclePushAsync(context.Background(), cfg, LifecyclePush{PostTitle: "t", ActionLine: "b"}, nil)
	time.Sleep(80 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("expected no request when disabled")
	}
}

func TestSendLifecyclePushAsync_EnabledPost(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	var lastBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		lastBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Mode = "dev"
	cfg.LarkNotify = config.LarkNotifyConf{
		Enabled:      true,
		WebHooks:     map[string]string{SceneRequirementLifecycle: srv.URL},
		BoardBaseURL: "https://board.example.com",
	}
	SendLifecyclePushAsync(context.Background(), cfg, LifecyclePush{
		PostTitle:        "📋 测试标题",
		RequirementTitle: "需求标题",
		ActionLine:       "操作说明",
		RequirementID:    "rid-1",
		StatusRaw:        "ACTIVE",
		StatusKind:       StatusKindRequirementDB,
		ShowStatus:       true,
	}, nil)
	time.Sleep(300 * time.Millisecond)
	if hits.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", hits.Load())
	}
	if !bytes.Contains(lastBody, []byte(`"msg_type":"post"`)) && !strings.Contains(string(lastBody), `"msg_type":"post"`) {
		t.Fatalf("expected post message, body=%s", string(lastBody))
	}
	if !strings.Contains(string(lastBody), "board.example.com/board/rid-1") {
		t.Fatalf("expected board link in payload: %s", string(lastBody))
	}
}

func TestSendLifecyclePushAsync_HTTPBoard(t *testing.T) {
	t.Parallel()
	var lastBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Mode = "dev"
	cfg.LarkNotify = config.LarkNotifyConf{
		Enabled:      true,
		WebHooks:     map[string]string{SceneRequirementLifecycle: srv.URL},
		BoardBaseURL: "http://board.example.com",
	}
	SendLifecyclePushAsync(context.Background(), cfg, LifecyclePush{
		PostTitle:     "t",
		ActionLine:    "a",
		RequirementID: "rid-2",
	}, nil)
	time.Sleep(300 * time.Millisecond)
	s := string(lastBody)
	if !strings.Contains(s, `"msg_type":"post"`) {
		t.Fatalf("expected post: %s", s)
	}
	if !strings.Contains(s, "http://board.example.com/board/rid-2") {
		t.Fatalf("expected http board url: %s", s)
	}
}

type schedulingMessageProbe chan string

func (schedulingMessageProbe) Ready() bool { return true }

func (p schedulingMessageProbe) SendMessage(_ context.Context, id, _, _, _ string) error {
	p <- id
	return nil
}

func TestSchedulingSystemDirectMessage(t *testing.T) {
	var webhooks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhooks.Add(1)
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer srv.Close()
	on := true
	cfg := &config.Config{}
	cfg.LarkNotify = config.LarkNotifyConf{Enabled: true, DMEnabled: &on, WebhookEnabled: &on, WebHooks: map[string]string{SceneRequirementLifecycle: srv.URL}}
	probe := make(schedulingMessageProbe, 2)
	SendLifecyclePushAsync(context.Background(), cfg, LifecyclePush{PostTitle: "评估排期已由系统自动完成", SystemDirectMessage: true, DMTargets: []string{"ou_owner", "ou_other"}, DMClient: probe}, nil)
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case id := <-probe:
			seen[id] = true
		case <-time.After(3 * time.Second):
			t.Fatal("missing direct message")
		}
	}
	if !seen["ou_owner"] || !seen["ou_other"] || webhooks.Load() != 0 || !*cfg.LarkNotify.WebhookEnabled {
		t.Fatal(seen, webhooks.Load())
	}
}
