package platformclient

import (
	"context"
	"errors"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type failedStopExecutor struct{}

func (failedStopExecutor) Execute(context.Context, supervisor.ExecutionRequest) (supervisor.ExecutionResult, error) {
	return supervisor.ExecutionResult{}, nil
}
func (failedStopExecutor) Stop(context.Context, string, string) error {
	return errors.New("run no longer active")
}
func (failedStopExecutor) AvailableSlots() int { return 1 }
func TestStopFailureIsRequestScopedAndKeepsTransportOpen(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	peers := make(chan *websocket.Conn, 1)
	done := make(chan struct{})
	defer close(done)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		ws, e := u.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		peers <- ws
		<-done
		ws.Close()
	}))
	defer server.Close()
	remote, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	peer := <-peers
	c, err := New(Config{BackendURL: server.URL, Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "token"}}, db, failedStopExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.handle(context.Background(), peer, protocol.Envelope{Type: protocol.TypeRunStop, RequestID: "stop-id", RunID: "run"}); err != nil {
		t.Fatalf("stop error would tear down transport: %v", err)
	}
	remote.SetReadDeadline(time.Now().Add(time.Second))
	var reply protocol.Envelope
	if err = remote.ReadJSON(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != protocol.TypeProtocolError || reply.RequestID != "stop-id" {
		t.Fatalf("wrong reply: %+v", reply)
	}
	if err = c.handle(context.Background(), peer, protocol.Envelope{Type: protocol.TypeHeartbeatAck}); err != nil {
		t.Fatal(err)
	}
}
