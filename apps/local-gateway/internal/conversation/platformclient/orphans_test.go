package platformclient

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestOrphanHandshakeRetriesUntilExplicitTerminalConfirmation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	durable, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	if _, err := durable.AcceptDispatch(ctx, store.DispatchRecord{RunID: "run", ConversationID: "conversation", DispatchVersion: 1, PayloadSHA256: []byte("hash"), ExecutionBootID: "old-boot", Provider: "codex"}); err != nil {
		t.Fatal(err)
	}
	orphan := protocol.OrphanedRun{RunID: "run", ExecutionBootID: "old-boot", Reason: "orphan_process_group_reaped"}
	if err := durable.RecordOrphan(ctx, orphan); err != nil {
		t.Fatal(err)
	}
	upgrader := websocket.Upgrader{Subprotocols: []string{subprotocol}}
	for _, scenario := range []struct {
		status      string
		wantReports int
	}{{"", 1}, {"running", 1}, {"interrupted", 1}, {"", 0}} {
		t.Run(fmt.Sprintf("%s_%d", scenario.status, scenario.wantReports), func(t *testing.T) {
			observed := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					observed <- err
					return
				}
				defer conn.Close()
				var hello protocol.Envelope
				if err := conn.ReadJSON(&hello); err != nil {
					observed <- err
					return
				}
				var payload protocol.HelloPayload
				if err := json.Unmarshal(hello.Payload, &payload); err != nil {
					observed <- err
					return
				}
				if len(payload.OrphanedRuns) != scenario.wantReports || (scenario.wantReports == 1 && payload.OrphanedRuns[0] != orphan) {
					observed <- fmt.Errorf("wrong reports: %+v", payload.OrphanedRuns)
					return
				}
				ack := protocol.HelloAckPayload{HeartbeatIntervalMS: 5000, ConnectionTimeoutMS: 60000}
				if scenario.status != "" {
					ack.RunReconcile = []protocol.RunReconcile{{RunID: "run", PlatformStatus: scenario.status}}
				}
				if err := conn.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeHelloAck, "", "", ack)); err != nil {
					observed <- err
					return
				}
				var capability protocol.Envelope
				observed <- conn.ReadJSON(&capability) // Sent only after applying the ACK.
			}))
			defer server.Close()
			client, err := New(Config{BackendURL: server.URL, Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "fixture"}}, durable, integrationExecutor{durable: durable})
			if err != nil {
				t.Fatal(err)
			}
			_ = client.connect(ctx)
			if err := <-observed; err != nil {
				t.Fatal(err)
			}
		})
	}
}
