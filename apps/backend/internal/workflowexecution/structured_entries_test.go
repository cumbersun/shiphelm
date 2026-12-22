package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStructuredEntriesSelectionAndPinnedContent(t *testing.T) {
	run := "run-1"
	out := Output{ID: "out", OutputID: "history", SourceRunID: &run, DraftValues: Values{
		"display":      map[string]any{"mode": "LIST", "listField": "requirements", "titleField": "title"},
		"requirements": []any{map[string]any{"title": "A", "url": "https://example.com/a"}, map[string]any{"title": "B", "url": "https://example.com/b"}},
	}}
	snapshot := Snapshot{}
	materials := structuredMaterials(out, "历史需求", snapshot)
	if len(materials) != 2 || len(nextMaterialRefs(materials)) != 2 {
		t.Fatal(materials)
	}
	snapshot.ExcludedEntries = map[string]bool{materials[0].MaterialID: true}
	refs := nextMaterialRefs(structuredMaterials(out, "历史需求", snapshot))
	if len(refs) != 1 || refs[0] != materials[1].MaterialRef {
		t.Fatal(refs)
	}
	raw, _ := json.Marshal(out.DraftValues)
	body, err := structuredEntryContent(raw, out, refs[0])
	if err != nil || strings.Contains(body, "example.com/a") || !strings.Contains(body, "example.com/b") {
		t.Fatalf("%s %v", body, err)
	}
	snapshot.ExcludedOutputs = map[string]bool{"history": true}
	snapshot.ExcludedEntries[materials[1].MaterialID] = false
	if refs := nextMaterialRefs(structuredMaterials(out, "历史需求", snapshot)); len(refs) != 1 {
		t.Fatal("legacy exclusion cannot restore one entry", refs)
	}
	nextRun := "run-2"
	out.SourceRunID = &nextRun
	snapshot.ExcludedOutputs = nil
	if len(nextMaterialRefs(structuredMaterials(out, "历史需求", snapshot))) != 2 {
		t.Fatal("old row exclusions leaked to new result")
	}
	if structuredReferenceRun(out, materials[1].MaterialRef) != run {
		t.Fatal("pinned reference lost old run")
	}
	if _, err := structuredEntryContent(raw, out, MaterialRef{OutputRecordID: out.ID, MaterialID: "out:entry:run-1:99", ContentVersion: "run:run-1:history"}); err == nil {
		t.Fatal("invalid entry accepted")
	}
	legacy, err := structuredEntryContent(raw, out, structuredMaterial(out, "历史需求", false).MaterialRef)
	if err != nil || !strings.Contains(legacy, "example.com/a") {
		t.Fatal("legacy whole-output reference broken")
	}
}

func TestStructuredEntrySelectionContract(t *testing.T) {
	var snapshot Snapshot
	if err := json.Unmarshal([]byte(`{"excludedOutputs":{"history":true},"excludedEntries":{"out:entry:run:1":false}}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	run := "run"
	out := Output{ID: "out", OutputID: "history", SourceRunID: &run}
	if err := json.Unmarshal([]byte(`{"display":{"mode":"LIST","listField":"items","titleField":"title"},"items":[null,{"title":"kept"},{"title":"excluded"}]}`), &out.DraftValues); err != nil {
		t.Fatal(err)
	}
	materials := structuredMaterials(out, "history", snapshot)
	if len(materials) != 2 || *materials[0].EntryIndex != 1 || materials[0].ExcludedFromNext || !materials[1].ExcludedFromNext {
		t.Fatal(materials)
	}
	out.StructuredMaterials = materials
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Output
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.StructuredMaterials[0].MaterialRef != materials[0].MaterialRef {
		t.Fatal("entry identity lost over API")
	}
	var request SelectDocumentRequest
	raw, _ = json.Marshal(Values{"materialId": materials[0].MaterialID, "outputRecordId": out.ID, "selected": true, "expectedMaterialVersion": 4, "expectedInputRevision": 1})
	if err := json.Unmarshal(raw, &request); err != nil || request.MaterialID != materials[0].MaterialID || !request.Selected {
		t.Fatal(request, err)
	}
	encoded, _ := json.Marshal(snapshot)
	if !strings.Contains(string(encoded), `"out:entry:run:1":false`) {
		t.Fatal("explicit restore lost")
	}
}

func TestStructuredDeliverableUsageAndPublication(t *testing.T) {
	run := "run"
	out := Output{ID: "out", OutputID: "json", SourceRunID: &run, DraftValues: Values{"display": map[string]any{"mode": "LIST", "listField": "rows", "titleField": "title"}, "rows": []any{map[string]any{"title": "a"}, map[string]any{"title": "b"}}}}
	docs := structuredReviewMaterials(out, "交付结果", Snapshot{}, "DELIVERABLE")
	if len(docs) != 1 || docs[0].MaterialID != "out" || docs[0].Type != "JSON" {
		t.Fatal(docs)
	}
	docs[0].PublishedArtifactID = "published"
	out.Materials = docs
	if structuredReviewMaterials(out, "交付结果", Snapshot{}, "DELIVERABLE")[0].PublishedArtifactID != "published" {
		t.Fatal("publication lost")
	}
	if len(structuredReviewMaterials(out, "参考", Snapshot{}, "REFERENCE")) != 2 {
		t.Fatal("reference rows lost")
	}
}
