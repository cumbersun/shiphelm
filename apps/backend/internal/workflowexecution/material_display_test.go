package workflowexecution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMaterialDisplayResultContract(t *testing.T) {
	base := `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"doc","type":"FILE","materials":[{"title":"材料","localFileRef":{"relativePath":"docs/a.md","evidence":{"kind":"reply_link"}},"metadata":{"context":"业务依据","score":2,"checked":false},"display":{"detailFields":[{"field":"context","label":"关联说明"},{"field":"score","label":"评分"}]}}]}]}`
	parse := func(raw string) ([]DocumentResult, string) {
		return ParseDocumentResult("```workflow-result\n"+raw+"\n```", "i", "s", 1, []OutputDeclaration{{ID: "doc", Type: "FILE"}})
	}
	docs, status := parse(base)
	if status != "SUCCEEDED" {
		t.Fatal(status)
	}
	raw, _ := json.Marshal(docs[0].Materials[0])
	if !strings.Contains(string(raw), `"context":"业务依据"`) {
		t.Fatal(string(raw))
	}
	for _, bad := range []string{strings.Replace(base, `"score":2`, `"score":{}`, 1), strings.Replace(base, `"detailFields":[`, `"script":"alert(1)","detailFields":[`, 1), strings.Replace(base, `"context":"业务依据"`, `"context":"`+strings.Repeat("x", 4001)+`"`, 1)} {
		if _, s := parse(bad); s != "FAILED" {
			t.Fatal("accepted malformed metadata/display")
		}
	}
	update := strings.Replace(base, `"localFileRef":{"relativePath":"docs/a.md","evidence":{"kind":"reply_link"}}`, `"operation":"update","materialId":"existing","expectedContentVersion":"v1"`, 1)
	if _, s := parse(update); s != "SUCCEEDED" {
		t.Fatal("metadata-only update rejected", s)
	}
}

func TestMaterialDetailsSurviveMergeAndSerialization(t *testing.T) {
	for _, kind := range []string{"FILE", "LINK"} {
		t.Run(kind, func(t *testing.T) {
			var old DocumentMaterial
			raw := `{"outputRecordId":"o","materialId":"m","contentVersion":"v1","sourceRunId":"original","title":"材料","sourceType":"REQUIREMENT_ARTIFACT","manualArtifact":{"id":"a","kind":"` + kind + `","url":"https://example.com/doc"},"metadata":{"previous":"旧"},"display":{"detailFields":[{"field":"previous","label":"旧说明"}]}}`
			if err := json.Unmarshal([]byte(raw), &old); err != nil {
				t.Fatal(err)
			}
			var ref DocumentReference
			if err := json.Unmarshal([]byte(`{"operation":"update","materialId":"m","expectedContentVersion":"v1","metadata":{"why":"新说明"},"display":{"detailFields":[{"field":"why","label":"用途"}]}}`), &ref); err != nil {
				t.Fatal(err)
			}
			for _, protected := range []bool{false, true} {
				got, err := mergeDocumentReferences(Output{ID: "o", Materials: []DocumentMaterial{old}}, []DocumentReference{ref}, DocumentMaterial{SourceRunID: "new"}, map[string]bool{"m": protected})
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(got)
				var roundtrip []DocumentMaterial
				if err = json.Unmarshal(data, &roundtrip); err != nil {
					t.Fatal(err)
				}
				latest := roundtrip[len(roundtrip)-1]
				if latest.Metadata["why"] != "新说明" || latest.Display.DetailFields[0].Label != "用途" || latest.ManualArtifact.ID != "a" || latest.SourceRunID != "original" {
					t.Fatalf("lost data: %s", data)
				}
				if protected && (len(got) != 2 || got[0].Metadata["previous"] != "旧" || got[0].ContentVersion != "v1") {
					t.Fatal("history overwritten")
				}
				if !protected && (len(got) != 1 || latest.MaterialID != "m") {
					t.Fatal("identity lost")
				}
			}
		})
	}
}

func TestMaterialDetailsUpdatePreservesClearsAndChecksVersion(t *testing.T) {
	var old DocumentMaterial
	if err := json.Unmarshal([]byte(`{"materialId":"m","contentVersion":"v1","title":"文件","metadata":{"custom":"值"},"display":{"detailFields":[{"field":"custom","label":"标签"}]}}`), &old); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  string
		want string
		fail bool
	}{
		{`{"operation":"update","materialId":"m","expectedContentVersion":"v1"}`, "值", false},
		{`{"operation":"update","materialId":"m","expectedContentVersion":"v1","metadata":{},"display":{"detailFields":[]}}`, "", false},
		{`{"operation":"update","materialId":"m","expectedContentVersion":"stale","metadata":{"custom":"改"}}`, "", true},
		{`{"operation":"update","materialId":"other","expectedContentVersion":"v1","metadata":{"custom":"改"}}`, "", true},
	} {
		var ref DocumentReference
		if err := json.Unmarshal([]byte(tc.raw), &ref); err != nil {
			t.Fatal(err)
		}
		got, err := mergeDocumentReferences(Output{ID: "o", Materials: []DocumentMaterial{old}}, []DocumentReference{ref}, DocumentMaterial{SourceRunID: "new"}, nil)
		if tc.fail {
			if err == nil {
				t.Fatal("accepted stale/foreign update")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if tc.want != "" && got[0].Metadata["custom"] != tc.want {
			t.Fatal("missing preservation")
		}
		if tc.want == "" && (len(got[0].Metadata) != 0 || got[0].Display == nil || len(got[0].Display.DetailFields) != 0) {
			t.Fatal("clear ignored")
		}
	}
}
