package content

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	pdfreader "github.com/ledongthuc/pdf"
)

const maxPDFPages = 1000

func parsePDFPages(ctx context.Context, path string) (pages []ParsedPage, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			pages = nil
			err = fmt.Errorf("parse Context PDF: parser panic: %v", recovered)
		}
	}()
	file, reader, err := pdfreader.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open Context PDF: %w", err)
	}
	defer file.Close()
	pageCount := reader.NumPage()
	if pageCount <= 0 {
		return nil, fmt.Errorf("parse Context PDF: document has no pages")
	}
	if pageCount > maxPDFPages {
		return nil, fmt.Errorf("parse Context PDF: page count %d exceeds limit %d", pageCount, maxPDFPages)
	}
	pages = make([]ParsedPage, 0, pageCount)
	for pageNumber := 1; pageNumber <= pageCount; pageNumber++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page := reader.Page(pageNumber)
		if page.V.IsNull() || page.V.Key("Contents").Kind() == pdfreader.Null {
			pages = append(pages, ParsedPage{Number: pageNumber})
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			return nil, fmt.Errorf("extract Context PDF page %d: %w", pageNumber, err)
		}
		if !utf8.ValidString(text) {
			return nil, fmt.Errorf("extract Context PDF page %d: %w", pageNumber, ErrInvalidText)
		}
		pages = append(pages, ParsedPage{Number: pageNumber, Text: strings.TrimSpace(text)})
	}
	return pages, nil
}
