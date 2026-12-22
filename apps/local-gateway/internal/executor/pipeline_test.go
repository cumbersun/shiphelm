package executor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
)

func TestBuildPromptPrefersBackendRenderedPromptWhenLaunchPromptEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/tasks/task-1" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("render_prompt"); got != "1" {
			t.Fatalf("expected render_prompt=1, got %q", got)
		}
		if got := r.URL.Query().Get("prompt_platform"); got != "codex-cli" {
			t.Fatalf("expected prompt_platform=codex-cli, got %q", got)
		}
		if got := r.Header.Get("X-User-Id"); got != "user-1" {
			t.Fatalf("expected X-User-Id=user-1, got %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"id":"task-1","rendered_prompt":"# backend prompt"}}`))
	}))
	defer server.Close()

	pipeline := &Pipeline{backendClient: client.NewBackendClient(server.URL, time.Second)}
	prompt, err := pipeline.buildPrompt(context.Background(), LaunchConfig{
		TaskID:       "task-1",
		PlatformName: "codex-cli",
		Prompt:       "",
		UserID:       "user-1",
	}, &executionContext{})
	if err != nil {
		t.Fatalf("buildPrompt() error = %v", err)
	}
	if prompt != "# backend prompt" {
		t.Fatalf("expected backend rendered prompt, got %q", prompt)
	}
}

func TestBuildPromptKeepsLocalRenderingForSupplementalLaunchPrompt(t *testing.T) {
	pipeline := &Pipeline{backendClient: client.NewBackendClient("http://127.0.0.1:1", time.Second)}
	prompt, err := pipeline.buildPrompt(context.Background(), LaunchConfig{
		TaskID:       "task-2",
		PlatformName: "codex-cli",
		Prompt:       "补充说明",
	}, &executionContext{
		Components: &client.TaskComponentsResp{
			PromptTemplate: "任务补充：{{.UserPrompt}}",
		},
		Task: &client.TaskDetail{ID: "task-2"},
	})
	if err != nil {
		t.Fatalf("buildPrompt() error = %v", err)
	}
	if prompt != "任务补充：补充说明" {
		t.Fatalf("expected local rendered prompt, got %q", prompt)
	}
}

func TestBuildPromptRendersEverySelectedTaskSkill(t *testing.T) {
	pipeline := &Pipeline{backendClient: client.NewBackendClient("http://127.0.0.1:1", time.Second)}
	promptText, err := pipeline.buildPrompt(context.Background(), LaunchConfig{
		TaskID:       "task-multi-skill",
		PlatformName: "codex-gui",
		Prompt:       "补充说明",
	}, &executionContext{
		Components: &client.TaskComponentsResp{
			PromptTemplate: `{{range .TaskSkills}}- {{.SkillKey}}（{{.Name}}）{{"\n"}}{{end}}`,
			Skills: []client.SkillComponent{
				{ID: "skill-pipeline", SkillKey: "pipeline", Name: "Pipeline"},
				{ID: "skill-coder", SkillKey: "coder", Name: "Coder"},
				{ID: "skill-qa", SkillKey: "qa", Name: "QA"},
			},
		},
		Task: &client.TaskDetail{ID: "task-multi-skill"},
	})
	if err != nil {
		t.Fatalf("buildPrompt() error = %v", err)
	}
	want := "- pipeline（Pipeline）\n- coder（Coder）\n- qa（QA）"
	if promptText != want {
		t.Fatalf("buildPrompt() = %q, want %q", promptText, want)
	}
}

func TestShouldUseBackendRenderedPrompt(t *testing.T) {
	if !shouldUseBackendRenderedPrompt("") {
		t.Fatal("expected empty prompt to use backend rendered prompt")
	}
	if !shouldUseBackendRenderedPrompt(" 无 ") {
		t.Fatal("expected legacy placeholder prompt to use backend rendered prompt")
	}
	if shouldUseBackendRenderedPrompt("补充说明") {
		t.Fatal("expected supplemental prompt to keep local rendering")
	}
}
