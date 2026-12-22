package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ ProjectRelationsModel = (*customProjectRelationsModel)(nil)

type (
	ProjectRelationsModel interface {
		FindRelatedIDs(ctx context.Context, projectID string) ([]string, error)
		UpsertRelations(ctx context.Context, projectID string, targetIDs []string) error
	}

	customProjectRelationsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewProjectRelationsModel(conn sqlx.SqlConn) ProjectRelationsModel {
	return &customProjectRelationsModel{
		conn:  conn,
		table: "project_relations",
	}
}

// FindRelatedIDs returns all project IDs related to the given project (excluding itself).
func (m *customProjectRelationsModel) FindRelatedIDs(ctx context.Context, projectID string) ([]string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return []string{}, nil
	}
	query := fmt.Sprintf(`
		SELECT CASE WHEN project_id = $1 THEN target_id ELSE project_id END
		FROM %s
		WHERE (project_id = $1 OR target_id = $1) AND deleted_at IS NULL
	`, m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, projectID); err != nil {
		return nil, err
	}
	return ids, nil
}

// UpsertRelations performs a full replacement of related project IDs.
// It soft-deletes removed relations, restores previously-deleted ones, and creates new rows.
func (m *customProjectRelationsModel) UpsertRelations(ctx context.Context, projectID string, targetIDs []string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}
	desired := make([]string, 0, len(targetIDs))
	seen := map[string]struct{}{}
	for _, id := range targetIDs {
		id = strings.TrimSpace(id)
		if id == "" || id == projectID {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		desired = append(desired, id)
	}

	type relRow struct {
		ID         string
		ProjectID  string
		TargetID   string
		DeletedAt  sql.NullTime
		CreatedBy  sql.NullString
		CreatedAt  sql.NullTime
		RelationType pq.StringArray
	}

	var rows []relRow
	listQuery := fmt.Sprintf(`
		SELECT id, project_id, target_id, deleted_at, created_by, created_at, relation_type
		FROM %s WHERE project_id = $1 ORDER BY created_at
	`, m.table)
	if err := m.conn.QueryRowsCtx(ctx, &rows, listQuery, projectID); err != nil {
		return err
	}

	activeByTag := map[string]relRow{}
	deletedByTag := map[string]relRow{}
	for _, row := range rows {
		if !row.DeletedAt.Valid {
			activeByTag[row.TargetID] = row
			continue
		}
		prev, ok := deletedByTag[row.TargetID]
		if !ok || row.CreatedAt.Valid && row.CreatedAt.Time.After(prev.CreatedAt.Time) {
			deletedByTag[row.TargetID] = row
		}
	}

	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		now := sql.NullTime{Valid: true}

		// Soft-delete removed relations
		for targetID, row := range activeByTag {
			if _, keep := seen[targetID]; keep {
				continue
			}
			delQuery := fmt.Sprintf("UPDATE %s SET deleted_at = $1 WHERE id = $2", m.table)
			if _, err := session.ExecCtx(ctx, delQuery, now, row.ID); err != nil {
				return err
			}
		}

		// Restore or create relations
		for _, targetID := range desired {
			if _, ok := activeByTag[targetID]; ok {
				continue
			}
			if old, ok := deletedByTag[targetID]; ok {
				restoreQuery := fmt.Sprintf("UPDATE %s SET deleted_at = $1 WHERE id = $2", m.table)
				var nullTime sql.NullTime
				if _, err := session.ExecCtx(ctx, restoreQuery, nullTime, old.ID); err != nil {
					return err
				}
				continue
			}
			insertQuery := fmt.Sprintf(`
				INSERT INTO %s (id, project_id, target_id, relation_type, created_by, created_at)
				VALUES ($1, $2, $3, $4, $5, $6)
			`, m.table)
			if _, err := session.ExecCtx(ctx, insertQuery,
				uuid.NewString(), projectID, targetID, pq.StringArray{}, sql.NullString{}, now); err != nil {
				return err
			}
		}
		return nil
	})
}
