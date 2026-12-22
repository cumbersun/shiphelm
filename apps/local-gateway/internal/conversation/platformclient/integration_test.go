/**
 * @file apps/local-gateway/internal/conversation/platformclient/integration_test.go
 * @module local-gateway/conversation/platform-client
 * @description 以真实 WebSocket 和 SQLite WAL 验证 dispatch、accepted、outbox 上传与累计 ACK 清理。
 * @owner Snow-Web3-BE
 */
package platformclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
)

type integrationExecutor struct {
	durable *store.Store
}

func (e integrationExecutor) Execute(ctx context.Context, request supervisor.ExecutionRequest) (supervisor.ExecutionResult, error) {
	if request.Input.Nexus != nil {
		return supervisor.ExecutionResult{}, errors.New("Gateway must not inject Nexus automatically")
	}
	accepted, err := e.durable.AcceptDispatch(ctx, request.Dispatch)
	if err != nil {
		return supervisor.ExecutionResult{}, err
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = e.durable.MarkStarted(context.Background(), request.Dispatch.RunID, store.ProcessIdentity{PID: 42, PGID: 42, StartedAt: time.Now(), ExecutableIdentity: "fake-provider"}, []byte(`{}`))
		for i := 0; i < 3; i++ {
			data, _ := json.Marshal(map[string]string{"content": strings.Repeat("x", 256<<10)})
			_, _ = e.durable.AppendEvent(context.Background(), request.Dispatch.RunID, protocol.EventText, protocol.EventTextDelta, data, time.Now())
		}
		_, _ = e.durable.Complete(context.Background(), request.Dispatch.RunID, store.StateCompleted, protocol.EventRunCompleted, []byte(`{}`), time.Now())
	}()
	return supervisor.ExecutionResult{Duplicate: accepted.Duplicate, State: accepted.State}, nil
}
func (integrationExecutor) Stop(context.Context, string, string) error { return nil }
func (integrationExecutor) AvailableSlots() int                        { return 1 }

func TestClientDispatchUploadsDurableOutboxAndAppliesAck(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	durable, err := store.Open(ctx, filepath.Join(t.TempDir(), "conversation-v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	workspace, err := durable.BindWorkspace(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	serverDone := make(chan error, 1)
	upgrader := websocket.Upgrader{Subprotocols: []string{subprotocol}, CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/local-gateways/ws" || r.Header.Get("Authorization") != "Bearer device-token" {
			serverDone <- errors.New("unexpected websocket request")
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		conn, upgradeErr := upgrader.Upgrade(w, r, nil)
		if upgradeErr != nil {
			serverDone <- upgradeErr
			return
		}
		defer conn.Close()
		var hello protocol.Envelope
		if readErr := conn.ReadJSON(&hello); readErr != nil {
			serverDone <- readErr
			return
		}
		ack := serverEnvelope(hello, "connection-1", protocol.TypeHelloAck, "", "", protocol.HelloAckPayload{HeartbeatIntervalMS: 5000, ConnectionTimeoutMS: 60000, MaxEventBatchCount: 100, MaxEventBatchBytes: protocol.MaxEventBatchBytes, RunReconcile: []protocol.RunReconcile{}})
		if writeErr := conn.WriteJSON(ack); writeErr != nil {
			serverDone <- writeErr
			return
		}
		var capability protocol.Envelope
		if readErr := conn.ReadJSON(&capability); readErr != nil || capability.Type != protocol.TypeCapabilityReport {
			serverDone <- errors.New("capability report missing")
			return
		}
		skillContent := []byte("# Skill\nUse the verified workflow")
		skillSum := sha256.Sum256(skillContent)
		skillDigest := hex.EncodeToString(skillSum[:])
		refs := make([]protocol.SkillRef, 9)
		for i := range refs {
			refs[i] = protocol.SkillRef{SkillID: fmt.Sprintf("skill-%d", i+1), Version: "1.0.0", Digest: skillDigest, Source: "platform", PackageObjectID: "object"}
		}
		dispatchPayload := protocol.RunDispatchPayload{DispatchVersion: 1, UserID: "user-1", Provider: "codex", WorkspaceRef: workspace.WorkspaceRef, Prompt: "hello", SkillRefs: refs, CreatedAt: protocol.RFC3339Time{Time: time.Now().UTC()}}
		if writeErr := conn.WriteJSON(serverEnvelope(hello, "connection-1", protocol.TypeRunDispatch, "conversation-1", "run-1", dispatchPayload)); writeErr != nil {
			serverDone <- writeErr
			return
		}
		resolved := 0
		accepted := false
		for {
			var incoming protocol.Envelope
			if readErr := conn.ReadJSON(&incoming); readErr != nil {
				serverDone <- readErr
				return
			}
			switch incoming.Type {
			case protocol.TypeSkillResolve:
				var request protocol.SkillResolvePayload
				if json.Unmarshal(incoming.Payload, &request) != nil || resolved >= len(refs) || request.SkillID != refs[resolved].SkillID || request.Digest != skillDigest {
					serverDone <- errors.New("invalid skill resolve request")
					return
				}
				resolved++
				result := protocol.SkillResolveResultPayload{SkillID: request.SkillID, Version: request.Version, Digest: request.Digest, PackageObjectID: request.PackageObjectID, DownloadURL: "https://storage/package"}
				if writeErr := conn.WriteJSON(serverEnvelope(incoming, "connection-1", protocol.TypeSkillResolveResult, incoming.ConversationID, incoming.RunID, result)); writeErr != nil {
					serverDone <- writeErr
					return
				}
			case protocol.TypeRunAccepted:
				if resolved != len(refs) {
					serverDone <- fmt.Errorf("resolved %d of %d skills", resolved, len(refs))
					return
				}
				accepted = true
			case protocol.TypeRunRejected:
				serverDone <- errors.New("run was rejected: " + string(incoming.Payload))
				return
			case protocol.TypeRunEvents:
				if len(incoming.Payload) > protocol.MaxEventBatchBytes {
					serverDone <- errors.New("event batch exceeds wire byte limit")
					return
				}
				if !accepted {
					serverDone <- errors.New("events arrived before run.accepted")
					return
				}
				var payload protocol.RunEventsPayload
				if json.Unmarshal(incoming.Payload, &payload) != nil || len(payload.Events) == 0 {
					serverDone <- errors.New("invalid event batch")
					return
				}
				last := payload.Events[len(payload.Events)-1]
				status := "running"
				if last.Name == protocol.EventRunCompleted {
					status = "completed"
				}
				if writeErr := conn.WriteJSON(serverEnvelope(incoming, "connection-1", protocol.TypeRunEventsAck, incoming.ConversationID, incoming.RunID, protocol.RunEventsAckPayload{PersistedThroughSeq: last.Seq, PlatformStatus: status})); writeErr != nil {
					serverDone <- writeErr
					return
				}
				if status == "completed" {
					serverDone <- nil
					return
				}
			}
		}
	}))
	defer server.Close()

	setupStarted := make(chan struct{})
	var logMu sync.Mutex
	var logLines []string
	client, err := New(Config{AfterAuthenticated: func(ctx context.Context) { close(setupStarted); <-ctx.Done() }, Logf: func(format string, args ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		logLines = append(logLines, fmt.Sprintf(format, args...))
	}, BackendURL: server.URL + "/legacy-api", GatewayVersion: "test", BootID: "boot-1", Credentials: device.Credentials{GatewayID: "gateway-1", UserID: "user-1", DeviceToken: "device-token"}, InstallSkill: func(context.Context, provider.Name, protocol.SkillRef, string) (provider.SkillInput, error) {
		return provider.SkillInput{Name: "demo", Path: "/cache/SKILL.md"}, nil
	}}, durable, integrationExecutor{durable: durable})
	if err != nil {
		t.Fatal(err)
	}
	connectDone := make(chan error, 1)
	go func() { connectDone <- client.connect(ctx) }()
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}

	select {
	case <-setupStarted:
	case <-ctx.Done():
		t.Fatal("authenticated setup did not run")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pending, queryErr := durable.PendingOutbox(ctx, "run-1", 0, 100)
		if queryErr == nil && len(pending) == 0 {
			run, runErr := durable.Run(ctx, "run-1")
			if runErr != nil || run.LocalState != store.StateCompleted || run.LastAckedSeq != 5 {
				t.Fatalf("run=%+v err=%v", run, runErr)
			}
			logMu.Lock()
			logs := strings.Join(logLines, "\n")
			logMu.Unlock()
			for _, expected := range []string{"connected connection_id=", "dispatch_received run_id=run-1", "dispatch_accepted run_id=run-1"} {
				if !strings.Contains(logs, expected) {
					t.Fatalf("missing %s in logs", expected)
				}
			}
			if strings.Contains(logs, "device-token") {
				t.Fatal("device token leaked in logs")
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	select {
	case connectErr := <-connectDone:
		if connectErr != nil && !strings.Contains(connectErr.Error(), "close") {
			t.Fatalf("connect error: %v", connectErr)
		}
	default:
	}
	t.Fatal("event outbox was not acknowledged and cleared")
}

func serverEnvelope(request protocol.Envelope, connectionID string, messageType protocol.MessageType, conversationID, runID string, payload any) protocol.Envelope {
	data, _ := json.Marshal(payload)
	return protocol.Envelope{Version: 1, Type: messageType, RequestID: request.RequestID, GatewayID: request.GatewayID, BootID: request.BootID, ConnectionID: connectionID, SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, ConversationID: conversationID, RunID: runID, Payload: data}
}
