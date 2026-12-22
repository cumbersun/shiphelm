package competitormonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type splitSummaryMessenger struct {
	fakeMessenger
	payloads []string
}

func (m *splitSummaryMessenger) SendMessageWithUUID(ctx context.Context, chat, kind, typ, content, id string) (string, error) {
	m.payloads = append(m.payloads, content)
	return m.fakeMessenger.SendMessageWithUUID(ctx, chat, kind, typ, content, id)
}

func TestSummarySplitIsDistinctAndSnapshotRetryDoesNotResend(t *testing.T) {
	s, _, _ := testService(t)
	messenger := &splitSummaryMessenger{}
	s.Messenger = messenger
	var report Report
	if err := json.Unmarshal(fixture(t, "release-report.json"), &report); err != nil {
		t.Fatal(err)
	}
	original := report.Items[0]
	report.Items = nil
	for n := 1; n <= 14; n++ {
		item := original
		item.ID = fmt.Sprintf("%064x", n)
		report.Items = append(report.Items, item)
	}
	raw, _ := json.Marshal(report)
	ctx := context.Background()
	first, duplicate, err := s.Accept(ctx, raw)
	if err != nil || duplicate {
		t.Fatal(err, duplicate)
	}
	second, duplicate, err := s.Accept(ctx, raw)
	if err != nil || !duplicate || second.ID != first.ID {
		t.Fatal("retry was not idempotent", err)
	}
	if err = s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 4; n++ {
		if _, err = s.DispatchOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(messenger.payloads) != 2 {
		t.Fatal("expected one 10+4 split", len(messenger.payloads))
	}
	for n, want := range []string{"条目 1–10/14", "条目 11–14/14"} {
		title, els := cardParts(t, messenger.payloads[n])
		if !strings.Contains(title, want) {
			t.Fatal("split title is indistinguishable", title, "expected", want)
		}
		if !strings.Contains(visible(els), "分片") {
			t.Fatal("missing explanation that this is one report split across cards")
		}
	}
	if _, duplicate, err = s.Accept(ctx, raw); err != nil || !duplicate {
		t.Fatal(err)
	}
	if err = s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.DispatchOnce(ctx); err != nil || sent {
		t.Fatal("retry produced another notification", sent, err)
	}
	var reports, deliveries, claims int64
	s.DB.Model(&StoredReport{}).Count(&reports)
	s.DB.Model(&Delivery{}).Where("kind='summary'").Count(&deliveries)
	s.DB.Model(&ItemClaim{}).Count(&claims)
	if reports != 1 || deliveries != 2 || claims != 14 {
		t.Fatal("unexpected durable counts", reports, deliveries, claims)
	}
}
func TestSummarySplitPositionsRespectFilteredItems(t *testing.T) {
	r, err := Decode(fixture(t, "release-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	base := r.Items[0]
	r.Items = nil
	for n := 1; n <= 5; n++ {
		item := base
		item.ID = fmt.Sprintf("%064x", n)
		r.Items = append(r.Items, item)
	}
	payload, err := RenderSummary(r, "job", []Item{r.Items[0], r.Items[2], r.Items[4]}, []Routing{{}, {}, {}})
	if err != nil {
		t.Fatal(err)
	}
	title, _ := cardParts(t, payload)
	if !strings.Contains(title, "条目 1、3、5/5") {
		t.Fatal("filtered-out entries included in range", title)
	}
}
