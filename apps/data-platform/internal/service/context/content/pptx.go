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

func parsePPTX(ctx context.Context, filePath string, maxBytes int64) ([]ParsedPage, error) {
	archive, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open Context PPTX: %w", err)
	}
	defer archive.Close()
	if len(archive.File) > maxOOXMLEntries {
		return nil, fmt.Errorf("open Context PPTX: archive entry count %d exceeds limit %d", len(archive.File), maxOOXMLEntries)
	}
	entries := zipEntries(archive.File)
	budget := newExpandedBudget(maxBytes)
	slideNames, err := pptxSlideOrder(entries, budget)
	if err != nil {
		return nil, err
	}
	if len(slideNames) == 0 {
		return nil, fmt.Errorf("parse Context PPTX: presentation has no readable slides")
	}
	pages := make([]ParsedPage, 0, len(slideNames))
	for index, name := range slideNames {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := readZipEntry(entries, name, budget)
		if err != nil {
			return nil, fmt.Errorf("read Context PPTX slide %d: %w", index+1, err)
		}
		text, err := parsePPTXSlide(ctx, data)
		if err != nil {
			return nil, fmt.Errorf("parse Context PPTX slide %d: %w", index+1, err)
		}
		pages = append(pages, ParsedPage{Number: index + 1, Kind: "slide", Text: text})
	}
	return pages, nil
}

func pptxSlideOrder(entries map[string]*zip.File, budget *expandedBudget) ([]string, error) {
	const presentationName = "ppt/presentation.xml"
	const relationshipsName = "ppt/_rels/presentation.xml.rels"
	if entries[presentationName] == nil || entries[relationshipsName] == nil {
		return sortedNumericEntries(entries, "ppt/slides/slide", ".xml"), nil
	}
	relationships, err := readZipEntry(entries, relationshipsName, budget)
	if err != nil {
		return nil, fmt.Errorf("read Context PPTX presentation relationships: %w", err)
	}
	relTargets := make(map[string]string)
	decoder := xml.NewDecoder(bytes.NewReader(relationships))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Context PPTX presentation relationships: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		var id, target string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "Id":
				id = strings.TrimSpace(attr.Value)
			case "Target":
				target = normalizeOOXMLTarget("ppt", attr.Value)
			}
		}
		if id != "" && strings.HasPrefix(target, "ppt/slides/") && entries[target] != nil {
			relTargets[id] = target
		}
	}
	presentation, err := readZipEntry(entries, presentationName, budget)
	if err != nil {
		return nil, fmt.Errorf("read Context PPTX presentation: %w", err)
	}
	decoder = xml.NewDecoder(bytes.NewReader(presentation))
	slides := make([]string, 0, len(relTargets))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Context PPTX presentation: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "sldId" {
			continue
		}
		var relID string
		for _, attr := range start.Attr {
			if attr.Name.Local == "id" && (attr.Name.Space != "" || strings.HasPrefix(attr.Value, "rId")) {
				relID = strings.TrimSpace(attr.Value)
				break
			}
		}
		if target := relTargets[relID]; target != "" {
			slides = append(slides, target)
		}
	}
	if len(slides) == 0 {
		return nil, fmt.Errorf("parse Context PPTX: presentation contains no resolvable slide order")
	}
	return slides, nil
}

func parsePPTXSlide(ctx context.Context, data []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	lines := make([]string, 0)
	var paragraph strings.Builder
	inText := 0
	flush := func() {
		value := strings.TrimSpace(paragraph.String())
		paragraph.Reset()
		if value != "" {
			lines = append(lines, value)
		}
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
			if value.Name.Local == "t" {
				inText++
			}
		case xml.CharData:
			if inText > 0 {
				paragraph.Write([]byte(value))
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				if inText > 0 {
					inText--
				}
			case "p":
				flush()
			}
		}
	}
	flush()
	return strings.Join(lines, "\n"), nil
}
