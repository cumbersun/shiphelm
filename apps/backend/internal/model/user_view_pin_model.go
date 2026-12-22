package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	QueryViewPinsModel interface {
		Insert(ctx context.Context, pin *QueryViewPin) error
		DeleteByViewID(ctx context.Context, userID, viewID string) error
		ListPinnedViews(ctx context.Context, userID string) ([]*QueryViewPinWithView, error)
		Exists(ctx context.Context, userID, viewID string) (bool, error)
	}

	defaultQueryViewPinsModel struct {
		conn  sqlx.SqlConn
		table string
	}

	QueryViewPin struct {
		Id        string    `db:"id"`
		UserId    string    `db:"user_id"`
		ViewId    string    `db:"view_id"`
		PinnedAt  time.Time `db:"pinned_at"`
		CreatedAt time.Time `db:"created_at"`
	}

	// QueryViewPinWithView 置顶记录及其关联的视图信息。
	QueryViewPinWithView struct {
		ViewId    string
		PinnedAt  time.Time
		CreatedAt time.Time
	}
)

func NewQueryViewPinsModel(conn sqlx.SqlConn) QueryViewPinsModel {
	return &defaultQueryViewPinsModel{
		conn:  conn,
		table: `"public"."user_view_pins"`,
	}
}

func (m *defaultQueryViewPinsModel) Insert(ctx context.Context, pin *QueryViewPin) error {
	query := fmt.Sprintf(`insert into %s (
		id, user_id, view_id, pinned_at, created_at
	) values ($1, $2, $3, $4, $5)
	on conflict (user_id, view_id) do nothing`, m.table)
	_, err := m.conn.ExecCtx(
		ctx,
		query,
		pin.Id,
		strings.TrimSpace(pin.UserId),
		strings.TrimSpace(pin.ViewId),
		pin.PinnedAt,
		pin.CreatedAt,
	)
	return err
}

func (m *defaultQueryViewPinsModel) DeleteByViewID(ctx context.Context, userID, viewID string) error {
	query := fmt.Sprintf(`delete from %s where user_id = $1 and view_id = $2`, m.table)
	_, err := m.conn.ExecCtx(
		ctx,
		query,
		strings.TrimSpace(userID),
		strings.TrimSpace(viewID),
	)
	return err
}

func (m *defaultQueryViewPinsModel) Exists(ctx context.Context, userID, viewID string) (bool, error) {
	query := fmt.Sprintf(`select exists(select 1 from %s where user_id = $1 and view_id = $2)`, m.table)
	var exists bool
	if err := m.conn.QueryRowCtx(ctx, &exists, query, strings.TrimSpace(userID), strings.TrimSpace(viewID)); err != nil {
		return false, err
	}
	return exists, nil
}

func (m *defaultQueryViewPinsModel) ListPinnedViews(ctx context.Context, userID string) ([]*QueryViewPinWithView, error) {
	query := fmt.Sprintf(`select uvp.view_id, uvp.pinned_at, uvp.created_at
	from %s uvp
	join query_views qv on qv.id = uvp.view_id and qv.deleted_at is null
	where uvp.user_id = $1
	order by uvp.pinned_at desc`, m.table)
	var rows []*QueryViewPinWithView
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, strings.TrimSpace(userID)); err != nil {
		return nil, err
	}
	return rows, nil
}
