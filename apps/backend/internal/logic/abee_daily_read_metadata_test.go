package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestDailyReadKeepsActualSentTimeSeparateFromWindow(t *testing.T) {
	var rows []repo.AbeeDailyPublishedCard
	if err := json.Unmarshal([]byte(`[{"LocalDate":"2026-10-29","RunKind":"debug","WindowStart":"2026-10-29T16:40:00+08:00","WindowEnd":"2026-10-29T16:50:00+08:00","SentAt":"2026-10-29T20:20:30+08:00","Content":"{\"header\":{\"title\":{\"content\":\"讨论总结\"}}}","MessageID":"om_late"}]`), &rows); err != nil {
		t.Fatal(err)
	}
	items := dailyReadItems(rows)
	b, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["sent_at"] != "2026-10-29T20:20:30+08:00" || got[0]["window_end"] == got[0]["sent_at"] {
		t.Fatalf("actual send time lost or replaced with window: %s", b)
	}
}

func TestDailyReadUnknownSentTimeDoesNotInventWindowTimestamp(t *testing.T) {
	rows := []repo.AbeeDailyPublishedCard{{LocalDate: "2026-10-29", RunKind: "debug", Content: `{"header":{"title":{"content":"讨论总结"}}}`, MessageID: "om_legacy"}}
	b, _ := json.Marshal(dailyReadItems(rows))
	var got []map[string]any
	_ = json.Unmarshal(b, &got)
	if _, present := got[0]["sent_at"]; present {
		t.Fatalf("missing timestamp invented: %s", b)
	}
}
