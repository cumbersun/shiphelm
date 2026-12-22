package platformclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
)

func TestSlowAckDoesNotFloodEventsOrStarveHeartbeats(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.AcceptDispatch(ctx, store.DispatchRecord{RunID: "run", ConversationID: "conversation", Provider: "codex", DispatchVersion: 1, ExecutionBootID: "boot", PayloadSHA256: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	appendEvent := func() {
		t.Helper()
		if _, err := db.AppendEvent(ctx, "run", protocol.EventText, protocol.EventTextDelta, []byte(`{"content":"hello"}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent()
	frames := make(chan protocol.Envelope, 64)
	connected := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{Subprotocols: []string{subprotocol}}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		var hello protocol.Envelope
		if ws.ReadJSON(&hello) != nil {
			return
		}
		ws.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeHelloAck, "", "", protocol.HelloAckPayload{HeartbeatIntervalMS: 100, ConnectionTimeoutMS: 60000}))
		connected <- ws
		for {
			var frame protocol.Envelope
			if ws.ReadJSON(&frame) != nil {
				return
			}
			select {
			case frames <- frame:
			case <-ctx.Done():
				return
			}
		}
	}))
	defer server.Close()
	c, err := New(Config{BackendURL: server.URL, BootID: "boot", Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "token"}}, db, integrationExecutor{durable: db})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.connect(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("connection did not close")
		}
	}()
	ws := <-connected
	var first protocol.Envelope
	deadline := time.After(3 * time.Second)
	for first.Type != protocol.TypeRunEvents {
		select {
		case first = <-frames:
		case <-deadline:
			t.Fatal("missing first batch")
		}
	}
	appendEvent()
	heartbeats := 0
	wait := time.NewTimer(1200 * time.Millisecond)
waiting:
	for {
		select {
		case frame := <-frames:
			if frame.Type == protocol.TypeRunEvents {
				t.Fatal("resent unacknowledged batch; slow persistence floods the heartbeat queue")
			}
			if frame.Type == protocol.TypeHeartbeat {
				heartbeats++
			}
		case <-wait.C:
			break waiting
		}
	}
	if heartbeats == 0 {
		t.Fatal("heartbeat blocked behind event ACK")
	}
	var batch protocol.RunEventsPayload
	json.Unmarshal(first.Payload, &batch)
	ws.WriteJSON(serverEnvelope(first, "connection", protocol.TypeRunEventsAck, "conversation", "run", protocol.RunEventsAckPayload{PersistedThroughSeq: batch.Events[len(batch.Events)-1].Seq}))
	deadline = time.After(3 * time.Second)
	for {
		select {
		case frame := <-frames:
			if frame.Type != protocol.TypeRunEvents {
				continue
			}
			json.Unmarshal(frame.Payload, &batch)
			if len(batch.Events) != 1 || batch.Events[0].Seq != 2 {
				t.Fatalf("wrong next batch: %+v", batch)
			}
			return
		case <-deadline:
			t.Fatal("ACK did not release next batch")
		}
	}
}
