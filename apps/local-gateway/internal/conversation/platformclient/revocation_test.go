package platformclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
)

func TestRevokedHandshake401StopsReconnectAndClearsCredentialsWithoutLeakingSecret(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	var revokedCalls atomic.Int32
	var logs []string
	secret := "revoked-device-secret-token-123"
	client, err := New(Config{
		BackendURL:  server.URL,
		Credentials: device.Credentials{GatewayID: "gw-1", DeviceToken: secret},
		Logf: func(format string, args ...any) {
			logs = append(logs, fmt.Sprintf(format, args...))
		},
		OnCredentialsRevoked: func(context.Context) {
			revokedCalls.Add(1)
		},
	}, db, integrationExecutor{durable: db})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		client.Run(ctx)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("client.Run did not stop immediately after 401 revocation")
	}

	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 connection attempt before stopping, got %d", got)
	}
	if got := revokedCalls.Load(); got != 1 {
		t.Fatalf("expected OnCredentialsRevoked called once, got %d", got)
	}
	if !client.Revoked() {
		t.Fatal("expected client.Revoked() == true")
	}
	joined := strings.Join(logs, "\n")
	if strings.Contains(joined, secret) {
		t.Fatalf("device secret leaked in logs: %s", joined)
	}
	if !strings.Contains(joined, "action=stop_reconnect") {
		t.Fatalf("expected stop_reconnect diagnostic in logs: %s", joined)
	}
}

func TestRevokedCloseFrame4003StopsReconnectAndInvokesCallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	upgrader := websocket.Upgrader{Subprotocols: []string{subprotocol}}
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var hello protocol.Envelope
		if err := conn.ReadJSON(&hello); err != nil {
			return
		}
		ackPayload, _ := json.Marshal(protocol.HelloAckPayload{
			HeartbeatIntervalMS: 15000,
			ConnectionTimeoutMS: 60000,
		})
		_ = conn.WriteJSON(protocol.Envelope{
			Version:      1,
			Type:         protocol.TypeHelloAck,
			RequestID:    hello.RequestID,
			GatewayID:    hello.GatewayID,
			BootID:       hello.BootID,
			ConnectionID: "conn-revoked-1",
			SentAt:       protocol.RFC3339Time{Time: time.Now().UTC()},
			Payload:      ackPayload,
		})
		// Read initial capability report, then simulate Backend Hub.Disconnect(4003).
		var capFrame protocol.Envelope
		_ = conn.ReadJSON(&capFrame)
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(CloseCodeDeviceRevoked, "device revoked"),
			time.Now().Add(time.Second),
		)
	}))
	defer server.Close()

	var revokedCalls atomic.Int32
	var logs []string
	secret := "active-ws-secret-token-456"
	client, err := New(Config{
		BackendURL:  server.URL,
		Credentials: device.Credentials{GatewayID: "gw-2", DeviceToken: secret},
		Logf: func(format string, args ...any) {
			logs = append(logs, fmt.Sprintf(format, args...))
		},
		OnCredentialsRevoked: func(context.Context) {
			revokedCalls.Add(1)
		},
	}, db, integrationExecutor{durable: db})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		client.Run(ctx)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("client.Run did not stop immediately after close code 4003")
	}

	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 connection attempt (no reconnect after 4003), got %d", got)
	}
	if got := revokedCalls.Load(); got != 1 {
		t.Fatalf("expected OnCredentialsRevoked called once, got %d", got)
	}
	if !client.Revoked() {
		t.Fatal("expected client.Revoked() == true")
	}
	joined := strings.Join(logs, "\n")
	if strings.Contains(joined, secret) {
		t.Fatalf("device secret leaked in logs: %s", joined)
	}
	if !strings.Contains(joined, "device_revoked close_code=4003") {
		t.Fatalf("expected device_revoked close_code=4003 in logs: %s", joined)
	}
}
