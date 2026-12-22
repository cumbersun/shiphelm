package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProcessorNormalizesAndBuildsContiguousChunks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(path, []byte("\ufeff第一行\r\n\r\n第二\t行\r\n第三行"), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(1024, ChunkOptions{MaxRunes: 8, MaxLines: 2})
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "spec.md", Title: "退款方案", MIMEType: "text/markdown; charset=utf-8",
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.LineCount != 4 || len(document.Chunks) < 2 {
		t.Fatalf("document = %#v", document)
	}
	for index, chunk := range document.Chunks {
		if index > 0 && chunk.StartLine != document.Chunks[index-1].EndLine+1 {
			t.Fatalf("chunks are not line-contiguous: %#v", document.Chunks)
		}
		if chunk.ContextSearchTerms == "" {
			t.Fatalf("chunk %d has no search terms", index)
		}
	}
}

func TestProcessorExtractsSafeHTMLText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact.html")
	html := `<html><style>.secret{}</style><body><h1>退款方案</h1><script>token="secret"</script><p>进入<strong>补偿队列</strong></p></body></html>`
	if err := os.WriteFile(path, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(4096, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "artifact.html", MIMEType: "text/html",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || strings.Contains(document.Chunks[0].Text, "secret") {
		t.Fatalf("HTML chunks = %#v", document.Chunks)
	}
	if document.Chunks[0].Text != "退款方案\n进入 补偿队列" {
		t.Fatalf("HTML text = %q", document.Chunks[0].Text)
	}
}

func TestProcessorBuildsExactTermsWithoutReparsingContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(path, []byte("正文 MCPPROD_20260901_P02_DOCX_001_MIDDLE"), 0o600); err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(4096, DefaultChunkOptions())
	if err != nil {
		t.Fatal(err)
	}
	document, err := processor.Process(context.Background(), FileInput{
		Path: path, FileName: "MCPPROD_20260901_P02_DOCX_001.txt", MIMEType: "text/plain",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Chunks) != 1 || !slices.Contains(document.Chunks[0].ContextExactTerms, "mcpprod_20260901_p02_docx_001_middle") {
		t.Fatalf("exact terms = %#v", document.Chunks)
	}
}

func TestParseFileFormatsJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte(`{"name":"退款方案","enabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "data.json", MIMEType: "application/json", MaxBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(document.Text, "\n") || document.MIMEType != "application/json" {
		t.Fatalf("JSON document = %#v", document)
	}
}

func TestParseFileAcceptsFormatAliasWithoutFileExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "artifact")
	if err := os.WriteFile(path, []byte("# 退款方案"), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "artifact", MIMEType: "MARKDOWN", MaxBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if document.MIMEType != "text/markdown" || document.Text != "# 退款方案" {
		t.Fatalf("document = %#v", document)
	}
}

func TestParseFileRejectsBinaryContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binary.txt")
	if err := os.WriteFile(path, []byte{'a', 0, 'b'}, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ParseFile(context.Background(), ParseInput{
		Path: path, FileName: "binary.txt", MIMEType: "text/plain", MaxBytes: 1024,
	})
	if !errors.Is(err, ErrInvalidText) {
		t.Fatalf("ParseFile() error = %v", err)
	}
}

func TestChunkTextWrapsSingleLongLineWithinLimit(t *testing.T) {
	chunks, err := ChunkText("一二三四五六七八九", ChunkOptions{MaxRunes: 4, MaxLines: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 || chunks[0].Text != "一二三四" || chunks[1].Text != "五六七八" || chunks[2].Text != "九" {
		t.Fatalf("chunks = %#v", chunks)
	}
	if chunks[0].StartLine != 1 || chunks[0].EndLine != 1 || chunks[1].StartLine != 1 || chunks[2].StartLine != 1 {
		t.Fatalf("chunk lines = %#v", chunks)
	}
}

func TestChunkTextDoesNotCreateBlankOnlyChunkAtBoundary(t *testing.T) {
	chunks, err := ChunkText("一二三四\n\n五六七八", ChunkOptions{MaxRunes: 4, MaxLines: 1})
	if err != nil {
		t.Fatal(err)
	}
	for index, chunk := range chunks {
		if strings.TrimSpace(chunk.Text) == "" {
			t.Fatalf("chunk %d is blank: %#v", index, chunks)
		}
		if index > 0 && chunk.StartLine < chunks[index-1].EndLine {
			t.Fatalf("chunk lines move backwards: %#v", chunks)
		}
	}
}

func TestNormalizeTextPreservesExtractedLineNumbers(t *testing.T) {
	text, lineMap := NormalizeTextWithLineMap("\n第一行\n\n\n第二行\n")
	if text != "第一行\n\n第二行" {
		t.Fatalf("NormalizeTextWithLineMap() text = %q", text)
	}
	want := []int{2, 3, 5}
	if len(lineMap) != len(want) {
		t.Fatalf("line map = %#v", lineMap)
	}
	for index := range want {
		if lineMap[index] != want[index] {
			t.Fatalf("line map = %#v, want %#v", lineMap, want)
		}
	}
}

func TestChunkTextWithLineMapKeepsCollapsedBlankLinePositions(t *testing.T) {
	chunks, err := ChunkTextWithLineMap("第一行\n\n第二行", []int{2, 3, 5}, ChunkOptions{MaxRunes: 4, MaxLines: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[0].StartLine != 2 || chunks[0].EndLine != 3 ||
		chunks[1].StartLine != 5 || chunks[1].EndLine != 5 {
		t.Fatalf("chunks = %#v", chunks)
	}
}
