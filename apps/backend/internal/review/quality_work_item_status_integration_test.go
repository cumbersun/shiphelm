package review

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQualityReviewWorkItemStatusIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TEMP TABLE work_items (
		id uuid PRIMARY KEY, work_item_type varchar NOT NULL, status varchar NOT NULL,
		started_at timestamptz, completed_at timestamptz, updated_at timestamptz, deleted_at timestamptz
	) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}

	type state struct {
		status                      string
		started, completed, updated time.Time
	}
	seed := func(t *testing.T, kind string, initial state, deletedAt *time.Time) string {
		t.Helper()
		id := uuid.NewString()
		if err := tx.Exec(`INSERT INTO work_items VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, kind, initial.status,
			sql.NullTime{Time: initial.started, Valid: !initial.started.IsZero()},
			sql.NullTime{Time: initial.completed, Valid: !initial.completed.IsZero()},
			sql.NullTime{Time: initial.updated, Valid: !initial.updated.IsZero()}, deletedAt).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	checkSync := func(t *testing.T, id, status string, now time.Time, wantRows int64, want state) {
		t.Helper()
		result := tx.Exec(QualityReviewWorkItemStatusUpdateSQL, status, status, now, status, now, now, id)
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		if result.RowsAffected != wantRows {
			t.Errorf("sync %s affected %d rows, want %d", status, result.RowsAffected, wantRows)
		}
		var gotStatus string
		var started, completed, updated sql.NullTime
		if err := tx.Raw(`SELECT status, started_at, completed_at, updated_at FROM work_items WHERE id = ?`, id).
			Row().Scan(&gotStatus, &started, &completed, &updated); err != nil {
			t.Fatal(err)
		}
		if gotStatus != want.status {
			t.Errorf("status = %q, want %q", gotStatus, want.status)
		}
		for _, field := range []struct {
			name string
			got  sql.NullTime
			want time.Time
		}{
			{"started_at", started, want.started},
			{"completed_at", completed, want.completed},
			{"updated_at", updated, want.updated},
		} {
			want := "NULL"
			if !field.want.IsZero() {
				want = field.want.Format(time.RFC3339Nano)
			}
			got := "NULL"
			if field.got.Valid {
				got = field.got.Time.UTC().Format(time.RFC3339Nano)
			}
			if got != want {
				t.Errorf("%s = %s, want %s", field.name, got, want)
			}
		}
	}

	created := time.Date(2026, 11, 18, 21, 0, 0, 123456000, time.UTC)
	start := created.Add(time.Minute)
	finish := start.Add(time.Minute)
	now := finish.Add(time.Minute)
	var unset time.Time

	t.Run("completed_repeat_preserves_all_timestamps", func(t *testing.T) {
		completed := state{"completed", start, finish, finish.Add(time.Second)}
		id := seed(t, "review", completed, nil)
		checkSync(t, id, "completed", now, 0, completed)
		checkSync(t, id, "completed", now.Add(time.Second), 0, completed)
	})

	t.Run("lifecycle_and_repeat_in_each_state", func(t *testing.T) {
		pending := state{"pending", unset, unset, created}
		id := seed(t, "review", pending, nil)
		checkSync(t, id, "pending", start, 0, pending)
		inProgress := state{"in_progress", start, unset, start}
		checkSync(t, id, "in_progress", start, 1, inProgress)
		checkSync(t, id, "in_progress", finish, 0, inProgress)
		checkSync(t, id, "completed", finish, 1, state{"completed", start, finish, finish})
		reset := state{"pending", unset, unset, now}
		checkSync(t, id, "pending", now, 1, reset)
		checkSync(t, id, "pending", now.Add(time.Second), 0, reset)
		// An automatic pass can complete directly after a reset.
		recomplete := now.Add(time.Minute)
		checkSync(t, id, "completed", recomplete, 1, state{"completed", recomplete, recomplete, recomplete})
	})

	for _, tc := range []struct {
		name string
		from state
		want state
	}{
		{"repair_missing_start_without_moving_completion", state{"completed", unset, finish, finish}, state{"completed", now, finish, now}},
		{"repair_missing_completion", state{"completed", start, unset, finish}, state{"completed", start, now, now}},
		{"repair_both_missing_timestamps", state{"completed", unset, unset, finish}, state{"completed", now, now, now}},
		{"repair_missing_update", state{"completed", start, finish, unset}, state{"completed", start, finish, now}},
		{"repair_in_progress_timestamps", state{"in_progress", unset, finish, finish}, state{"in_progress", now, unset, now}},
		{"repair_pending_timestamps", state{"pending", start, finish, finish}, state{"pending", unset, unset, now}},
		{"new_completion_replaces_stale_timestamp", state{"in_progress", start, finish, finish}, state{"completed", start, now, now}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := seed(t, "review", tc.from, nil)
			checkSync(t, id, tc.want.status, now, 1, tc.want)
			checkSync(t, id, tc.want.status, now.Add(time.Second), 0, tc.want)
		})
	}

	t.Run("ignores_non_review_and_soft_deleted_rows", func(t *testing.T) {
		initial := state{"in_progress", start, unset, start}
		for _, id := range []string{seed(t, "requirement", initial, nil), seed(t, "review", initial, &finish)} {
			checkSync(t, id, "completed", now, 0, initial)
		}
	})
}
