package repo

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestContextSyncPublishRepositoryClaimAckAndRetry(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewContextSyncPublishRepository(db)
	now := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	eventID := "10000000-0000-4000-8000-000000000001"
	occurredAt := now
	failedAt := now.Add(5 * time.Second)
	mock.ExpectExec(`(?s)INSERT INTO context_sync_publish_jobs.*ON CONFLICT \(object_type, object_id\) DO UPDATE.*generation = context_sync_publish_jobs\.generation \+ 1`).
		WithArgs("task_artifact", "artifact-1", eventID, occurredAt, failedAt, "*errors.errorString").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.StoreFailed(context.Background(), "task_artifact", "artifact-1", eventID, occurredAt, failedAt, "*errors.errorString"); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)WITH candidates AS \(.*FOR UPDATE SKIP LOCKED.*UPDATE context_sync_publish_jobs AS jobs.*RETURNING jobs\.object_type.*jobs\.event_id.*jobs\.occurred_at`).
		WithArgs(25, 60).
		WillReturnRows(sqlmock.NewRows([]string{"object_type", "object_id", "event_id", "occurred_at", "generation", "attempts", "updated_at"}).
			AddRow("task_artifact", "artifact-1", eventID, occurredAt, int64(3), 2, now))
	jobs, err := store.Claim(context.Background(), 25, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ObjectID != "artifact-1" || jobs[0].EventID != eventID ||
		!jobs[0].OccurredAt.Equal(occurredAt) || jobs[0].Generation != 3 || jobs[0].Attempts != 2 {
		t.Fatalf("jobs=%+v", jobs)
	}

	job := jobs[0]
	mock.ExpectExec(regexp.QuoteMeta(`
DELETE FROM context_sync_publish_jobs
WHERE object_type = $1 AND object_id = $2 AND event_id = $3::uuid
  AND generation = $4 AND status = 'PROCESSING'`)).
		WithArgs(job.ObjectType, job.ObjectID, job.EventID, job.Generation).
		WillReturnResult(sqlmock.NewResult(0, 1))
	acked, err := store.Acknowledge(context.Background(), job)
	if err != nil || !acked {
		t.Fatalf("acked=%v err=%v", acked, err)
	}

	retryAt := now.Add(time.Minute)
	mock.ExpectExec(`(?s)UPDATE context_sync_publish_jobs.*SET status = 'PENDING'.*last_error_code = \$2.*WHERE object_type = \$3 AND object_id = \$4 AND event_id = \$5::uuid.*generation = \$6`).
		WithArgs(retryAt, "*errors.errorString", job.ObjectType, job.ObjectID, job.EventID, job.Generation).
		WillReturnResult(sqlmock.NewResult(0, 1))
	retried, err := store.Retry(context.Background(), job, retryAt, "*errors.errorString")
	if err != nil || !retried {
		t.Fatalf("retried=%v err=%v", retried, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextSyncPublishRepositoryStoresActivityAttachmentAsTaskArtifactAlias(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewContextSyncPublishRepository(db)
	now := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	eventID := "10000000-0000-4000-8000-000000000009"
	mock.ExpectExec(`(?s)INSERT INTO context_sync_publish_jobs.*ON CONFLICT \(object_type, object_id\) DO UPDATE`).
		WithArgs("task_artifact", "activity_attachment:attachment-1", eventID, now, now.Add(time.Minute), "KAFKA_UNAVAILABLE").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.StoreFailed(context.Background(), "activity_attachment", "attachment-1", eventID, now, now.Add(time.Minute), "KAFKA_UNAVAILABLE"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextSyncPublishRepositoryCheckReady(t *testing.T) {
	tests := []struct {
		name                                                         string
		table, columns, primaryKey, eventIndex, dueIndex, privileges bool
		triggerCount                                                 int
		wantErr                                                      bool
	}{
		{name: "ready", table: true, columns: true, primaryKey: true, eventIndex: true, dueIndex: true, privileges: true},
		{name: "table missing", columns: true, primaryKey: true, eventIndex: true, dueIndex: true, privileges: true, wantErr: true},
		{name: "columns incompatible", table: true, primaryKey: true, eventIndex: true, dueIndex: true, privileges: true, wantErr: true},
		{name: "primary key missing", table: true, columns: true, eventIndex: true, dueIndex: true, privileges: true, wantErr: true},
		{name: "event index missing", table: true, columns: true, primaryKey: true, dueIndex: true, privileges: true, wantErr: true},
		{name: "due index missing", table: true, columns: true, primaryKey: true, eventIndex: true, privileges: true, wantErr: true},
		{name: "privileges missing", table: true, columns: true, primaryKey: true, eventIndex: true, dueIndex: true, wantErr: true},
		{name: "legacy trigger remains", table: true, columns: true, primaryKey: true, eventIndex: true, dueIndex: true, privileges: true, triggerCount: 1, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			store := NewContextSyncPublishRepository(db)
			mock.ExpectQuery(`(?s)WITH required_columns.*to_regclass\('public\.context_sync_publish_jobs'\).*information_schema\.columns.*has_table_privilege.*pg_trigger`).
				WillReturnRows(sqlmock.NewRows([]string{"table_exists", "columns_ready", "primary_key_ready", "event_id_index_ready", "due_index_ready", "has_privileges", "legacy_trigger_count"}).
					AddRow(test.table, test.columns, test.primaryKey, test.eventIndex, test.dueIndex, test.privileges, test.triggerCount))
			err = store.CheckReady(context.Background())
			if (err != nil) != test.wantErr {
				t.Fatalf("CheckReady() error=%v wantErr=%v", err, test.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestContextSyncKafkaFailureMigrationCreatesFirstReleaseSchemaOnly(t *testing.T) {
	data, err := os.ReadFile("../../sql/migrations/add_context_sync_kafka_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(data)
	for _, marker := range []string{
		"BEGIN;",
		"CREATE TABLE IF NOT EXISTS public.context_sync_publish_jobs",
		"event_id        UUID",
		"occurred_at     TIMESTAMPTZ",
		"uq_context_sync_publish_jobs_event_id",
		"idx_context_sync_publish_jobs_due",
		"'task_artifact'",
		"'requirement_asset'",
		"written only when asynchronous delivery",
		"COMMIT;",
	} {
		if !strings.Contains(sql, marker) {
			t.Fatalf("migration missing %q", marker)
		}
	}
	if strings.Contains(sql, "CREATE TRIGGER") {
		t.Fatal("failure-only migration must not create Context sync triggers")
	}
	for _, forbidden := range []string{
		"ALTER TABLE public.context_sync_publish_jobs",
		"UPDATE public.context_sync_publish_jobs",
		"DROP TRIGGER",
		"DROP FUNCTION",
		"DROP INDEX",
	} {
		if strings.Contains(sql, forbidden) {
			t.Fatalf("first-release migration must not contain %q", forbidden)
		}
	}
}
