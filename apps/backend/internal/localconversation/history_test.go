package localconversation

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
	"time"
)

func TestHistoryCursorRoundTripAndValidation(t *testing.T) {
	run := Run{ID: "00000000-0000-0000-0000-000000000001", CreatedAt: time.Now().UTC()}
	encoded := encodeHistoryCursor(run)
	got, err := decodeHistoryCursor(encoded)
	if err != nil || got.ID != run.ID || !got.CreatedAt.Equal(run.CreatedAt) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{"not cursor", "e30", "WyJhIiwiYiJd"} {
		if _, err := decodeHistoryCursor(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestRunSummaryOmitsLargeRequestSnapshots(t *testing.T) {
	repo, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectQuery(`SELECT r.id,.*r.persisted_through_seq.*r.final_text FROM local_conversation_runs r`).WithArgs("run", "owner", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "persisted_through_seq"}).AddRow("run", "running", 50))
	run, err := repo.(*sqlRepository).GetRunSummary(context.Background(), "owner", "run")
	if err != nil || run.PersistedThroughSeq != 50 || len(run.AgentSnapshot) != 0 || run.PromptSnapshot != "" {
		t.Fatalf("%+v %v", run, err)
	}
}
