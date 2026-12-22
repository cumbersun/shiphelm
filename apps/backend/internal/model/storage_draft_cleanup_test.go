package model

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type lockedStorageDraftCleaner interface {
	CleanupDraft(context.Context, string, time.Time, func(context.Context, string) error) (bool, error)
}

func TestStorageDraftCleanupRechecksLockedState(t *testing.T) {
	for _, test := range []struct {
		name, status string
		deleted      bool
		deleteErr    error
	}{
		{"old draft", "DRAFT", true, nil}, {"activated after listing", "ACTIVE", false, nil}, {"lowercase legacy draft", "draft", true, nil}, {"object store failure", "DRAFT", false, errors.New("S3 unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			cleaner, ok := NewStorageObjectsModel(sqlx.NewSqlConnFromDB(db)).(lockedStorageDraftCleaner)
			if !ok {
				t.Fatal("storage cleanup has no transaction-bound recheck")
			}
			before := time.Now().UTC()
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)select .* from "public"\."storage_objects" where id = \$1 for update`).WithArgs("object").WillReturnRows(sqlmock.NewRows([]string{"id", "provider", "bucket", "object_key", "region", "content_type", "size_bytes", "checksum", "status", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra"}).AddRow("object", "s3", "bucket", "actual-key", nil, "text/plain", 1, nil, test.status, before.Add(-time.Hour), before, nil, nil, nil, "{}"))
			if test.deleted {
				mock.ExpectExec(regexp.QuoteMeta(`update "public"."storage_objects" set deleted_at = now(), updated_at = now() where id = $1 and deleted_at is null`)).WithArgs("object").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if test.deleteErr != nil {
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}
			calls := 0
			deleted, err := cleaner.CleanupDraft(context.Background(), "object", before, func(_ context.Context, key string) error {
				calls++
				if key != "actual-key" {
					t.Fatalf("stale object key: %s", key)
				}
				return test.deleteErr
			})
			if deleted != test.deleted || !errors.Is(err, test.deleteErr) {
				t.Fatalf("deleted=%v err=%v", deleted, err)
			}
			wantCalls := 1
			if test.status == "ACTIVE" {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatalf("object deletion calls=%d", calls)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
