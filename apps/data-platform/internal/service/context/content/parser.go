package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gateai_aicp/packages/context-search"

	nethtml "golang.org/x/net/html"
)

const ParserVersion = contextsearch.FileParserVersion

var (
	ErrUnsupportedFormat = errors.New("unsupported Context file format")
	ErrInvalidText       = errors.New("Context file is not valid UTF-8 text")
	ErrEmptyContent      = errors.New("Context file has no searchable text")
	ErrFileTooLarge      = errors.New("Context file exceeds the parser size limit")
)

type ParseInput struct {
	Path     string
	FileName string
	MIMEType string
	MaxBytes int64
	OCR      OCRExtractor
	Office   OfficeConverter
}

type ParsedDocument struct {
	Text     string
	MIMEType string
	Pages    []ParsedPage
}

type ParsedPage struct {
	Number int
	Kind   string
	Name   string
	Text   string
}

func ParseFile(ctx context.Context, input ParseInput) (ParsedDocument, error) {
	if err := ctx.Err(); err != nil {
		return ParsedDocument{}, err
	}
	path := strings.TrimSpace(input.Path)
	if path == "" {
		return ParsedDocument{}, fmt.Errorf("file path is required")
	}
	if input.MaxBytes <= 0 {
		return ParsedDocument{}, fmt.Errorf("parser maximum file size must be positive")
	}
	file, err := os.Open(path)
	if err != nil {
		return ParsedDocument{}, fmt.Errorf("open Context file: %w", err)
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return ParsedDocument{}, fmt.Errorf("stat Context file: %w", err)
	} else if info.Size() > input.MaxBytes {
		return ParsedDocument{}, fmt.Errorf("%w: size=%d limit=%d", ErrFileTooLarge, info.Size(), input.MaxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, input.MaxBytes+1))
	if err != nil {
		return ParsedDocument{}, fmt.Errorf("read Context file: %w", err)
	}
	if int64(len(data)) > input.MaxBytes {
		return ParsedDocument{}, fmt.Errorf("%w: downloaded=%d limit=%d", ErrFileTooLarge, len(data), input.MaxBytes)
	}
	if err := ctx.Err(); err != nil {
		return ParsedDocument{}, err
	}

	mediaType := normalizeMediaType(input.MIMEType)
	fileName := firstNonEmpty(input.FileName, filepath.Base(path))
	detectedMediaType := normalizeMediaType(http.DetectContentType(data))
	extensionFormat := classifyExtension(fileName)
	mediaFormat := classifyMediaType(mediaType)
	detectedFormat := classifyMediaType(detectedMediaType)
	format := selectFormat(extensionFormat, mediaFormat, detectedFormat)
	if format == detectedFormat && (detectedFormat == formatPDF || detectedFormat == formatImage) {
		mediaType = detectedMediaType
	}
	if format == formatUnknown {
		return ParsedDocument{}, fmt.Errorf("%w: mime=%q file=%q", ErrUnsupportedFormat, mediaType, input.FileName)
	}
	if format == formatPDF {
		pages, err := parsePDFPages(ctx, path)
		if err != nil {
			return ParsedDocument{}, err
		}
		blankPages := blankPageNumbers(pages)
		if input.OCR != nil && len(blankPages) > 0 {
			ocrPages, err := input.OCR.PDFPages(ctx, path, blankPages)
			if err != nil {
				if !hasSearchablePage(pages) {
					return ParsedDocument{}, err
				}
			} else {
				pages = mergeOCRPages(pages, ocrPages)
			}
		}
		return ParsedDocument{MIMEType: "application/pdf", Pages: pages}, nil
	}
	if format == formatDOCX {
		text, err := parseDOCX(ctx, path, input.MaxBytes)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{
			Text: text, MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		}, nil
	}
	if format == formatXLSX {
		pages, err := parseXLSX(ctx, path, input.MaxBytes)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{MIMEType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Pages: pages}, nil
	}
	if format == formatPPTX {
		pages, err := parsePPTX(ctx, path, input.MaxBytes)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{MIMEType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", Pages: pages}, nil
	}
	if format == formatXMind {
		pages, err := parseXMind(ctx, path, input.MaxBytes)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{MIMEType: "application/xmind", Pages: pages}, nil
	}
	if format == formatDOC || format == formatXLS || format == formatPPT {
		if input.Office == nil {
			return ParsedDocument{}, ErrOfficeUnavailable
		}
		converted, err := input.Office.Convert(ctx, path, format, input.MaxBytes)
		if err != nil {
			return ParsedDocument{}, err
		}
		if converted.Cleanup != nil {
			defer converted.Cleanup()
		}
		switch format {
		case formatDOC:
			text, err := parseDOCX(ctx, converted.Path, input.MaxBytes)
			if err != nil {
				return ParsedDocument{}, err
			}
			return ParsedDocument{Text: text, MIMEType: "application/msword"}, nil
		case formatXLS:
			pages, err := parseXLSX(ctx, converted.Path, input.MaxBytes)
			if err != nil {
				return ParsedDocument{}, err
			}
			return ParsedDocument{MIMEType: "application/vnd.ms-excel", Pages: pages}, nil
		case formatPPT:
			pages, err := parsePPTX(ctx, converted.Path, input.MaxBytes)
			if err != nil {
				return ParsedDocument{}, err
			}
			return ParsedDocument{MIMEType: "application/vnd.ms-powerpoint", Pages: pages}, nil
		}
	}
	if format == formatImage {
		if input.OCR == nil {
			return ParsedDocument{}, ErrOCRUnavailable
		}
		text, err := input.OCR.ImageText(ctx, path, fileName, mediaType)
		if err != nil {
			return ParsedDocument{}, err
		}
		return ParsedDocument{Text: text, MIMEType: canonicalImageMediaType(mediaType, fileName)}, nil
	}

	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return ParsedDocument{}, ErrInvalidText
	}
	var text string
	switch format {
	case formatHTML:
		text = extractHTMLText(data)
		mediaType = "text/html"
	case formatJSON:
		if !json.Valid(data) {
			return ParsedDocument{}, fmt.Errorf("parse Context JSON: invalid JSON")
		}
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, data, "", "  "); err != nil {
			return ParsedDocument{}, fmt.Errorf("format Context JSON: %w", err)
		}
		text = formatted.String()
		mediaType = "application/json"
	case formatMarkdown:
		text = string(data)
		mediaType = "text/markdown"
	case formatText:
		text = string(data)
		if !strings.HasPrefix(mediaType, "text/") {
			if strings.HasPrefix(detectedMediaType, "text/") {
				mediaType = detectedMediaType
			} else {
				mediaType = "text/plain"
			}
		}
		if mediaType == "" {
			mediaType = "text/plain"
		}
	}
	return ParsedDocument{Text: text, MIMEType: mediaType}, nil
}

type fileFormat uint8

const (
	formatUnknown fileFormat = iota
	formatText
	formatMarkdown
	formatJSON
	formatHTML
	formatPDF
	formatDOCX
	formatXLSX
	formatPPTX
	formatXMind
	formatDOC
	formatXLS
	formatPPT
	formatImage
)

func selectFormat(extensionFormat, mediaFormat, detectedFormat fileFormat) fileFormat {
	if detectedFormat == formatPDF || detectedFormat == formatImage {
		return detectedFormat
	}
	if isContainerFormat(extensionFormat) {
		return extensionFormat
	}
	if mediaFormat != formatUnknown && mediaFormat != formatText {
		return mediaFormat
	}
	if extensionFormat != formatUnknown {
		return extensionFormat
	}
	if mediaFormat != formatUnknown {
		return mediaFormat
	}
	return detectedFormat
}

func isContainerFormat(format fileFormat) bool {
	switch format {
	case formatPDF, formatDOCX, formatXLSX, formatPPTX, formatXMind, formatDOC, formatXLS, formatPPT, formatImage:
		return true
	default:
		return false
	}
}

func classifyMediaType(mediaType string) fileFormat {
	switch mediaType {
	case "html", "text/html", "application/xhtml+xml":
		return formatHTML
	case "json", "application/json", "application/ld+json":
		return formatJSON
	case "md", "markdown", "text/markdown", "text/x-markdown":
		return formatMarkdown
	case "pdf", "application/pdf":
		return formatPDF
	case "docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return formatDOCX
	case "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return formatXLSX
	case "pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return formatPPTX
	case "xmind", "application/xmind", "application/vnd.xmind.workbook":
		return formatXMind
	case "doc", "application/msword":
		return formatDOC
	case "xls", "application/vnd.ms-excel":
		return formatXLS
	case "ppt", "application/vnd.ms-powerpoint":
		return formatPPT
	case "image/svg+xml":
		return formatImage
	case "txt", "text":
		return formatText
	}
	if strings.HasPrefix(mediaType, "image/") && mediaType != "image/svg+xml" {
		return formatImage
	}
	if strings.HasSuffix(mediaType, "+json") {
		return formatJSON
	}
	if strings.HasPrefix(mediaType, "text/") {
		return formatText
	}
	return formatUnknown
}

func classifyExtension(fileName string) fileFormat {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fileName))) {
	case ".html", ".htm":
		return formatHTML
	case ".json":
		return formatJSON
	case ".md", ".markdown":
		return formatMarkdown
	case ".pdf":
		return formatPDF
	case ".docx":
		return formatDOCX
	case ".xlsx":
		return formatXLSX
	case ".pptx":
		return formatPPTX
	case ".xmind":
		return formatXMind
	case ".doc":
		return formatDOC
	case ".xls":
		return formatXLS
	case ".ppt":
		return formatPPT
	case ".png", ".jpg", ".jpeg", ".tif", ".tiff", ".bmp", ".webp", ".gif", ".svg", ".avif":
		return formatImage
	case ".txt", ".log", ".csv", ".yaml", ".yml":
		return formatText
	default:
		return formatUnknown
	}
}

func blankPageNumbers(pages []ParsedPage) []int {
	numbers := make([]int, 0)
	for _, page := range pages {
		if strings.TrimSpace(page.Text) == "" {
			numbers = append(numbers, page.Number)
		}
	}
	return numbers
}

func hasSearchablePage(pages []ParsedPage) bool {
	for _, page := range pages {
		if strings.TrimSpace(page.Text) != "" {
			return true
		}
	}
	return false
}

func mergeOCRPages(pages, ocrPages []ParsedPage) []ParsedPage {
	ocr := make(map[int]ParsedPage, len(ocrPages))
	for _, page := range ocrPages {
		ocr[page.Number] = page
	}
	for index := range pages {
		if strings.TrimSpace(pages[index].Text) != "" {
			continue
		}
		if replacement, ok := ocr[pages[index].Number]; ok {
			pages[index].Text = replacement.Text
			pages[index].Kind = "page"
		}
	}
	return pages
}

func canonicalImageMediaType(mediaType, fileName string) string {
	if strings.HasPrefix(mediaType, "image/") {
		return mediaType
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fileName))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".bmp":
		return "image/bmp"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".avif":
		return "image/avif"
	default:
		return "application/octet-stream"
	}
}

func normalizeMediaType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	parsed, _, err := mime.ParseMediaType(value)
	if err == nil {
		return strings.ToLower(strings.TrimSpace(parsed))
	}
	if index := strings.IndexByte(value, ';'); index >= 0 {
		return strings.TrimSpace(value[:index])
	}
	return value
}

func extractHTMLText(data []byte) string {
	tokenizer := nethtml.NewTokenizer(bytes.NewReader(data))
	lines := make([]string, 0)
	current := make([]string, 0)
	skipDepth := 0
	flush := func() {
		line := strings.TrimSpace(strings.Join(current, " "))
		if line != "" {
			lines = append(lines, line)
		}
		current = current[:0]
	}
	for {
		switch tokenizer.Next() {
		case nethtml.ErrorToken:
			flush()
			return strings.Join(lines, "\n")
		case nethtml.StartTagToken:
			nameBytes, _ := tokenizer.TagName()
			name := strings.ToLower(string(nameBytes))
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			if isSkippedTag(name) {
				skipDepth = 1
				continue
			}
			if name == "br" || isBlockTag(name) {
				flush()
			}
		case nethtml.SelfClosingTagToken:
			if skipDepth > 0 {
				continue
			}
			nameBytes, _ := tokenizer.TagName()
			name := strings.ToLower(string(nameBytes))
			if name == "br" || isBlockTag(name) {
				flush()
			}
		case nethtml.EndTagToken:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			nameBytes, _ := tokenizer.TagName()
			if isBlockTag(strings.ToLower(string(nameBytes))) {
				flush()
			}
		case nethtml.TextToken:
			if skipDepth > 0 {
				continue
			}
			text := strings.TrimSpace(html.UnescapeString(string(tokenizer.Text())))
			if text != "" {
				current = append(current, text)
			}
		}
	}
}

func isSkippedTag(name string) bool {
	switch name {
	case "script", "style", "template", "noscript", "svg", "canvas":
		return true
	default:
		return false
	}
}

func isBlockTag(name string) bool {
	switch name {
	case "address", "article", "aside", "blockquote", "div", "dl", "fieldset", "figcaption", "figure",
		"footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main", "nav",
		"ol", "p", "pre", "section", "table", "tbody", "td", "tfoot", "th", "thead", "tr", "ul":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
