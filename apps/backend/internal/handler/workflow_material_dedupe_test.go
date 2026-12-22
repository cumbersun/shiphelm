package handler

import (
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"testing"
)

func TestWorkflowMaterialCrossSourceDeduplication(t *testing.T) {
	wf := []lc.Material{
		{ID: "workflow-link", Name: "Dapp基本用法", OriginIDs: []string{"artifact:a"}, Kind: "LINK", SourceURL: "https://team.feishu.cn/docx/Token"},
		{ID: "local", Name: "本地.md"},
	}
	platform := []lc.Material{
		{ID: "document:phase", Name: "v1 · Dapp基本用法", OriginIDs: []string{"artifact:a", "document:phase"}, Kind: "LINK"},
		{ID: "artifact:b", Name: "Dapp基本用法", OriginIDs: []string{"artifact:b"}, Kind: "LINK", SourceURL: "https://TEAM.feishu.cn/docx/Token/#section"},
		{ID: "different", Name: "Dapp基本用法", Kind: "LINK", SourceURL: "https://team.feishu.cn/docx/Other"},
		{ID: "same-name", Name: "本地.md"},
	}
	rows := mergeWorkflowMaterials(wf, platform, "")
	want := []string{"workflow-link", "local", "different", "same-name"}
	if len(rows) != len(want) {
		t.Fatalf("duplicate sources: %+v", rows)
	}
	for i, id := range want {
		if rows[i].ID != id {
			t.Fatal(rows)
		}
	}
	// Existing selections remain resolvable by their original request IDs.
	rows = mergeWorkflowMaterials(wf, platform, "artifact:b")
	found := false
	for _, row := range rows {
		if row.ID == "artifact:b" {
			found = true
		}
	}
	if !found {
		t.Fatal("old selected ID no longer resolvable")
	}
}

func TestWorkflowMaterialIdentityBoundaries(t *testing.T) {
	rows := mergeWorkflowMaterials(nil, []lc.Material{
		{ID: "one", OriginIDs: []string{"document:x"}, Name: "same"},
		{ID: "two", OriginIDs: []string{"artifact:x"}, Name: "same"},
		{ID: "three", Kind: "LINK", SourceURL: "https://example.com/docx/x"},
		{ID: "four", Kind: "LINK", SourceURL: "https://example.com/docx/x"},
	}, "")
	if len(rows) != 4 {
		t.Fatal("merged unrelated identities", rows)
	}
	// A source record can bridge a document ID and artifact ID; keep the first.
	rows = mergeWorkflowMaterials([]lc.Material{{ID: "wf", OriginIDs: []string{"artifact:a"}}}, []lc.Material{
		{ID: "doc", OriginIDs: []string{"document:d"}},
		{ID: "bridge", OriginIDs: []string{"document:d", "artifact:a"}},
	}, "")
	if len(rows) != 1 || rows[0].ID != "wf" {
		t.Fatal("aliases not merged", rows)
	}
}

func TestWorkflowMaterialSourceMappingAndPriority(t *testing.T) {
	wf := workflowMaterialDisplay(we.DocumentMaterial{
		MaterialRef: we.MaterialRef{MaterialID: "wf"}, Type: "MARKDOWN", Title: "Dapp基本用法",
		ManualArtifact: &we.ManualArtifact{ID: "linked", Kind: "LINK", URL: "https://team.feishu.cn/docx/abc"},
	})
	local := workflowMaterialDisplay(we.DocumentMaterial{
		MaterialRef: we.MaterialRef{MaterialID: "local"}, Title: "本地.md",
		BrowserFile: &we.BrowserDocument{Name: "本地.md"}, PublishedArtifactID: "published",
	})
	docs := types.LifecycleRequirementDocuments{{Cards: []types.LifecycleRequirementDocumentCard{{Files: []types.LifecycleDocumentOutput{
		{ArtifactID: "linked", DocumentID: "phase-doc", Name: "v1 · Dapp基本用法", ArtifactKind: "LINK", SourceURL: "https://team.feishu.cn/docx/abc"},
		{ArtifactID: "another-link-record", Name: "Dapp基本用法", ArtifactKind: "LINK", SourceURL: "https://team.feishu.cn/docx/abc"},
		{ArtifactID: "published", Name: "上传后文件.md"},
	}}}}}
	platform, err := workflowRequirementMaterials(docs, "", func(string) (string, error) { t.Fatal("listing fetched content"); return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	rows := mergeWorkflowMaterials([]lc.Material{wf, local}, platform, "")
	if len(rows) != 2 || rows[0].ID != "wf" || rows[1].ID != "local" {
		t.Fatal(rows)
	}
	if platform[0].OriginIDs[1] != "document:phase-doc" {
		t.Fatal(platform)
	}
}

func TestLarkMaterialIdentityPreservesDistinctDocuments(t *testing.T) {
	base := "https://team.feishu.cn/docx/abc"
	for _, other := range []string{
		"https://other.feishu.cn/docx/abc",
		"https://team.feishu.cn/docx/ABC",
		"https://team.feishu.cn/wiki/abc",
		"https://team.feishu.cn/docx/abc?sheet=another",
	} {
		if larkMaterialIdentity(base) == larkMaterialIdentity(other) {
			t.Fatal("merged distinct URL", other)
		}
	}
	for _, bad := range []string{"https://feishu.cn.evil.test/docx/abc", "https://team.feishu.cn/", "not a URL"} {
		if larkMaterialIdentity(bad) != "" {
			t.Fatal("invalid identity", bad)
		}
	}
}
