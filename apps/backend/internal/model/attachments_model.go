package model

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	AttachmentsModel interface {
		Insert(ctx context.Context, data *Attachments) (sql.Result, error)
		FindOne(ctx context.Context, id string) (*Attachments, error)
		Delete(ctx context.Context, id string) error
		FindByEntity(ctx context.Context, entityType, entityId string, offset, limit int) ([]*Attachments, int64, error)
		CountByEntity(ctx context.Context, entityType, entityId string) (int64, error)
	}

	Attachments struct {
		Id         string    `db:"id"`
		EntityType string    `db:"entity_type"`
		EntityId   string    `db:"entity_id"`
		FileUrl    string    `db:"file_url"`
		FileName   string    `db:"file_name"`
		CreatedAt  time.Time `db:"created_at"`
	}

	defaultAttachmentsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewAttachmentsModel(conn sqlx.SqlConn) AttachmentsModel {
	return &defaultAttachmentsModel{
		conn:  conn,
		table: `"public"."attachments"`,
	}
}

func (m *defaultAttachmentsModel) Insert(ctx context.Context, data *Attachments) (sql.Result, error) {
	query := fmt.Sprintf("insert into %s (id, entity_type, entity_id, file_url, file_name, created_at) values ($1, $2, $3, $4, $5, $6)", m.table)
	return m.conn.ExecCtx(ctx, query, data.Id, data.EntityType, data.EntityId, data.FileUrl, data.FileName, data.CreatedAt)
}

func (m *defaultAttachmentsModel) FindOne(ctx context.Context, id string) (*Attachments, error) {
	query := fmt.Sprintf("select id, entity_type, entity_id, file_url, file_name, created_at from %s where id = $1 limit 1", m.table)
	var row Attachments
	if err := m.conn.QueryRowCtx(ctx, &row, query, id); err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *defaultAttachmentsModel) Delete(ctx context.Context, id string) error {
	query := fmt.Sprintf("delete from %s where id = $1", m.table)
	_, err := m.conn.ExecCtx(ctx, query, id)
	return err
}

func (m *defaultAttachmentsModel) FindByEntity(ctx context.Context, entityType, entityId string, offset, limit int) ([]*Attachments, int64, error) {
	query := fmt.Sprintf("select id, entity_type, entity_id, file_url, file_name, created_at from %s where entity_type = $1 and entity_id = $2 order by created_at desc limit $3 offset $4", m.table)
	countQuery := fmt.Sprintf("select count(*) from %s where entity_type = $1 and entity_id = $2", m.table)

	var total int64
	if err := m.conn.QueryRowCtx(ctx, &total, countQuery, entityType, entityId); err != nil {
		return nil, 0, err
	}

	var rows []*Attachments
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, entityType, entityId, limit, offset); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (m *defaultAttachmentsModel) CountByEntity(ctx context.Context, entityType, entityId string) (int64, error) {
	query := fmt.Sprintf("select count(*) from %s where entity_type = $1 and entity_id = $2", m.table)
	var count int64
	if err := m.conn.QueryRowCtx(ctx, &count, query, entityType, entityId); err != nil {
		return 0, err
	}
	return count, nil
}
