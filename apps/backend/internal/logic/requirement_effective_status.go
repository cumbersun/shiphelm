package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/svc"
)

// loadEffectiveRequirementStatuses shares the filter/group expression. One
// query serves all requested rows, and errors must not silently restore stale status.
func loadEffectiveRequirementStatuses(ctx context.Context, svcCtx *svc.ServiceContext, ids []string) (map[string]string, error) {
	return loadRequirementStatusLabels(ctx, svcCtx, ids, false)
}

// Completion events snapshot the label shown on the detail page, including
// the effective node's title when its template has no status text.
func loadRequirementActivityStatusLabel(ctx context.Context, svcCtx *svc.ServiceContext, id string) (string, error) {
	labels, err := loadRequirementStatusLabels(ctx, svcCtx, []string{id}, true)
	return labels[id], err
}

func loadRequirementStatusLabels(ctx context.Context, svcCtx *svc.ServiceContext, ids []string, fallbackToNodeTitle bool) (map[string]string, error) {
	result := map[string]string{}
	if len(ids) == 0 {
		return result, nil
	}
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		// Model-only callers have no SQL projection source; preserve their existing fallback.
		return result, nil
	}
	resolved, err := (queryrequirement.CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		return nil, err
	}
	columns := resolved.Expression + " AS status_text"
	if fallbackToNodeTitle {
		columns += ", rn_visible.title AS node_title"
	}
	query := "SELECT r.id, " + columns + " FROM requirements r"
	for _, join := range resolved.Joins {
		query += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
	}
	query += " WHERE r.id IN ? AND r.deleted_at IS NULL"
	var rows []struct {
		ID         string
		StatusText string
		NodeTitle  string
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(query, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		text := row.StatusText
		if text == "completed" {
			text = "已完成"
		} else if text == "terminated" {
			text = "已终止"
		} else if text == "suspended" {
			text = "挂起"
		} else if fallbackToNodeTitle && strings.TrimSpace(text) == "" {
			text = strings.TrimSpace(row.NodeTitle)
		}
		result[row.ID] = text
	}
	return result, nil
}
