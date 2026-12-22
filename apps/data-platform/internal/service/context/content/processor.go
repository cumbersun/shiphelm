package content

import (
	"context"
	"fmt"
	"strings"

	contextsearch "gateai_aicp/apps/data-platform/internal/service/context/search"
	sharedsearch "gateai_aicp/packages/context-search"
)

type Processor struct {
	maxFileBytes int64
	chunkOptions ChunkOptions
	tokenizer    contextsearch.Tokenizer
	ocr          OCRExtractor
	office       OfficeConverter
}

type FileInput struct {
	Path     string
	FileName string
	Title    string
	MIMEType string
}

type ProcessedChunk struct {
	Text               string
	StartLine          int
	EndLine            int
	LineMap            []int
	PageStart          int
	PageEnd            int
	SlideStart         int
	SlideEnd           int
	SheetName          string
	ContextSearchTerms string
	ContextExactTerms  []string
}

type ProcessedDocument struct {
	MIMEType          string
	LineCount         int
	ParserVersion     int
	NormalizerVersion int
	TokenizerVersion  int
	Chunks            []ProcessedChunk
}

func NewProcessor(maxFileBytes int64, chunkOptions ChunkOptions) (*Processor, error) {
	return NewProcessorWithOCR(maxFileBytes, chunkOptions, nil)
}

func NewProcessorWithOCR(maxFileBytes int64, chunkOptions ChunkOptions, ocr OCRExtractor) (*Processor, error) {
	return NewProcessorWithDependencies(maxFileBytes, chunkOptions, ProcessorDependencies{OCR: ocr})
}

type ProcessorDependencies struct {
	OCR    OCRExtractor
	Office OfficeConverter
}

func NewProcessorWithDependencies(maxFileBytes int64, chunkOptions ChunkOptions, dependencies ProcessorDependencies) (*Processor, error) {
	if maxFileBytes <= 0 {
		return nil, fmt.Errorf("processor maximum file size must be positive")
	}
	if chunkOptions.MaxRunes <= 0 || chunkOptions.MaxLines <= 0 {
		return nil, fmt.Errorf("processor chunk limits must be positive")
	}
	return &Processor{
		maxFileBytes: maxFileBytes, chunkOptions: chunkOptions,
		ocr: dependencies.OCR, office: dependencies.Office,
	}, nil
}

func (p *Processor) Process(ctx context.Context, input FileInput) (ProcessedDocument, error) {
	if p == nil {
		return ProcessedDocument{}, fmt.Errorf("Context content processor is not initialized")
	}
	parsed, err := ParseFile(ctx, ParseInput{
		Path: input.Path, FileName: input.FileName, MIMEType: input.MIMEType, MaxBytes: p.maxFileBytes,
		OCR: p.ocr, Office: p.office,
	})
	if err != nil {
		return ProcessedDocument{}, err
	}
	result := ProcessedDocument{
		MIMEType:      parsed.MIMEType,
		ParserVersion: ParserVersion, NormalizerVersion: NormalizerVersion,
		TokenizerVersion: p.tokenizer.Version(),
	}
	sections := parsed.Pages
	if len(sections) == 0 {
		sections = []ParsedPage{{Text: parsed.Text}}
	}
	lineOffset := 0
	for _, section := range sections {
		if err := ctx.Err(); err != nil {
			return ProcessedDocument{}, err
		}
		sectionLineCount := extractedLineCount(section.Text)
		normalized, lineMap := NormalizeTextWithLineMap(section.Text)
		if strings.TrimSpace(normalized) == "" {
			lineOffset += sectionLineCount
			continue
		}
		chunks, err := ChunkTextWithLineMap(normalized, lineMap, p.chunkOptions)
		if err != nil {
			return ProcessedDocument{}, err
		}
		for _, chunk := range chunks {
			absoluteLineMap := make([]int, len(chunk.LineMap))
			for index, lineNumber := range chunk.LineMap {
				absoluteLineMap[index] = lineOffset + lineNumber
			}
			processed := ProcessedChunk{
				Text: chunk.Text, StartLine: lineOffset + chunk.StartLine, EndLine: lineOffset + chunk.EndLine,
				LineMap:            absoluteLineMap,
				ContextSearchTerms: p.tokenizer.Terms(input.Title, input.FileName, chunk.Text),
				ContextExactTerms:  sharedsearch.ExactTerms(input.Title, input.FileName, chunk.Text),
			}
			switch section.Kind {
			case "slide":
				processed.SlideStart, processed.SlideEnd = section.Number, section.Number
			case "sheet":
				processed.SheetName = section.Name
			default:
				processed.PageStart, processed.PageEnd = section.Number, section.Number
			}
			result.Chunks = append(result.Chunks, processed)
		}
		lineOffset += sectionLineCount
	}
	if len(result.Chunks) == 0 {
		return ProcessedDocument{}, ErrEmptyContent
	}
	result.LineCount = lineOffset
	return result, nil
}

func extractedLineCount(value string) int {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	if value == "" {
		return 0
	}
	return strings.Count(value, "\n") + 1
}
