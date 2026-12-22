package logic

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func TestBuildRequirementDocumentGroups(t *testing.T) {
	t.Parallel()

	assets := []*model.RequirementAssets{
		{
			Id:                "asset-1",
			Title:             "PRD_Overview.md",
			RequirementNodeId: sql.NullString{String: "node-p1", Valid: true},
			DocumentId:        sql.NullString{String: "doc-p1", Valid: true},
			Extra:             `{"lifecycle":{"cardId":"P1"}}`,
		},
		{
			Id:         "asset-2",
			Title:      "API_Interface.ts",
			DocumentId: sql.NullString{String: "doc-v1", Valid: true},
			Extra:      `{"cardId":"V1"}`,
		},
	}
	nodeByID := map[string]*model.RequirementNodes{
		"node-p1": {
			Id:       "node-p1",
			NodeCode: "P1",
		},
	}
	documents := map[string]*model.Documents{
		"doc-p1": {
			Id:      "doc-p1",
			Title:   "PRD_Overview.md",
			Content: "# PRD",
		},
		"doc-v1": {
			Id:      "doc-v1",
			Title:   "API_Interface.ts",
			Content: "export interface ApiResponse {}",
		},
	}

	got, err := buildRequirementDocumentCardFiles(assets, nodeByID, func(documentID string) (*model.Documents, error) {
		return documents[documentID], nil
	})
	if err != nil {
		t.Fatalf("buildRequirementDocumentCardFiles() error = %v", err)
	}
	if len(got["P1"]) != 1 {
		t.Fatalf("P1 documents len = %d, want 1", len(got["P1"]))
	}
	if got["P1"][0].Name != "PRD_Overview.md" {
		t.Fatalf("P1 first name = %q, want PRD_Overview.md", got["P1"][0].Name)
	}
	if got["P1"][0].Body != "# PRD" {
		t.Fatalf("P1 first body = %q, want # PRD", got["P1"][0].Body)
	}
	if len(got["V1"]) != 1 {
		t.Fatalf("V1 documents len = %d, want 1", len(got["V1"]))
	}
	if got["V1"][0].Name != "API_Interface.ts" {
		t.Fatalf("V1 first name = %q, want API_Interface.ts", got["V1"][0].Name)
	}
	if got["V1"][0].Body != "export interface ApiResponse {}" {
		t.Fatalf("V1 first body = %q, want export interface ApiResponse {}", got["V1"][0].Body)
	}
}

func TestBuildRequirementDocumentGroups_IncludesTaskOutputAsset(t *testing.T) {
	t.Parallel()

	assets := []*model.RequirementAssets{
		{
			Id:                 "asset-task-output",
			AssetType:          "TASK_OUTPUT",
			Title:              "TASK-20260408-571cfc-output.md",
			RequirementNodeId:  sql.NullString{String: "node-v3", Valid: true},
			RequirementTaskId:  sql.NullString{String: "task-v3", Valid: true},
			DocumentId:         sql.NullString{String: "doc-task-output", Valid: true},
			RequirementPhaseId: sql.NullString{String: "phase-v", Valid: true},
			Extra:              `{"cardId":"V3"}`,
		},
	}
	nodeByID := map[string]*model.RequirementNodes{
		"node-v3": {
			Id:       "node-v3",
			NodeCode: "V3",
		},
	}
	documents := map[string]*model.Documents{
		"doc-task-output": {
			Id:      "doc-task-output",
			Title:   "TASK-20260408-571cfc-output.md",
			Content: "## Skill output",
		},
	}

	got, err := buildRequirementDocumentCardFiles(assets, nodeByID, func(documentID string) (*model.Documents, error) {
		return documents[documentID], nil
	})
	if err != nil {
		t.Fatalf("buildRequirementDocumentCardFiles() error = %v", err)
	}
	if len(got["V3"]) != 1 {
		t.Fatalf("V3 documents len = %d, want 1", len(got["V3"]))
	}
	if got["V3"][0].DocumentID != "doc-task-output" {
		t.Fatalf("V3 first document id = %q, want doc-task-output", got["V3"][0].DocumentID)
	}
	if got["V3"][0].Name != "TASK-20260408-571cfc-output.md" {
		t.Fatalf("V3 first name = %q, want TASK-20260408-571cfc-output.md", got["V3"][0].Name)
	}
	if got["V3"][0].Body != "## Skill output" {
		t.Fatalf("V3 first body = %q, want ## Skill output", got["V3"][0].Body)
	}
}

func TestRequirementAssetBody_UsesObjectBodyBeforeDocumentContent(t *testing.T) {
	t.Parallel()

	doc := &model.Documents{
		Id:      "doc-1",
		Content: `"db body"`,
		Extra:   `{"storageObject":{"id":"object-1"}}`,
	}
	asset := &model.RequirementAssets{Extra: `{"body":"asset body"}`}

	got := requirementAssetBodyWithResolver(asset, doc, func(document *model.Documents) (string, bool) {
		if document.Id != "doc-1" {
			t.Fatalf("resolver document id = %q", document.Id)
		}
		return "object body", true
	})

	if got != "object body" {
		t.Fatalf("body = %q, want object body", got)
	}
}

func TestArtifactRecordsToLifecycleDocuments(t *testing.T) {
	t.Parallel()

	got := artifactRecordsToLifecycleDocuments([]repo.ArtifactRecord{
		{
			ID:        "artifact-1",
			TaskID:    "task-1",
			Title:     "Competitor Report",
			FileName:  "report.md",
			Format:    "markdown",
			MimeType:  "text/markdown",
			SizeBytes: 123,
			ObjectKey: "space/s1/requirements/r1/artifacts/report.md",
			CreatedAt: 42,
		},
		{
			ID:       "artifact-2",
			TaskID:   "task-2",
			FileName: "prototype.html",
			Format:   "html",
			MimeType: "text/html",
		},
	})

	if len(got) != 2 {
		t.Fatalf("documents len = %d, want 2", len(got))
	}
	if got[0].ID != "artifact-1" || got[0].ArtifactID != "artifact-1" {
		t.Fatalf("first artifact ids = %q/%q, want artifact-1", got[0].ID, got[0].ArtifactID)
	}
	if got[0].Name != "Competitor Report" {
		t.Fatalf("first name = %q, want Competitor Report", got[0].Name)
	}
	if got[0].Body != "" {
		t.Fatalf("first body = %q, want empty lazy content", got[0].Body)
	}
	if got[0].PreviewSource != "task-result" {
		t.Fatalf("first preview source = %q, want task-result", got[0].PreviewSource)
	}
	if got[0].CreatedAt != 42 {
		t.Fatalf("first created_at = %d, want 42", got[0].CreatedAt)
	}
	if got[0].UpdatedAt != 42 {
		t.Fatalf("first updated_at = %d, want 42", got[0].UpdatedAt)
	}
	if got[1].Name != "prototype.html" {
		t.Fatalf("second name = %q, want prototype.html", got[1].Name)
	}
}

func TestNormalizeRequirementArtifactTypeQuery(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"FINAL":   "FINAL",
		"'FINAL'": "FINAL",
		`"FINAL"`: "FINAL",
		" draft ": "draft",
		"":        "",
	}
	for input, want := range cases {
		if got := normalizeRequirementArtifactTypeQuery(input); got != want {
			t.Fatalf("normalizeRequirementArtifactTypeQuery(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsSupportedRequirementArtifactTypeIncludesWorkItemInput(t *testing.T) {
	t.Parallel()

	if !isSupportedRequirementArtifactType(types.ArtifactTypeWorkItemInput) {
		t.Fatal("WORK_ITEM_INPUT must be a supported task_artifacts.artifact_type")
	}
	if !isSupportedRequirementArtifactType(types.ArtifactTypeDraft) || !isSupportedRequirementArtifactType(types.ArtifactTypeFinal) {
		t.Fatal("DRAFT and FINAL must stay supported")
	}
	if isSupportedRequirementArtifactType("INPUT") {
		t.Fatal("unknown artifact_type must stay rejected")
	}
}

func TestNormalizeWritableArtifactType(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"":                types.ArtifactTypeFinal,
		"final":           types.ArtifactTypeFinal,
		"work_item_input": types.ArtifactTypeWorkItemInput,
	} {
		got, err := normalizeWritableArtifactType(input)
		if err != nil {
			t.Fatalf("normalizeWritableArtifactType(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("normalizeWritableArtifactType(%q) = %q, want %q", input, got, want)
		}
	}
	if _, err := normalizeWritableArtifactType(types.ArtifactTypeDraft); err == nil {
		t.Fatal("DRAFT must be rejected for new writes")
	}
}

func TestRequirementDraftNexusHelpers(t *testing.T) {
	t.Parallel()

	projectID := requirementProjectID(&model.Requirements{
		ProjectId: sql.NullString{String: "project-from-row", Valid: true},
	}, lifecycleRequirementExtra{ProjectID: "project-from-extra"})
	if projectID != "project-from-row" {
		t.Fatalf("project id = %q, want project-from-row", projectID)
	}

	fallbackProjectID := requirementProjectID(&model.Requirements{}, lifecycleRequirementExtra{ProjectID: "project-from-extra"})
	if fallbackProjectID != "project-from-extra" {
		t.Fatalf("fallback project id = %q, want project-from-extra", fallbackProjectID)
	}

	idempotencyKey := requirementDraftMaterialSlug(
		&model.Requirements{Id: "req/1"},
		&model.WorkItems{Id: "wi/2"},
		"node/3",
		"draft.md",
	)
	if len(idempotencyKey) != len("aicp-draft-")+32 || !strings.HasPrefix(idempotencyKey, "aicp-draft-") {
		t.Fatalf("idempotency key = %q, want short aicp-draft hash", idempotencyKey)
	}
	if sameNameDifferentContent := requirementDraftMaterialSlug(
		&model.Requirements{Id: "req/1"},
		&model.WorkItems{Id: "wi/2"},
		"node/3",
		"draft.md",
		"content-hash-2",
	); sameNameDifferentContent == idempotencyKey {
		t.Fatalf("idempotency key should include content hash")
	}

	longID := strings.Repeat("x", 128)
	longKey := requirementDraftMaterialSlug(
		&model.Requirements{Id: longID},
		&model.WorkItems{Id: longID},
		longID,
		strings.Repeat("draft", 64)+".md",
	)
	if len(longKey) > 128 {
		t.Fatalf("long idempotency key length = %d, want <= 128: %q", len(longKey), longKey)
	}
}

func TestRequirementFinalNexusTargetExternalIDPrefersTicketTargets(t *testing.T) {
	t.Parallel()

	got := requirementFinalNexusTargetExternalID(requirementArtifactNexusUploadInput{
		RequirementRow: &model.Requirements{Id: "req-1"},
		WorkItem:       &model.WorkItems{Id: "wi-1"},
		NodeID:         "node-1",
		TaskID:         "task-1",
	})
	if got != "node-1" {
		t.Fatalf("target = %q, want node-1", got)
	}

	got = requirementFinalNexusTargetExternalID(requirementArtifactNexusUploadInput{
		RequirementRow: &model.Requirements{Id: "req-1"},
		WorkItem:       &model.WorkItems{Id: "wi-1"},
		TaskID:         "task-1",
	})
	if got != "req-1" {
		t.Fatalf("fallback target = %q, want req-1", got)
	}
}

func TestTaskArtifactsToLifecycleDocumentsOutput(t *testing.T) {
	t.Parallel()

	now := time.Unix(1781687366, 0).UTC()
	rows := []*model.TaskArtifact{
		{
			Id:                "artifact-1",
			TaskId:            sql.NullString{String: "task-1", Valid: true},
			RequirementNodeId: "node-1",
			Format:            "markdown",
			MimeType:          "text/markdown",
			FileName:          sql.NullString{String: "report.md", Valid: true},
			Title:             sql.NullString{String: "Final Report", Valid: true},
			SizeBytes:         sql.NullInt64{Int64: 123, Valid: true},
			WorkItemId:        sql.NullString{String: "wi-1", Valid: true},
			ArtifactType:      "FINAL",
			CreatedAt:         now,
			UpdatedAt:         now,
		},
	}
	got := taskArtifactsToLifecycleDocumentsOutput(rows)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].ArtifactID != "artifact-1" || got[0].WorkItemID != "wi-1" || got[0].ArtifactType != "FINAL" {
		t.Fatalf("unexpected artifact output: %#v", got[0])
	}
	if got[0].Name != "Final Report" || got[0].FileName != "report.md" {
		t.Fatalf("unexpected names: %#v", got[0])
	}
}

func TestSortedLifecycleDocumentOutputsNewestFirst(t *testing.T) {
	t.Parallel()

	files := []types.LifecycleDocumentOutput{
		{ID: "old-doc", Name: "旧文档", CreatedAt: time.Date(2026, 5, 28, 10, 0, 0, 0, time.UTC).Unix(), UpdatedAt: time.Date(2026, 5, 29, 11, 0, 0, 0, time.UTC).Unix()},
		{ID: "new-artifact", Name: "新产物", CreatedAt: time.Date(2026, 5, 29, 10, 0, 0, 0, time.UTC).Unix()},
		{ID: "middle-doc", Name: "中间文档", CreatedAt: time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC).Unix()},
	}

	got := sortedLifecycleDocumentOutputs(files)
	if len(got) != 3 {
		t.Fatalf("files len = %d, want 3", len(got))
	}
	if got[0].ID != "old-doc" || got[1].ID != "new-artifact" || got[2].ID != "middle-doc" {
		t.Fatalf("unexpected order: %#v", got)
	}
	if files[0].ID != "old-doc" {
		t.Fatalf("sortedLifecycleDocumentOutputs mutated input: %#v", files)
	}
}
