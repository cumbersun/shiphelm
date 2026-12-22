package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	ViewSpacesModel interface {
		BatchReplace(ctx context.Context, viewID string, spaceIDs []string) error
		FindByViewID(ctx context.Context, viewID string) ([]string, error)
		DeleteByViewID(ctx context.Context, viewID string) error
	}

	defaultViewSpacesModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewViewSpacesModel(conn sqlx.SqlConn) ViewSpacesModel {
	return &defaultViewSpacesModel{
		conn:  conn,
		table: `"public"."view_spaces"`,
	}
}

func (m *defaultViewSpacesModel) BatchReplace(ctx context.Context, viewID string, spaceIDs []string) error {
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return fmt.Errorf("viewID is required")
	}
	// 先清理旧数据
	if err := m.DeleteByViewID(ctx, viewID); err != nil {
		return err
	}
	// 过滤空值
	cleanIDs := make([]string, 0, len(spaceIDs))
	for _, id := range spaceIDs {
		if id = strings.TrimSpace(id); id != "" {
			cleanIDs = append(cleanIDs, id)
		}
	}
	if len(cleanIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	// 批量插入
	var queryBuilder strings.Builder
	queryBuilder.WriteString(`INSERT INTO ` + m.table + ` (view_id, space_id, created_at) VALUES `)
	args := make([]any, 0, len(cleanIDs)*3)
	placeholder := 1
	for i, spaceID := range cleanIDs {
		if i > 0 {
			queryBuilder.WriteString(",")
		}
		queryBuilder.WriteString(fmt.Sprintf("($%d, $%d, $%d)", placeholder, placeholder+1, placeholder+2))
		args = append(args, viewID, spaceID, now)
		placeholder += 3
	}
	_, err := m.conn.ExecCtx(ctx, queryBuilder.String(), args...)
	return err
}

func (m *defaultViewSpacesModel) FindByViewID(ctx context.Context, viewID string) ([]string, error) {
	query := `SELECT space_id::text FROM ` + m.table + ` WHERE view_id = $1`
	var spaceIDs []string
	err := m.conn.QueryRowsCtx(ctx, &spaceIDs, query, strings.TrimSpace(viewID))
	if err != nil {
		if err == sqlx.ErrNotFound {
			return []string{}, nil
		}
		return nil, err
	}
	return spaceIDs, nil
}

func (m *defaultViewSpacesModel) DeleteByViewID(ctx context.Context, viewID string) error {
	query := `DELETE FROM ` + m.table + ` WHERE view_id = $1`
	_, err := m.conn.ExecCtx(ctx, query, strings.TrimSpace(viewID))
	return err
}

// FindByViewIDs is an optional bulk capability; existing model implementations remain compatible.
func (m *defaultViewSpacesModel) FindByViewIDs(ctx context.Context, ids []string) (map[string][]string, error) {
	out := make(map[string][]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	marks := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		marks[i] = fmt.Sprintf("$%d", i+1)
	}
	var rows []struct {
		ViewID  string `db:"view_id"`
		SpaceID string `db:"space_id"`
	}
	err := m.conn.QueryRowsCtx(ctx, &rows, `SELECT view_id::text,space_id::text FROM `+m.table+` WHERE view_id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil && err != sqlx.ErrNotFound {
		return nil, err
	}
	for _, row := range rows {
		out[row.ViewID] = append(out[row.ViewID], row.SpaceID)
	}
	return out, nil
}
