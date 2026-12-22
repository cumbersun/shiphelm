package workflowexecution

import "testing"

func TestReplaceManualDocument(t *testing.T) {
	old := DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: "o", MaterialID: "m", ContentVersion: "old"}, BrowserFile: &BrowserDocument{ID: "old-file"}, PublishedArtifactID: "published", Selected: true}
	replacement := DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: "o", MaterialID: "new", ContentVersion: "new"}, BrowserFile: &BrowserDocument{ID: "new-file"}}
	for _, protected := range []bool{false, true} {
		rows, err := replaceManualDocument([]DocumentMaterial{old}, old.MaterialRef, replacement, map[string]bool{"m": protected})
		if err != nil {
			t.Fatal(err)
		}
		if protected {
			if len(rows) != 2 || rows[0].SupersededBy != "new" || rows[0].BrowserFile.ID != "old-file" {
				t.Fatal(rows)
			}
		} else if len(rows) != 1 || rows[0].MaterialID != "m" || rows[0].BrowserFile.ID != "new-file" || rows[0].PublishedArtifactID != "published" {
			t.Fatal(rows)
		}
	}
	stale := old.MaterialRef
	stale.ContentVersion = "stale"
	if _, err := replaceManualDocument([]DocumentMaterial{old}, stale, replacement, nil); err == nil {
		t.Fatal("stale write accepted")
	}
	old.BrowserFile = nil
	if _, err := replaceManualDocument([]DocumentMaterial{old}, old.MaterialRef, replacement, nil); err == nil {
		t.Fatal("generated file accepted")
	}
}
