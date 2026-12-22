package workflowexecution

import "testing"

func TestMaterialFlowDefaultsAndFinalUsage(t *testing.T) {
	legacy := DocumentMaterial{MaterialRef: MaterialRef{MaterialID: "legacy"}}
	excluded := legacy
	excluded.MaterialID = "excluded"
	excluded.ExcludedFromNext = true
	old := legacy
	old.MaterialID = "old"
	old.SupersededBy = "legacy"
	refs := nextMaterialRefs([]DocumentMaterial{legacy, excluded, old})
	if len(refs) != 1 || refs[0].MaterialID != "legacy" {
		t.Fatalf("unexpected defaults: %+v", refs)
	}
	docs := []ReviewDocument{{Usage: "REFERENCE"}, {Usage: "DELIVERABLE"}, {DocumentMaterial: DocumentMaterial{Type: "TEXT"}}}
	if got := finalDeliveryDocuments(docs); len(got) != 2 {
		t.Fatalf("final documents: %+v", got)
	}
}

func TestStructuredLinksAreCarryableButNotFinalDocuments(t *testing.T) {
	run := "run"
	out := Output{ID: "o", OutputID: "history", SourceRunID: &run, DraftValues: Values{"links": []string{"https://example.com"}}}
	m := structuredMaterial(out, "历史需求", false)
	if m.MaterialID != "o" || m.ContentVersion != "run:run:history" {
		t.Fatal(m)
	}
	if len(nextMaterialRefs([]DocumentMaterial{m})) != 1 {
		t.Fatal("structured links excluded")
	}
}

func TestDeliverableAlwaysCarried(t *testing.T) {
	materials := []DocumentMaterial{{MaterialRef: MaterialRef{MaterialID: "delivery"}, ExcludedFromNext: true}, {MaterialRef: MaterialRef{MaterialID: "old"}, SupersededBy: "delivery"}}
	refs := outputMaterialRefs(materials, "DELIVERABLE")
	if len(refs) != 1 || refs[0].MaterialID != "delivery" {
		t.Fatal(refs)
	}
	if len(outputMaterialRefs(materials, "REFERENCE")) != 0 {
		t.Fatal("reference exclusion ignored")
	}
}

func TestLegacyDocumentUsageMatchesConfigurationDefault(t *testing.T) {
	for _, kind := range []string{"FILE", "TEXT", "MARKDOWN", "HTML"} {
		if outputUsage(OutputDeclaration{Type: kind}) != "DELIVERABLE" {
			t.Fatalf("%s missing delivery default", kind)
		}
		if outputUsage(OutputDeclaration{Type: kind, Usage: "REFERENCE"}) != "REFERENCE" {
			t.Fatal("explicit reference overridden")
		}
	}
	if outputUsage(OutputDeclaration{Type: "JSON"}) != "REFERENCE" {
		t.Fatal("JSON must remain reference")
	}
}

func TestFinalDeliveryUsesResolvedUsage(t *testing.T) {
	docs := []ReviewDocument{{DocumentMaterial: DocumentMaterial{Type: "JSON"}}, {DocumentMaterial: DocumentMaterial{Type: "JSON"}, Usage: "DELIVERABLE"}, {DocumentMaterial: DocumentMaterial{Type: "MARKDOWN"}, Usage: "REFERENCE"}, {DocumentMaterial: DocumentMaterial{Type: "MARKDOWN"}}}
	got := finalDeliveryDocuments(docs)
	if len(got) != 2 || got[0].Usage != "DELIVERABLE" || got[1].Type != "MARKDOWN" {
		t.Fatal(got)
	}
}

func TestExplicitUsageOverridesEveryFormat(t *testing.T) {
	for _, kind := range []string{"FILE", "TEXT", "MARKDOWN", "HTML", "LINK", "JSON"} {
		for _, usage := range []string{"REFERENCE", "DELIVERABLE"} {
			if outputUsage(OutputDeclaration{Type: kind, Usage: usage}) != usage {
				t.Fatalf("%s overrode %s", kind, usage)
			}
		}
	}
}
