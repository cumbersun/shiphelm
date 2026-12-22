package competitormonitor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestReportedActivityWithNoBusinessItemsIsStoredSilently(t *testing.T) {
	s, _, messenger := testService(t)
	report, err := Decode(fixture(t, "activity-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	report.Items = []Item{}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	stored, duplicate, err := s.Accept(ctx, raw)
	if err != nil || duplicate || stored.ID == "" {
		t.Fatalf("failed to store quiet activity: %+v %t %v", stored, duplicate, err)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := s.DB.Model(&Delivery{}).Where("report_id = ?", stored.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 || messenger.sends != 0 {
		t.Fatal("quiet campaigns must not enqueue any delivery")
	}
}

func TestUncomparableItemStaysQuietAlongsideEligibleFinding(t *testing.T) {
	m := testMonitor()
	r, err := Decode(fixture(t, "release-report.json"), m)
	if err != nil {
		t.Fatal(err)
	}
	other := r.Items[0]
	other.ID = "uncomparable-finding"
	other.Comparison = "not_comparable"
	r.Items = append(r.Items, other)
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(raw, m)
	if err != nil {
		t.Fatal(err)
	}
	if !Eligible(got, got.Items[0], m) || Eligible(got, got.Items[1], m) || got.Items[1].Comparison != "not_comparable" {
		t.Fatal("only the compared item should be eligible")
	}
}

func TestUnclassifiedOriginalCanHaveNoQuotedUnknowns(t *testing.T) {
	m := testMonitor()
	r, err := Decode(fixture(t, "release-report.json"), m)
	if err != nil {
		t.Fatal(err)
	}
	item := &r.Items[0]
	var f Feature
	if err := json.Unmarshal(item.Detail, &f); err != nil {
		t.Fatal(err)
	}
	f.FunctionID = nil
	item.Detail, err = json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	item.Unknowns = []string{}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(raw, m); !errors.Is(err, ErrInvalid) {
		t.Fatalf("legacy analysis requires its missing classification to be explained: %v", err)
	}
	r.OriginalTitle = "APK 报告"
	item.Original = &OriginalExcerpt{Title: "当日榜单", Summary: "页面新增榜单入口。"}
	raw, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(raw, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items[0].Unknowns) != 0 {
		t.Fatal("original mode must use only the cited record's unknowns")
	}
}
