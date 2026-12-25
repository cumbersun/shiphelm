/**
 * @file apps/backend/internal/platformws/hub.go
 * @module backend/platform-ws
 * @description 单 Gateway 单当前连接的 Platform WebSocket Hub，处理 hello fencing、heartbeat、dispatch 和累计 Event ACK。
 * @owner Snow-Web3-BE
 */
package platformws

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const Subprotocol = "codriver.gateway.v1"

type connection struct {
	gatewayID, bootID, connectionID string
	ws                              *websocket.Conn
	writeMu                         sync.Mutex
}

func (c *connection) write(envelope protocol.Envelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.ws.WriteJSON(envelope)
}

func (c *connection) close(code int, reason string) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
	_ = c.ws.Close()
}

type Hub struct {
	backend  Backend
	upgrader websocket.Upgrader
	mu       sync.RWMutex
	current  map[string]*connection
	router   RouteBridge
}

func (h *Hub) SetMaterialValidator(validate func(context.Context, string, string, []string) error) {
	if b, ok := h.backend.(*SQLBackend); ok {
		b.SetMaterialValidator(validate)
	}
}

func (h *Hub) SetRouteBridge(router RouteBridge) { h.router = router }

func NewHub(backend Backend) *Hub {
	if backend == nil {
		return nil
	}
	return &Hub{backend: backend, upgrader: websocket.Upgrader{Subprotocols: []string{Subprotocol}, CheckOrigin: func(*http.Request) bool { return true }}, current: map[string]*connection{}}
}

func (h *Hub) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !containsProtocol(r.Header.Values("Sec-WebSocket-Protocol"), Subprotocol) {
			http.Error(w, "unsupported websocket protocol", http.StatusUpgradeRequired)
			return
		}
		authorization := r.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
		device, err := h.backend.Authenticate(r.Context(), token)
		if err != nil || token == "" || device.Revoked || device.ID == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ws, err := h.upgrader.Upgrade(w, r, nil)
		if err != nil {
			// Log only handshake diagnostics, never Authorization, cookies, query
			// parameters or the WebSocket key. Quote and bound proxy-supplied headers.
			log.Printf("[gateway-ws] handshake_failed gateway_id=%q error=%q http_protocol=%q connection=%.256q upgrade=%.256q websocket_version=%.64q websocket_key_present=%t",
				device.ID, err.Error(), r.Proto, r.Header.Get("Connection"), r.Header.Get("Upgrade"),
				r.Header.Get("Sec-WebSocket-Version"), r.Header.Get("Sec-WebSocket-Key") != "")
			return
		}
		h.serve(ws, device)
	}
}

func containsProtocol(values []string, want string) bool {
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			if strings.TrimSpace(candidate) == want {
				return true
			}
		}
	}
	return false
}

func (h *Hub) serve(ws *websocket.Conn, device gatewaydevice.Device) {
	defer ws.Close()
	ws.SetReadLimit(protocol.MaxFrameBytes)
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var hello protocol.Envelope
	if err := ws.ReadJSON(&hello); err != nil || hello.Type != protocol.TypeHello || hello.GatewayID != device.ID || hello.BootID == "" {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4408, "hello required"), time.Now().Add(time.Second))
		return
	}
	var payload protocol.HelloPayload
	if json.Unmarshal(hello.Payload, &payload) != nil || !supportsV1(payload.ProtocolVersions) {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4406, "protocol unsupported"), time.Now().Add(time.Second))
		return
	}
	if payload.Platform != device.Platform || payload.Arch != device.Arch || !containsCapability(payload.Capabilities, "conversation_ws_v1") {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4403, "device identity mismatch"), time.Now().Add(time.Second))
		return
	}
	connectionID := uuid.NewString()
	reconcile, err := h.backend.Hello(context.Background(), device, hello.BootID, connectionID, payload)
	if err != nil {
		return
	}
	current := &connection{gatewayID: device.ID, bootID: hello.BootID, connectionID: connectionID, ws: ws}
	h.replace(current)
	defer h.remove(current)
	if h.router != nil {
		_ = h.router.Online(context.Background(), device.ID)
	}
	ackPayload := protocol.HelloAckPayload{Capabilities: []string{protocol.CapabilityResultChunks}, ServerTime: protocol.RFC3339Time{Time: time.Now().UTC()}, HeartbeatIntervalMS: 15000, ConnectionTimeoutMS: 60000, MaxEventBatchCount: protocol.MaxEventBatchCount, MaxEventBatchBytes: protocol.MaxEventBatchBytes, RunReconcile: reconcile}
	if err := current.write(h.envelope(current, protocol.TypeHelloAck, hello.RequestID, "", "", ackPayload)); err != nil {
		return
	}
	_ = ws.SetReadDeadline(time.Now().Add(60 * time.Second))
	if err := h.dispatch(context.Background(), current, payload.AvailableSlots); err != nil {
		return
	}
	for {
		var incoming protocol.Envelope
		if err := ws.ReadJSON(&incoming); err != nil {
			return
		}
		if !h.isCurrent(current) || incoming.GatewayID != current.gatewayID || incoming.BootID != current.bootID || incoming.ConnectionID != current.connectionID {
			_ = current.write(h.protocolError(current, incoming, protocol.ErrStaleConnection, "stale connection"))
			continue
		}
		_ = ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		if err := h.handle(context.Background(), current, incoming); err != nil {
			_ = current.write(h.protocolError(current, incoming, protocol.ErrInvalidPayload, err.Error()))
		}
	}
}

func supportsV1(versions []int) bool {
	for _, version := range versions {
		if version == protocol.Version1 {
			return true
		}
	}
	return false
}

func containsCapability(capabilities []string, want string) bool {
	for _, capability := range capabilities {
		if capability == want {
			return true
		}
	}
	return false
}

func (h *Hub) replace(next *connection) {
	h.mu.Lock()
	previous := h.current[next.gatewayID]
	h.current[next.gatewayID] = next
	h.mu.Unlock()
	if previous != nil {
		previous.close(4001, "replaced")
	}
}

func (h *Hub) Disconnect(ctx context.Context, gatewayID string) error {
	if h == nil || strings.TrimSpace(gatewayID) == "" {
		return nil
	}
	h.disconnectLocal(gatewayID)
	if h.router != nil {
		if bridge, ok := h.router.(DisconnectBridge); ok {
			return bridge.PublishDisconnect(ctx, gatewayID)
		}
	}
	return nil
}

func (h *Hub) disconnectLocal(gatewayID string) {
	h.mu.Lock()
	target := h.current[gatewayID]
	if target != nil {
		delete(h.current, gatewayID)
	}
	h.mu.Unlock()
	if target != nil {
		target.close(4003, "device revoked")
	}
	if h.router != nil {
		_ = h.router.Offline(context.Background(), gatewayID)
	}
}

func (h *Hub) remove(target *connection) {
	h.mu.Lock()
	removed := false
	if h.current[target.gatewayID] == target {
		delete(h.current, target.gatewayID)
		removed = true
	}
	h.mu.Unlock()
	if removed && h.router != nil {
		_ = h.router.Offline(context.Background(), target.gatewayID)
	}
}

func (h *Hub) isCurrent(target *connection) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.current[target.gatewayID] == target
}

func (h *Hub) handle(ctx context.Context, conn *connection, incoming protocol.Envelope) error {
	switch incoming.Type {
	case protocol.TypeHeartbeat:
		var payload protocol.HeartbeatPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		if err := h.backend.Heartbeat(ctx, conn.gatewayID, conn.bootID, conn.connectionID, payload); err != nil {
			return err
		}
		if h.router != nil {
			_ = h.router.Online(ctx, conn.gatewayID)
		}
		if err := conn.write(h.envelope(conn, protocol.TypeHeartbeatAck, incoming.RequestID, "", "", map[string]any{})); err != nil {
			return err
		}
		return h.dispatch(ctx, conn, payload.AvailableSlots)
	case protocol.TypeCapabilityReport:
		var payload protocol.CapabilityReportPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		return h.backend.Capability(ctx, conn.gatewayID, payload)
	case protocol.TypeRunAccepted:
		var payload protocol.RunAcceptedPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		if payload.ExecutionBootID == "" || payload.ExecutionBootID != conn.bootID {
			return errors.New("accepted execution boot does not match current connection")
		}
		return h.backend.Accepted(ctx, conn.gatewayID, incoming.RunID, conn.bootID, payload)
	case protocol.TypeRunRejected:
		var payload protocol.RunRejectedPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		return h.backend.Rejected(ctx, conn.gatewayID, incoming.RunID, incoming.RequestID, payload)
	case protocol.TypeRunEvents:
		var payload protocol.RunEventsPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		ack, err := h.backend.Events(ctx, conn.gatewayID, incoming.RunID, payload.Events)
		if err != nil {
			return err
		}
		return conn.write(h.envelope(conn, protocol.TypeRunEventsAck, incoming.RequestID, incoming.ConversationID, incoming.RunID, protocol.RunEventsAckPayload{PersistedThroughSeq: ack.PersistedThroughSeq, PlatformStatus: string(ack.Status)}))
	case protocol.TypeSkillResolve:
		var payload protocol.SkillResolvePayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			return err
		}
		result, err := h.backend.ResolveSkill(ctx, conn.gatewayID, incoming.RunID, payload)
		if err != nil {
			result = protocol.SkillResolveResultPayload{SkillID: payload.SkillID, Version: payload.Version, Digest: payload.Digest, PackageObjectID: payload.PackageObjectID, Error: "所选 Skill 包不可用或未授权，请重新选择后发送"}
		}
		return conn.write(h.envelope(conn, protocol.TypeSkillResolveResult, incoming.RequestID, incoming.ConversationID, incoming.RunID, result))
	default:
		return errors.New("unsupported platform websocket message")
	}
}

func (h *Hub) dispatch(ctx context.Context, conn *connection, available int) error {
	dispatches, err := h.backend.ClaimDispatches(ctx, conn.gatewayID, available)
	if err != nil {
		return err
	}
	for _, dispatch := range dispatches {
		if err := conn.write(h.envelope(conn, protocol.TypeRunDispatch, dispatch.RequestID, dispatch.ConversationID, dispatch.RunID, dispatch.Payload)); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) Notify(ctx context.Context, gatewayID string) error {
	if h.router != nil {
		if err := h.router.Publish(ctx, gatewayID); err != nil {
			return err
		}
	}
	return h.notifyLocal(ctx, gatewayID)
}

func (h *Hub) notifyLocal(ctx context.Context, gatewayID string) error {
	h.mu.RLock()
	conn := h.current[gatewayID]
	h.mu.RUnlock()
	if conn == nil {
		return nil
	}
	return h.dispatch(ctx, conn, 1)
}

func (h *Hub) envelope(conn *connection, messageType protocol.MessageType, requestID, conversationID, runID string, payload any) protocol.Envelope {
	data, _ := json.Marshal(payload)
	return protocol.Envelope{Version: 1, Type: messageType, RequestID: requestID, GatewayID: conn.gatewayID, BootID: conn.bootID, ConnectionID: conn.connectionID, SentAt: protocol.RFC3339Time{Time: time.Now().UTC()}, ConversationID: conversationID, RunID: runID, Payload: data}
}

func (h *Hub) protocolError(conn *connection, incoming protocol.Envelope, code protocol.ErrorCode, message string) protocol.Envelope {
	return h.envelope(conn, protocol.TypeProtocolError, incoming.RequestID, incoming.ConversationID, incoming.RunID, protocol.ProtocolErrorPayload{Code: code, Message: message, Retryable: false})
}
