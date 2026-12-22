package content

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

const maxDOCXEntries = 10000

func parseDOCX(ctx context.Context, path string, maxBytes int64) (string, error) {
	document, err := readDOCXDocumentXML(path, maxBytes)
	if err != nil {
		return "", err
	}
	decoder := xml.NewDecoder(bytes.NewReader(document))
	lines := make([]string, 0)
	var paragraph strings.Builder
	var cellParagraphs []string
	var rowCells []string
	tableDepth := 0
	inCell := false
	textDepth := 0
	flushParagraph := func() {
		value := strings.TrimSpace(paragraph.String())
		paragraph.Reset()
		if value == "" {
			return
		}
		if tableDepth > 0 && inCell {
			cellParagraphs = append(cellParagraphs, value)
			return
		}
		lines = append(lines, value)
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
			return "", fmt.Errorf("parse Context DOCX XML: %w", err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "t":
				textDepth++
			case "tbl":
				tableDepth++
			case "tr":
				if tableDepth == 1 {
					rowCells = nil
				}
			case "tc":
				if tableDepth == 1 {
					inCell = true
					cellParagraphs = nil
				}
			case "tab":
				paragraph.WriteByte('\t')
			case "br", "cr":
				paragraph.WriteByte('\n')
			}
		case xml.CharData:
			if textDepth > 0 {
				paragraph.Write([]byte(value))
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				if textDepth > 0 {
					textDepth--
				}
			case "p":
				flushParagraph()
			case "tc":
				if tableDepth == 1 {
					flushParagraph()
					rowCells = append(rowCells, strings.Join(cellParagraphs, " "))
					cellParagraphs = nil
					inCell = false
				}
			case "tr":
				if tableDepth == 1 {
					line := strings.TrimSpace(strings.Join(rowCells, "\t"))
					if line != "" {
						lines = append(lines, line)
					}
					rowCells = nil
				}
			case "tbl":
				if tableDepth > 0 {
					tableDepth--
				}
			}
		}
	}
	flushParagraph()
	return strings.Join(lines, "\n"), nil
}

func readDOCXDocumentXML(path string, maxBytes int64) ([]byte, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open Context DOCX: %w", err)
	}
	defer archive.Close()
	if len(archive.File) > maxDOCXEntries {
		return nil, fmt.Errorf("open Context DOCX: archive entry count %d exceeds limit %d", len(archive.File), maxDOCXEntries)
	}
	for _, entry := range archive.File {
		if entry.Name != "word/document.xml" {
			continue
		}
		if entry.UncompressedSize64 > uint64(maxBytes) {
			return nil, fmt.Errorf("%w: DOCX document XML size=%d limit=%d", ErrFileTooLarge, entry.UncompressedSize64, maxBytes)
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("open Context DOCX document XML: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, maxBytes+1))
		closeErr := reader.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read Context DOCX document XML: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close Context DOCX document XML: %w", closeErr)
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("%w: DOCX document XML exceeds limit=%d", ErrFileTooLarge, maxBytes)
		}
		return data, nil
	}
	return nil, fmt.Errorf("open Context DOCX: word/document.xml is missing")
}
