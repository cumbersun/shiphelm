package content

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type ChunkOptions struct {
	MaxRunes int
	MaxLines int
}

func DefaultChunkOptions() ChunkOptions {
	return ChunkOptions{MaxRunes: 2000, MaxLines: 80}
}

type TextChunk struct {
	Text      string
	StartLine int
	EndLine   int
	LineMap   []int
}

func ChunkText(text string, opts ChunkOptions) ([]TextChunk, error) {
	trimmed := strings.Trim(text, "\n")
	lines := strings.Split(trimmed, "\n")
	lineMap := make([]int, len(lines))
	for index := range lineMap {
		lineMap[index] = index + 1
	}
	return ChunkTextWithLineMap(trimmed, lineMap, opts)
}

func ChunkTextWithLineMap(text string, lineMap []int, opts ChunkOptions) ([]TextChunk, error) {
	if opts.MaxRunes <= 0 || opts.MaxLines <= 0 {
		return nil, fmt.Errorf("chunk rune and line limits must be positive")
	}
	text = strings.Trim(text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil, ErrEmptyContent
	}
	lines := strings.Split(text, "\n")
	if len(lineMap) != len(lines) {
		return nil, fmt.Errorf("chunk line map length %d does not match text line count %d", len(lineMap), len(lines))
	}
	for index, lineNumber := range lineMap {
		if lineNumber <= 0 || (index > 0 && lineNumber < lineMap[index-1]) {
			return nil, fmt.Errorf("chunk line map must contain positive nondecreasing line numbers")
		}
	}
	lines, lineMap = splitLongLines(lines, lineMap, opts.MaxRunes)
	chunks := make([]TextChunk, 0, (len(lines)+opts.MaxLines-1)/opts.MaxLines)
	start := 0
	runes := 0
	for index, line := range lines {
		lineRunes := utf8.RuneCountInString(line)
		if index > start {
			lineRunes++
		}
		lineLimit := index-start >= opts.MaxLines
		runeLimit := index > start && runes+lineRunes > opts.MaxRunes
		if (lineLimit || runeLimit) && strings.TrimSpace(line) != "" {
			chunks = appendChunk(chunks, lines, lineMap, start, index-1)
			start = index
			runes = utf8.RuneCountInString(line)
			continue
		}
		runes += lineRunes
	}
	chunks = appendChunk(chunks, lines, lineMap, start, len(lines)-1)
	return chunks, nil
}

func splitLongLines(lines []string, lineMap []int, maxRunes int) ([]string, []int) {
	result := make([]string, 0, len(lines))
	resultMap := make([]int, 0, len(lines))
	for index, line := range lines {
		runes := []rune(line)
		if len(runes) == 0 {
			result = append(result, "")
			resultMap = append(resultMap, lineMap[index])
			continue
		}
		for len(runes) > maxRunes {
			result = append(result, string(runes[:maxRunes]))
			resultMap = append(resultMap, lineMap[index])
			runes = runes[maxRunes:]
		}
		if len(runes) > 0 {
			result = append(result, string(runes))
			resultMap = append(resultMap, lineMap[index])
		}
	}
	return result, resultMap
}

func appendChunk(chunks []TextChunk, lines []string, lineMap []int, start, end int) []TextChunk {
	return append(chunks, TextChunk{
		Text: strings.Join(lines[start:end+1], "\n"), StartLine: lineMap[start], EndLine: lineMap[end],
		LineMap: append([]int(nil), lineMap[start:end+1]...),
	})
}
