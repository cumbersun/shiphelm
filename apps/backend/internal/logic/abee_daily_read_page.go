package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Leave room for the MCP envelope and transport formatting under the upstream
// tool persistence threshold. Never cut a serialized JSON document or card.
const abeeDailyReadPageBytes = 20 * 1024

type AbeeDailyReadPage struct {
	Items         []AbeeDailyReadItem `json:"items"`
	Total         int                 `json:"total"`
	HasMore       bool                `json:"has_more"`
	NextCursor    string              `json:"next_cursor,omitempty"`
	ContentNotice string              `json:"content_notice,omitempty"`
}

func dailyReadCursor(row AbeeDailyReadItem) string {
	raw, _ := json.Marshal([]string{row.RecordType, row.MessageID, row.LocalDate, row.RunKind, row.WindowStart, row.WindowEnd, row.Status, row.Reason})
	sum := sha256.Sum256(raw)
	return "v1:" + hex.EncodeToString(sum[:])
}

// The caller must authorize and scope the read before pagination. The anchor
// is not an authorization token; it must occur in that freshly scoped result.
func PaginateAbeeDailyReadItems(rows []AbeeDailyReadItem, limit int, cursor, recordType string) (AbeeDailyReadPage, error) {
	page := AbeeDailyReadPage{Items: []AbeeDailyReadItem{}}
	if limit < 1 || limit > 20 || (recordType != "" && recordType != "published" && recordType != "processing") {
		return page, fmt.Errorf("invalid daily summary page parameters")
	}
	filtered := make([]AbeeDailyReadItem, 0, len(rows))
	for _, row := range rows {
		if recordType == "" || row.RecordType == recordType {
			filtered = append(filtered, row)
		}
	}
	page.Total = len(filtered)
	start := 0
	if cursor != "" {
		found := false
		for i, row := range filtered {
			if dailyReadCursor(row) == cursor {
				start = i + 1
				found = true
				break
			}
		}
		if !found {
			return page, fmt.Errorf("daily summary cursor is no longer in this authorized result; restart the query")
		}
	}
	end := start
	for end < len(filtered) && len(page.Items) < limit {
		row := filtered[end]
		single, _ := json.Marshal(row)
		if len(single) > abeeDailyReadPageBytes-1024 {
			row.Preview = strings.SplitN(row.Text, "\n", 2)[0]
			if chars := []rune(row.Preview); len(chars) > 240 {
				row.Preview = string(chars[:240])
			}
			row.Text = ""
			row.TextOmitted = true
		}
		candidate := page
		candidate.Items = append(append([]AbeeDailyReadItem(nil), page.Items...), row)
		candidate.HasMore = end+1 < len(filtered)
		if candidate.HasMore {
			candidate.NextCursor = dailyReadCursor(filtered[end])
		} else {
			candidate.NextCursor = ""
		}
		if row.TextOmitted {
			candidate.ContentNotice = "部分原卡过长，正文未在本页传输；preview仅为标题，不是完整正文。不得将目录或概括冒充原卡全文，可在原群查看对应消息。"
		}
		raw, err := json.Marshal(candidate)
		if err != nil {
			return page, fmt.Errorf("encode daily summary page")
		}
		if len(raw) > abeeDailyReadPageBytes {
			break
		}
		page = candidate
		end++
	}
	if end < len(filtered) && len(page.Items) == 0 {
		return page, fmt.Errorf("daily summary metadata exceeds safe page budget")
	}
	page.HasMore = end < len(filtered)
	if page.HasMore {
		page.NextCursor = dailyReadCursor(filtered[end-1])
	} else {
		page.NextCursor = ""
	}
	return page, nil
}
