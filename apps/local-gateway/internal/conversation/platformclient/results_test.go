package platformclient

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestResultOutboxReconnectCapabilityAndPoisonIsolation(t *testing.T) {
	for _, supported := range []bool{false, true} {
		t.Run(fmt.Sprint(supported), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "outbox.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, id := range []string{"poison", "rejected", "large", "small"} {
				_, err := db.AcceptDispatch(ctx, store.DispatchRecord{RunID: id, ConversationID: id, DispatchVersion: 1, ExecutionBootID: "boot", Provider: "codex", PayloadSHA256: make([]byte, 32)})
				if err != nil {
					t.Fatal(err)
				}
			}
			poison, _ := json.Marshal(map[string]string{"output": strings.Repeat("x", 600000)})
			db.AppendEvent(ctx, "poison", protocol.EventToolResult, protocol.EventToolResultCompleted, poison, time.Now())
			db.AppendEvent(ctx, "rejected", protocol.EventToolResult, protocol.EventToolResultCompleted, []byte(`{"output":"rejected by server"}`), time.Now())
			answer := strings.Repeat("中文🙂\"<&>\n", 70000)
			data, _ := json.Marshal(map[string]any{"final_text": answer, "exit_code": 0})
			if _, err := db.Complete(ctx, "large", store.StateCompleted, protocol.EventRunCompleted, data, time.Now()); err != nil {
				t.Fatal(err)
			}
			// Ordinary text equal to a protocol field name must remain compatible with old backends.
			if _, err := db.AppendEvent(ctx, "small", protocol.EventText, protocol.EventTextDelta, []byte(`{"text":"final_text_ref"}`), time.Now()); err != nil {
				t.Fatal(err)
			}
			db.Complete(ctx, "small", store.StateCompleted, protocol.EventRunCompleted, []byte(`{"final_text":"final_text_ref"}`), time.Now())
			var mu sync.Mutex
			watermarks := map[string]int64{}
			received := map[int64]protocol.RunEvent{}
			disconnected := false
			completed := make(chan struct{}, 1)
			fail := make(chan error, 8)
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
				ack := protocol.HelloAckPayload{HeartbeatIntervalMS: 100, ConnectionTimeoutMS: 60000}
				if supported {
					ack.Capabilities = []string{protocol.CapabilityResultChunks}
				}
				mu.Lock()
				for _, id := range []string{"poison", "rejected", "large", "small"} {
					ack.RunReconcile = append(ack.RunReconcile, protocol.RunReconcile{RunID: id, PersistedThroughSeq: watermarks[id]})
				}
				mu.Unlock()
				ws.WriteJSON(serverEnvelope(hello, "connection", protocol.TypeHelloAck, "", "", ack))
				for {
					var frame protocol.Envelope
					if ws.ReadJSON(&frame) != nil {
						return
					}
					if frame.Type != protocol.TypeRunEvents {
						continue
					}
					var batch protocol.RunEventsPayload
					if err := json.Unmarshal(frame.Payload, &batch); err != nil {
						fail <- err
						return
					}
					if err := protocol.ValidateRunEvents(batch.Events); err != nil {
						fail <- err
						return
					}
					if frame.RunID == "poison" || (!supported && frame.RunID == "large") {
						fail <- fmt.Errorf("sent unsupported/oversized event %s", frame.RunID)
						return
					}
					if frame.RunID == "rejected" {
						ws.WriteJSON(serverEnvelope(frame, "connection", protocol.TypeProtocolError, frame.ConversationID, frame.RunID, protocol.ProtocolErrorPayload{Code: protocol.ErrInvalidPayload, Message: "injected storage failure", Retryable: true}))
						continue
					}
					mu.Lock()
					for _, event := range batch.Events {
						if frame.RunID == "large" {
							received[event.Seq] = event
						}
						watermarks[frame.RunID] = event.Seq
					}
					through := watermarks[frame.RunID]
					// Simulate disconnect AFTER durable remote commit but BEFORE the ACK reaches Gateway.
					if supported && frame.RunID == "large" && !disconnected {
						disconnected = true
						mu.Unlock()
						return
					}
					mu.Unlock()
					if err := ws.WriteJSON(serverEnvelope(frame, "connection", protocol.TypeRunEventsAck, frame.ConversationID, frame.RunID, protocol.RunEventsAckPayload{PersistedThroughSeq: through})); err != nil {
						return
					}
					if frame.RunID == "small" {
						select {
						case completed <- struct{}{}:
						default:
						}
					}
				}
			}))
			defer server.Close()
			client, err := New(Config{BackendURL: server.URL, BootID: "boot", Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "token"}, Logf: t.Logf}, db, integrationExecutor{durable: db})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for ctx.Err() == nil {
					_ = client.connect(ctx)
				}
			}()
			defer func() { cancel(); <-done }()
			select {
			case err := <-fail:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal("outbox stalled")
			case <-completed:
			}
			if supported {
				mu.Lock()
				var text strings.Builder
				for seq := int64(1); seq <= watermarks["large"]; seq++ {
					event := received[seq]
					if event.Name == protocol.EventResultChunk {
						var c protocol.ResultChunk
						json.Unmarshal(event.Data, &c)
						text.WriteString(c.Content)
					}
				}
				mu.Unlock()
				if text.String() != answer {
					t.Fatal("reconnection lost result")
				}
			}
			pending, _ := db.PendingOutbox(ctx, "poison", 0, 100)
			if len(pending) != 1 {
				t.Fatal("poison original lost")
			}
			if !supported {
				pending, _ = db.PendingOutbox(ctx, "large", 0, 100)
				if len(pending) < 2 {
					t.Fatal("old server discarded new result")
				}
			}
		})
	}
}
