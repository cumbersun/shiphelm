package larknotify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestClient_SendText_DisabledNoOp(t *testing.T) {
	t.Parallel()
	c := NewClient(config.LarkNotifyConf{Enabled: false, WebHooks: map[string]string{"x": "http://invalid"}}, "dev")
	if err := c.SendText(context.Background(), "x", "hello"); err != nil {
		t.Fatal(err)
	}
}

func TestClient_SendText_IncludesEnvPrefix(t *testing.T) {
	t.Parallel()
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	cli := NewClient(config.LarkNotifyConf{
		Enabled:  true,
		EnvLabel: "",
		WebHooks: map[string]string{"req": srv.URL},
	}, "pro")

	if err := cli.SendText(context.Background(), "req", "需求已创建"); err != nil {
		t.Fatal(err)
	}
	var msg textMessage
	if err := json.Unmarshal([]byte(gotBody), &msg); err != nil {
		t.Fatalf("invalid json: %v body=%s", err, gotBody)
	}
	wantPrefix := "【环境：生产环境】"
	if len(msg.Content.Text) < len(wantPrefix) || msg.Content.Text[:len(wantPrefix)] != wantPrefix {
		t.Fatalf("unexpected text: %q", msg.Content.Text)
	}
	if msg.MsgType != "text" {
		t.Fatalf("msg_type: %q", msg.MsgType)
	}
}

func TestNewFromConfig_NilSafe(t *testing.T) {
	t.Parallel()
	c := NewFromConfig(nil)
	if c.PushEnabled() {
		t.Fatal("expected disabled")
	}
}
