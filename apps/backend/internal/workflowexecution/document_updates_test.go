package workflowexecution

import "testing"

func TestDocumentUpdateContract(t *testing.T) {
	for _, action := range []string{"update", "create"} {
		identity := ""
		if action == "update" {
			identity = `,"materialId":"existing","expectedContentVersion":"run:old"`
		}
		text := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"doc","type":"FILE","materials":[{"title":"方案","operation":"` + action + `"` + identity + `,"localFileRef":{"relativePath":"docs/plan.md","evidence":{"kind":"reply_link"}}}]}]}` + "\n```"
		_, status := ParseDocumentResult(text, "i", "s", 1, []OutputDeclaration{{ID: "doc", Type: "FILE"}})
		if status != "SUCCEEDED" {
			t.Fatalf("%s rejected: %s", action, status)
		}
	}
}

func TestMergeDocumentUpdates(t *testing.T) {
	ref := func(p string) *LocalDocumentRef { return &LocalDocumentRef{RelativePath: p} }
	old := DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: "o", MaterialID: "m", ContentVersion: "v1"}, SourceType: "LOCAL_FILE", GatewayID: "g", WorkspaceRef: "w", LocalFileRef: ref("docs/a.md"), Title: "same", ArtifactID: "registered"}
	source := DocumentMaterial{GatewayID: "g", WorkspaceRef: "w", SourceRunID: "r2", SourceType: "LOCAL_FILE"}
	out := Output{ID: "o", Materials: []DocumentMaterial{old}}
	update := DocumentReference{Operation: "update", MaterialID: "m", ExpectedContentVersion: "v1", Title: "changed", LocalFileRef: ref("docs/a.md")}
	got, err := mergeDocumentReferences(out, []DocumentReference{update}, source, nil)
	if err != nil || len(got) != 1 || got[0].MaterialID != "m" || got[0].Revision != 2 || got[0].ArtifactID != "" || got[0].ContentVersion == "v1" {
		t.Fatalf("mutable update: %+v %v", got, err)
	}
	// Legacy replies using the same path update without guessing by title.
	legacy := update
	legacy.Operation = ""
	legacy.MaterialID = ""
	legacy.ExpectedContentVersion = ""
	got, err = mergeDocumentReferences(out, []DocumentReference{legacy}, source, nil)
	if err != nil || len(got) != 1 || got[0].MaterialID != "m" {
		t.Fatal("legacy same-path update", err)
	}
	create := DocumentReference{Operation: "create", Title: "same", LocalFileRef: ref("docs/b.md")}
	got, err = mergeDocumentReferences(out, []DocumentReference{create}, source, nil)
	if err != nil || len(got) != 2 || got[1].Revision != 1 {
		t.Fatal("explicit new document", err)
	}
	if _, err = mergeDocumentReferences(out, []DocumentReference{update}, source, map[string]bool{"m": true}); err == nil {
		t.Fatal("protected overwrite allowed")
	}
	update.LocalFileRef = ref("docs/new.md")
	got, err = mergeDocumentReferences(out, []DocumentReference{update}, source, map[string]bool{"m": true})
	if err != nil || len(got) != 2 || got[0].ContentVersion != "v1" || got[0].SupersededBy != got[1].MaterialID || got[1].Revision != 2 {
		t.Fatalf("history lost: %+v %v", got, err)
	}
	if _, err = mergeDocumentReferences(out, []DocumentReference{update}, source, nil); err == nil {
		t.Fatal("mutable update moved path")
	}
	update.LocalFileRef = ref("docs/a.md")
	update.ExpectedContentVersion = "stale"
	if _, err = mergeDocumentReferences(out, []DocumentReference{update}, source, nil); err == nil {
		t.Fatal("stale update accepted")
	}
}
