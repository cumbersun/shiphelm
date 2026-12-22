package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
)

type fakeEventStore struct {
	calls   int
	err     error
	rows    []StoredEvent
	through int64
}

func (f *fakeEventStore) Append(_ context.Context, run Run, events []protocol.RunEvent) error {
	f.calls++
	return f.err
}
func (f *fakeEventStore) Read(_ context.Context, _ string, _ int64, through int64, _ int) ([]StoredEvent, error) {
	f.through = through
	return f.rows, f.err
}

func TestMongoPersistenceNeverACKsPartialCommit(t *testing.T) {
	for _, stage := range []string{"mongo", "postgres", "commit", "success", "gap", "boot"} {
		t.Run(stage, func(t *testing.T) {
			base, mock, cleanup := newRepositoryMock(t)
			defer cleanup()
			store := &fakeEventStore{}
			repo := NewRepository(base.(*sqlRepository).db, store)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "conversation_id", "status", "persisted_through_seq", "accepted_boot_id"}).AddRow("r", "c", "running", 1, "boot"))
			seq := int64(2)
			boot := "boot"
			if stage == "gap" {
				seq = 3
			}
			if stage == "boot" {
				boot = "other"
			}
			if stage == "mongo" {
				store.err = errors.New("mongo unavailable")
			}
			if stage == "postgres" {
				mock.ExpectExec(`UPDATE "local_conversation_runs"`).WillReturnError(errors.New("PG unavailable"))
			}
			if stage == "commit" || stage == "success" {
				mock.ExpectExec(`UPDATE "local_conversation_runs"`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if stage == "success" {
				mock.ExpectCommit()
			} else if stage == "commit" {
				mock.ExpectCommit().WillReturnError(errors.New("commit lost"))
			} else {
				mock.ExpectRollback()
			}
			ack, err := repo.PersistEventBatch(context.Background(), "g", "r", []protocol.RunEvent{{Seq: seq, ExecutionBootID: boot, EventType: protocol.EventText, Name: protocol.EventTextDelta, EmittedAt: protocol.RFC3339Time{Time: time.Now()}, Data: json.RawMessage(`{"content":"hello"}`)}})
			if stage == "success" {
				if err != nil || ack.PersistedThroughSeq != 2 {
					t.Fatalf("ack=%+v err=%v", ack, err)
				}
			} else if err == nil || ack.PersistedThroughSeq != 0 {
				t.Fatalf("must not acknowledge failed commit: %+v %v", ack, err)
			}
			if (stage == "gap" || stage == "boot") && store.calls != 0 {
				t.Fatal("invalid batch reached Mongo")
			}
		})
	}
}
func TestEventReadScopesOwnerAndCommittedWatermark(t *testing.T) {
	base, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	store := &fakeEventStore{rows: []StoredEvent{{RunID: "r", Seq: 2}}}
	repo := NewRepository(base.(*sqlRepository).db, store)
	mock.ExpectQuery(`SELECT r\.\* FROM local_conversation_runs r`).WithArgs("r", "owner", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "persisted_through_seq"}).AddRow("r", 2))
	rows, err := repo.ListEvents(context.Background(), "owner", "r", 1, 50)
	if err != nil || len(rows) != 1 || store.through != 2 {
		t.Fatalf("rows=%v through=%d err=%v", rows, store.through, err)
	}
}
