package logic

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	reqsource "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/types"
)

// Enrich only the already-authorized, paginated projection. The same native
// resolver is used by aggregate statistics; phase codes are a different axis.
func (l *AgentMCPLogic) enrichAgentRequirementWorkflowStatus(items []types.AgentRequirementListItem) error {
	if len(items) == 0 {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("workflow status projection database unavailable")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	resolved, err := (reqsource.CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		return err
	}
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements r").Where("r.id IN ? AND r.deleted_at IS NULL", ids)
	for _, join := range resolved.Joins {
		query = query.Joins(join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On)
	}
	var rows []struct {
		ID             string
		WorkflowStatus string
	}
	if err := query.Select("r.id,COALESCE(" + resolved.Expression + ",'') AS workflow_status").Scan(&rows).Error; err != nil {
		return err
	}
	values := make(map[string]string, len(rows))
	for _, row := range rows {
		if _, exists := values[row.ID]; exists {
			return fmt.Errorf("%w: workflow status does not resolve uniquely", ErrAgentBusinessRule)
		}
		values[row.ID] = row.WorkflowStatus
	}
	for i := range items {
		value, exists := values[items[i].ID]
		if !exists {
			return ErrObjectVersionConflict
		}
		items[i].WorkflowStatus = &value
	}
	return nil
}
