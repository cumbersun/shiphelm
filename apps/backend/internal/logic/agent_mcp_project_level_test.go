package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestAgentProjectLevelCreateAndUpdateContract(t *testing.T) {
	created, err := decodeAgentProjectCreateArguments(json.RawMessage(`{"name":"Project","space_id":"space-1","project_type":"BUSINESS","project_level":"S"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := agentProjectCreateToLifecycle(created).ProjectLevel; got != "S" {
		t.Fatalf("create level=%q", got)
	}
	updated, err := decodeAgentProjectUpdateArguments(json.RawMessage(`{"project_id":"project-1","patch":{"project_level":" b "}}`))
	if err != nil {
		t.Fatal(err)
	}
	patch := agentProjectPatchToLifecycle(updated.Patch)
	if patch.ProjectLevel == nil || *patch.ProjectLevel != "B" {
		t.Fatalf("patch=%+v", patch)
	}
	before := &types.LifecycleProject{ID: "project-1", ProjectLevel: "S", Priority: "P2"}
	after := &types.LifecycleProject{ID: "project-1", ProjectLevel: "B", Priority: "P2"}
	result := agentProjectWriteResult(after)
	if result["project_level"] != "B" {
		t.Fatalf("write result=%+v", result)
	}
	if _, exists := result["priority"]; exists {
		t.Fatal("obsolete priority is exposed")
	}
	if agentAuditChangeFieldLabel("project_level") != "项目等级" {
		t.Fatal("audit label must be 项目等级")
	}
	changes := buildAgentProjectChangeRecords(updated.Patch, before, after)
	if len(changes) != 1 || changes[0].Field != "project_level" || changes[0].Before != "S" || changes[0].After != "B" {
		t.Fatalf("changes=%+v", changes)
	}
}

func TestAgentProjectLevelRejectsInvalidPatch(t *testing.T) {
	for _, raw := range []string{"Z", "P0", ""} {
		_, err := decodeAgentProjectUpdateArguments(json.RawMessage(`{"project_id":"project-1","patch":{"project_level":"` + raw + `"}}`))
		if !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("level=%q err=%v", raw, err)
		}
	}
}

func TestAgentProjectLevelListAndDetailProjection(t *testing.T) {
	const projectID = "11111111-1111-4111-8111-111111111111"
	projectRepo := &agentProjectListRepo{rows: []repo.ProjectRecord{
		{ID: projectID, Name: "S project", ProjectLevel: "S", Priority: "P3"},
		{ID: "22222222-2222-4222-8222-222222222222", Name: "A project", ProjectLevel: "A", Priority: "P0"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{ProjectRepo: projectRepo})
	var request types.AgentProjectListRequest
	if err := json.Unmarshal([]byte(`{"project_levels":["S"]}`), &request); err != nil {
		t.Fatal(err)
	}
	list, err := logicSvc.SearchProjects(&request)
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 {
		t.Fatalf("list=%+v", list)
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	item := value["projects"].([]any)[0].(map[string]any)
	if item["project_level"] != "S" {
		t.Fatalf("item=%+v", item)
	}
	if _, exists := item["priority"]; exists {
		t.Fatal("obsolete priority is exposed")
	}
	logicSvc.lifecycle = nil // Detail inherits the authorized list projection; no lifecycle fake needed.
	detail, err := logicSvc.GetProjectDetail(projectID, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	if value["project_level"] != "S" {
		t.Fatalf("detail=%s", data)
	}
}
