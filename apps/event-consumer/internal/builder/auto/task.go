package auto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("task", buildTask)
}

type taskLifecycleExtra struct {
	CardID        string   `json:"cardId"`
	SkillIDs      []string `json:"skillIds"`
	AgentIDs      []string `json:"agentIds"`
	WorkspaceHint string   `json:"workspaceHint"`
	StatusNote    string   `json:"statusNote"`
}

type taskSkillPayload struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SkillKey string `json:"skill_key"`
}

func buildTask(
	_ context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	eventType string,
	base map[string]any,
) (map[string]any, error) {
	taskID := stringValue(base["id"])
	if taskID == "" {
		taskID = resourceID
	}

	var extraRaw string
	if err := bctx.DB.Table("requirement_tasks").
		Select("COALESCE(extra::text, '{}')").
		Where("id = ?", taskID).
		Row().Scan(&extraRaw); err != nil {
		return nil, err
	}
	var extraRoot struct {
		Lifecycle taskLifecycleExtra `json:"lifecycle"`
	}
	_ = json.Unmarshal([]byte(extraRaw), &extraRoot)
	extra := extraRoot.Lifecycle
	base["cardId"] = extra.CardID

	skillIDs := cleanIDs(extra.SkillIDs)
	if len(skillIDs) == 0 {
		skillIDs = cleanIDs([]string{stringValue(base["skillId"])})
	}
	base["skillIds"] = skillIDs
	base["agentIds"] = cleanIDs(extra.AgentIDs)
	base["agentId"] = firstString(extra.AgentIDs)
	base["workspaceHint"] = extra.WorkspaceHint
	base["statusNote"] = extra.StatusNote

	skills := make([]taskSkillPayload, 0)
	if len(skillIDs) > 0 {
		if err := bctx.DB.Table("skills").
			Select("id, name, skill_key").
			Where("id IN ? AND deleted_at IS NULL", skillIDs).
			Scan(&skills).Error; err != nil {
			return nil, err
		}
	}
	base["skills"] = skills
	if len(skills) > 0 {
		base["skillId"] = skills[0].ID
		base["skillKey"] = skills[0].SkillKey
		base["skillName"] = skills[0].Name
	}
	for _, key := range []string{"skillId", "skillKey", "skillName", "agentId"} {
		if _, exists := base[key]; !exists {
			base[key] = ""
		}
	}

	var artifactIDs []string
	if err := bctx.DB.Table("task_artifacts").
		Where("task_id = ? AND deleted_at IS NULL", taskID).
		Order("created_at ASC").
		Pluck("id", &artifactIDs).Error; err != nil {
		return nil, err
	}
	base["artifactIds"] = artifactIDs

	inputPayloadText := jsonText(base["inputPayload"])
	resultSummaryText := jsonText(base["resultSummaryRaw"])
	generatedMaterialText := jsonText(base["generatedMaterial"])
	var inputPayload map[string]any
	_ = json.Unmarshal([]byte(inputPayloadText), &inputPayload)
	var summary map[string]any
	_ = json.Unmarshal([]byte(resultSummaryText), &summary)

	resultText := stringValue(summary["result_text"])
	if resultText == "" {
		var materials []map[string]any
		_ = json.Unmarshal([]byte(generatedMaterialText), &materials)
		for _, material := range materials {
			if resultText = stringValue(material["content"]); resultText != "" {
				break
			}
		}
	}
	resultSummary := stringValue(summary["summary"])
	if resultSummary == "" {
		resultSummary = stringValue(summary["title"])
	}
	if resultSummary == "" && resultText != "" {
		resultSummary = firstLineText(resultText)
	}
	base["resultSummary"] = resultSummary
	base["description"] = resultSummary
	base["expectedOutput"] = firstNonEmptyString(
		stringValue(inputPayload["expected_output"]),
		stringValue(inputPayload["expectedOutput"]),
	)
	base["inputPayloadHash"] = sha256Text(inputPayloadText)
	if eventType == "task.created" && resultText == "" {
		base["resultTextHash"] = ""
	} else {
		base["resultTextHash"] = sha256Text(resultText)
	}

	status := strings.ToLower(stringValue(base["status"]))
	base["completedAt"] = nil
	base["failedAt"] = nil
	switch status {
	case "completed", "done", "success":
		base["completedAt"] = base["finishedAt"]
	case "failed", "error":
		base["failedAt"] = base["finishedAt"]
	}
	if eventType == "task.created" {
		base["title"] = stringValue(base["taskNo"])
	} else if len(skills) > 0 {
		base["title"] = skills[0].Name
	} else {
		base["title"] = ""
	}
	base["name"] = base["title"]
	return base, nil
}

func jsonText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []byte:
		return strings.TrimSpace(string(typed))
	case json.RawMessage:
		return strings.TrimSpace(string(typed))
	case map[string]any, []any:
		data, _ := json.Marshal(typed)
		return string(data)
	default:
		return ""
	}
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func firstLineText(value string) string {
	value = strings.TrimSpace(value)
	if before, _, found := strings.Cut(value, "\n"); found {
		return strings.TrimSpace(before)
	}
	return value
}

func sha256Text(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
