package content

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessorExtractsModernXMindSheetsAndTopicHierarchy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requirements.xmind")
	writeTestOfficeArchive(t, path, map[string]string{
		"content.json": `[
  {
    "title": "支付需求",
    "rootTopic": {
      "title": "退款方案",
      "children": {
        "attached": [
          {"title": "失败补偿", "children": {"attached": [{"title": "进入补偿队列"}]}},
          {"title": "人工复核"}
        ]
      }
    }
  }
]`,
	})
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "requirements.xmind", MIMEType: "application/xmind",
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.MIMEType != "application/xmind" || len(document.Chunks) != 1 || document.Chunks[0].SheetName != "支付需求" {
		t.Fatalf("XMind document = %#v", document)
	}
	want := "退款方案\n  失败补偿\n    进入补偿队列\n  人工复核"
	if document.Chunks[0].Text != want {
		t.Fatalf("XMind text = %q, want %q", document.Chunks[0].Text, want)
	}
}

func TestProcessorExtractsModernXMindPlainAndRichNotesAndLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.xmind")
	writeTestOfficeArchive(t, path, map[string]string{
		"content.json": `[{
  "title": "支付需求",
  "rootTopic": {
    "title": "退款方案",
    "notes": {"plain": {"content": "根节点补充说明"}},
    "labels": ["P0", "支付"],
    "children": {"attached": [{
      "title": "失败补偿",
      "notes": {"html": {"content": {"paragraphs": [
        {"spans": [{"text": "进入补偿队列"}, {"spans": [{"text": "并告警"}]}]}
      ]}}}
    }]}
  }
}]`,
	})
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "notes.xmind", MIMEType: "application/xmind",
	})
	if err != nil {
		t.Fatal(err)
	}
	text := document.Chunks[0].Text
	for _, want := range []string{"根节点补充说明", "P0", "支付", "进入补偿队列", "并告警"} {
		if !strings.Contains(text, want) {
			t.Fatalf("XMind text %q does not contain %q", text, want)
		}
	}
}

func TestProcessorExtractsLegacyXMindContentXML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.xmind")
	writeTestOfficeArchive(t, path, map[string]string{
		"content.xml": `<?xml version="1.0" encoding="UTF-8"?>
<xmap-content xmlns="urn:xmind:xmap:xmlns:content:2.0">
  <sheet><title>历史需求</title><topic><title>退款方案</title><children><topics type="attached">
    <topic><title>失败补偿</title></topic>
  </topics></children></topic></sheet>
</xmap-content>`,
	})
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "legacy.xmind", MIMEType: "application/xmind",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || document.Chunks[0].SheetName != "历史需求" ||
		document.Chunks[0].Text != "退款方案\n  失败补偿" {
		t.Fatalf("legacy XMind document = %#v", document)
	}
}

type fakeOfficeConverter struct {
	paths  map[fileFormat]string
	calls  []fileFormat
	maxima []int64
}

func (f *fakeOfficeConverter) Convert(_ context.Context, _ string, format fileFormat, maxBytes int64) (ConvertedOfficeFile, error) {
	f.calls = append(f.calls, format)
	f.maxima = append(f.maxima, maxBytes)
	return ConvertedOfficeFile{Path: f.paths[format]}, nil
}

func TestParseFileConvertsLegacyOfficeAndReusesOOXMLParsers(t *testing.T) {
	dir := t.TempDir()
	docxPath := filepath.Join(dir, "converted.docx")
	writeTestDOCX(t, docxPath, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>旧版需求文档</w:t></w:r></w:p></w:body></w:document>`)
	xlsxPath := filepath.Join(dir, "converted.xlsx")
	writeTestOfficeArchive(t, xlsxPath, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="旧版表格" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>旧版清单</t></is></c></row></sheetData></worksheet>`,
	})
	pptxPath := filepath.Join(dir, "converted.pptx")
	writeTestOfficeArchive(t, pptxPath, map[string]string{
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><a:p><a:r><a:t>旧版演示</a:t></a:r></a:p></p:cSld></p:sld>`,
	})
	converter := &fakeOfficeConverter{paths: map[fileFormat]string{
		formatDOC: docxPath, formatXLS: xlsxPath, formatPPT: pptxPath,
	}}

	tests := []struct {
		name     string
		format   fileFormat
		mimeType string
		wantText string
	}{
		{name: "requirements.doc", format: formatDOC, mimeType: "application/msword", wantText: "旧版需求文档"},
		{name: "requirements.xls", format: formatXLS, mimeType: "application/vnd.ms-excel", wantText: "旧版清单"},
		{name: "requirements.ppt", format: formatPPT, mimeType: "application/vnd.ms-powerpoint", wantText: "旧版演示"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(dir, test.name)
			if err := os.WriteFile(path, []byte("legacy-office"), 0o600); err != nil {
				t.Fatal(err)
			}
			document, err := ParseFile(context.Background(), ParseInput{
				Path: path, FileName: test.name, MIMEType: test.mimeType, MaxBytes: 1024 * 1024, Office: converter,
			})
			if err != nil {
				t.Fatal(err)
			}
			text := document.Text
			for _, page := range document.Pages {
				text += "\n" + page.Text
			}
			if !strings.Contains(text, test.wantText) {
				t.Fatalf("legacy Office document = %#v", document)
			}
		})
	}
	if len(converter.calls) != 3 || len(converter.maxima) != 3 {
		t.Fatalf("converter calls = %#v, maxima = %#v", converter.calls, converter.maxima)
	}
}

func TestProcessorUsesOCRForNewImageFormats(t *testing.T) {
	tests := []struct {
		name     string
		mimeType string
		data     []byte
	}{
		{name: "diagram.gif", mimeType: "image/gif", data: []byte("GIF89a")},
		{name: "diagram.svg", mimeType: "image/svg+xml", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>退款方案</text></svg>`)},
		{name: "diagram.avif", mimeType: "image/avif", data: []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), test.name)
			if err := os.WriteFile(path, test.data, 0o600); err != nil {
				t.Fatal(err)
			}
			processor, err := NewProcessorWithOCR(1024, DefaultChunkOptions(), fakeOCR{imageText: "图中退款方案"})
			if err != nil {
				t.Fatal(err)
			}
			document, err := processor.Process(context.Background(), FileInput{
				Path: path, FileName: test.name, MIMEType: test.mimeType,
			})
			if err != nil {
				t.Fatal(err)
			}
			if document.MIMEType != test.mimeType || len(document.Chunks) != 1 || document.Chunks[0].Text != "图中退款方案" {
				t.Fatalf("image document = %#v", document)
			}
		})
	}
}

func TestParseFileAcceptsSVGMediaTypeWithoutExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>退款方案</text></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "artifact", MIMEType: "image/svg+xml", MaxBytes: 1024,
		OCR: fakeOCR{imageText: "图中退款方案"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.MIMEType != "image/svg+xml" || document.Text != "图中退款方案" {
		t.Fatalf("SVG document = %#v", document)
	}
}

func TestXMindRejectsExpandedContentOverLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.xmind")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("content.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`[{"title":"sheet","rootTopic":{"title":"` + strings.Repeat("退款", 2000) + `"}}]`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "oversized.xmind", MIMEType: "application/xmind", MaxBytes: 1024,
	})
	if err == nil || !strings.Contains(err.Error(), ErrFileTooLarge.Error()) {
		t.Fatalf("ParseFile() error = %v", err)
	}
}

func TestXMindRejectsTopicDepthOverLimit(t *testing.T) {
	topic := map[string]any{"title": "叶子节点"}
	for depth := 0; depth <= maxXMindTopicDepth; depth++ {
		topic = map[string]any{
			"title":    "节点",
			"children": map[string]any{"attached": []any{topic}},
		}
	}
	data, err := json.Marshal([]any{map[string]any{"title": "深层脑图", "rootTopic": topic}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = parseXMindJSON(context.Background(), data, int64(len(data))*2)
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("parseXMindJSON() error = %v", err)
	}
}

func TestXMindRejectsGeneratedTextOverLimit(t *testing.T) {
	topic := map[string]any{"title": "叶子节点"}
	for depth := 0; depth < 120; depth++ {
		topic = map[string]any{
			"title":    "节点",
			"children": map[string]any{"attached": []any{topic}},
		}
	}
	data, err := json.Marshal([]any{map[string]any{"title": "脑图", "rootTopic": topic}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = parseXMindJSON(context.Background(), data, int64(len(data))+1)
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("parseXMindJSON() error = %v", err)
	}
}
