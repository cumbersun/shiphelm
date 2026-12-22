package model

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestActivityAttachmentsFindByItemsBatchesDistinctItemIDs(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	attachments := NewActivityAttachmentsModel(sqlx.NewSqlConnFromDB(db))
	query := `select aa.id::text as id, aa.item_type, aa.item_id::text as item_id, aa.storage_object_id::text as storage_object_id, aa.file_name, aa.file_url, aa.file_size, aa.content_type, aa.created_at, aa.created_by::text as created_by, coalesce(so.object_key, '') as object_key from "public"."activity_attachments" aa left join "public"."storage_objects" so on so.id = aa.storage_object_id and so.deleted_at is null where aa.item_type = $1 and aa.item_id::text = any($2::text[]) and aa.deleted_at is null order by aa.item_id::text asc, aa.created_at asc`
	createdAt := time.Unix(10, 0).UTC()
	mock.ExpectQuery(regexp.QuoteMeta(query)).
		WithArgs("comment", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "item_type", "item_id", "storage_object_id", "file_name", "file_url", "file_size", "content_type", "created_at", "created_by", "object_key"}).
			AddRow("attachment-1", "comment", "comment-1", nil, "first.txt", "", 12, "text/plain", createdAt, "user-1", "").
			AddRow("attachment-2", "comment", "comment-2", nil, "second.txt", "", 34, "text/plain", createdAt, "user-1", ""))

	rows, err := attachments.FindByItems(context.Background(), " comment ", []string{"comment-1", "", "comment-2", "comment-1"})
	if err != nil {
		t.Fatalf("FindByItems() error = %v", err)
	}
	if len(rows) != 2 || rows[0].ItemID != "comment-1" || rows[1].ItemID != "comment-2" {
		t.Fatalf("FindByItems() = %#v, want both attachment rows", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActivityAttachmentsFindByItemsSkipsEmptyInput(t *testing.T) {
	attachments := NewActivityAttachmentsModel(nil)

	rows, err := attachments.FindByItems(context.Background(), "comment", []string{"", "  "})
	if err != nil {
		t.Fatalf("FindByItems() error = %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("FindByItems() = %#v, want no rows", rows)
	}
}
