package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type StorageObject struct {
	Id          string         `db:"id"`
	Provider    string         `db:"provider"`
	Bucket      string         `db:"bucket"`
	ObjectKey   string         `db:"object_key"`
	Region      sql.NullString `db:"region"`
	ContentType sql.NullString `db:"content_type"`
	SizeBytes   sql.NullInt64  `db:"size_bytes"`
	Checksum    sql.NullString `db:"checksum"`
	Status      string         `db:"status"`
	CreatedAt   time.Time      `db:"created_at"`
	UpdatedAt   time.Time      `db:"updated_at"`
	CreatedBy   sql.NullString `db:"created_by"`
	UpdatedBy   sql.NullString `db:"updated_by"`
	DeletedAt   sql.NullTime   `db:"deleted_at"`
	Extra       string         `db:"extra"`
}

type StorageObjectsModel interface {
	Insert(ctx context.Context, data *StorageObject) error
	FindOne(ctx context.Context, id string) (*StorageObject, error)
	FindOneByBucketKey(ctx context.Context, bucket, objectKey string) (*StorageObject, error)
	FindActiveByBucketKeyPrefix(ctx context.Context, bucket, objectKeyPrefix string) ([]*StorageObject, error)
	FindDraftBefore(ctx context.Context, before time.Time, limit int) ([]*StorageObject, error)
	CountDraftsByCreatorAndExtraKey(ctx context.Context, createdBy, extraKey string, createdAfter time.Time) (int, error)
	MarkDeleted(ctx context.Context, id string) error
	UpdateStatus(ctx context.Context, id, status string) error
}

// StorageDraftCleaner is an optional capability so existing model consumers
// keep their contract. Cleanup never falls back to an unlocked deletion.
type StorageDraftCleaner interface {
	CleanupDraft(context.Context, string, time.Time, func(context.Context, string) error) (bool, error)
}

type defaultStorageObjectsModel struct {
	conn  sqlx.SqlConn
	table string
}

func NewStorageObjectsModel(conn sqlx.SqlConn) StorageObjectsModel {
	return &defaultStorageObjectsModel{conn: conn, table: `"public"."storage_objects"`}
}

func (m *defaultStorageObjectsModel) Insert(ctx context.Context, data *StorageObject) error {
	if data == nil {
		return fmt.Errorf("storage object is required")
	}
	query := fmt.Sprintf(`insert into %s
		(id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_by, updated_by, deleted_at, extra)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		on conflict (bucket, object_key) do update set
		  content_type = excluded.content_type,
		  size_bytes = excluded.size_bytes,
		  checksum = excluded.checksum,
		  status = excluded.status,
		  updated_at = now(),
		  updated_by = excluded.updated_by,
		  extra = excluded.extra
		returning id`, m.table)
	// Write back the actual id (may differ from data.Id on conflict).
	return m.conn.QueryRowCtx(ctx, &data.Id, query,
		data.Id,
		data.Provider,
		data.Bucket,
		data.ObjectKey,
		data.Region,
		data.ContentType,
		data.SizeBytes,
		data.Checksum,
		firstNonEmptyStorageStatus(data.Status),
		data.CreatedBy,
		data.UpdatedBy,
		data.DeletedAt,
		firstNonEmptyJSON(data.Extra),
	)
}

func (m *defaultStorageObjectsModel) FindOne(ctx context.Context, id string) (*StorageObject, error) {
	query := fmt.Sprintf(`select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_at, updated_at, created_by, updated_by, deleted_at, extra from %s where id = $1 limit 1`, m.table)
	var row StorageObject
	err := m.conn.QueryRowCtx(ctx, &row, query, strings.TrimSpace(id))
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *defaultStorageObjectsModel) FindOneByBucketKey(ctx context.Context, bucket, objectKey string) (*StorageObject, error) {
	query := fmt.Sprintf(`select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_at, updated_at, created_by, updated_by, deleted_at, extra from %s where bucket = $1 and object_key = $2 limit 1`, m.table)
	var row StorageObject
	err := m.conn.QueryRowCtx(ctx, &row, query, strings.TrimSpace(bucket), strings.TrimSpace(objectKey))
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *defaultStorageObjectsModel) FindActiveByBucketKeyPrefix(ctx context.Context, bucket, objectKeyPrefix string) ([]*StorageObject, error) {
	prefix := strings.TrimSpace(objectKeyPrefix)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	query := fmt.Sprintf(`select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_at, updated_at, created_by, updated_by, deleted_at, extra
		from %s
		where bucket = $1 and object_key like $2 and status = 'ACTIVE' and deleted_at is null
		order by object_key asc`, m.table)
	var rows []*StorageObject
	err := m.conn.QueryRowsCtx(ctx, &rows, query, strings.TrimSpace(bucket), prefix+"%")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *defaultStorageObjectsModel) FindDraftBefore(ctx context.Context, before time.Time, limit int) ([]*StorageObject, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	query := fmt.Sprintf(`select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_at, updated_at, created_by, updated_by, deleted_at, extra from %s where lower(status) = 'draft' and deleted_at is null and created_at < $1 order by created_at asc limit $2`, m.table)
	var rows []*StorageObject
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, before.UTC(), limit); err != nil {
		return nil, err
	}
	return rows, nil
}

// CountDraftsByCreatorAndExtraKey 统计某人名下、带指定 extra 顶层键、且在 createdAfter
// 之后创建的未删除 DRAFT 数量。按 extra 键过滤是为了让不同业务的 DRAFT 配额互不挤占
// （Agent 直传与动态区附件都用 DRAFT 状态，混在一起算会互相限流）。
func (m *defaultStorageObjectsModel) CountDraftsByCreatorAndExtraKey(ctx context.Context, createdBy, extraKey string, createdAfter time.Time) (int, error) {
	createdBy = strings.TrimSpace(createdBy)
	extraKey = strings.TrimSpace(extraKey)
	if createdBy == "" || extraKey == "" {
		return 0, nil
	}
	query := fmt.Sprintf(`select count(1) from %s
		where lower(status) = 'draft' and deleted_at is null
		  and created_by = $1 and created_at >= $2
		  and (extra::jsonb -> $3) is not null`, m.table)
	var total int
	if err := m.conn.QueryRowCtx(ctx, &total, query, createdBy, createdAfter.UTC(), extraKey); err != nil {
		return 0, err
	}
	return total, nil
}

func (m *defaultStorageObjectsModel) MarkDeleted(ctx context.Context, id string) error {
	query := fmt.Sprintf(`update %s set deleted_at = now(), updated_at = now() where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, strings.TrimSpace(id))
	return err
}

func (m *defaultStorageObjectsModel) CleanupDraft(ctx context.Context, id string, before time.Time, remove func(context.Context, string) error) (bool, error) {
	if remove == nil {
		return false, fmt.Errorf("storage draft cleanup requires object deleter")
	}
	removed := false
	err := m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		query := fmt.Sprintf(`select id, provider, bucket, object_key, region, content_type, size_bytes, checksum, status, created_at, updated_at, created_by, updated_by, deleted_at, extra from %s where id = $1 for update`, m.table)
		var row StorageObject
		if err := session.QueryRowCtx(ctx, &row, query, strings.TrimSpace(id)); err != nil {
			if err == sqlx.ErrNotFound {
				return nil
			}
			return err
		}
		// Binding also locks this row before making it ACTIVE. A stale listing
		// is only a candidate; the locked state is the deletion authority.
		if row.DeletedAt.Valid || !strings.EqualFold(strings.TrimSpace(row.Status), "DRAFT") || !row.CreatedAt.Before(before) {
			return nil
		}
		if err := remove(ctx, row.ObjectKey); err != nil {
			return err
		}
		query = fmt.Sprintf(`update %s set deleted_at = now(), updated_at = now() where id = $1 and deleted_at is null`, m.table)
		if _, err := session.ExecCtx(ctx, query, row.Id); err != nil {
			return err
		}
		removed = true
		return nil
	})
	return removed && err == nil, err
}

func (m *defaultStorageObjectsModel) UpdateStatus(ctx context.Context, id, status string) error {
	query := fmt.Sprintf(`update %s set status = $2, updated_at = now() where id = $1`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, strings.TrimSpace(id), strings.TrimSpace(status))
	return err
}

func firstNonEmptyStorageStatus(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "ACTIVE"
	}
	return value
}

func firstNonEmptyJSON(value string) string {
	if strings.TrimSpace(value) == "" {
		return "{}"
	}
	return value
}
