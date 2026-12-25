/**
 * @file apps/backend/internal/platformws/hub_test.go
 * @module backend/platform-ws
 * @description 以真实 WebSocket 帧验证 hello、定向 dispatch、accept、event 与累计 ACK 主链路。
 * @owner Snow-Web3-BE
 */
package platformws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
)

type hubBackendFake struct {
	mu             sync.Mutex
	dispatchIssued bool
	accepted       bool
	events         []protocol.RunEvent
}

func (f *hubBackendFake) Authenticate(_ context.Context, token string) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{ID: "gateway-1", Platform: "darwin", Arch: "arm64"}, nil
}
func (f *hubBackendFake) Hello(context.Context, gatewaydevice.Device, string, string, protocol.HelloPayload) ([]protocol.RunReconcile, error) {
	return []protocol.RunReconcile{}, nil
}
func (f *hubBackendFake) Heartbeat(context.Context, string, string, string, protocol.HeartbeatPayload) error {
	return nil
}
func (f *hubBackendFake) Capability(context.Context, string, protocol.CapabilityReportPayload) error {
	return nil
}
func (f *hubBackendFake) Accepted(_ context.Context, gatewayID, runID, bootID string, payload protocol.RunAcceptedPayload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accepted = gatewayID == "gateway-1" && runID == "run-1" && bootID == "boot-1" && payload.ExecutionBootID == bootID
	return nil
}
func (f *hubBackendFake) Rejected(context.Context, string, string, string, protocol.RunRejectedPayload) error {
	return nil
}
func (f *hubBackendFake) Events(_ context.Context, gatewayID, runID string, events []protocol.RunEvent) (localconversation.EventBatchACK, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if gatewayID == "gateway-1" && runID == "run-1" {
		f.events = append(f.events, events...)
	}
	return localconversation.EventBatchACK{PersistedThroughSeq: events[len(events)-1].Seq, Status: localconversation.RunCompleted}, nil
}
func (f *hubBackendFake) ResolveSkill(_ context.Context, gatewayID, runID string, request protocol.SkillResolvePayload) (protocol.SkillResolveResultPayload, error) {
	if gatewayID != "gateway-1" || runID != "run-1" {
		return protocol.SkillResolveResultPayload{}, errors.New("wrong skill ownership")
	}
	return protocol.SkillResolveResultPayload{SkillID: request.SkillID, Version: request.Version, Digest: request.Digest, Content: []byte("verified")}, nil
}
func (f *hubBackendFake) ClaimDispatches(_ context.Context, gatewayID string, limit int) ([]Dispatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if gatewayID != "gateway-1" || limit < 1 || f.dispatchIssued {
		return []Dispatch{}, nil
	}
	f.dispatchIssued = true
	return []Dispatch{{RequestID: "dispatch-1", RunID: "run-1", ConversationID: "conversation-1", Payload: protocol.RunDispatchPayload{DispatchVersion: 1, UserID: "user-1", Provider: "codex", WorkspaceRef: "workspace-1", Prompt: "hello", CreatedAt: protocol.RFC3339Time{Time: time.Now().UTC()}}}}, nil
}

func TestHubDispatchAcceptEventsAndAck(t *testing.T) {
	backend := &hubBackendFake{}
	server := httptest.NewServer(NewHub(backend).Handler())
	defer server.Close()

	dialer := websocket.Dialer{Subprotocols: []string{Subprotocol}}
	header := http.Header{"Authorization": []string{"Bearer device-token"}}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	writeGatewayFrame(t, conn, protocol.Envelope{Version: 1, Type: protocol.TypeHello, RequestID: "hello-1", GatewayID: "gateway-1", BootID: "boot-1", SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Payload: mustJSON(t, protocol.HelloPayload{ProtocolVersions: []int{1}, Capabilities: []string{"conversation_ws_v1"}, Platform: "darwin", Arch: "arm64", MaxSlots: 1, AvailableSlots: 1})})

	var helloAck protocol.Envelope
	if err := conn.ReadJSON(&helloAck); err != nil {
		t.Fatal(err)
	}
	if helloAck.Type != protocol.TypeHelloAck || helloAck.ConnectionID == "" {
		t.Fatalf("unexpected hello ack: %+v", helloAck)
	}

	var dispatch protocol.Envelope
	if err := conn.ReadJSON(&dispatch); err != nil {
		t.Fatal(err)
	}
	if dispatch.Type != protocol.TypeRunDispatch || dispatch.RunID != "run-1" {
		t.Fatalf("unexpected dispatch: %+v", dispatch)
	}
	skillRequest := gatewayFrame(dispatch, helloAck.ConnectionID, protocol.TypeSkillResolve, protocol.SkillResolvePayload{SkillID: "skill-1", Version: "1.0.0", Digest: "sha256:digest"})
	writeGatewayFrame(t, conn, skillRequest)
	var skillResult protocol.Envelope
	if err := conn.ReadJSON(&skillResult); err != nil || skillResult.Type != protocol.TypeSkillResolveResult || !strings.Contains(string(skillResult.Payload), "dmVyaWZpZWQ=") {
		t.Fatalf("unexpected skill result: envelope=%+v err=%v", skillResult, err)
	}

	wrongBoot := protocol.RunAcceptedPayload{DispatchVersion: 1, ExecutionBootID: "boot-stale", AcceptedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, CurrentState: "starting"}
	writeGatewayFrame(t, conn, gatewayFrame(dispatch, helloAck.ConnectionID, protocol.TypeRunAccepted, wrongBoot))
	var protocolErr protocol.Envelope
	if err := conn.ReadJSON(&protocolErr); err != nil || protocolErr.Type != protocol.TypeProtocolError {
		t.Fatalf("stale boot was not rejected: envelope=%+v err=%v", protocolErr, err)
	}

	accepted := protocol.RunAcceptedPayload{DispatchVersion: 1, ExecutionBootID: "boot-1", AcceptedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, CurrentState: "starting"}
	writeGatewayFrame(t, conn, gatewayFrame(dispatch, helloAck.ConnectionID, protocol.TypeRunAccepted, accepted))
	event := protocol.RunEvent{Seq: 1, EventType: protocol.EventLifecycle, Name: protocol.EventRunCompleted, ExecutionBootID: "boot-1", EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{}`)}
	writeGatewayFrame(t, conn, gatewayFrame(dispatch, helloAck.ConnectionID, protocol.TypeRunEvents, protocol.RunEventsPayload{Events: []protocol.RunEvent{event}}))

	var eventAck protocol.Envelope
	if err := conn.ReadJSON(&eventAck); err != nil {
		t.Fatal(err)
	}
	var ack protocol.RunEventsAckPayload
	if eventAck.Type != protocol.TypeRunEventsAck || json.Unmarshal(eventAck.Payload, &ack) != nil || ack.PersistedThroughSeq != 1 || ack.PlatformStatus != "completed" {
		t.Fatalf("unexpected event ack: %+v payload=%s", eventAck, eventAck.Payload)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if !backend.accepted || len(backend.events) != 1 {
		t.Fatalf("accepted=%v events=%d", backend.accepted, len(backend.events))
	}
}

func TestHubRequiresBearerAuthorizationScheme(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/internal/v1/local-gateways/ws", nil)
	request.Header.Set("Authorization", "device-token")
	request.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
	NewHub(&hubBackendFake{}).Handler().ServeHTTP(recorder, request)
	if recorder.Code != 401 {
		t.Fatalf("status=%d", recorder.Code)
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeGatewayFrame(t *testing.T, conn *websocket.Conn, envelope protocol.Envelope) {
	t.Helper()
	if err := conn.WriteJSON(envelope); err != nil {
		t.Fatal(err)
	}
}

func gatewayFrame(dispatch protocol.Envelope, connectionID string, messageType protocol.MessageType, payload any) protocol.Envelope {
	data, _ := json.Marshal(payload)
	return protocol.Envelope{Version: 1, Type: messageType, RequestID: dispatch.RequestID, GatewayID: "gateway-1", BootID: "boot-1", ConnectionID: connectionID, SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, ConversationID: dispatch.ConversationID, RunID: dispatch.RunID, Payload: data}
}

type multiDeviceHubBackend struct {
	hubBackendFake
	mu      sync.Mutex
	devices map[string]gatewaydevice.Device
	revoked map[string]bool
	claimed map[string]int
}

func (b *multiDeviceHubBackend) Authenticate(_ context.Context, token string) (gatewaydevice.Device, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	device, ok := b.devices[token]
	if !ok || b.revoked[device.ID] {
		return gatewaydevice.Device{}, errors.New("invalid gateway device token")
	}
	return device, nil
}

func (b *multiDeviceHubBackend) ClaimDispatches(_ context.Context, gatewayID string, limit int) ([]Dispatch, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.claimed == nil {
		b.claimed = map[string]int{}
	}
	b.claimed[gatewayID]++
	return []Dispatch{}, nil
}

func TestHubDisconnectClosesRevokedDeviceWithoutAffectingOtherDevices(t *testing.T) {
	backend := &multiDeviceHubBackend{
		devices: map[string]gatewaydevice.Device{
			"linux-token":   {ID: "gw-linux", UserID: "user-1", Platform: "linux", Arch: "amd64"},
			"windows-token": {ID: "gw-windows", UserID: "user-2", Platform: "windows", Arch: "amd64"},
		},
		revoked: map[string]bool{},
	}
	hub := NewHub(backend)
	server := httptest.NewServer(hub.Handler())
	defer server.Close()

	dial := func(token, gwID, platform, arch string) *websocket.Conn {
		t.Helper()
		dialer := websocket.Dialer{Subprotocols: []string{Subprotocol}}
		conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Authorization": []string{"Bearer " + token}})
		if err != nil {
			t.Fatalf("dial %s failed: %v", gwID, err)
		}
		writeGatewayFrame(t, conn, protocol.Envelope{
			Version: 1, Type: protocol.TypeHello, RequestID: "hello-" + gwID, GatewayID: gwID, BootID: "boot-" + gwID,
			SentAt:  protocol.RFC3339Time{Time: time.Now().UTC()},
			Payload: mustJSON(t, protocol.HelloPayload{ProtocolVersions: []int{1}, Capabilities: []string{"conversation_ws_v1"}, Platform: platform, Arch: arch, MaxSlots: 1, AvailableSlots: 1}),
		})
		var ack protocol.Envelope
		if err := conn.ReadJSON(&ack); err != nil || ack.Type != protocol.TypeHelloAck {
			t.Fatalf("hello ack for %s failed: ack=%+v err=%v", gwID, ack, err)
		}
		return conn
	}

	linuxConn := dial("linux-token", "gw-linux", "linux", "amd64")
	defer linuxConn.Close()
	windowsConn := dial("windows-token", "gw-windows", "windows", "amd64")
	defer windowsConn.Close()

	// Revoke linux device and disconnect it via Hub.
	backend.mu.Lock()
	backend.revoked["gw-linux"] = true
	backend.mu.Unlock()

	if err := hub.Disconnect(context.Background(), "gw-linux"); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}

	// Active linux WS connection must receive close frame 4003 immediately.
	_ = linuxConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, readErr := linuxConn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(readErr, &closeErr) || closeErr.Code != 4003 {
		t.Fatalf("expected close code 4003 for revoked device, got err=%v", readErr)
	}

	// Notify for revoked linux device must not claim dispatches.
	backend.mu.Lock()
	beforeClaims := backend.claimed["gw-linux"]
	backend.mu.Unlock()
	if err := hub.Notify(context.Background(), "gw-linux"); err != nil {
		t.Fatalf("Notify failed: %v", err)
	}
	backend.mu.Lock()
	afterClaims := backend.claimed["gw-linux"]
	backend.mu.Unlock()
	if afterClaims != beforeClaims {
		t.Fatalf("revoked device must not receive dispatches: before=%d after=%d", beforeClaims, afterClaims)
	}

	// Reconnecting with revoked linux token must return HTTP 401.
	dialer := websocket.Dialer{Subprotocols: []string{Subprotocol}}
	_, resp, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Authorization": []string{"Bearer linux-token"}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("expected 401 on revoked device reconnect, got status=%d err=%v", status, err)
	}

	// Other active device (windows) must remain connected and healthy.
	if err := hub.Notify(context.Background(), "gw-windows"); err != nil {
		t.Fatalf("Notify windows device failed: %v", err)
	}
	backend.mu.Lock()
	winClaims := backend.claimed["gw-windows"]
	backend.mu.Unlock()
	if winClaims < 2 {
		t.Fatalf("expected windows device to stay active and receive notify dispatch, claims=%d", winClaims)
	}
}
