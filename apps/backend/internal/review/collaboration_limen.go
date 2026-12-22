package review

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func parseCollaborationAssessmentJSON(content string) (*CollaborationAIResult, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, fmt.Errorf("AI response is empty")
	}
	if strings.Contains(trimmed, "```") {
		return nil, fmt.Errorf("markdown is not a valid collab-assessment-v1 result")
	}
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil, fmt.Errorf("AI response is not a JSON object")
	}
	var result CollaborationAIResult
	if err := json.Unmarshal([]byte(trimmed), &result); err != nil {
		return nil, fmt.Errorf("collab assessment JSON cannot be decoded: %w", err)
	}
	if result.SchemaVersion != CollaborationSchemaVersion {
		return nil, fmt.Errorf("schemaVersion must be %s", CollaborationSchemaVersion)
	}
	if result.ReviewState != "completed" {
		return nil, fmt.Errorf("reviewState must be completed")
	}
	if err := ValidateCollaborationAIDecisions(result.Decisions); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *LimenClient) ExecuteCollaboration(ctx context.Context, input CollaborationExecutionInput) (*CollaborationLimenExecution, error) {
	if err := c.config.Validate(); err != nil {
		return nil, &LimenExecutionError{Code: "AI_CONFIG_ERROR", Message: err.Error()}
	}
	threadID, err := c.createThread(ctx, input.TraceID, c.config.GateUserID)
	if err != nil {
		return nil, enrichLimenError(err, "", "", 0, 0)
	}
	prompt, err := buildCollaborationPrompt(input)
	if err != nil {
		return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: err.Error(), ThreadID: threadID}
	}
	content, err := c.runWaitInlineBlocks(ctx, threadID, input.TraceID, input.MessageID, []any{map[string]any{"type": "text", "text": prompt}}, "角色协同判定", ExpertModeCollabNeedAssess)
	if err == nil {
		if result, parseErr := parseCollaborationAssessmentJSON(content); parseErr == nil {
			return &CollaborationLimenExecution{Result: *result, ThreadID: threadID, RunCount: 1}, nil
		} else {
			c.logValidationFailure("角色协同判定", c.config.GateUserID, parseErr, content)
		}
	} else if typed, ok := err.(*LimenExecutionError); !ok || typed.Code != "AI_RESPONSE_INVALID" {
		return nil, enrichLimenError(err, threadID, "", 1, 0)
	}

	repairMessageID, idErr := NewMessageID()
	if idErr != nil {
		return nil, enrichLimenError(idErr, threadID, "", 1, 0)
	}
	repairPrompt := "上一条返回不是符合 collab-assessment-v1 的 JSON 对象。请只返回完整、可解析的 JSON；不要使用 Markdown 代码块，不要在 JSON 前后添加解释，不要改变判定标准。"
	repaired, repairErr := c.runWaitInlineBlocks(ctx, threadID, input.TraceID, repairMessageID, []any{map[string]any{"type": "text", "text": repairPrompt}}, "角色协同判定 JSON 修复", ExpertModeCollabNeedAssess)
	if repairErr != nil {
		return nil, enrichLimenError(repairErr, threadID, repairMessageID, 2, 1)
	}
	result, parseErr := parseCollaborationAssessmentJSON(repaired)
	if parseErr != nil {
		c.logValidationFailure("角色协同判定 JSON 修复", c.config.GateUserID, parseErr, repaired)
		return nil, &LimenExecutionError{
			Code: "AI_RESPONSE_INVALID", Message: "response remained invalid after one format repair: " + parseErr.Error(),
			ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 2, FormatRepairCount: 1,
		}
	}
	return &CollaborationLimenExecution{Result: *result, ThreadID: threadID, RunCount: 2, FormatRepairCount: 1}, nil
}

func buildCollaborationPrompt(input CollaborationExecutionInput) (string, error) {
	payload := map[string]any{
		"meta": map[string]any{
			"schemaVersion": CollaborationSchemaVersion,
			"requirementId": input.RequirementID,
			"workItemId":    input.WorkItemID,
			"unitId":        input.UnitID,
			"cycleId":       input.CycleID,
			"attemptNo":     input.AttemptNo,
			"environment":   input.Environment,
		},
		"source": map[string]any{
			"artifactId":        input.Snapshot.ArtifactID,
			"artifactChecksum":  input.Snapshot.Checksum,
			"contentHash":       input.Snapshot.ContentHash,
			"completionVersion": input.Snapshot.CompletionVersion,
			"format":            valueOrDefault(input.Snapshot.Format, "markdown"),
			"title":             input.Snapshot.Title,
			"body":              input.Snapshot.Body,
		},
		"judgmentCriteria": map[string]any{
			"skill":     "collab-need-assess",
			"reference": "judgment-criteria.md",
			"version":   "v1",
		},
		"outputContract": map[string]any{
			"format":        "json",
			"schemaVersion": CollaborationSchemaVersion,
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return "请独占执行 collab-need-assess，对下面的完整 PRD 快照做角色协同判定。只返回 collab-assessment-v1 JSON 对象，不要输出 Markdown 或解释。\n" + string(encoded), nil
}

func valueOrDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
