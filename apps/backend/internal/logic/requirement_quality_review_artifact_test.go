package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
)

type qualityArtifactListFake struct {
	repo.TaskArtifactRepository
	records []repo.ArtifactRecord
}

func (f qualityArtifactListFake) ListByWorkItem(_ context.Context, _, _ string) ([]repo.ArtifactRecord, error) {
	return f.records, nil
}

func TestInitialQualityArtifactRequiresExplicitChoiceWhenSeveralMarkdownFilesExist(t *testing.T) {
	t.Parallel()
	records := []repo.ArtifactRecord{
		{ID: "prd", ArtifactType: "FINAL", ArtifactKind: "FILE", FileName: "product-prd.md", Format: "markdown", UpdatedAt: 100},
		{ID: "technical", ArtifactType: "FINAL", ArtifactKind: "FILE", FileName: "technical-design.md", Format: "markdown", UpdatedAt: 200},
	}
	if got := selectInitialQualityArtifact(records); got != nil {
		t.Fatalf("ambiguous documents must require a choice, got %+v", got)
	}
	if got := selectInitialQualityArtifact(records[:1]); got == nil || got.ID != "prd" {
		t.Fatalf("single PRD should be selected, got %+v", got)
	}
	input := repo.ArtifactRecord{ID: "input", WorkItemID: "source", ArtifactType: "WORK_ITEM_INPUT", ArtifactKind: "FILE", FileName: "uploaded-prd.md", Format: "markdown"}
	if got := qualityMarkdownCandidates([]repo.ArtifactRecord{input}); len(got) != 1 || got[0].ID != "input" {
		t.Fatalf("source task Markdown input must be selectable, got %+v", got)
	}
	if got := selectInitialQualityArtifact([]repo.ArtifactRecord{records[0], input}); got == nil || got.ID != "prd" {
		t.Fatalf("automatic selection must still use the final PRD, got %+v", got)
	}
	if got, err := selectedQualityArtifact([]repo.ArtifactRecord{input}, "source", "input"); err != nil || got == nil || got.ID != "input" {
		t.Fatalf("explicit selection of source task input failed, got %+v err=%v", got, err)
	}
}

func TestSelectedQualityArtifactRejectsDeletedOrForeignFile(t *testing.T) {
	t.Parallel()
	records := []repo.ArtifactRecord{{ID: "prd", WorkItemID: "source", ArtifactType: "FINAL", ArtifactKind: "FILE", FileName: "prd.md", Format: "markdown", ChecksumSHA256: "v1"}}
	if _, err := selectedQualityArtifact(records, "source", "prd"); err != nil {
		t.Fatalf("active PRD rejected: %v", err)
	}
	for _, id := range []string{"deleted", "technical"} {
		if _, err := selectedQualityArtifact(records, "source", id); err == nil {
			t.Fatalf("%s must not be selected", id)
		}
	}
	if _, err := selectedQualityArtifact(records, "other-source", "prd"); err == nil {
		t.Fatal("foreign source artifact must be rejected")
	}
}

func TestQualityCurrentFinalRejectsRemovedOrChangedSelectedPRD(t *testing.T) {
	t.Parallel()
	record := repo.ArtifactRecord{ID: "prd", WorkItemID: "source", ArtifactType: "WORK_ITEM_INPUT", ArtifactKind: "FILE", FileName: "prd.md", ChecksumSHA256: "v1"}
	unit := &review.QualityReviewUnit{SourceWorkItemID: "source", WorkingArtifact: &review.QualityArtifactRef{ArtifactID: "prd", Checksum: "v1"}}
	logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{TaskArtifactRepo: qualityArtifactListFake{records: []repo.ArtifactRecord{record}}}}
	if _, err := logic.validateCurrentFinal(unit); err != nil {
		t.Fatalf("active selected PRD: %v", err)
	}
	logic.svcCtx.TaskArtifactRepo = qualityArtifactListFake{}
	if _, err := logic.validateCurrentFinal(unit); err == nil {
		t.Fatal("deleted PRD must invalidate prior review")
	}
	record.ChecksumSHA256 = "v2"
	logic.svcCtx.TaskArtifactRepo = qualityArtifactListFake{records: []repo.ArtifactRecord{record}}
	if _, err := logic.validateCurrentFinal(unit); err == nil {
		t.Fatal("changed PRD must invalidate prior review")
	}
}

func TestNextQualityReviewArtifactVersionUsesCreatedArtifactMetadata(t *testing.T) {
	t.Parallel()

	if got := nextQualityReviewArtifactVersion(nil); got != 1 {
		t.Fatalf("empty artifact version = %d, want 1", got)
	}
	artifacts := []repo.ArtifactRecord{
		{ID: "source", Extra: `{"origin":"upload"}`},
		{ID: "ai-v1", Extra: `{"qualityReviewVersion":1}`},
		{ID: "invalid", Extra: `{"qualityReviewVersion":0}`},
		{ID: "ai-v3", Extra: `{"qualityReviewVersion":3}`},
	}
	if got := nextQualityReviewArtifactVersion(artifacts); got != 4 {
		t.Fatalf("next artifact version = %d, want 4", got)
	}
}

func TestQualityReviewArtifactNamesUseHyphenatedVersion(t *testing.T) {
	t.Parallel()

	title, fileName := qualityReviewArtifactNames("需求文档", "prd.md", 1)
	if title != "需求文档-AI审查版-V1" {
		t.Fatalf("title = %q", title)
	}
	if fileName != "prd-AI审查版-V1.md" {
		t.Fatalf("fileName = %q", fileName)
	}
}

func TestQualityReviewArtifactNamesReplacePreviousGeneratedVersion(t *testing.T) {
	t.Parallel()

	title, fileName := qualityReviewArtifactNames("需求文档-AI审查版-V1", "prd-AI审查版-V1.markdown", 2)
	if title != "需求文档-AI审查版-V2" || fileName != "prd-AI审查版-V2.markdown" {
		t.Fatalf("names = %q, %q", title, fileName)
	}
}

func TestQualityReviewArtifactNamesFallbackAndRespectColumnLimit(t *testing.T) {
	t.Parallel()

	title, fileName := qualityReviewArtifactNames("", strings.Repeat("文", 600), 1)
	if len([]rune(title)) != qualityReviewArtifactNameLimit || len([]rune(fileName)) != qualityReviewArtifactNameLimit {
		t.Fatalf("name lengths = %d, %d, want %d", len([]rune(title)), len([]rune(fileName)), qualityReviewArtifactNameLimit)
	}
	if !strings.HasSuffix(title, "-AI审查版-V1") || !strings.HasSuffix(fileName, "-AI审查版-V1.md") {
		t.Fatalf("generated suffix was not preserved: %q, %q", title, fileName)
	}
}

func TestValidateManualQualityLocationOverridesAcceptsOtherManualFindings(t *testing.T) {
	quoteOne, quoteTwo := "涉及端为 Web。", "补充验收负责人。"
	occurrence := 1
	manualFinding := func(id, quote string) review.QualityFinding {
		return review.QualityFinding{
			ID: id, Status: review.QualityFindingPending,
			Locations: []review.QualityLocation{{Kind: "exact", HeadingPath: []string{"范围边界"}, Quote: &quote, Occurrence: &occurrence, Confidence: "high"}},
			WritePlan: review.QualityWritePlan{Mode: review.QualityWriteManual},
		}
	}
	round := &review.QualityReviewRound{AIResult: review.QualityAIResult{Findings: []review.QualityFinding{
		manualFinding("Q-01", quoteOne), manualFinding("Q-02", quoteTwo),
	}}}
	overrides := []review.QualityLocationOverrideInput{
		{FindingID: "Q-01", Locations: []review.QualityRebasedLocation{{LocationIndex: 0, Location: round.AIResult.Findings[0].Locations[0]}}},
		{FindingID: "Q-02", Locations: []review.QualityRebasedLocation{{LocationIndex: 0, Location: round.AIResult.Findings[1].Locations[0]}}},
	}
	validated, err := validateManualQualityLocationOverrides(round, overrides, "## 范围边界\n\n涉及端为 Web。\n\n补充验收负责人。")
	if err != nil {
		t.Fatalf("validate manual overrides: %v", err)
	}
	if len(validated) != 2 {
		t.Fatalf("validated overrides = %d, want 2", len(validated))
	}
}
