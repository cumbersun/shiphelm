package logic

import (
	"database/sql"
	"encoding/json"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
)

// Manual tasks inherit the first default task rule of their node, just as the UI does.
func applyManualWorkItemType(wi *model.WorkItems, node *model.RequirementNodes) error {
	if wi.WorkItemType != "requirement" {
		return nil
	}
	kind, subType := "delivery", ""
	if node != nil {
		var rules []templaterules.Rule
		if node.DefaultTaskRules.Valid {
			var err error
			rules, err = templaterules.Parse(json.RawMessage(node.DefaultTaskRules.String))
			if err != nil {
				return err
			}
		}
		if len(rules) > 0 {
			kind, subType = rules[0].TaskKind, rules[0].TaskSubType
		} else if isReleaseNodeTitle(node.Title) {
			kind, subType = "operation", "release"
		}
	}
	wi.TaskKind = sql.NullString{String: kind, Valid: true}
	wi.TaskSubType = sql.NullString{String: subType, Valid: subType != ""}
	return nil
}
