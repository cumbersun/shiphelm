package content

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

const maxOOXMLEntries = 20000

type xlsxSheet struct {
	Name   string
	Target string
}

func parseXLSX(ctx context.Context, filePath string, maxBytes int64) ([]ParsedPage, error) {
	archive, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open Context XLSX: %w", err)
	}
	defer archive.Close()
	if len(archive.File) > maxOOXMLEntries {
		return nil, fmt.Errorf("open Context XLSX: archive entry count %d exceeds limit %d", len(archive.File), maxOOXMLEntries)
	}
	entries := zipEntries(archive.File)
	budget := newExpandedBudget(maxBytes)
	workbook, err := readZipEntry(entries, "xl/workbook.xml", budget)
	if err != nil {
		return nil, fmt.Errorf("read Context XLSX workbook: %w", err)
	}
	rels, err := readZipEntry(entries, "xl/_rels/workbook.xml.rels", budget)
	if err != nil {
		return nil, fmt.Errorf("read Context XLSX workbook relationships: %w", err)
	}
	sheets, err := parseXLSXSheets(workbook, rels)
	if err != nil {
		return nil, err
	}
	sharedStrings := []string(nil)
	if _, ok := entries["xl/sharedStrings.xml"]; ok {
		data, err := readZipEntry(entries, "xl/sharedStrings.xml", budget)
		if err != nil {
			return nil, fmt.Errorf("read Context XLSX shared strings: %w", err)
		}
		sharedStrings, err = parseXLSXSharedStrings(data)
		if err != nil {
			return nil, err
		}
	}
	pages := make([]ParsedPage, 0, len(sheets))
	for index, sheet := range sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := readZipEntry(entries, sheet.Target, budget)
		if err != nil {
			return nil, fmt.Errorf("read Context XLSX sheet %q: %w", sheet.Name, err)
		}
		text, err := parseXLSXWorksheet(ctx, data, sharedStrings)
		if err != nil {
			return nil, fmt.Errorf("parse Context XLSX sheet %q: %w", sheet.Name, err)
		}
		pages = append(pages, ParsedPage{Number: index + 1, Kind: "sheet", Name: sheet.Name, Text: text})
	}
	return pages, nil
}

func parseXLSXSheets(workbook, rels []byte) ([]xlsxSheet, error) {
	relTargets := make(map[string]string)
	decoder := xml.NewDecoder(bytes.NewReader(rels))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Context XLSX relationships: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		var id, target string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "Id":
				id = attr.Value
			case "Target":
				target = attr.Value
			}
		}
		if id != "" && target != "" {
			relTargets[id] = normalizeOOXMLTarget("xl", target)
		}
	}
	decoder = xml.NewDecoder(bytes.NewReader(workbook))
	sheets := make([]xlsxSheet, 0)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Context XLSX workbook: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "sheet" {
			continue
		}
		var name, relID string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "name":
				name = strings.TrimSpace(attr.Value)
			case "id":
				relID = strings.TrimSpace(attr.Value)
			}
		}
		target := relTargets[relID]
		if target == "" || !strings.HasPrefix(target, "xl/worksheets/") {
			continue
		}
		if name == "" {
			name = fmt.Sprintf("Sheet%d", len(sheets)+1)
		}
		sheets = append(sheets, xlsxSheet{Name: name, Target: target})
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("parse Context XLSX: workbook has no readable worksheets")
	}
	return sheets, nil
}

func parseXLSXSharedStrings(data []byte) ([]string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	values := make([]string, 0)
	var current strings.Builder
	inItem := false
	inText := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Context XLSX shared strings: %w", err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "si":
				inItem = true
				current.Reset()
			case "t":
				if inItem {
					inText++
				}
			}
		case xml.CharData:
			if inItem && inText > 0 {
				current.Write([]byte(value))
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				if inText > 0 {
					inText--
				}
			case "si":
				values = append(values, current.String())
				current.Reset()
				inItem = false
			}
		}
	}
	return values, nil
}

func parseXLSXWorksheet(ctx context.Context, data []byte, sharedStrings []string) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	lines := make([]string, 0)
	rowNumber := ""
	cells := make([]string, 0)
	cellRef := ""
	cellType := ""
	cellValue := ""
	inValue := 0
	inInlineText := 0
	flushCell := func() error {
		value := strings.TrimSpace(cellValue)
		if cellType == "s" && value != "" {
			index, err := strconv.Atoi(value)
			if err != nil || index < 0 || index >= len(sharedStrings) {
				return fmt.Errorf("shared string index %q is invalid", value)
			}
			value = strings.TrimSpace(sharedStrings[index])
		} else if cellType == "b" {
			if value == "1" {
				value = "TRUE"
			} else if value == "0" {
				value = "FALSE"
			}
		}
		if value != "" {
			label := strings.TrimSpace(cellRef)
			if label == "" {
				label = fmt.Sprintf("C%d", len(cells)+1)
			}
			cells = append(cells, label+"="+value)
		}
		cellRef, cellType, cellValue = "", "", ""
		return nil
	}
	flushRow := func() {
		if len(cells) == 0 {
			return
		}
		if rowNumber == "" {
			rowNumber = strconv.Itoa(len(lines) + 1)
		}
		lines = append(lines, "row "+rowNumber+"\t"+strings.Join(cells, "\t"))
		cells = cells[:0]
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "row":
				rowNumber = ""
				cells = cells[:0]
				for _, attr := range value.Attr {
					if attr.Name.Local == "r" {
						rowNumber = strings.TrimSpace(attr.Value)
					}
				}
			case "c":
				cellRef, cellType, cellValue = "", "", ""
				for _, attr := range value.Attr {
					switch attr.Name.Local {
					case "r":
						cellRef = attr.Value
					case "t":
						cellType = attr.Value
					}
				}
			case "v":
				inValue++
			case "t":
				if cellType == "inlineStr" {
					inInlineText++
				}
			}
		case xml.CharData:
			if inValue > 0 || inInlineText > 0 {
				cellValue += string(value)
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "v":
				if inValue > 0 {
					inValue--
				}
			case "t":
				if inInlineText > 0 {
					inInlineText--
				}
			case "c":
				if err := flushCell(); err != nil {
					return "", err
				}
			case "row":
				flushRow()
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

func zipEntries(files []*zip.File) map[string]*zip.File {
	entries := make(map[string]*zip.File, len(files))
	for _, file := range files {
		name := path.Clean(strings.TrimPrefix(file.Name, "/"))
		if name == "." || strings.HasPrefix(name, "../") {
			continue
		}
		entries[name] = file
	}
	return entries
}

type expandedBudget struct {
	remaining int64
}

func newExpandedBudget(maxBytes int64) *expandedBudget {
	return &expandedBudget{remaining: maxBytes}
}

func readZipEntry(entries map[string]*zip.File, name string, budget *expandedBudget) ([]byte, error) {
	entry := entries[path.Clean(name)]
	if entry == nil {
		return nil, fmt.Errorf("archive entry %q is missing", name)
	}
	if budget == nil || budget.remaining <= 0 || entry.UncompressedSize64 > uint64(budget.remaining) {
		return nil, fmt.Errorf("%w: expanded Office content exceeds remaining limit", ErrFileTooLarge)
	}
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(reader, budget.remaining+1))
	closeErr := reader.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > budget.remaining {
		return nil, fmt.Errorf("%w: expanded Office content exceeds remaining limit", ErrFileTooLarge)
	}
	budget.remaining -= int64(len(data))
	return data, nil
}

func normalizeOOXMLTarget(base, target string) string {
	target = strings.ReplaceAll(strings.TrimSpace(target), `\`, "/")
	if strings.HasPrefix(target, "/") {
		return path.Clean(strings.TrimPrefix(target, "/"))
	}
	return path.Clean(path.Join(base, target))
}

func sortedNumericEntries(entries map[string]*zip.File, prefix, suffix string) []string {
	names := make([]string, 0)
	for name := range entries {
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		return numericPathPart(names[i]) < numericPathPart(names[j])
	})
	return names
}

func numericPathPart(value string) int {
	start := -1
	for index, char := range value {
		if char >= '0' && char <= '9' {
			if start < 0 {
				start = index
			}
			continue
		}
		if start >= 0 {
			number, _ := strconv.Atoi(value[start:index])
			return number
		}
	}
	if start >= 0 {
		number, _ := strconv.Atoi(value[start:])
		return number
	}
	return 0
}
