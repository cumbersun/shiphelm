package localconversation

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestChunkedResultStorageIntegration(t *testing.T) {
	for _, useMongo := range []bool{false, true} {
		name := "postgres"
		if useMongo {
			name = "mongo"
		}
		t.Run(name, func(t *testing.T) {
			db := integrationStorageDB(t)
			var store EventStore
			if useMongo {
				store = integrationEventStore(t)
			}
			repo := NewRepository(db, store).(*sqlRepository)
			ctx := context.Background()
			user, conv, gateway, run, msg, boot := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			must := func(q string, args ...any) {
				t.Helper()
				if err := db.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			must(`INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash) VALUES(?,?,'darwin','arm64','test')`, gateway, user)
			must(`INSERT INTO local_conversations(id,user_id,title) VALUES(?,?,'large result')`, conv, user)
			must(`INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES(?,?,'user','hello')`, msg, conv)
			must(`INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,gateway_id,provider,prompt_snapshot,status,accepted_boot_id,started_at) VALUES(?,?,?,?,?,'codex','hello','running',?,now())`, run, conv, user, msg, gateway, boot)
			answer := strings.Repeat("中文🙂\n\"<&>", 110000)
			data, _ := json.Marshal(map[string]any{"final_text": answer, "exit_code": 0})
			events, err := protocol.ExpandTerminal(protocol.RunEvent{Seq: 1, ExecutionBootID: boot, EventType: protocol.EventLifecycle, Name: protocol.EventRunCompleted, Data: data, EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}})
			if err != nil {
				t.Fatal(err)
			}
			last := events[len(events)-1]
			// No finish or ACK across missing chunks.
			if _, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{last}); err == nil {
				t.Fatal("accepted missing result")
			}
			for _, event := range events[:len(events)-1] {
				ack, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{event})
				if err != nil || ack.PersistedThroughSeq != event.Seq || ack.Status != RunRunning {
					t.Fatalf("chunk ack: %v %v", ack, err)
				}
			}
			// A fresh repository uses only durable chunks, and rejects tampering.
			repo = NewRepository(db, store).(*sqlRepository)
			var fields map[string]json.RawMessage
			json.Unmarshal(last.Data, &fields)
			var ref protocol.FinalTextRef
			json.Unmarshal(fields["final_text_ref"], &ref)
			ref.SHA256 = strings.Repeat("0", 64)
			fields["final_text_ref"], _ = json.Marshal(ref)
			bad := last
			bad.Data, _ = json.Marshal(fields)
			if _, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{bad}); err == nil {
				t.Fatal("accepted corrupted result")
			}
			// PG failure after Mongo writes remains replayable without losing the result.
			must(`CREATE FUNCTION fail_result() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected result failure'; END $$`)
			must(`CREATE TRIGGER fail_result BEFORE INSERT ON local_conversation_messages FOR EACH ROW WHEN (NEW.role='assistant') EXECUTE FUNCTION fail_result()`)
			if _, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{last}); err == nil {
				t.Fatal("acknowledged rolled-back result")
			}
			var before Run
			db.First(&before, "id=?", run)
			if before.Status != RunRunning || before.PersistedThroughSeq != last.Seq-1 {
				t.Fatal("partial terminal commit")
			}
			must(`DROP TRIGGER fail_result ON local_conversation_messages`)
			for i := 0; i < 2; i++ {
				ack, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{last})
				if err != nil || ack.Status != RunCompleted || ack.PersistedThroughSeq != last.Seq {
					t.Fatalf("final ack: %v %v", ack, err)
				}
			}
			var saved Run
			db.First(&saved, "id=?", run)
			var messages []Message
			db.Where("run_id=? AND role='assistant'", run).Find(&messages)
			if saved.FinalText == nil || *saved.FinalText != answer || len(messages) != 1 || messages[0].Content != answer {
				t.Fatal("final history differs or duplicated")
			}
		})
	}
}
