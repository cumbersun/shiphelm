package review

import (
	"encoding/json"
	"testing"
)

func TestExpectedPatchContentFormat(t *testing.T) {
	docx := QualityLarkObjDocx
	sheet := QualityLarkObjSheet
	bitable := QualityLarkObjBitable
	minutes := QualityLarkObjMinutes

	cases := []struct {
		sourceType string
		objType    *string
		want       string
	}{
		{QualitySourceMarkdown, nil, QualityContentMarkdown},
		{QualitySourcePlainText, nil, QualityContentPlainText},
		{QualitySourceRichTextHTML, nil, QualityContentRichTextHTML},
		{QualitySourceLark, &docx, QualityContentLarkDocxBlocks},
		{QualitySourceLark, nil, QualityContentLarkDocxBlocks},
		{QualitySourceLark, &sheet, QualityContentLarkSheetValues},
		{QualitySourceLark, &bitable, QualityContentLarkBitableRecord},
		{QualitySourceLark, &minutes, ""},
	}
	for _, tc := range cases {
		if got := ExpectedPatchContentFormat(tc.sourceType, tc.objType); got != tc.want {
			t.Fatalf("ExpectedPatchContentFormat(%q, %v)=%q want %q", tc.sourceType, tc.objType, got, tc.want)
		}
	}
}

func TestQualityAIResultRoundTripKeepsLarkFields(t *testing.T) {
	objType := QualityLarkObjDocx
	blockID := "blk_1"
	quote := "原目标文案"
	newContent := "新目标文案"
	result := QualityAIResult{
		SchemaVersion: QualitySchemaVersion,
		ReviewState:   "completed",
		Meta: QualityReviewMeta{
			TaskID: "task-1", RoundNo: 1, ReviewedAt: "2026-09-11T00:00:00Z",
			SkillVersion: QualitySkillVersion, StandardVersion: QualityStandardVersion,
			Environment: "platform", Owner: strPtr("owner"),
		},
		Source: QualityReviewSourceMeta{
			SourceID: "doc-1", Title: "支付 PRD", SourceType: QualitySourceLark,
			ObjType: &objType, SourceURL: strPtr("https://example.larksuite.com/docx/doc-1"),
			SourceVersion: strPtr("12"), SnapshotID: strPtr("snap-1"), ContentHash: strPtr("sha256:abc"),
		},
		Classification: QualityClassification{DocumentShape: "prd", Complexity: strPtr("L2"), RequirementTypes: []string{"OTHER"}},
		Score:          &QualityScore{Total: 10, Percentage: 100, PassThreshold: 90, Conclusion: "pass", Reviewable: true},
		Findings: []QualityFinding{{
			ID: "Q-01", Title: "目标可测", Severity: "improvement", Deduction: 0.5, Role: "PD",
			Standards: []QualityStandardReference{{Section: "2.1", Label: "目标"}},
			Tags:      []string{"目标"}, Status: QualityFindingPending, LocationLabel: "「支付 PRD」(docx) / 目标",
			Locations: []QualityLocation{{
				Kind: "exact", HeadingPath: []string{"目标"}, BlockID: &blockID,
				Quote: &quote, Confidence: "high",
				DocumentRef: &QualityDocumentRef{
					DocumentID: "doc-1", Title: "支付 PRD",
					SourceURL: "https://example.larksuite.com/docx/doc-1",
					ObjType:   QualityLarkObjDocx, Role: QualityDocumentRolePrimary,
				},
			}},
			Excerpt: quote, Suggestion: "改为可测指标", Rationale: "缺少量化",
			WritePlan: QualityWritePlan{
				PlanID: "WP-Q-01-R1", Mode: QualityWriteStructured, RiskLevel: "low", Reason: "可安全替换",
				SourceGuard: QualitySourceGuard{SnapshotID: strPtr("snap-1"), ContentHash: strPtr("sha256:abc"), SourceVersion: strPtr("12")},
				ManualItems: []QualityManualItem{},
				Changes: []QualityPatchChange{{
					ChangeID: "C-01", Action: QualityPatchReplace, LocationIndex: 0,
					ExpectedTargetText: quote, NewContent: &newContent,
					ContentFormat: QualityContentLarkDocxBlocks, ChangeSummary: "改为可测",
				}},
			},
			DocumentRef: &QualityDocumentRef{
				DocumentID: "doc-1", Title: "支付 PRD",
				SourceURL: "https://example.larksuite.com/docx/doc-1",
				ObjType:   QualityLarkObjDocx, Role: QualityDocumentRolePrimary,
			},
		}},
		Messages: []string{},
	}

	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded QualityAIResult
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Source.SourceType != QualitySourceLark || decoded.Source.ObjType == nil || *decoded.Source.ObjType != QualityLarkObjDocx {
		t.Fatalf("source lark fields lost: %#v", decoded.Source)
	}
	loc := decoded.Findings[0].Locations[0]
	if loc.BlockID == nil || *loc.BlockID != blockID || loc.DocumentRef == nil || loc.DocumentRef.Role != QualityDocumentRolePrimary {
		t.Fatalf("location lark fields lost: %#v", loc)
	}
	if decoded.Findings[0].WritePlan.Changes[0].ContentFormat != QualityContentLarkDocxBlocks {
		t.Fatalf("contentFormat lost: %#v", decoded.Findings[0].WritePlan.Changes[0])
	}
}

func strPtr(v string) *string { return &v }
