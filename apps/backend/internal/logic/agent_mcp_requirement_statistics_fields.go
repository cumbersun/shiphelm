package logic

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
)

// Expose only registered capabilities, never SQL expressions or entity rows.
func agentRequirementStatisticsFields() []types.AgentStatisticsField {
	resource, _ := getQueryResource("requirement")
	result := []types.AgentStatisticsField{}
	for _, field := range resource.Fields {
		if !field.Capability.Filterable && !field.Capability.Groupable {
			continue
		}
		out := types.AgentStatisticsField{Key: field.Key, Label: field.Label, DataType: string(field.DataType), Filterable: field.Capability.Filterable, Groupable: field.Capability.Groupable}
		for _, op := range field.Capability.Operators {
			out.Operators = append(out.Operators, string(op.Operator))
		}
		result = append(result, out)
		if field.Key == "current_visible_node" {
			alias := out
			alias.Key, alias.Label = "workflow_status", "当前流程状态（group_by别名；筛选用workflow_statuses）"
			alias.Filterable, alias.Operators = false, nil
			result = append(result, alias)
		}
	}
	result = append(result, types.AgentStatisticsField{Key: "entered_workflow_status", Label: "时间范围内进入过的流程状态（配合 entered_stages）", DataType: "enum", Groupable: true})
	return result
}

func agentStatisticsFilter(input types.AgentRequirementStatisticsFilter, depth int, count *int) (QueryFilterNode, error) {
	*count++
	if depth > 6 || *count > 100 {
		return QueryFilterNode{}, fmt.Errorf("%w: filter exceeds 6 levels or 100 nodes", ErrAgentValidation)
	}
	result := QueryFilterNode{Logic: input.Logic, Field: input.Field, Operator: input.Operator, Value: input.Value}
	if len(input.Children) > 0 {
		result.Logic = strings.ToUpper(strings.TrimSpace(input.Logic))
		if input.Field != "" || input.Operator != "" || input.Value != nil || (result.Logic != "AND" && result.Logic != "OR") {
			return result, fmt.Errorf("%w: filter group requires AND/OR and children only", ErrAgentValidation)
		}
		for _, child := range input.Children {
			v, err := agentStatisticsFilter(child, depth+1, count)
			if err != nil {
				return result, err
			}
			result.Children = append(result.Children, v)
		}
	} else if strings.TrimSpace(input.Field) == "" || strings.TrimSpace(input.Operator) == "" || input.Logic != "" {
		return result, fmt.Errorf("%w: filter leaf requires field and operator", ErrAgentValidation)
	}
	return result, nil
}

func agentStatisticsStage(value string) string {
	switch value {
	case "已完成", "DONE", "done":
		return "completed"
	case "已终止", "TERMINATED":
		return "terminated"
	}
	return requirementstatus.Normalize(value)
}

// Use the event's occurredAt, not outbox retry time or the requirement's updated_at.
// Outbox stores the transition command in PostgreSQL even before Mongo delivery.
// Never reconstruct a historical entry from today's node/template or latest row timestamp.
func agentStatisticsEnteredStageSQL() string {
	stage := func(expr string) string {
		return "(CASE " + expr + " WHEN '已完成' THEN 'completed' WHEN 'DONE' THEN 'completed' WHEN 'done' THEN 'completed' WHEN '已终止' THEN 'terminated' WHEN 'TERMINATED' THEN 'terminated' ELSE " + requirementstatus.SQL(expr) + " END)"
	}
	newStage := stage("change->>'newValue'")
	oldStage := stage("change->>'oldValue'")
	// The outer aggregate already counts DISTINCT requirement IDs. An extra
	// DISTINCT here prevents filter pushdown and needlessly materializes history.
	return `SELECT event_payload->>'objectId' AS requirement_id, ` + newStage + ` AS stage
 FROM activity_outbox ao
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(event_payload#>'{detail,changes}')='array' THEN event_payload#>'{detail,changes}' ELSE '[]'::jsonb END) change
 WHERE event_payload->>'objectType'='requirement'
 AND event_payload->>'eventType' IN ('requirement_status_changed','requirement_node_completed','requirement_node_reopened')
 AND change->>'field'='status'
 AND (event_payload->>'occurredAt')::timestamptz >= ?
 AND (event_payload->>'occurredAt')::timestamptz < ?
 AND ` + newStage + ` IN ?
 AND ` + newStage + ` IS DISTINCT FROM ` + oldStage
}
