package browserws

import (
	"context"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stopRecorder struct{ calls chan string }

func (s stopRecorder) Stop(_ context.Context, id, by string) error { s.calls <- id; return nil }
func TestBrowserStopIsScopedToSubscribedRun(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "stop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.AcceptDispatch(context.Background(), store.DispatchRecord{RunID: "run", ConversationID: "conversation", Provider: "codex", DispatchVersion: 1, ExecutionBootID: "boot", PayloadSHA256: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	recorder := stopRecorder{make(chan string, 2)}
	h := New(db, []string{"http://localhost:5173"})
	h.Stopper = recorder
	server := httptest.NewServer(h)
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Origin": []string{"http://localhost:5173"}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	ws.WriteJSON(map[string]any{"type": "run.subscribe", "payload": map[string]any{"run_id": "run"}})
	for _, id := range []string{"other", "run"} {
		ws.WriteJSON(map[string]any{"type": "run.stop", "request_id": id, "payload": map[string]any{"run_id": id}})
		var frame struct {
			Type string `json:"type"`
		}
		if err := ws.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		want := "error"
		if id == "run" {
			want = "run.stop_ack"
		}
		if frame.Type != want {
			t.Fatalf("got %s want %s", frame.Type, want)
		}
	}
	select {
	case id := <-recorder.calls:
		if id != "run" {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("stop not called")
	}
	select {
	case id := <-recorder.calls:
		t.Fatalf("unexpected stop %s", id)
	default:
	}
}

func TestBrowserDirectSubscribeWithoutToken(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "direct.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.AcceptDispatch(ctx, store.DispatchRecord{RunID: "run", ConversationID: "conversation", Provider: "codex", DispatchVersion: 1, ExecutionBootID: "boot", PayloadSHA256: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	appendText := func() {
		t.Helper()
		if _, err := db.AppendEvent(ctx, "run", protocol.EventText, protocol.EventTextDelta, []byte(`{"content":"hello"}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	appendText()
	server := httptest.NewServer(New(db, []string{"http://localhost:5173"}))
	defer server.Close()
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")
	dial := func() *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Origin": []string{"http://localhost:5173"}})
		if err != nil {
			t.Fatal(err)
		}
		ws.SetReadDeadline(time.Now().Add(2 * time.Second))
		return ws
	}
	subscribe := func(ws *websocket.Conn, after int64) {
		t.Helper()
		if err := ws.WriteJSON(map[string]any{"type": "run.subscribe", "payload": map[string]any{"run_id": "run", "after_seq": after}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(ws *websocket.Conn, want string, seq int64) {
		t.Helper()
		var frame struct {
			Type    string `json:"type"`
			Payload struct {
				Seq int64 `json:"seq"`
			} `json:"payload"`
		}
		if err := ws.ReadJSON(&frame); err != nil || frame.Type != want || (seq > 0 && frame.Payload.Seq != seq) {
			t.Fatalf("frame=%+v error=%v", frame, err)
		}
	}
	ws := dial()
	defer ws.Close()
	subscribe(ws, 0)
	read(ws, "run.event", 1)
	appendText()
	read(ws, "run.event", 2)
	ws.Close()
	// Closing a browser does not stop the local Run or prevent new durable events.
	appendText()
	resumed := dial()
	defer resumed.Close()
	subscribe(resumed, 2)
	read(resumed, "run.event", 3)
	if err := db.Ack(ctx, "run", 3); err != nil {
		t.Fatal(err)
	}
	gap := dial()
	defer gap.Close()
	subscribe(gap, 0)
	read(gap, "history_gap", 0)
	invalid := dial()
	defer invalid.Close()
	invalid.WriteJSON(map[string]any{"type": "run.subscribe", "payload": map[string]any{"run_id": "run", "after_seq": -1}})
	read(invalid, "error", 0)
}

func TestBrowserStrictOriginAndLoopback(t *testing.T) {
	for _, tc := range []struct {
		name, origin, remote string
		allow                []string
		want                 int
	}{
		{"allowed", "http://localhost:5173", "127.0.0.1:1234", []string{"http://localhost:5173"}, 204},
		{"wrong origin", "https://evil.example", "127.0.0.1:1234", []string{"http://localhost:5173"}, 403},
		{"missing origin", "", "127.0.0.1:1234", []string{"http://localhost:5173"}, 403},
		{"wildcard", "https://example.com", "127.0.0.1:1234", []string{"*"}, 403},
		{"non loopback", "https://example.com", "192.0.2.1:1234", []string{"https://example.com"}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1/api/execution/v1/ws", nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			New(nil, tc.allow).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d", rec.Code)
			}
		})
	}
	server := httptest.NewServer(New(nil, []string{"https://example.com"}))
	defer server.Close()
	ws, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Origin": []string{"https://evil.example"}})
	if err == nil {
		ws.Close()
		t.Fatal("untrusted websocket accepted")
	}
	if response == nil || response.StatusCode != 403 {
		t.Fatalf("wrong rejection: %v", response)
	}
}

func TestDirectStopDoesNotRequireHistorySubscription(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(fmt.Sprint(terminal), func(t *testing.T) {
			ctx := context.Background()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "stop.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			_, err = db.AcceptDispatch(ctx, store.DispatchRecord{RunID: "run", ConversationID: "conversation", Provider: "codex", DispatchVersion: 1, ExecutionBootID: "boot", PayloadSHA256: make([]byte, 32)})
			if err != nil {
				t.Fatal(err)
			}
			if terminal {
				_, err = db.Complete(ctx, "run", store.StateCompleted, protocol.EventRunCompleted, []byte(`{"final_text":"done"}`), time.Now())
				if err != nil {
					t.Fatal(err)
				}
			}
			recorder := stopRecorder{make(chan string, 1)}
			h := New(db, []string{"http://localhost:5173"})
			h.Stopper = recorder
			server := httptest.NewServer(h)
			defer server.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Origin": []string{"http://localhost:5173"}})
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			ws.SetReadDeadline(time.Now().Add(time.Second))
			ws.WriteJSON(map[string]any{"type": "run.stop", "request_id": "stop", "payload": map[string]any{"run_id": "run"}})
			var frame struct {
				Type    string `json:"type"`
				Payload struct {
					LocalState string `json:"local_state"`
				} `json:"payload"`
			}
			if err = ws.ReadJSON(&frame); err != nil {
				t.Fatal(err)
			}
			if frame.Type != "run.stop_ack" {
				t.Fatalf("direct stop rejected: %+v", frame)
			}
			if terminal {
				if frame.Payload.LocalState != "completed" {
					t.Fatalf("lost terminal state: %+v", frame)
				}
				select {
				case <-recorder.calls:
					t.Fatal("attempted to stop completed process")
				default:
				}
			} else {
				select {
				case <-recorder.calls:
				default:
					t.Fatal("stop not delivered")
				}
			}
		})
	}
}
