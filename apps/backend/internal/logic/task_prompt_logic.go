package logic

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	texttemplate "text/template"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type taskPromptTemplateData struct {
	TaskID           string
	Platform         string
	Task             *taskPromptTaskData
	AgentID          string
	AgentName        string
	AgentInstruction string
	AgentSkills      []types.SkillComponent
	TaskSkills       []types.TaskSkillSummary
	SkillKey         string
	SkillName        string
	UserPrompt       string
}

type taskPromptTaskData struct {
	ExpectedOutput       string
	Documents            []taskPromptDocument
	DocumentsBodyOmitted bool
	Materials            []taskPromptMaterial
}

type taskPromptDocument struct {
	Title      string
	DocumentID string
	Body       string
}

type taskPromptMaterial struct {
	ArtifactID     string
	Name           string
	FileName       string
	LocalPath      string
	DownloadFailed bool
}

func BuildRenderedTaskPrompt(ctx context.Context, svcCtx *svc.ServiceContext, taskID, platform, gatewayVersion, userID string) (string, error) {
	task, err := NewInnerTaskLogic(ctx, svcCtx).GetTask(taskID)
	if err != nil {
		return "", err
	}

	components, resolvedPlatform, err := getTaskComponentsForPrompt(ctx, svcCtx, taskID, platform, gatewayVersion, userID)
	if err != nil {
		return "", err
	}

	prompt, err := renderTaskPromptText(strings.TrimSpace(components.PromptTemplate), resolvedPlatform, task, components)
	if err == nil && strings.TrimSpace(prompt) != "" {
		return prompt, nil
	}

	if fallback := strings.TrimSpace(task.PromptTemplate); fallback != "" {
		prompt, renderErr := renderTaskPromptText(fallback, resolvedPlatform, task, components)
		if renderErr == nil && strings.TrimSpace(prompt) != "" {
			return prompt, nil
		}
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("prompt template is empty")
}

func getTaskComponentsForPrompt(ctx context.Context, svcCtx *svc.ServiceContext, taskID, platform, gatewayVersion, userID string) (*types.TaskComponentsData, string, error) {
	logic := NewInnerTaskComponentsLogic(ctx, svcCtx)
	var lastErr error
	for _, candidate := range promptPlatformCandidates(platform) {
		components, err := logic.GetTaskComponents(taskID, candidate, gatewayVersion, userID)
		if err != nil {
			lastErr = err
			continue
		}
		if strings.TrimSpace(components.PromptTemplate) != "" {
			return components, candidate, nil
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("prompt template is empty")
		}
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", fmt.Errorf("prompt template is empty")
}

func promptPlatformCandidates(platform string) []string {
	seen := make(map[string]struct{}, 4)
	result := make([]string, 0, 4)
	appendCandidate := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	appendCandidate(platform)
	if idx := strings.Index(strings.TrimSpace(platform), "-"); idx > 0 {
		appendCandidate(strings.TrimSpace(platform)[:idx])
	}
	appendCandidate("codex")
	appendCandidate("cursor")
	appendCandidate("claude")
	return result
}

func renderTaskPromptText(templateText, platform string, task *types.Task, components *types.TaskComponentsData) (string, error) {
	templateText = strings.TrimSpace(templateText)
	if templateText == "" {
		return "", fmt.Errorf("prompt template is empty")
	}
	data := buildTaskPromptTemplateData(task, components, platform)
	tpl, err := texttemplate.New("task_prompt").Option("missingkey=zero").Parse(templateText)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return normalizeRenderedLocalToolPrompt(strings.TrimSpace(buf.String()), platform), nil
}

func buildTaskPromptTemplateData(task *types.Task, components *types.TaskComponentsData, platform string) taskPromptTemplateData {
	data := taskPromptTemplateData{}
	if task != nil {
		data.TaskID = strings.TrimSpace(task.ID)
		data.Task = buildTaskPromptTaskData(task)
	}
	data.Platform = strings.TrimSpace(platform)

	if components != nil {
		if components.Agent != nil {
			data.AgentID = strings.TrimSpace(components.Agent.ID)
			data.AgentName = strings.TrimSpace(components.Agent.Name)
			data.AgentInstruction = strings.TrimSpace(components.Agent.Instruction)
		}
		if len(components.Skills) > 0 {
			data.AgentSkills = append([]types.SkillComponent(nil), components.Skills...)
		}
	}

	data.TaskSkills = resolvePromptSkills(task, components)
	if len(data.TaskSkills) > 0 {
		data.SkillKey = data.TaskSkills[0].SkillKey
		data.SkillName = data.TaskSkills[0].Name
	}
	return data
}

func resolvePromptSkills(task *types.Task, components *types.TaskComponentsData) []types.TaskSkillSummary {
	result := make([]types.TaskSkillSummary, 0)
	seen := make(map[string]struct{})
	appendSkill := func(id, key, name string) {
		id = strings.TrimSpace(id)
		key = strings.TrimSpace(key)
		name = strings.TrimSpace(name)
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		if name == "" {
			name = key
		}
		result = append(result, types.TaskSkillSummary{ID: id, SkillKey: key, Name: name})
	}

	if task != nil {
		for _, skill := range task.Skills {
			appendSkill(skill.ID, skill.SkillKey, skill.Name)
		}
		if len(result) == 0 {
			appendSkill(task.SkillID, task.SkillKey, task.SkillName)
		}
	}
	if len(result) == 0 && components != nil {
		for _, skill := range components.Skills {
			appendSkill(skill.ID, skill.SkillKey, skill.Name)
		}
	}
	return result
}

func buildTaskPromptTaskData(task *types.Task) *taskPromptTaskData {
	if task == nil {
		return nil
	}

	documents := make([]taskPromptDocument, 0, len(task.Documents))
	for _, doc := range task.Documents {
		title := strings.TrimSpace(doc.Title)
		documentID := strings.TrimSpace(doc.DocumentID)
		body := strings.TrimSpace(doc.Body)
		if title == "" && documentID == "" && body == "" {
			continue
		}
		documents = append(documents, taskPromptDocument{
			Title:      title,
			DocumentID: documentID,
			Body:       body,
		})
	}

	materials := make([]taskPromptMaterial, 0)
	for _, material := range task.Materials {
		artifactID := strings.TrimSpace(material.ArtifactID)
		name := strings.TrimSpace(material.Name)
		fileName := strings.TrimSpace(material.FileName)
		if artifactID == "" && name == "" && fileName == "" {
			continue
		}
		materials = append(materials, taskPromptMaterial{
			ArtifactID: artifactID,
			Name:       name,
			FileName:   fileName,
		})
	}

	return &taskPromptTaskData{
		ExpectedOutput:       strings.TrimSpace(task.ExpectedOutput),
		Documents:            documents,
		DocumentsBodyOmitted: false,
		Materials:            materials,
	}
}

func resolvePrimaryPromptSkill(task *types.Task, components *types.TaskComponentsData) (string, string) {
	skills := resolvePromptSkills(task, components)
	if len(skills) > 0 {
		return skills[0].SkillKey, skills[0].Name
	}
	return "", ""
}

func normalizeRenderedLocalToolPrompt(prompt, platform string) string {
	prompt = strings.TrimSpace(prompt)
	platform = strings.TrimSpace(platform)
	if prompt == "" || platform == "" {
		return prompt
	}
	return strings.ReplaceAll(prompt, fmt.Sprintf("你是 %s 中的执行 Agent", platform), "你是本地工具中的执行 Agent")
}
