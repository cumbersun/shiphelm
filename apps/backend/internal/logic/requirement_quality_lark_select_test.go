package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
)

func TestSelectQualityReviewTargetPrefersMarkdownWhenNoExplicitLarkPRD(t *testing.T) {
	t.Parallel()

	selected, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "md", ArtifactKind: "FILE", FileName: "prd.md", Format: "markdown", UpdatedAt: 100},
		{ID: "link", ArtifactKind: "LINK", Title: "外部说明", SourceURL: "https://example.feishu.cn/docx/docToken1", UpdatedAt: 300},
	}, "")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if selected == nil || selected.Record.ID != "md" || selected.Format != "md" {
		t.Fatalf("selected = %#v, want markdown md", selected)
	}
}

func TestSelectQualityReviewTargetUniqueExplicitLarkBeatsMarkdown(t *testing.T) {
	t.Parallel()

	selected, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "md", ArtifactKind: "FILE", FileName: "prd.md", Format: "markdown", UpdatedAt: 100},
		{ID: "link", ArtifactKind: "LINK", Title: "[PRD] 支付", SourceURL: "https://example.feishu.cn/docx/docToken1", UpdatedAt: 50},
	}, "")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if selected == nil || selected.Record.ID != "link" || selected.Format != "lark_docx" || selected.Lark == nil {
		t.Fatalf("selected = %#v, want explicit lark link", selected)
	}
}

func TestSelectQualityReviewTargetAmbiguousExplicitLark(t *testing.T) {
	t.Parallel()

	_, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "a", ArtifactKind: "LINK", Title: "[PRD] A", SourceURL: "https://example.feishu.cn/docx/tokenA", UpdatedAt: 1},
		{ID: "b", ArtifactKind: "LINK", FileName: "【PRD】B", SourceURL: "https://example.feishu.cn/docx/tokenB", UpdatedAt: 2},
	}, "")
	if err == nil {
		t.Fatal("expected ambiguous error")
	}
	if typed, ok := err.(*review.Error); !ok || typed.Code != "QUALITY_LARK_SOURCE_AMBIGUOUS" {
		t.Fatalf("err = %#v", err)
	}
}

func TestSelectQualityReviewTargetRanksLarkWhenNoMarkdown(t *testing.T) {
	t.Parallel()

	selected, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "tech", ArtifactKind: "LINK", Title: "技术方案", SourceURL: "https://example.feishu.cn/docx/techToken", UpdatedAt: 300},
		{ID: "prd", ArtifactKind: "LINK", Title: "支付 PRD", SourceURL: "https://example.feishu.cn/docx/prdToken", UpdatedAt: 100},
	}, "")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if selected == nil || selected.Record.ID != "prd" {
		t.Fatalf("selected = %#v, want ranked prd link", selected)
	}
}

func TestSelectQualityReviewTargetSelectsWikiLink(t *testing.T) {
	t.Parallel()

	selected, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "wiki", ArtifactKind: "LINK", Title: "支付 PRD", SourceURL: "https://example.feishu.cn/wiki/wikiToken", UpdatedAt: 300},
	}, "")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if selected == nil || selected.Record.ID != "wiki" || selected.Format != "lark_wiki" || selected.Lark == nil || selected.Lark.ObjType != review.QualityLarkObjWiki {
		t.Fatalf("selected = %#v, want wiki link", selected)
	}
}

func TestListQualityReviewCandidatesIncludesMarkdownAndLark(t *testing.T) {
	t.Parallel()

	candidates := listQualityReviewCandidates([]repo.ArtifactRecord{
		{ID: "md", ArtifactKind: "FILE", FileName: "prd.md", Format: "markdown", UpdatedAt: 100},
		{ID: "link", ArtifactKind: "LINK", Title: "飞书 PRD", SourceURL: "https://example.feishu.cn/docx/docToken1", UpdatedAt: 200},
		{ID: "pdf", ArtifactKind: "FILE", FileName: "note.pdf", Format: "pdf", UpdatedAt: 300},
	})
	if len(candidates) != 2 {
		t.Fatalf("candidates = %#v, want 2", candidates)
	}
	if candidates[0].ArtifactID != "link" || candidates[0].Kind != "link" {
		t.Fatalf("first = %#v, want newest link", candidates[0])
	}
	if candidates[1].ArtifactID != "md" || candidates[1].Kind != "md" {
		t.Fatalf("second = %#v, want markdown", candidates[1])
	}
}

func TestSelectQualityReviewTargetByID(t *testing.T) {
	t.Parallel()

	records := []repo.ArtifactRecord{
		{ID: "md", ArtifactKind: "FILE", FileName: "prd.md", Format: "markdown", UpdatedAt: 100},
		{ID: "link", ArtifactKind: "LINK", Title: "飞书 PRD", SourceURL: "https://example.feishu.cn/docx/docToken1", UpdatedAt: 200},
	}
	selected, err := selectQualityReviewTargetByID(records, "link")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if selected == nil || selected.Record.ID != "link" || selected.Format != "lark_docx" {
		t.Fatalf("selected = %#v", selected)
	}
	_, err = selectQualityReviewTargetByID(records, "missing")
	if err == nil {
		t.Fatal("expected not found")
	}
	if typed, ok := err.(*review.Error); !ok || typed.Code != "QUALITY_ARTIFACT_NOT_FOUND" {
		t.Fatalf("err = %#v", err)
	}
}

func TestSelectQualityReviewTargetRejectsLegacyDocsLink(t *testing.T) {
	t.Parallel()

	_, err := selectQualityReviewTarget([]repo.ArtifactRecord{
		{ID: "docs", ArtifactKind: "LINK", Title: "PRD docs", SourceURL: "https://example.feishu.cn/docs/docsToken", UpdatedAt: 300},
	}, "")
	if err == nil {
		t.Fatal("expected QUALITY_LARK_LINK_INVALID for legacy docs link")
	}
	if typed, ok := err.(*review.Error); !ok || typed.Code != "QUALITY_LARK_LINK_INVALID" {
		t.Fatalf("err = %#v", err)
	}
}

func TestQualityArtifactRefFromLarkLinkUsesSyntheticChecksum(t *testing.T) {
	t.Parallel()

	parsed, ok := review.ParseLarkURL("https://example.feishu.cn/docx/docToken1")
	if !ok {
		t.Fatal("parse failed")
	}
	ref := qualityArtifactRefFromLarkLink(repo.ArtifactRecord{
		ID: "artifact-1", Title: "支付 PRD", SourceURL: "https://example.feishu.cn/docx/docToken1", MimeType: "text/uri-list",
	}, "lark_docx", parsed)
	if ref == nil || ref.Format != "lark_docx" || ref.ArtifactID != "artifact-1" || !strings.HasPrefix(ref.Checksum, "lark:") {
		t.Fatalf("ref = %#v", ref)
	}
	if ref.ObjectKey != "" || ref.StorageObjectID != "" {
		t.Fatalf("lark ref must not point at object storage: %#v", ref)
	}
}
