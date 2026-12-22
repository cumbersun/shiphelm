package platformclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkflowToolConfigUsesDeviceAuthAndRunScope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/local-gateways/workflow-tool-config" || r.Header.Get("Authorization") != "Bearer device-secret" {
			t.Error("wrong auth/path")
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["runId"] != "run" {
			t.Error(body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"run-secret"}`))
	}))
	defer server.Close()
	c := &Client{config: Config{BackendURL: server.URL, Credentials: device.Credentials{DeviceToken: "device-secret"}}}
	config, err := c.workflowToolConfig(context.Background(), "run")
	if err != nil || config.Headers["Authorization"] != "Bearer run-secret" || !strings.HasSuffix(config.URL, "/internal/v1/workflow-artifacts/mcp") {
		t.Fatal(config, err)
	}
}
func TestWorkflowToolConfigFormAndFailure(t *testing.T) {
	for _, status := range []int{204, 404, 403, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		c := &Client{config: Config{BackendURL: server.URL}}
		config, err := c.workflowToolConfig(context.Background(), "run")
		if config != nil || ((status != 204) != (err != nil)) {
			t.Fatal(status, config, err)
		}
		server.Close()
	}
}

type workflowTransport func(*http.Request) (*http.Response, error)

func (f workflowTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWorkflowRemoteHTTPReachesProviders(t *testing.T) {
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"token":"run-secret"}`))
	}))
	defer server.Close()
	http.DefaultTransport = workflowTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "gate-aicp.test.halftrust.xyz" {
			t.Fatalf("unexpected origin %s", r.URL.Host)
		}
		clone := r.Clone(r.Context())
		u := *r.URL
		clone.URL = &u
		clone.URL.Host = strings.TrimPrefix(server.URL, "http://")
		return original.RoundTrip(clone)
	})
	c := &Client{config: Config{BackendURL: "http://gate-aicp.test.halftrust.xyz"}}
	cfg, err := c.workflowToolConfig(context.Background(), "run")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []provider.Name{provider.Codex, provider.Cursor, provider.Claude} {
		if _, err := provider.BuildInvocation(provider.RunInput{Provider: name, Workflow: cfg}); err != nil {
			t.Fatal(name, err)
		}
	}
}

func TestWorkflowToolErrorsIncludeStatusWithoutResponseSecrets(t *testing.T) {
	for _, status := range []int{301, 401, 403, 404, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("private-token-and-internal-details"))
			}))
			defer server.Close()
			c := &Client{config: Config{BackendURL: server.URL}}
			_, err := c.workflowToolConfig(context.Background(), "run")
			if err == nil || !strings.Contains(err.Error(), fmt.Sprint(status)) || strings.Contains(err.Error(), "private-token") {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}

func TestWorkflowConfigDiagnosticFailures(t *testing.T) {
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	for _, tc := range []struct {
		name, body, want string
		err              error
	}{
		{name: "invalid JSON", body: `not-json`, want: "响应格式错误"},
		{name: "missing token", body: `{}`, want: "缺少运行令牌"},
		{name: "cancelled", err: context.Canceled, want: "已取消"},
		{name: "timeout", err: context.DeadlineExceeded, want: "超时"},
		{name: "DNS", err: &net.DNSError{Err: "not found", Name: "private"}, want: "域名解析失败"},
		{name: "unreachable", err: errors.New("private network details"), want: "无法连接"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = workflowTransport(func(r *http.Request) (*http.Response, error) {
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})
			c := &Client{config: Config{BackendURL: "http://backend.test"}}
			_, err := c.workflowToolConfig(context.Background(), "run")
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected diagnostic: %v", err)
			}
		})
	}
}

func TestWorkflowConfigRejectsUnsafeBackendBeforeSendingCredentials(t *testing.T) {
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	http.DefaultTransport = workflowTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unsafe backend received a request")
		return nil, errors.New("unexpected request")
	})
	for _, address := range []string{"https://user:secret@backend.test", "file:///tmp/mcp", "http://backend.test#fragment"} {
		c := &Client{config: Config{BackendURL: address}}
		_, err := c.workflowToolConfig(context.Background(), "run")
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestWorkflowDispatchReportsSpecificFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	durable, err := store.Open(ctx, filepath.Join(t.TempDir(), "conversation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	workspace, err := durable.BindWorkspace(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	c := &Client{store: durable, config: Config{Logf: t.Logf}}
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/local-gateways/workflow-tool-config" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("PRIVATE token and backend details"))
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		raw, _ := json.Marshal(protocol.RunDispatchPayload{Provider: "codex", WorkspaceRef: workspace.WorkspaceRef, WorkflowArtifacts: true})
		result <- c.dispatch(ctx, conn, protocol.Envelope{RunID: "run", ConversationID: "conversation", Payload: raw})
	}))
	defer server.Close()
	c.config.BackendURL = server.URL
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var response protocol.Envelope
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if response.Type != protocol.TypeRunRejected || !strings.Contains(string(response.Payload), "invalid_dispatch") || !strings.Contains(string(response.Payload), "HTTP 404") || !strings.Contains(string(response.Payload), "后端未提供") || strings.Contains(string(response.Payload), "PRIVATE") {
		t.Fatalf("unexpected rejection: %s", response.Payload)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
