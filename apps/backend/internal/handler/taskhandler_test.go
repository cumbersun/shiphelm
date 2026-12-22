package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestGetTaskHandler_ReturnsTask(t *testing.T) {
	svcCtx, repo := newTaskTestServiceContext()
	mustSeedTask(t, repo, types.Task{
		ID:             "task-1",
		SkillID:        "skill-1",
		SkillIDs:       []string{"skill-1", "skill-2"},
		Skills:         []types.TaskSkillSummary{{ID: "skill-1", Name: "demo", SkillKey: "demo-key"}, {ID: "skill-2", Name: "review", SkillKey: "review-key"}},
		SkillName:      "demo",
		PromptTemplate: "template",
		ExpectedOutput: "output",
		Status:         "created",
		StatusNote:     "waiting",
		Metadata: map[string]any{
			"source": "test",
		},
		Attachments: []types.TaskAttachment{
			{
				ID:          "att-1",
				Name:        "brief.txt",
				ContentType: "text/plain",
				DownloadURL: "https://example.com/brief.txt",
			},
		},
		WorkspaceHint: "workspace-a",
	})

	req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-1", nil)
	req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
	rec := httptest.NewRecorder()

	GetTaskHandler(svcCtx).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body=%s", rec.Code, rec.Body.String())
	}

	var resp types.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if resp.ID != "task-1" {
		t.Fatalf("expected task id task-1, got %q", resp.ID)
	}
	if resp.Status != "created" {
		t.Fatalf("expected status created, got %q", resp.Status)
	}
	if len(resp.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(resp.Attachments))
	}
	if len(resp.SkillIDs) != 2 || resp.SkillIDs[0] != "skill-1" || resp.SkillIDs[1] != "skill-2" {
		t.Fatalf("unexpected skill ids: %#v", resp.SkillIDs)
	}
	if len(resp.Skills) != 2 || resp.Skills[0].SkillKey != "demo-key" || resp.Skills[1].Name != "review" {
		t.Fatalf("unexpected skills: %#v", resp.Skills)
	}
	if resp.Metadata["source"] != "test" {
		t.Fatalf("expected metadata source=test, got %#v", resp.Metadata["source"])
	}
}

func TestGetTaskHandler_ReturnsNotFound(t *testing.T) {
	svcCtx, _ := newTaskTestServiceContext()
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/missing", nil)
	req = pathvar.WithVars(req, map[string]string{"task_id": "missing"})
	rec := httptest.NewRecorder()

	GetTaskHandler(svcCtx).ServeHTTP(rec, req)

	assertErrorResponse(t, rec, http.StatusNotFound, "task not found")
}

func TestGetInnerTaskHandler_RenderPromptRequiresUserHeader(t *testing.T) {
	svcCtx, repo := newTaskTestServiceContext()
	mustSeedTask(t, repo, types.Task{ID: "task-1", Status: "created"})

	req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-1?render_prompt=1&prompt_platform=codex-cli", nil)
	req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
	rec := httptest.NewRecorder()

	GetInnerTaskHandler(svcCtx).ServeHTTP(rec, req)

	assertErrorResponse(t, rec, http.StatusBadRequest, "X-User-Id header is required")
}

func TestUpdateTaskStatusHandler_ValidatesAndUpdatesTask(t *testing.T) {
	svcCtx, repo := newTaskTestServiceContext()
	mustSeedTask(t, repo, types.Task{ID: "task-1", Status: "created"})

	t.Run("invalid json body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/status", bytes.NewBufferString("{"))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		UpdateTaskStatusHandler(svcCtx).ServeHTTP(rec, req)

		assertErrorResponse(t, rec, http.StatusBadRequest, "invalid json body")
	})

	t.Run("status is required", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/status", bytes.NewBufferString(`{"note":"hi"}`))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		UpdateTaskStatusHandler(svcCtx).ServeHTTP(rec, req)

		assertErrorResponse(t, rec, http.StatusBadRequest, "status is required")
	})

	t.Run("unsupported status", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/status", bytes.NewBufferString(`{"status":"paused"}`))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		UpdateTaskStatusHandler(svcCtx).ServeHTTP(rec, req)

		assertErrorResponse(t, rec, http.StatusBadRequest, "unsupported status: paused")
	})

	t.Run("success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/status", bytes.NewBufferString(`{"status":"running","note":"worker started"}`))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		UpdateTaskStatusHandler(svcCtx).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d, body=%s", rec.Code, rec.Body.String())
		}

		var resp types.TaskStatusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if resp.TaskID != "task-1" || resp.Status != "running" {
			t.Fatalf("unexpected response: %#v", resp)
		}

		task, err := repo.Get(context.Background(), "task-1")
		if err != nil {
			t.Fatalf("get task from store: %v", err)
		}
		if task.Status != "running" {
			t.Fatalf("expected stored status running, got %q", task.Status)
		}
		if task.StatusNote != "worker started" {
			t.Fatalf("expected status note updated, got %q", task.StatusNote)
		}
		if task.StartedAt == 0 {
			t.Fatal("expected started_at to be set")
		}
	})
}

func TestSubmitTaskResultHandler_ValidatesAndCompletesTask(t *testing.T) {
	svcCtx, repo := newTaskTestServiceContext()
	mustSeedTask(t, repo, types.Task{ID: "task-1", Status: "running"})

	t.Run("result_text is required", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/result", bytes.NewBufferString(`{"result_text":"   "}`))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		SubmitTaskResultHandler(svcCtx).ServeHTTP(rec, req)

		assertErrorResponse(t, rec, http.StatusBadRequest, "result_text is required")
	})

	t.Run("success", func(t *testing.T) {
		body := map[string]any{
			"result_text": "done",
			"summary":     "brief",
			"metadata": map[string]any{
				"token_usage":         123,
				"trace" + "Id":        "old-trace",
				"wiki" + "Id":         "old-wiki",
				"nexus" + "Knowledge": map[string]any{"enabled": true},
				"documents":           []string{"doc-1"},
				"local" + "." + "raw": "old",
			},
		}
		rawBody, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/result", bytes.NewReader(rawBody))
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-1"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		SubmitTaskResultHandler(svcCtx).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d, body=%s", rec.Code, rec.Body.String())
		}

		var resp types.TaskResultResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if resp.TaskID != "task-1" || resp.Status != "completed" {
			t.Fatalf("unexpected response: %#v", resp)
		}

		task, err := repo.Get(context.Background(), "task-1")
		if err != nil {
			t.Fatalf("get task from store: %v", err)
		}
		if task.Status != "completed" {
			t.Fatalf("expected stored status completed, got %q", task.Status)
		}
		if task.ResultText != "done" {
			t.Fatalf("expected result text updated, got %q", task.ResultText)
		}
		if task.CompletedAt == 0 {
			t.Fatal("expected completed_at to be set")
		}
		if task.Metadata["token_usage"] != float64(123) {
			t.Fatalf("expected metadata token_usage=123, got %#v", task.Metadata["token_usage"])
		}
		if task.Metadata["trace"+"Id"] != nil || task.Metadata["wiki"+"Id"] != nil || task.Metadata["nexus"+"Knowledge"] != nil || task.Metadata["documents"] != nil || task.Metadata["local"+"."+"raw"] != nil {
			t.Fatalf("legacy metadata should be filtered, got %#v", task.Metadata)
		}
	})
}

func newTaskTestServiceContext() (*svc.ServiceContext, *fakeTaskRepository) {
	svcCtx := svc.NewServiceContext(config.Config{})
	repo := newFakeTaskRepository()
	svcCtx.TaskRepo = repo
	return svcCtx, repo
}

func mustSeedTask(t *testing.T, repo *fakeTaskRepository, task types.Task) {
	t.Helper()
	if err := repo.Put(task); err != nil {
		t.Fatalf("seed task: %v", err)
	}
}

func assertErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, statusCode int, message string) {
	t.Helper()
	if rec.Code != statusCode {
		t.Fatalf("expected status %d, got %d, body=%s", statusCode, rec.Code, rec.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	got, _ := resp["message"].(string)
	if got != message {
		t.Fatalf("expected message %q, got %q", message, got)
	}
}

type fakeTaskRepository struct {
	tasks map[string]types.Task
}

func newFakeTaskRepository() *fakeTaskRepository {
	return &fakeTaskRepository{
		tasks: make(map[string]types.Task),
	}
}

func (r *fakeTaskRepository) Put(task types.Task) error {
	r.tasks[task.ID] = task
	return nil
}

func (r *fakeTaskRepository) Get(_ context.Context, taskID string) (types.Task, error) {
	task, ok := r.tasks[taskID]
	if !ok {
		return types.Task{}, repo.ErrTaskNotFound
	}
	return task, nil
}

func (r *fakeTaskRepository) UpdateStatus(_ context.Context, taskID, status, note string) (types.Task, error) {
	task, ok := r.tasks[taskID]
	if !ok {
		return types.Task{}, repo.ErrTaskNotFound
	}

	task.Status = status
	task.StatusNote = note
	if status == "running" {
		task.StartedAt = time.Date(2026, 4, 7, 0, 0, 0, 0, time.UTC).Unix()
	}
	r.tasks[taskID] = task
	return task, nil
}

func (r *fakeTaskRepository) Complete(_ context.Context, taskID, resultText, summary string, artifactIDs []string, metadata map[string]any) (types.Task, error) {
	task, ok := r.tasks[taskID]
	if !ok {
		return types.Task{}, repo.ErrTaskNotFound
	}
	_ = artifactIDs

	task.Status = "completed"
	task.ResultText = resultText
	task.Summary = summary
	task.CompletedAt = time.Date(2026, 4, 7, 0, 0, 0, 0, time.UTC).Unix()
	task.Metadata = metadata
	r.tasks[taskID] = task
	return task, nil
}
