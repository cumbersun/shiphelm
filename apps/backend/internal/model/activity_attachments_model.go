package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type ActivityAttachment struct {
	ID              string         `db:"id"`
	ItemType        string         `db:"item_type"`
	ItemID          string         `db:"item_id"`
	StorageObjectID sql.NullString `db:"storage_object_id"`
	FileName        string         `db:"file_name"`
	FileURL         string         `db:"file_url"`
	FileSize        int64          `db:"file_size"`
	ContentType     string         `db:"content_type"`
	ObjectKey       string         `db:"object_key"`
	CreatedAt       time.Time      `db:"created_at"`
	CreatedBy       string         `db:"created_by"`
}

type ActivityAttachmentsModel interface {
	Insert(ctx context.Context, data *ActivityAttachment) error
	FindByItem(ctx context.Context, itemType, itemID string) ([]*ActivityAttachment, error)
	FindByItems(ctx context.Context, itemType string, itemIDs []string) ([]*ActivityAttachment, error)
	FindByID(ctx context.Context, id string) (*ActivityAttachment, error)
}

type defaultActivityAttachmentsModel struct {
	conn  sqlx.SqlConn
	table string
}

func NewActivityAttachmentsModel(conn sqlx.SqlConn) ActivityAttachmentsModel {
	return &defaultActivityAttachmentsModel{conn: conn, table: `"public"."activity_attachments"`}
}

// activityAttachmentSelect casts uuid columns to text so V019 (item_id uuid)
// and the backend migration (item_id text) both scan into string fields.
const activityAttachmentSelect = `aa.id::text as id, aa.item_type, aa.item_id::text as item_id, aa.storage_object_id::text as storage_object_id, aa.file_name, aa.file_url, aa.file_size, aa.content_type, aa.created_at, aa.created_by::text as created_by, coalesce(so.object_key, '') as object_key`

func (m *defaultActivityAttachmentsModel) attachmentQuery(where, order string) string {
	return fmt.Sprintf(`select %s from %s aa left join "public"."storage_objects" so on so.id = aa.storage_object_id and so.deleted_at is null where %s %s`, activityAttachmentSelect, m.table, where, order)
}

func (m *defaultActivityAttachmentsModel) Insert(ctx context.Context, data *ActivityAttachment) error {
	if data == nil || strings.TrimSpace(data.ID) == "" {
		return fmt.Errorf("activity attachment is required")
	}
	query := fmt.Sprintf(`insert into %s (id, item_type, item_id, storage_object_id, file_name, file_url, file_size, content_type, created_at, created_by) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, data.ID, data.ItemType, data.ItemID, nullableString(data.StorageObjectID), data.FileName, data.FileURL, data.FileSize, data.ContentType, data.CreatedAt, data.CreatedBy)
	return err
}

func (m *defaultActivityAttachmentsModel) FindByItem(ctx context.Context, itemType, itemID string) ([]*ActivityAttachment, error) {
	query := m.attachmentQuery(`aa.item_type = $1 and aa.item_id::text = $2 and aa.deleted_at is null`, `order by aa.created_at asc`)
	var rows []*ActivityAttachment
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, strings.TrimSpace(itemType), strings.TrimSpace(itemID)); err != nil {
		if errors.Is(err, sqlx.ErrNotFound) {
			return []*ActivityAttachment{}, nil
		}
		return nil, err
	}
	if rows == nil {
		return []*ActivityAttachment{}, nil
	}
	return rows, nil
}

func (m *defaultActivityAttachmentsModel) FindByItems(ctx context.Context, itemType string, itemIDs []string) ([]*ActivityAttachment, error) {
	itemType = strings.TrimSpace(itemType)
	itemIDs = uniqueNonBlankActivityAttachmentItemIDs(itemIDs)
	if itemType == "" || len(itemIDs) == 0 {
		return []*ActivityAttachment{}, nil
	}
	query := m.attachmentQuery(`aa.item_type = $1 and aa.item_id::text = any($2::text[]) and aa.deleted_at is null`, `order by aa.item_id::text asc, aa.created_at asc`)
	var rows []*ActivityAttachment
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, itemType, pq.Array(itemIDs)); err != nil {
		if errors.Is(err, sqlx.ErrNotFound) {
			return []*ActivityAttachment{}, nil
		}
		return nil, err
	}
	if rows == nil {
		return []*ActivityAttachment{}, nil
	}
	return rows, nil
}

func (m *defaultActivityAttachmentsModel) FindByID(ctx context.Context, id string) (*ActivityAttachment, error) {
	query := m.attachmentQuery(`aa.id::text = $1 and aa.deleted_at is null`, ``)
	var row ActivityAttachment
	err := m.conn.QueryRowCtx(ctx, &row, query, strings.TrimSpace(id))
	switch {
	case err == nil:
		return &row, nil
	case errors.Is(err, sqlx.ErrNotFound):
		return nil, sqlx.ErrNotFound
	default:
		return nil, err
	}
}

func uniqueNonBlankActivityAttachmentItemIDs(ids []string) []string {
	unique := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := unique[id]; exists {
			continue
		}
		unique[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func nullableString(value sql.NullString) any {
	if value.Valid && strings.TrimSpace(value.String) != "" {
		return value.String
	}
	return nil
}
