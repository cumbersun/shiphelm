package content

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessorExtractsDOCXParagraphsAndTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requirements.docx")
	documentXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
  <w:p><w:r><w:t>需求方案</w:t></w:r></w:p>
  <w:tbl>
    <w:tr><w:tc><w:p><w:r><w:t>字段</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>说明</w:t></w:r></w:p></w:tc></w:tr>
    <w:tr><w:tc><w:p><w:r><w:t>退款</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>失败后补偿</w:t></w:r></w:p></w:tc></w:tr>
  </w:tbl>
  <w:p><w:r><w:t>处理结论</w:t></w:r></w:p>
</w:body></w:document>`
	writeTestDOCX(t, path, documentXML)
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "requirements.docx",
		MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 {
		t.Fatalf("DOCX document = %#v", document)
	}
	want := "需求方案\n字段    说明\n退款    失败后补偿\n处理结论"
	if document.Chunks[0].Text != want {
		t.Fatalf("DOCX text = %q, want %q", document.Chunks[0].Text, want)
	}
}

func TestParseFileUsesSpecificOfficeMIMEWhenFileExtensionIsGeneric(t *testing.T) {
	path := filepath.Join(t.TempDir(), "uploaded-file.txt")
	writeTestDOCX(t, path, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>退款方案</w:t></w:r></w:p></w:body></w:document>`)
	document, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "uploaded-file.txt",
		MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", MaxBytes: 1024 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.Text != "退款方案" {
		t.Fatalf("document = %#v", document)
	}
}

func TestProcessorExtractsPDFPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requirements.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{
		"First page refund plan", "Second page compensation queue",
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "requirements.pdf", MIMEType: "text/plain",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 2 {
		t.Fatalf("PDF document = %#v", document)
	}
	if document.Chunks[0].PageStart != 1 || document.Chunks[0].PageEnd != 1 ||
		document.Chunks[1].PageStart != 2 || document.Chunks[1].PageEnd != 2 {
		t.Fatalf("PDF page metadata = %#v", document.Chunks)
	}
	if !strings.Contains(document.Chunks[0].Text, "First page") || !strings.Contains(document.Chunks[1].Text, "Second page") {
		t.Fatalf("PDF text = %#v", document.Chunks)
	}
	if document.Chunks[1].StartLine != document.Chunks[0].EndLine+1 {
		t.Fatalf("PDF chunks are not line-contiguous: %#v", document.Chunks)
	}
}

func TestProcessorExtractsXLSXSheetsAndCellCoordinates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requirements.xlsx")
	writeTestOfficeArchive(t, path, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="需求清单" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>退款需求</t></si><si><t>处理中</t></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row r="3"><c r="A3" t="inlineStr"><is><t>补偿队列</t></is></c></row></sheetData></worksheet>`,
	})
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "requirements.xlsx",
		MIMEType: "application/vnd.ms-excel",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || document.Chunks[0].SheetName != "需求清单" {
		t.Fatalf("XLSX document = %#v", document)
	}
	if text := document.Chunks[0].Text; !strings.Contains(text, "row 1") || !strings.Contains(text, "A1=退款需求") || !strings.Contains(text, "A3=补偿队列") {
		t.Fatalf("XLSX text = %q", text)
	}
}

func TestProcessorExtractsPPTXSlides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.pptx")
	writeTestOfficeArchive(t, path, map[string]string{
		"ppt/presentation.xml":            `<p:presentation xmlns:p="p" xmlns:r="r"><p:sldIdLst><p:sldId id="256" r:id="rId2"/><p:sldId id="257" r:id="rId1"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="rId1" Target="slides/slide1.xml"/><Relationship Id="rId2" Target="slides/slide2.xml"/></Relationships>`,
		"ppt/slides/slide1.xml":           `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><a:p><a:r><a:t>退款方案</a:t></a:r></a:p></p:cSld></p:sld>`,
		"ppt/slides/slide2.xml":           `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><a:p><a:r><a:t>补偿队列</a:t></a:r></a:p></p:cSld></p:sld>`,
	})
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "review.pptx",
		MIMEType: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 2 || document.Chunks[0].SlideStart != 1 || document.Chunks[1].SlideStart != 2 {
		t.Fatalf("PPTX document = %#v", document)
	}
	if document.Chunks[0].Text != "补偿队列" || document.Chunks[1].Text != "退款方案" {
		t.Fatalf("PPTX text = %#v", document.Chunks)
	}
}

func TestDOCXRejectsExpandedDocumentOverLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.docx")
	writeTestDOCX(t, path, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>`+
		strings.Repeat("退款方案", 2000)+`</w:t></w:r></w:p></w:body></w:document>`)
	_, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "oversized.docx", MIMEType: "application/zip", MaxBytes: 1024,
	})
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("ParseFile() error = %v", err)
	}
}

func TestPDFWithoutEmbeddedTextHasNoSearchableText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{""}), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(1024*1024, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	_, err = processor.Process(context.Background(), FileInput{
		Path: path, FileName: "empty.pdf", MIMEType: "application/pdf",
	})
	if !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("Process() error = %v", err)
	}
}

type fakeOCR struct {
	imageText      string
	pages          []ParsedPage
	pdfErr         error
	requestedPages *[]int
}

func (f fakeOCR) ImageText(context.Context, string, string, string) (string, error) {
	return f.imageText, nil
}
func (f fakeOCR) PDFPages(_ context.Context, _ string, pageNumbers []int) ([]ParsedPage, error) {
	if f.requestedPages != nil {
		*f.requestedPages = append([]int(nil), pageNumbers...)
	}
	return f.pages, f.pdfErr
}

func TestProcessorOCRsOnlyBlankPDFPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mixed.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{"Embedded refund plan", ""}), 0o600); err != nil {
		t.Fatal(err)
	}
	var requested []int
	processor, err := NewProcessorWithOCR(1024*1024, DefaultChunkOptions(), fakeOCR{
		pages: []ParsedPage{{Number: 2, Kind: "page", Text: "扫描识别补偿队列"}}, requestedPages: &requested,
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "mixed.pdf", MIMEType: "application/pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(requested) != 1 || requested[0] != 2 || len(document.Chunks) != 2 || document.Chunks[1].PageStart != 2 {
		t.Fatalf("requested = %#v, document = %#v", requested, document)
	}
}

func TestProcessorKeepsEmbeddedPDFTextWhenOptionalOCRErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mixed.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{"Embedded refund plan", ""}), 0o600); err != nil {
		t.Fatal(err)
	}
	ocrErr := errors.New("OCR temporarily unavailable")
	processor, err := NewProcessorWithOCR(1024*1024, DefaultChunkOptions(), fakeOCR{pdfErr: ocrErr})
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "mixed.pdf", MIMEType: "application/pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || !strings.Contains(document.Chunks[0].Text, "Embedded") {
		t.Fatalf("document = %#v", document)
	}
}

func TestProcessorReturnsOCRErrorWhenEveryPDFPageIsBlank(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scanned.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{"", ""}), 0o600); err != nil {
		t.Fatal(err)
	}
	ocrErr := errors.New("OCR temporarily unavailable")
	processor, err := NewProcessorWithOCR(1024*1024, DefaultChunkOptions(), fakeOCR{pdfErr: ocrErr})
	if err != nil {
		t.Fatal(err)
	}
	_, err = processor.Process(context.Background(), FileInput{
		Path: path, FileName: "scanned.pdf", MIMEType: "application/pdf",
	})
	if !errors.Is(err, ocrErr) {
		t.Fatalf("Process() error = %v", err)
	}
}

func TestProcessorUsesOCRForScannedPDFPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scanned.pdf")
	if err := os.WriteFile(path, buildTestPDF([]string{""}), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessorWithOCR(1024*1024, DefaultChunkOptions(), fakeOCR{
		pages: []ParsedPage{{Number: 1, Kind: "page", Text: "扫描识别退款方案"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "scanned.pdf", MIMEType: "application/pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || document.Chunks[0].PageStart != 1 || document.Chunks[0].Text != "扫描识别退款方案" {
		t.Fatalf("OCR PDF document = %#v", document)
	}
}

func TestProcessorUsesOCRForImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "screenshot.png")
	if err := os.WriteFile(path, []byte{0x89, 'P', 'N', 'G', 0, 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessorWithOCR(1024, DefaultChunkOptions(), fakeOCR{imageText: "截图中的补偿队列"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "screenshot.png", MIMEType: "image/png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || document.Chunks[0].Text != "截图中的补偿队列" {
		t.Fatalf("OCR image document = %#v", document)
	}
}

func TestCommandOCRReportsMissingCommandsAsUnavailable(t *testing.T) {
	_, err := NewCommandOCR(CommandOCROptions{
		TesseractPath: "codrive-definitely-missing-tesseract", PDFToPPMPath: "pdftoppm",
		Languages: "chi_sim+eng", PageSegMode: 6, MaxPages: 10, DPI: 200, MaxOutputBytes: 1024,
	})
	if !errors.Is(err, ErrOCRUnavailable) {
		t.Fatalf("NewCommandOCR() error = %v", err)
	}
}

func writeTestDOCX(t *testing.T, path, documentXML string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(documentXML)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTestOfficeArchive(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, body := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func buildTestPDF(pageTexts []string) []byte {
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := make([]int, 1, 4+len(pageTexts)*2)
	writeObject := func(number int, body string) {
		for len(offsets) <= number {
			offsets = append(offsets, 0)
		}
		offsets[number] = output.Len()
		_, _ = fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", number, body)
	}
	pageRefs := make([]string, 0, len(pageTexts))
	for index := range pageTexts {
		pageRefs = append(pageRefs, fmt.Sprintf("%d 0 R", 3+index*2))
	}
	writeObject(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObject(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(pageRefs, " "), len(pageRefs)))
	fontObject := 3 + len(pageTexts)*2
	for index, text := range pageTexts {
		pageObject := 3 + index*2
		streamObject := pageObject + 1
		writeObject(pageObject, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>",
			fontObject, streamObject,
		))
		stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", escapePDFText(text))
		writeObject(streamObject, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	writeObject(fontObject, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	xrefOffset := output.Len()
	_, _ = fmt.Fprintf(&output, "xref\n0 %d\n", fontObject+1)
	output.WriteString("0000000000 65535 f \n")
	for number := 1; number <= fontObject; number++ {
		_, _ = fmt.Fprintf(&output, "%010d 00000 n \n", offsets[number])
	}
	_, _ = fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", fontObject+1, xrefOffset)
	return output.Bytes()
}

func escapePDFText(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `(`, `\(`)
	return strings.ReplaceAll(value, `)`, `\)`)
}
