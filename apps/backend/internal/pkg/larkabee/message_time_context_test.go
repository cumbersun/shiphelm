package larkabee

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func TestWorkerRelativeDatesUseSourceMessageBusinessDay(t *testing.T) {
	for _, tc := range []struct {
		name, source, wantDate, wantOrigin string
	}{
		{"utc_previous_day", "2026-10-29T19:53:00Z", "2026-10-30", "message_created_at"},
		{"delayed_across_midnight", "2026-10-29T15:59:59Z", "2026-10-29", "message_created_at"},
		{"year_boundary", "2026-12-31T16:00:00Z", "2027-01-01", "message_created_at"},
		{"missing_source_time", "", "2026-10-31", "processing_clock_fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asker := &stubAsker{reply: "ok"}
			w := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
			w.now = func() time.Time { return time.Date(2026, 10, 30, 16, 1, 0, 0, time.UTC) }
			message := &channeltypes.NormalizedMessage{MessageID: "om", ChatID: "oc", ChatType: "group", UserID: "ou", Content: "本群今天03:20–03:30发出的总结原文是什么？只要这一张。"}
			if tc.source != "" {
				source, _ := time.Parse(time.RFC3339, tc.source)
				message.CreateTimeMs = source.UnixMilli()
			}
			_, err := w.replyFor(context.Background(), message, "key", nil)
			if err != nil {
				t.Fatal(err)
			}
			parts := strings.SplitN(asker.input.Prompt, "<lark_context>", 2)
			if len(parts) != 2 {
				t.Fatal("missing channel context")
			}
			var block struct {
				TimeContext struct {
					ReferenceTime string `json:"reference_time"`
					Timezone      string `json:"timezone"`
					Today         string `json:"today"`
					Yesterday     string `json:"yesterday"`
					Tomorrow      string `json:"tomorrow"`
					AnchorSource  string `json:"anchor_source"`
				} `json:"time_context"`
			}
			if err := json.Unmarshal([]byte(strings.SplitN(parts[1], "</lark_context>", 2)[0]), &block); err != nil {
				t.Fatal(err)
			}
			c := block.TimeContext
			if c.Today != tc.wantDate || c.Timezone != "UTC+08:00" || c.AnchorSource != tc.wantOrigin {
				t.Fatalf("wrong source-relative date context: %+v", c)
			}
			ref, err := time.Parse(time.RFC3339, c.ReferenceTime)
			if err != nil || ref.Format(time.DateOnly) != c.Today || ref.AddDate(0, 0, -1).Format(time.DateOnly) != c.Yesterday || ref.AddDate(0, 0, 1).Format(time.DateOnly) != c.Tomorrow {
				t.Fatalf("inconsistent reference calendar: %+v", c)
			}
			if !strings.HasSuffix(asker.input.Prompt, message.Content) {
				t.Fatal("user question rewritten")
			}
		})
	}
}
