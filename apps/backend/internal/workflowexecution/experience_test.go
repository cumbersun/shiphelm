package workflowexecution

import (
	"encoding/json"
	"testing"
)

func TestFileOutputUsesRealFiles(t *testing.T) {
	nodes, err := ParseGraph(json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"files","type":"FILE","required":true}]}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(output string) string {
		return "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[` + output + `]}` + "\n```"
	}
	for _, name := range []string{"prd.md", "preview.html", "cases.xlsx"} {
		body := wrap(`{"outputId":"files","type":"FILE","materials":[{"title":"产物","localFileRef":{"relativePath":"` + name + `","evidence":{"kind":"reply_link"}}}]}`)
		if _, status := ParseDocumentResult(body, "i", "s", 1, nodes[0].Outputs); status != "SUCCEEDED" {
			t.Fatalf("%s: %s", name, status)
		}
	}
	if _, status := ParseDocumentResult(wrap(`{"outputId":"files","type":"FILE","content":"fake file"}`), "i", "s", 1, nodes[0].Outputs); status != "FAILED" {
		t.Fatal("inline text accepted as file")
	}
}
func TestFormConfirmationRequiresSavedValuesWithoutAI(t *testing.T) {
	out := Output{BaseValues: Values{"title": "old"}, DraftValues: Values{"title": "new"}}
	if err := validateSavedForm(out, Values{"title": "old"}); err == nil {
		t.Fatal("unsaved form allowed")
	}
	out.DraftValues["title"] = "old"
	if err := validateSavedForm(out, Values{"title": "old"}); err != nil {
		t.Fatal("saved form must confirm without AI", err)
	}
	run := "valid-check-run"
	out.SourceRunID = &run
	if err := validateSavedForm(out, Values{"title": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := validateSavedForm(out, Values{"title": "concurrent edit"}); err == nil {
		t.Fatal("stale business values accepted")
	}
	out.BaseValues["title"], out.DraftValues["title"] = "edited", "edited"
	if err := validateSavedForm(out, Values{"title": "edited"}); err != nil {
		t.Fatal("editing reset historical check", err)
	}
}
func TestReprocessAffectsOnlyConfirmedSuccessors(t *testing.T) {
	steps := []Step{{ID: "a", Status: "CONFIRMED", StepOrder: 1}, {ID: "b", Status: "READY", StepOrder: 2}, {ID: "c", Status: "CONFIRMED", StepOrder: 3}, {ID: "d", Status: "LOCKED", StepOrder: 4}}
	if ids := reprocessTargets(steps, 1, false); len(ids) != 1 || ids[0] != "a" {
		t.Fatal(ids)
	}
	if ids := reprocessTargets(steps, 1, true); len(ids) != 2 || ids[0] != "a" || ids[1] != "c" {
		t.Fatal(ids)
	}
}
