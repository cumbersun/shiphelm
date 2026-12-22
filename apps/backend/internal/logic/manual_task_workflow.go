package logic

import (
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
)

// Manual tasks keep the card's role and are not generated member tasks. In
// particular, do not populate source_task_rule_key: member synchronization owns it.
const manualWorkflowRuleKey = "manualWorkflowTaskRuleKey"

func manualTaskWorkflowRule(node *model.RequirementNodes) (templaterules.Rule, error) {
	var selected templaterules.Rule
	if node == nil || !node.DefaultTaskRules.Valid || strings.TrimSpace(node.RoleId) == "" {
		return selected, nil
	}
	rules, err := templaterules.Parse(json.RawMessage(node.DefaultTaskRules.String))
	if err != nil {
		return selected, err
	}
	for _, rule := range rules {
		if rule.RoleID != node.RoleId || (rule.WorkflowID == "" && rule.WorkflowPublicationID == "") {
			continue
		}
		if rule.WorkflowPublicationID == "" {
			return selected, fmt.Errorf("节点角色对应的 Workflow 尚未固定发布版本，请检查节点配置")
		}
		if selected.WorkflowPublicationID != "" && selected.WorkflowPublicationID != rule.WorkflowPublicationID {
			return selected, fmt.Errorf("节点角色对应多个不同 Workflow，请明确模板任务配置")
		}
		selected = rule
	}
	return selected, nil
}
