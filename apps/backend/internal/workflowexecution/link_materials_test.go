package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestFileMaterialsAcceptGenericLinksAndEmptyResults(t *testing.T) {
	for _, materials := range []string{`[]`, `[{"title":"参考","url":"https://example.com/item?id=1","metadata":{"note":"依据"},"display":{"detailFields":[{"field":"note","label":"说明"}]}}]`, `[{"title":"参考","url":"https://example.com/a"},{"title":"文件","localFileRef":{"relativePath":"a.md","evidence":{"kind":"reply_link"}}}]`} {
		body := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"docs","type":"FILE","materials":` + materials + `}]}` + "\n```"
		got := ParseDocumentResults(body, "i", "s", 1, []OutputDeclaration{{ID: "docs", Type: "FILE"}})
		if len(got.Outputs) != 1 || len(got.Issues) > 0 {
			t.Fatalf("%s: %+v", materials, got)
		}
	}
}
func TestFileMaterialsRejectUnsafeOrAmbiguousLinks(t *testing.T) {
	for _, link := range []string{"javascript:alert(1)", "/relative", "https://u:p@example.com", "file:///tmp/a", "https://"} {
		raw, _ := json.Marshal(map[string]any{"schemaVersion": 1, "instanceId": "i", "stepId": "s", "inputRevision": 1, "outputs": []any{map[string]any{"outputId": "docs", "type": "FILE", "materials": []any{map[string]any{"title": "x", "url": link}}}}})
		got := ParseDocumentResults("```workflow-result\n"+string(raw)+"\n```", "i", "s", 1, []OutputDeclaration{{ID: "docs", Type: "FILE"}})
		if len(got.Issues) != 1 {
			t.Fatal(link, got)
		}
	}
}

func TestLinkMaterialVersionsAndIdentity(t *testing.T) {
	source := DocumentMaterial{SourceType: "LOCAL_FILE", SourceRunID: "r1", OutputID: "docs", Type: "FILE", GatewayID: "g", WorkspaceRef: "w"}
	out := Output{ID: "o"}
	refs := []DocumentReference{{Title: "同名", URL: "https://example.com/a"}, {Title: "同名", URL: "https://example.com/b"}}
	rows, err := mergeDocumentReferences(out, refs, source, nil)
	if err != nil || len(rows) != 2 || rows[0].GatewayID != "" || rows[0].SourceType != "EXTERNAL_LINK" {
		t.Fatal(rows, err)
	}
	out.Materials = rows
	source.SourceRunID = "r2"
	rows, err = mergeDocumentReferences(out, []DocumentReference{{Operation: "update", MaterialID: rows[0].MaterialID, ExpectedContentVersion: rows[0].ContentVersion, Title: "更新", URL: "https://example.com/new"}}, source, nil)
	if err != nil || len(rows) != 2 || rows[0].MaterialID != out.Materials[0].MaterialID || rows[0].URL != "https://example.com/new" {
		t.Fatal(rows, err)
	}
	out.Materials = rows
	source.SourceRunID = "r3"
	updated := DocumentReference{Operation: "update", MaterialID: rows[0].MaterialID, ExpectedContentVersion: rows[0].ContentVersion, Title: "保护版本", URL: rows[0].URL}
	rows, err = mergeDocumentReferences(out, []DocumentReference{updated}, source, map[string]bool{rows[0].MaterialID: true})
	if err != nil || len(rows) != 3 || rows[0].SupersededBy != rows[2].MaterialID {
		t.Fatal(rows, err)
	}
	if _, err = mergeDocumentReferences(out, []DocumentReference{{Operation: "update", MaterialID: updated.MaterialID, ExpectedContentVersion: "stale", URL: updated.URL}}, source, nil); err == nil {
		t.Fatal("accepted stale version")
	}
}

func TestFileMaterialsRejectMixedAndDuplicateSources(t *testing.T) {
	for _, entries := range []string{
		`[{"title":"x","url":"https://example.com","localFileRef":{"relativePath":"a.md","evidence":{"kind":"reply_link"}}}]`,
		`[{"title":"x","url":"https://example.com"},{"title":"y","url":"https://example.com"}]`,
		`null`,
	} {
		raw := `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"docs","type":"FILE","materials":` + entries + `}]}`
		got := ParseDocumentResults("```workflow-result\n"+raw+"\n```", "i", "s", 1, []OutputDeclaration{{ID: "docs", Type: "FILE"}})
		if len(got.Issues) != 1 {
			t.Fatal(entries, got)
		}
	}
}
