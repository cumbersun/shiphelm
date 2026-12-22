package content

import (
	"archive/zip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
)

const (
	maxXMindEntries    = 10000
	maxXMindTopicDepth = 256
	maxXMindTopics     = 100000
)

type xmindJSONSheet struct {
	Title     string         `json:"title"`
	RootTopic xmindJSONTopic `json:"rootTopic"`
}

type xmindJSONTopic struct {
	Title    string          `json:"title"`
	Labels   json.RawMessage `json:"labels"`
	Notes    xmindJSONNotes  `json:"notes"`
	Children struct {
		Attached []xmindJSONTopic `json:"attached"`
		Detached []xmindJSONTopic `json:"detached"`
		Summary  []xmindJSONTopic `json:"summary"`
		Callout  []xmindJSONTopic `json:"callout"`
	} `json:"children"`
}

type xmindJSONNotes struct {
	Plain struct {
		Content string `json:"content"`
	} `json:"plain"`
	HTML struct {
		Content struct {
			Paragraphs []xmindJSONNoteParagraph `json:"paragraphs"`
		} `json:"content"`
	} `json:"html"`
}

type xmindJSONNoteParagraph struct {
	Spans []xmindJSONNoteSpan `json:"spans"`
}

type xmindJSONNoteSpan struct {
	Text  string              `json:"text"`
	Spans []xmindJSONNoteSpan `json:"spans"`
}

type legacyXMindContent struct {
	Sheets []legacyXMindSheet `xml:"sheet"`
}

type legacyXMindSheet struct {
	Title string           `xml:"title"`
	Topic legacyXMindTopic `xml:"topic"`
}

type legacyXMindTopic struct {
	Title    string             `xml:"title"`
	Notes    legacyXMindNotes   `xml:"notes"`
	Labels   []string           `xml:"labels>label"`
	Children []legacyXMindTopic `xml:"children>topics>topic"`
}

type legacyXMindNotes struct {
	Plain string `xml:"plain"`
}

func parseXMind(ctx context.Context, filePath string, maxBytes int64) ([]ParsedPage, error) {
	archive, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open Context XMind: %w", err)
	}
	defer archive.Close()
	if len(archive.File) > maxXMindEntries {
		return nil, fmt.Errorf("open Context XMind: archive entry count %d exceeds limit %d", len(archive.File), maxXMindEntries)
	}
	entries := zipEntries(archive.File)
	budget := newExpandedBudget(maxBytes)
	if entries["content.json"] != nil {
		data, err := readZipEntry(entries, "content.json", budget)
		if err != nil {
			return nil, fmt.Errorf("read Context XMind content.json: %w", err)
		}
		return parseXMindJSON(ctx, data, maxBytes)
	}
	if entries["content.xml"] != nil {
		data, err := readZipEntry(entries, "content.xml", budget)
		if err != nil {
			return nil, fmt.Errorf("read Context XMind content.xml: %w", err)
		}
		return parseLegacyXMindXML(ctx, data, maxBytes)
	}
	return nil, fmt.Errorf("parse Context XMind: content.json or content.xml is required")
}

func parseXMindJSON(ctx context.Context, data []byte, maxBytes int64) ([]ParsedPage, error) {
	var sheets []xmindJSONSheet
	if err := json.Unmarshal(data, &sheets); err != nil {
		return nil, fmt.Errorf("parse Context XMind content.json: %w", err)
	}
	pages := make([]ParsedPage, 0, len(sheets))
	budget := newXMindTextBudget(maxBytes)
	for index, sheet := range sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lines := make([]string, 0)
		if err := appendXMindJSONTopic(ctx, &lines, sheet.RootTopic, 0, budget); err != nil {
			return nil, err
		}
		pages = append(pages, ParsedPage{
			Number: index + 1, Kind: "sheet", Name: xmindSheetName(sheet.Title, index),
			Text: strings.Join(lines, "\n"),
		})
	}
	return pages, nil
}

func appendXMindJSONTopic(ctx context.Context, lines *[]string, topic xmindJSONTopic, depth int, budget *xmindTextBudget) error {
	if err := budget.takeTopic(ctx, depth); err != nil {
		return err
	}
	title := strings.TrimSpace(topic.Title)
	if title != "" {
		if err := budget.appendLines(lines, depth, "", title); err != nil {
			return err
		}
	}
	detailDepth := depth
	if title != "" {
		detailDepth++
	}
	if note := xmindJSONNoteText(topic.Notes); note != "" {
		if err := budget.appendLines(lines, detailDepth, "备注: ", note); err != nil {
			return err
		}
	}
	if labels := xmindJSONLabels(topic.Labels); len(labels) > 0 {
		if err := budget.appendLines(lines, detailDepth, "标签: ", strings.Join(labels, ", ")); err != nil {
			return err
		}
	}
	for _, child := range topic.Children.Attached {
		if err := appendXMindJSONTopic(ctx, lines, child, detailDepth, budget); err != nil {
			return err
		}
	}
	for _, child := range topic.Children.Detached {
		if err := appendXMindJSONTopic(ctx, lines, child, detailDepth, budget); err != nil {
			return err
		}
	}
	for _, child := range topic.Children.Summary {
		if err := appendXMindJSONTopic(ctx, lines, child, detailDepth, budget); err != nil {
			return err
		}
	}
	for _, child := range topic.Children.Callout {
		if err := appendXMindJSONTopic(ctx, lines, child, detailDepth, budget); err != nil {
			return err
		}
	}
	return nil
}

func parseLegacyXMindXML(ctx context.Context, data []byte, maxBytes int64) ([]ParsedPage, error) {
	var content legacyXMindContent
	if err := xml.Unmarshal(data, &content); err != nil {
		return nil, fmt.Errorf("parse Context XMind content.xml: %w", err)
	}
	pages := make([]ParsedPage, 0, len(content.Sheets))
	budget := newXMindTextBudget(maxBytes)
	for index, sheet := range content.Sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lines := make([]string, 0)
		if err := appendLegacyXMindTopic(ctx, &lines, sheet.Topic, 0, budget); err != nil {
			return nil, err
		}
		pages = append(pages, ParsedPage{
			Number: index + 1, Kind: "sheet", Name: xmindSheetName(sheet.Title, index),
			Text: strings.Join(lines, "\n"),
		})
	}
	return pages, nil
}

func appendLegacyXMindTopic(ctx context.Context, lines *[]string, topic legacyXMindTopic, depth int, budget *xmindTextBudget) error {
	if err := budget.takeTopic(ctx, depth); err != nil {
		return err
	}
	title := strings.TrimSpace(topic.Title)
	if title != "" {
		if err := budget.appendLines(lines, depth, "", title); err != nil {
			return err
		}
	}
	detailDepth := depth
	if title != "" {
		detailDepth++
	}
	if err := budget.appendLines(lines, detailDepth, "备注: ", topic.Notes.Plain); err != nil {
		return err
	}
	if len(topic.Labels) > 0 {
		if err := budget.appendLines(lines, detailDepth, "标签: ", strings.Join(topic.Labels, ", ")); err != nil {
			return err
		}
	}
	for _, child := range topic.Children {
		if err := appendLegacyXMindTopic(ctx, lines, child, detailDepth, budget); err != nil {
			return err
		}
	}
	return nil
}

type xmindTextBudget struct {
	remaining int64
	topics    int
}

func newXMindTextBudget(maxBytes int64) *xmindTextBudget {
	return &xmindTextBudget{remaining: maxBytes}
}

func (b *xmindTextBudget) takeTopic(ctx context.Context, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > maxXMindTopicDepth {
		return fmt.Errorf("%w: XMind topic depth=%d limit=%d", ErrFileTooLarge, depth, maxXMindTopicDepth)
	}
	b.topics++
	if b.topics > maxXMindTopics {
		return fmt.Errorf("%w: XMind topics=%d limit=%d", ErrFileTooLarge, b.topics, maxXMindTopics)
	}
	return nil
}

func (b *xmindTextBudget) appendLines(lines *[]string, depth int, prefix, value string) error {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	for _, valueLine := range strings.Split(value, "\n") {
		valueLine = strings.TrimSpace(valueLine)
		if valueLine == "" {
			continue
		}
		line := strings.Repeat("  ", depth) + prefix + valueLine
		required := int64(len(line) + 1)
		if required > b.remaining {
			return fmt.Errorf("%w: generated XMind text exceeds parser limit", ErrFileTooLarge)
		}
		b.remaining -= required
		*lines = append(*lines, line)
	}
	return nil
}

func xmindJSONNoteText(notes xmindJSONNotes) string {
	if plain := strings.TrimSpace(notes.Plain.Content); plain != "" {
		return plain
	}
	paragraphs := make([]string, 0, len(notes.HTML.Content.Paragraphs))
	for _, paragraph := range notes.HTML.Content.Paragraphs {
		spans := make([]string, 0, len(paragraph.Spans))
		for _, span := range paragraph.Spans {
			appendXMindNoteSpanText(&spans, span)
		}
		if text := strings.TrimSpace(strings.Join(spans, "")); text != "" {
			paragraphs = append(paragraphs, text)
		}
	}
	return strings.Join(paragraphs, "\n")
}

func appendXMindNoteSpanText(values *[]string, span xmindJSONNoteSpan) {
	if span.Text != "" {
		*values = append(*values, span.Text)
	}
	for _, child := range span.Spans {
		appendXMindNoteSpanText(values, child)
	}
}

func xmindJSONLabels(data json.RawMessage) []string {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var labels []string
	if err := json.Unmarshal(data, &labels); err == nil {
		return nonEmptyXMindLabels(labels)
	}
	var label string
	if err := json.Unmarshal(data, &label); err == nil {
		return nonEmptyXMindLabels([]string{label})
	}
	return nil
}

func nonEmptyXMindLabels(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func xmindSheetName(value string, index int) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fmt.Sprintf("Sheet%d", index+1)
}
