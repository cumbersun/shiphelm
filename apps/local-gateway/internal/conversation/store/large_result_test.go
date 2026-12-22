package store

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLargeTerminalIsDurableBoundedAndLossless(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "result.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.AcceptDispatch(ctx, DispatchRecord{RunID: "large", ConversationID: "c", DispatchVersion: 1, ExecutionBootID: "boot", Provider: "codex", PayloadSHA256: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	answer := strings.Repeat("中🙂\"\n<&>", 150000)
	data, _ := json.Marshal(map[string]any{"final_text": answer, "exit_code": 0})
	_, err = db.Complete(ctx, "large", StateCompleted, protocol.EventRunCompleted, data, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Complete(ctx, "large", StateCompleted, protocol.EventRunCompleted, data, time.Now()); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var after int64
	var text strings.Builder
	terminalCount := 0
	for {
		events, err := db.PendingOutbox(ctx, "large", after, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) == 0 {
			break
		}
		for _, e := range events {
			if err := protocol.ValidateRunEvents([]protocol.RunEvent{e}); err != nil {
				t.Fatal("unuploadable event", err)
			}
			var fields map[string]json.RawMessage
			json.Unmarshal(e.Data, &fields)
			if string(e.Name) == "result.chunk" {
				var chunk struct {
					Content string `json:"content"`
				}
				json.Unmarshal(e.Data, &chunk)
				text.WriteString(chunk.Content)
			}
			if e.Name == protocol.EventRunCompleted {
				terminalCount++
				if len(fields["final_text_ref"]) == 0 {
					t.Fatal("missing final reference")
				}
			}
			after = e.Seq
		}
	}
	if text.String() != answer || terminalCount != 1 {
		t.Fatalf("result lost or duplicated: %d/%d, terminals=%d", text.Len(), len(answer), terminalCount)
	}
}

func TestLegacyOversizedTerminalRecoveryRequiresRemoteFenceAndKeepsOriginal(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.AcceptDispatch(ctx, DispatchRecord{RunID: "legacy", ConversationID: "c", DispatchVersion: 1, ExecutionBootID: "boot", Provider: "codex", PayloadSHA256: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"final_text": strings.Repeat("legacy", 200000), "exit_code": 0})
	// Simulate v1 durable terminal without going through the new Complete path.
	_, err = db.AppendEvent(ctx, "legacy", protocol.EventLifecycle, protocol.EventRunCompleted, data, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	db.db.ExecContext(ctx, `UPDATE local_runs SET local_state='completed' WHERE run_id='legacy'`)
	if err := db.RecoverOversizedTerminal(ctx, "legacy", 1); err == nil {
		t.Fatal("rewrote without confirmed prefix")
	}
	if err := db.RecoverOversizedTerminal(ctx, "legacy", 0); err != nil {
		t.Fatal(err)
	}
	var original []byte
	var seq int64
	if err := db.db.QueryRowContext(ctx, `SELECT seq,payload_json FROM oversized_result_archive WHERE run_id='legacy'`).Scan(&seq, &original); err != nil {
		t.Fatal(err)
	}
	if seq != 1 || string(original) != string(data) {
		t.Fatal("lost original")
	}
	events, err := db.PendingOutbox(ctx, "legacy", 0, 100)
	if err != nil || len(events) < 2 {
		t.Fatal("missing recovery", err)
	}
	for _, event := range events {
		if err := protocol.ValidateRunEvents([]protocol.RunEvent{event}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecoverOversizedTerminal(ctx, "legacy", 0); err == nil {
		t.Fatal("rewrote uploadable chunks")
	}
}
