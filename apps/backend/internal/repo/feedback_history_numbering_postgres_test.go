package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackHistoryDisplayVersionPostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database", err)
	}
	if err := db.Exec(`CREATE TEMP TABLE feedback_node_submissions (id UUID PRIMARY KEY, feedback_id UUID, module_key TEXT, action TEXT, submitted_by UUID, submitted_at TIMESTAMPTZ, cycle_no INT, node_attempt INT, submitted_version BIGINT, snapshot JSONB, operation_id UUID)`).Error; err != nil {
		t.Fatal(err)
	}
	id, other := uuid.NewString(), uuid.NewString()
	insert := func(ticket string, version int64) {
		// The derived display field must never become a persisted column or write.
		row := FeedbackSubmissionRecord{ID: uuid.NewString(), FeedbackID: ticket, ModuleKey: "confirmation", Action: "confirm_pass", SubmittedBy: uuid.NewString(), SubmittedAt: time.Now(), CycleNo: 1, NodeAttempt: 1, SubmittedVersion: version, Snapshot: JSONBytes(`{}`), OperationID: uuid.NewString()}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []int64{9, 14, 17, 23} {
		insert(id, v)
	}
	insert(other, 1)
	insert(other, 2)
	r := NewFeedbackRepository(db)
	first, err := r.Submissions(context.Background(), id, 0, "", 2)
	if err != nil || len(first) != 2 {
		t.Fatal(first, err)
	}
	if first[0].SubmittedVersion != 23 || first[0].DisplayVersion != 4 || first[1].SubmittedVersion != 17 || first[1].DisplayVersion != 3 {
		t.Fatalf("non-contiguous or cross-ticket numbering: %+v", first)
	}
	// New snapshots must not renumber the older page or reset numbering at cursor.
	insert(id, 24)
	second, err := r.Submissions(context.Background(), id, first[1].SubmittedVersion, first[1].ID, 2)
	if err != nil || len(second) != 2 {
		t.Fatal(second, err)
	}
	if second[0].SubmittedVersion != 14 || second[0].DisplayVersion != 2 || second[1].SubmittedVersion != 9 || second[1].DisplayVersion != 1 {
		t.Fatalf("cursor reset numbering: %+v", second)
	}
	latest, err := r.Submissions(context.Background(), id, 0, "", 2)
	if err != nil || len(latest) != 2 || latest[0].DisplayVersion != 5 || latest[1].DisplayVersion != 4 {
		t.Fatal(latest, err)
	}
	empty, err := r.Submissions(context.Background(), uuid.NewString(), 0, "", 2)
	if err != nil || len(empty) != 0 {
		t.Fatal(empty, err)
	}
}
