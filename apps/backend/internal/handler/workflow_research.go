// Keeps research publication and execution contracts aligned without AI conversations.
// @owner Codrive
package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/workflowexecution"
)

// Research runs in Cosignal; its detail must not depend on local AI conversation tables.
func researchStepView(view workflowexecution.Values) bool {
	node, ok := view["config"].(workflowexecution.Node)
	if !ok || node.Type != "competitive-research" {
		return false
	}
	view["aiAvailable"] = false
	return true
}

func validateResearchWorkflowNode(node workflowNodeDTO) error {
	if err := validateWorkflowOutputContract(node, true); err != nil {
		return err
	}
	if node.Capabilities != nil {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "capabilities", "竞品调研节点不配置 AI 会话能力")
	}
	raw, err := json.Marshal(map[string]interface{}{"nodes": []workflowNodeDTO{node}, "edges": []interface{}{}})
	if err != nil {
		return err
	}
	if _, err = workflowexecution.ParseGraph(raw); err != nil {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputs", "竞品调研必须保留 report、evidence-images 两个 FILE 产物，并使用人工确认")
	}
	return nil
}
