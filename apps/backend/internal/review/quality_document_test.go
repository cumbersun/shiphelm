package review

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
)

func TestApplyMarkdownQualityIssue(t *testing.T) {
	body := []byte("# PRD\n\n目标：提升体验。")
	updated, err := ApplyQualityChanges("md", body, qualityTestFinding("提升体验"), []QualityPatchChange{qualityTestChange("提升体验", "将返工率降低 20%")})
	if err != nil {
		t.Fatalf("apply markdown: %v", err)
	}
	if string(updated) != "# PRD\n\n目标：将返工率降低 20%。" {
		t.Fatalf("unexpected markdown: %s", updated)
	}
}

func TestNormalizeQualityFormatOnlyAllowsMarkdown(t *testing.T) {
	if got := NormalizeQualityFormat("word", "prd.docx", ""); got != "" {
		t.Fatalf("docx must be unsupported, got %q", got)
	}
	if got := NormalizeQualityFormat("word", "prd.doc", "application/msword"); got != "" {
		t.Fatalf("legacy doc must be unsupported, got %q", got)
	}
}

func TestExtractQualityDocumentAllowsEmptyMarkdown(t *testing.T) {
	snapshot, err := ExtractQualityDocumentSnapshot("md", nil)
	if err != nil {
		t.Fatalf("extract empty markdown: %v", err)
	}
	if snapshot.Text != "" || snapshot.Hash == "" {
		t.Fatalf("unexpected empty markdown snapshot: %+v", snapshot)
	}
}

func TestExtractQualityDocumentAllowsValidEmptyDocx(t *testing.T) {
	body := makeTestDocx(t, map[string][]byte{
		"word/document.xml": []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body/></w:document>`),
	})
	snapshot, err := ExtractQualityDocumentSnapshot("docx", body)
	if err != nil {
		t.Fatalf("extract empty docx: %v", err)
	}
	if snapshot.Text != "" || snapshot.Hash == "" {
		t.Fatalf("unexpected empty docx snapshot: %+v", snapshot)
	}
}

func TestApplyMarkdownQualityIssueRejectsAmbiguousSource(t *testing.T) {
	_, err := ApplyQualityChanges("md", []byte("重复 重复"), qualityTestFinding("重复"), []QualityPatchChange{qualityTestChange("重复", "替换")})
	if err == nil {
		t.Fatal("expected ambiguous source error")
	}
}

func TestApplyMarkdownQualityIssueHonorsQuoteOccurrence(t *testing.T) {
	quote := "相同目标"
	occurrence := 2
	finding := QualityFinding{Locations: []QualityLocation{{Kind: "exact", Quote: &quote, Occurrence: &occurrence, Confidence: "high"}}}
	updated, err := ApplyQualityChanges("md", []byte("相同目标\n\n相同目标"), finding, []QualityPatchChange{qualityTestChange(quote, "第二处已修改")})
	if err != nil {
		t.Fatalf("apply repeated quote by occurrence: %v", err)
	}
	if string(updated) != "相同目标\n\n第二处已修改" {
		t.Fatalf("unexpected occurrence writeback: %s", updated)
	}
}

func TestValidateQualityWorkingLocationsAcceptsRebasedManualAnchors(t *testing.T) {
	quote := "本期涉及端为 Web。"
	occurrence := 1
	locations := []QualityRebasedLocation{{
		LocationIndex: 0,
		Location: QualityLocation{
			Kind: "exact", HeadingPath: []string{"PRD", "2. 范围边界"}, Quote: &quote,
			Occurrence: &occurrence, Confidence: "high",
		},
	}}
	if err := ValidateQualityWorkingLocations("# PRD\n\n## 2. 范围边界\n\n本期涉及端为 Web。", locations, 1); err != nil {
		t.Fatalf("validate rebased locations: %v", err)
	}
}

func TestValidateQualityWorkingLocationsRejectsStaleOrOutOfRangeAnchors(t *testing.T) {
	quote := "旧原文"
	occurrence := 1
	locations := []QualityRebasedLocation{{
		LocationIndex: 1,
		Location:      QualityLocation{Kind: "exact", HeadingPath: []string{"范围"}, Quote: &quote, Occurrence: &occurrence, Confidence: "high"},
	}}
	if err := ValidateQualityWorkingLocations("## 范围\n\n新原文", locations, 1); err == nil {
		t.Fatal("expected stale or out-of-range anchor error")
	}
}

func TestApplyMarkdownQualityIssuesAppendToSameSectionInOrder(t *testing.T) {
	body := []byte("# PRD\n\n## 产品目标\n\n原有内容\n\n## 验收标准\n\n原有标准")
	first := qualityHeadingInsertFinding([]string{"PRD", "产品目标"}, "### 指标 A\n\nA 的说明")
	updated, err := ApplyQualityChanges("md", body, first, first.WritePlan.Changes)
	if err != nil {
		t.Fatalf("apply first section patch: %v", err)
	}
	second := qualityHeadingInsertFinding([]string{"PRD", "产品目标"}, "## 产品目标\n\n### 指标 B\n\nB 的说明")
	updated, err = ApplyQualityChanges("md", updated, second, second.WritePlan.Changes)
	if err != nil {
		t.Fatalf("apply second section patch: %v", err)
	}
	text := string(updated)
	if strings.Count(text, "## 产品目标") != 1 {
		t.Fatalf("anchor heading was duplicated:\n%s", text)
	}
	if strings.Index(text, "### 指标 A") > strings.Index(text, "### 指标 B") {
		t.Fatalf("section patches were written in reverse order:\n%s", text)
	}
	if strings.Index(text, "### 指标 B") > strings.Index(text, "## 验收标准") {
		t.Fatalf("section patch escaped its target section:\n%s", text)
	}
}

func TestApplyMarkdownQualityIssueRejectsDuplicateChildHeading(t *testing.T) {
	body := []byte("# PRD\n\n## 产品目标\n\n### 验收指标\n\n原有内容")
	finding := qualityHeadingInsertFinding([]string{"PRD", "产品目标"}, "### 验收指标\n\n新内容")
	if _, err := ApplyQualityChanges("md", body, finding, finding.WritePlan.Changes); err == nil || !strings.Contains(err.Error(), "duplicate markdown heading path") {
		t.Fatalf("expected duplicate child heading error, got %v", err)
	}
}

func TestDocxExtractAndReplacePreservesOtherEntries(t *testing.T) {
	body := makeTestDocx(t, map[string][]byte{
		"[Content_Types].xml":   []byte(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`),
		"word/document.xml":     []byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>产品目标</w:t></w:r></w:p><w:p><w:r><w:t>提升</w:t></w:r><w:r><w:t>体验</w:t></w:r></w:p></w:body></w:document>`),
		"word/media/image1.png": []byte("image-bytes"),
	})
	text, err := ExtractQualityDocument("docx", body)
	if err != nil {
		t.Fatalf("extract docx: %v", err)
	}
	if text != "# 产品目标\n提升体验" {
		t.Fatalf("unexpected text: %q", text)
	}
	updated, err := ApplyQualityChanges("docx", body, qualityTestFinding("提升体验"), []QualityPatchChange{qualityTestChange("提升体验", "返工率降低 20%")})
	if err != nil {
		t.Fatalf("replace docx: %v", err)
	}
	updatedText, err := ExtractQualityDocument("docx", updated)
	if err != nil {
		t.Fatalf("extract updated docx: %v", err)
	}
	if updatedText != "# 产品目标\n返工率降低 20%" {
		t.Fatalf("unexpected updated text: %q", updatedText)
	}
	entries := readTestDocx(t, updated)
	if string(entries["word/media/image1.png"]) != "image-bytes" {
		t.Fatal("embedded image was not preserved")
	}
}

func TestDocxExtractsTableAsMarkdown(t *testing.T) {
	body := makeTestDocx(t, map[string][]byte{
		"word/document.xml": []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:tbl><w:tr><w:tc><w:p><w:r><w:t>字段</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>说明</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>状态</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>完成</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`),
	})
	text, err := ExtractQualityDocument("docx", body)
	if err != nil {
		t.Fatalf("extract docx table: %v", err)
	}
	want := "| 字段 | 说明 |\n| --- | --- |\n| 状态 | 完成 |"
	if text != want {
		t.Fatalf("unexpected table:\n%s", text)
	}
}

func TestDocxExtractsEmbeddedImageAsMultimodalBlock(t *testing.T) {
	var imageBody bytes.Buffer
	canvas := image.NewRGBA(image.Rect(0, 0, 2, 2))
	canvas.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&imageBody, canvas); err != nil {
		t.Fatal(err)
	}
	body := makeTestDocx(t, map[string][]byte{
		"word/document.xml":            []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body><w:p><w:r><w:t>界面说明</w:t></w:r><w:r><w:drawing><a:blip r:embed="rId5"/></w:drawing></w:r></w:p></w:body></w:document>`),
		"word/_rels/document.xml.rels": []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/></Relationships>`),
		"word/media/image1.png":        imageBody.Bytes(),
	})
	snapshot, err := ExtractQualityDocumentSnapshot("docx", body)
	if err != nil {
		t.Fatalf("extract image: %v", err)
	}
	if !strings.Contains(snapshot.Text, "[PRD_IMAGE_001]") || len(snapshot.Images) != 1 || len(snapshot.Images[0].Data) == 0 || snapshot.Images[0].MIMEType != "image/jpeg" {
		t.Fatalf("unexpected multimodal snapshot: %+v text=%q", snapshot.Images, snapshot.Text)
	}
}

func TestDocxRejectsExcessiveArchiveEntries(t *testing.T) {
	entries := make(map[string][]byte, qualityMaxDocxEntries+1)
	entries["word/document.xml"] = []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body/></w:document>`)
	for index := 0; index < qualityMaxDocxEntries; index++ {
		entries[fmt.Sprintf("custom/item-%04d.xml", index)] = nil
	}
	body := makeTestDocx(t, entries)
	if _, err := ExtractQualityDocumentSnapshot("docx", body); err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("expected DOCX entry limit error, got %v", err)
	}
}

func qualityTestFinding(target string) QualityFinding {
	quote := target
	return QualityFinding{Locations: []QualityLocation{{Kind: "exact", Quote: &quote, Confidence: "high"}}}
}

func qualityTestChange(target, replacement string) QualityPatchChange {
	return QualityPatchChange{
		ChangeID: "C-01", Action: QualityPatchReplace, LocationIndex: 0,
		ExpectedTargetText: target, NewContent: &replacement, ContentFormat: "plain_text",
		ChangeSummary: "replace target",
	}
}

func qualityHeadingInsertFinding(path []string, content string) QualityFinding {
	target := path[len(path)-1]
	return QualityFinding{
		Locations: []QualityLocation{{Kind: "insert_after", HeadingPath: path, Confidence: "high"}},
		WritePlan: QualityWritePlan{Mode: QualityWriteStructured, Changes: []QualityPatchChange{{
			ChangeID: "C-01", Action: QualityPatchInsertAfter, LocationIndex: 0,
			ExpectedTargetText: target, NewContent: &content, ContentFormat: "markdown", ChangeSummary: "append section",
		}}},
	}
}

func makeTestDocx(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, body := range entries {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func readTestDocx(t *testing.T, body []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, file := range r.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[file.Name] = data
	}
	return out
}
