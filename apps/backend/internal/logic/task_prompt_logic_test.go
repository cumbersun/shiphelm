package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestRenderTaskPromptTextNormalizesPlatformLine(t *testing.T) {
	task := &types.Task{ID: "task-123"}
	components := &types.TaskComponentsData{}

	prompt, err := renderTaskPromptText(
		"任务：执行平台任务 `{{.TaskID}}`。\n- 你是 {{.Platform}} 中的执行 Agent。",
		"codex-cli",
		task,
		components,
	)
	if err != nil {
		t.Fatalf("renderTaskPromptText() error = %v", err)
	}
	if strings.Contains(prompt, "codex-cli") {
		t.Fatalf("prompt should be platform-agnostic, got %q", prompt)
	}
	if !strings.Contains(prompt, "你是本地工具中的执行 Agent") {
		t.Fatalf("prompt should use normalized local-tool wording, got %q", prompt)
	}
}

func TestResolvePrimaryPromptSkillFallsBackToComponents(t *testing.T) {
	key, name := resolvePrimaryPromptSkill(&types.Task{}, &types.TaskComponentsData{
		Skills: []types.SkillComponent{{ID: "skill-1", SkillKey: "prd-lite", Name: "PRD Lite"}},
	})
	if key != "prd-lite" || name != "PRD Lite" {
		t.Fatalf("resolvePrimaryPromptSkill() = (%q, %q)", key, name)
	}
}

func TestRenderTaskPromptTextKeepsStoredLegacyTemplateContract(t *testing.T) {
	task := &types.Task{
		ID: "task-multi-skill",
		Skills: []types.TaskSkillSummary{
			{ID: "skill-pipeline", SkillKey: "pipeline", Name: "Pipeline"},
			{ID: "skill-coder", SkillKey: "coder", Name: "Coder"},
			{ID: "skill-qa", SkillKey: "qa", Name: "QA"},
		},
	}
	templateText := `{{- if .AgentID }}agent{{- else if .SkillKey }}

### 任务 Skill
- skill_key：` + "`{{.SkillKey}}`" + `
- Skill 名称：{{if .SkillName}}{{.SkillName}}{{else}}{{.SkillKey}}{{end}}
{{- end }}`

	prompt, err := renderTaskPromptText(templateText, "codex", task, &types.TaskComponentsData{})
	if err != nil {
		t.Fatalf("renderTaskPromptText() error = %v", err)
	}
	if !strings.Contains(prompt, "`pipeline`") {
		t.Fatalf("legacy prompt should include the primary Skill, got %q", prompt)
	}
	if strings.Contains(prompt, "`coder`") || strings.Contains(prompt, "`qa`") {
		t.Fatalf("legacy prompt must keep the single-Skill contract, got %q", prompt)
	}
	if !strings.Contains(prompt, "### 任务 Skill\n") {
		t.Fatalf("legacy prompt should use the single-Skill section, got %q", prompt)
	}
}

func TestRenderTaskPromptTextIncludesEverySelectedSkillWithMultiSkillTemplate(t *testing.T) {
	task := &types.Task{
		ID: "task-multi-skill",
		Skills: []types.TaskSkillSummary{
			{ID: "skill-pipeline", SkillKey: "pipeline", Name: "Pipeline"},
			{ID: "skill-coder", SkillKey: "coder", Name: "Coder"},
			{ID: "skill-qa", SkillKey: "qa", Name: "QA"},
		},
	}
	templateText := `{{range .TaskSkills}}- {{.SkillKey}}（{{.Name}}）{{"\n"}}{{end}}`
	prompt, err := renderTaskPromptText(templateText, "codex", task, &types.TaskComponentsData{})
	if err != nil {
		t.Fatalf("renderTaskPromptText() error = %v", err)
	}
	for _, key := range []string{"pipeline", "coder", "qa"} {
		if !strings.Contains(prompt, key) {
			t.Fatalf("multi-Skill prompt should include %q, got %q", key, prompt)
		}
	}
}

func TestRenderTaskPromptTextSupportsLegacyTaskFields(t *testing.T) {
	task := &types.Task{
		ID:             "task-123",
		ExpectedOutput: "Markdown",
		Documents: []types.TaskDocument{{
			DocumentID: "doc-1",
			Title:      "方案",
			Body:       "正文",
		}},
	}

	prompt, err := renderTaskPromptText(
		"{{- if .Task }}{{.Task.ExpectedOutput}} {{range .Task.Documents}}{{.Title}} {{.DocumentID}} {{.Body}}{{end}}{{- end }}",
		"cursor",
		task,
		&types.TaskComponentsData{},
	)
	if err != nil {
		t.Fatalf("renderTaskPromptText() error = %v", err)
	}
	if !strings.Contains(prompt, "Markdown") || !strings.Contains(prompt, "方案") || !strings.Contains(prompt, "doc-1") {
		t.Fatalf("legacy task fields not rendered, got %q", prompt)
	}
}

func TestRenderTaskPromptTextMatchesLegacyCodriveTemplate(t *testing.T) {
	content, err := os.ReadFile(filepath.Clean("../../db/upsert_prompt_templates_0.4.0.sql"))
	if err != nil {
		t.Fatalf("read prompt template sql: %v", err)
	}
	parts := strings.Split(string(content), "$template_content$")
	if len(parts) < 3 {
		t.Fatalf("unexpected prompt template sql format")
	}
	templateText := strings.TrimSpace(parts[1])

	task := &types.Task{
		ID:             "task-456",
		ExpectedOutput: "输出 Markdown 文档",
		Skills: []types.TaskSkillSummary{
			{ID: "skill-pipeline", SkillKey: "pipeline", Name: "Pipeline"},
			{ID: "skill-coder", SkillKey: "coder", Name: "Coder"},
		},
		Documents: []types.TaskDocument{{
			DocumentID: "doc-2",
			Title:      "联调记录",
			Body:       "这里是正文",
		}},
	}

	prompt, err := renderTaskPromptText(templateText, "cursor", task, &types.TaskComponentsData{})
	if err != nil {
		t.Fatalf("renderTaskPromptText() error = %v", err)
	}
	if strings.Contains(prompt, "你是 cursor 中的执行 Agent") {
		t.Fatalf("prompt should normalize platform wording, got %q", prompt)
	}
	if !strings.Contains(prompt, "你是本地工具中的执行 Agent") {
		t.Fatalf("prompt should use local-tool wording, got %q", prompt)
	}
	if !strings.Contains(prompt, "输出 Markdown 文档") || !strings.Contains(prompt, "联调记录") {
		t.Fatalf("prompt should render task fields, got %q", prompt)
	}
	if !strings.Contains(prompt, "`pipeline`") || strings.Contains(prompt, "`coder`") {
		t.Fatalf("0.4.0 prompt should render only the primary Skill, got %q", prompt)
	}
	if strings.Contains(prompt, "{{.Task.ExpectedOutput}}") || strings.Contains(prompt, "{{.Platform}}") {
		t.Fatalf("prompt still contains template placeholders, got %q", prompt)
	}
}
