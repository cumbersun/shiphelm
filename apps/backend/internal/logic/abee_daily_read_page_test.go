package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestDailyReadPagesKeepCompleteJSONAndProgressWithoutRepeatedRows(t *testing.T) {
	rows := make([]AbeeDailyReadItem, 79)
	for i := range rows {
		rows[i] = AbeeDailyReadItem{MessageID: fmt.Sprintf("om_%03d", i), RecordType: "published", LocalDate: "2026-10-29", WindowStart: fmt.Sprintf("%03d", i), Text: strings.Repeat("完整中文结论。", 600)}
	}
	cursor := ""
	seen := map[string]bool{}
	pages := 0
	for {
		page, err := PaginateAbeeDailyReadItems(rows, 10, cursor, "published")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(page)
		if err != nil || !json.Valid(raw) || len(raw) > abeeDailyReadPageBytes {
			t.Fatalf("invalid or oversized JSON: %d %v", len(raw), err)
		}
		pages++
		for _, row := range page.Items {
			if seen[row.MessageID] || row.Text != rows[len(seen)].Text || row.TextOmitted {
				t.Fatal("text changed or row repeated")
			}
			seen[row.MessageID] = true
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			t.Fatal("pagination does not advance")
		}
		cursor = page.NextCursor
	}
	if len(seen) != 79 || pages < 8 {
		t.Fatalf("missing pages: %d %d", len(seen), pages)
	}
}
func TestDailyReadOversizedSingleCardIsExplicitlyOmittedNotCutJSON(t *testing.T) {
	rows := []AbeeDailyReadItem{{MessageID: "om_huge", RecordType: "published", Text: "讨论总结 · 原卡标题\n" + strings.Repeat("正文", 30000)}, {MessageID: "om_next", RecordType: "published", Text: "下一张完整原文"}}
	page, err := PaginateAbeeDailyReadItems(rows, 10, "", "published")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	if !json.Valid(raw) || len(raw) > abeeDailyReadPageBytes || !page.Items[0].TextOmitted || page.Items[0].Text != "" || page.Items[0].Preview != "讨论总结 · 原卡标题" || len(page.Items) != 2 || page.Items[1].Text != "下一张完整原文" {
		t.Fatalf("unsafe oversized card: rows=%d bytes=%d", len(page.Items), len(raw))
	}
	if rows[0].Text == "" {
		t.Fatal("mutated frozen original")
	}
	for _, bad := range []string{"forged", "v1:not-a-real-anchor"} {
		if _, err := PaginateAbeeDailyReadItems(rows, 10, bad, "published"); err == nil {
			t.Fatal("invalid cursor accepted")
		}
	}
	if _, err := PaginateAbeeDailyReadItems(rows, 0, "", "published"); err == nil {
		t.Fatal("zero limit accepted")
	}
	if _, err := PaginateAbeeDailyReadItems(rows, 21, "", "published"); err == nil {
		t.Fatal("oversized limit accepted")
	}
}
