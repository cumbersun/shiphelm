package handler

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequirementMaterialsAllDocuments(t *testing.T) {
	docs := types.LifecycleRequirementDocuments{{PhaseName: "设计", Cards: []types.LifecycleRequirementDocumentCard{
		{CardID: "one", Title: "任务一", Files: []types.LifecycleDocumentOutput{{DocumentID: "a", Name: "A", Body: "body", WorkItemID: "one"}}},
		{CardID: "two", Title: "任务二", Files: []types.LifecycleDocumentOutput{{DocumentID: "b", Name: "B", Body: "body", WorkItemID: "two"}, {DocumentID: "a", Name: "A", Body: "body"}}},
	}}}
	rows, err := requirementMaterials(docs, "", nil)
	if err != nil || len(rows) != 2 || rows[1].ID != "document:b" || rows[1].Source != "设计 / 任务二" || rows[0].Content != "" {
		t.Fatalf("%+v %v", rows, err)
	}
	rows, err = requirementMaterials(nil, "", nil)
	if err != nil || len(rows) != 0 {
		t.Fatal("invented task document", rows, err)
	}
	reads := 0
	docs[0].Cards[1].Files = []types.LifecycleDocumentOutput{{ArtifactID: "file", Name: "File", Format: "md", SizeBytes: 10}}
	fetch := func(id string) ([]byte, error) {
		reads++
		if id != "file" {
			t.Fatal(id)
		}
		return []byte("preview"), nil
	}
	rows, err = requirementMaterials(docs, "", fetch)
	if err != nil || reads != 0 {
		t.Fatal("list fetched attachment", err)
	}
	rows, err = requirementMaterials(docs, "artifact:file", fetch)
	if err != nil || reads != 1 || rows[1].Content != "preview" {
		t.Fatal(rows, err)
	}
}

func TestRequirementMaterialsHTTPContract(t *testing.T) {
	h := NewExecutionHandler(&executionServiceFake{})
	h.materialsLoader = func(_ *http.Request, user, task, id string) ([]localconversation.Material, error) {
		if user != "owner" || task != "work" {
			t.Fatal("wrong scope")
		}
		return requirementMaterials(types.LifecycleRequirementDocuments{{PhaseName: "设计", Cards: []types.LifecycleRequirementDocumentCard{{Title: "其他任务", Files: []types.LifecycleDocumentOutput{{DocumentID: "doc", Name: "方案", Body: "body", WorkItemID: "other"}}}}}}, id, nil)
	}
	for _, query := range []string{"", "?id=document:doc"} {
		req := httptest.NewRequest("GET", "/"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
		req = pathvar.WithVars(req, map[string]string{"work_item_id": "work"})
		rec := httptest.NewRecorder()
		h.Materials(rec, req)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body)
		}
		var body struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		var item localconversation.Material
		if query == "" {
			var list struct {
				Items []localconversation.Material `json:"items"`
			}
			_ = json.Unmarshal(body.Data, &list)
			if len(list.Items) != 1 {
				t.Fatal(string(body.Data))
			}
			item = list.Items[0]
			if item.Content != "" {
				t.Fatal("list leaked body")
			}
		} else {
			_ = json.Unmarshal(body.Data, &item)
			if item.Content != "body" {
				t.Fatal(item)
			}
		}
		if item.Source != "设计 / 其他任务" || item.ID != "document:doc" {
			t.Fatal(item)
		}
	}
}

type materialDocumentSourceFake struct {
	docs      types.LifecycleRequirementDocuments
	artifacts []types.LifecycleDocumentOutput
	err       error
	calls     int
}

func (f *materialDocumentSourceFake) GetRequirementDocuments(id string) (types.LifecycleRequirementDocuments, error) {
	if id != "req" {
		return nil, errors.New("wrong requirement")
	}
	return f.docs, nil
}
func (f *materialDocumentSourceFake) ListRequirementArtifacts(id string, q types.ListRequirementArtifactsQuery) (*types.RequirementArtifactsListResponse, error) {
	f.calls++
	if id != "req" || q.Scope != "requirement" || q.WorkItemID != "" {
		return nil, errors.New("wrong artifact scope")
	}
	return &types.RequirementArtifactsListResponse{Artifacts: f.artifacts}, f.err
}
func TestLoadRequirementMaterialDocumentsIncludesDirectUploads(t *testing.T) {
	source := &materialDocumentSourceFake{
		docs:      types.LifecycleRequirementDocuments{{PhaseName: "设计", Cards: []types.LifecycleRequirementDocumentCard{{Files: []types.LifecycleDocumentOutput{{ArtifactID: "spring", Name: "春天.md", Format: "md"}}}}}},
		artifacts: []types.LifecycleDocumentOutput{{ArtifactID: "skill", Name: "SKILL.md", Format: "md"}},
	}
	docs, err := loadRequirementMaterialDocuments(source, "req")
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	fetch := func(id string) ([]byte, error) {
		reads++
		if id != "skill" {
			t.Fatalf("unexpected artifact %s", id)
		}
		return []byte("skill body"), nil
	}
	rows, err := requirementMaterials(docs, "", fetch)
	if err != nil || len(rows) != 2 || source.calls != 1 || reads != 0 {
		t.Fatalf("rows=%+v calls=%d reads=%d err=%v", rows, source.calls, reads, err)
	}
	rows, err = requirementMaterials(docs, "artifact:skill", fetch)
	if err != nil || reads != 1 || rows[1].Name != "SKILL.md" || rows[1].Content != "skill body" || rows[1].Source != "需求文档" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	source.err = errors.New("permission denied")
	if _, err := loadRequirementMaterialDocuments(source, "req"); !errors.Is(err, source.err) {
		t.Fatalf("permission failure swallowed: %v", err)
	}
}

func TestMaterialDisplayMetadata(t *testing.T) {
	docs := types.LifecycleRequirementDocuments{{Cards: []types.LifecycleRequirementDocumentCard{{Files: []types.LifecycleDocumentOutput{
		{DocumentID: "link", Name: "在线方案", ArtifactKind: "LINK", Format: "markdown"},
		{DocumentID: "file", Name: "方案", FileName: "plan.html", Format: "markdown"},
	}}}}}
	rows, err := requirementMaterials(docs, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rows)
	var payload []map[string]any
	_ = json.Unmarshal(raw, &payload)
	if payload[0]["kind"] != "LINK" || payload[1]["fileName"] != "plan.html" || payload[1]["format"] != "markdown" {
		t.Fatalf("missing display metadata: %s", raw)
	}
}

func TestWorkflowMaterialDisplayMetadata(t *testing.T) {
	link := workflowMaterialDisplay(we.DocumentMaterial{Type: "MARKDOWN", Title: "在线方案", ManualArtifact: &we.ManualArtifact{Kind: "LINK"}})
	if link.Kind != "LINK" || link.Format != "MARKDOWN" {
		t.Fatal(link)
	}
	file := workflowMaterialDisplay(we.DocumentMaterial{Type: "MARKDOWN", BrowserFile: &we.BrowserDocument{Name: "plan.pdf"}})
	if file.Kind == "LINK" || file.FileName != "plan.pdf" {
		t.Fatal(file)
	}
}

func TestWorkflowExternalLinkDisplay(t *testing.T) {
	got := workflowMaterialDisplay(we.DocumentMaterial{Type: "FILE", Title: "参考", URL: "https://example.com/item", SourceType: "EXTERNAL_LINK"})
	if got.Kind != "LINK" || got.SourceURL != "https://example.com/item" || got.LinkLabel != "链接" {
		t.Fatal(got)
	}
}
