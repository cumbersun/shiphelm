package competitormonitor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fakeDirectory struct {
	fail  bool
	calls int
}

func (d *fakeDirectory) Resolve(_ context.Context, m Monitor, key string) (Routing, error) {
	d.calls++
	if d.fail {
		return Routing{}, errors.New("directory down")
	}
	route, _ := m.routeForTaxonomy(key)
	return Routing{BusinessID: route.BusinessID, BusinessName: "衍生品", Owners: []Owner{{Name: "Owner", LarkUserID: "real-lark-user-id"}}}, nil
}
func (d *fakeDirectory) CanRouteBusiness(context.Context, string, string) (bool, error) {
	if d.fail {
		return false, errors.New("directory down")
	}
	return true, nil
}

type fakeMessenger struct {
	fail                  bool
	sends, replies        int
	content, uuid, parent string
}

func (f *fakeMessenger) SendMessageWithUUID(_ context.Context, chat, kind, typ, content, id string) (string, error) {
	f.sends++
	f.content = content
	f.uuid = id
	if f.fail {
		return "", errors.New("timeout")
	}
	return "om_summary", nil
}
func (f *fakeMessenger) CanNotifyChat(context.Context, string) (bool, error) {
	return true, nil
}
func (f *fakeMessenger) ReplyCardWithUUID(_ context.Context, parent, content, id string) (string, error) {
	f.replies++
	f.content = content
	f.parent = parent
	return "om_detail", nil
}
func testService(t *testing.T) (*Service, *fakeDirectory, *fakeMessenger) {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(t.TempDir()+"/monitor.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&StoredReport{}, &Delivery{}, &ItemClaim{}); e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	db.Exec("CREATE UNIQUE INDEX report_run ON competitor_monitor_reports(monitor_id,run_id)")
	db.Exec("CREATE UNIQUE INDEX item_dedupe ON competitor_monitor_item_claims(dedupe_key)")
	db.Exec("CREATE UNIQUE INDEX reply_dedupe ON competitor_monitor_deliveries(parent_id,item_ids) WHERE kind = 'detail'")
	c := Config{Enabled: true, ServiceToken: "service", AppID: "app", Monitors: []Monitor{testMonitor()}}
	f := &fakeMessenger{}
	s := New(db, func() Config { return c }, f)
	d := &fakeDirectory{}
	s.Directory = d
	return s, d, f
}
func TestAcceptSendRetryAndThreadDetail(t *testing.T) {
	s, d, m := testService(t)
	ctx := context.Background()
	raw := fixture(t, "release-report.json")
	saved, duplicate, e := s.Accept(ctx, raw)
	if e != nil || duplicate {
		t.Fatal(saved, e)
	}
	again, duplicate, e := s.Accept(ctx, raw)
	if e != nil || !duplicate || again.ID != saved.ID {
		t.Fatal(again, e)
	}
	changed := strings.Replace(string(raw), "尚未验证", "仍未验证", 1)
	if _, _, e = s.Accept(ctx, []byte(changed)); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e = s.Prepare(ctx); e != nil {
		t.Fatal(e)
	}
	d.fail = true
	if _, e = s.DispatchOnce(ctx); e == nil || m.sends != 0 {
		t.Fatal("directory failure sent notification", e)
	}
	s.DB.Model(&Delivery{}).Where("state = ?", "pending").Update("next_attempt_at", time.Now().UTC().Add(-time.Minute))
	d.fail = false
	m.fail = true
	if _, e = s.DispatchOnce(ctx); e == nil {
		t.Fatal("send failure hidden")
	}
	frozen, uid := m.content, m.uuid
	s.DB.Model(&Delivery{}).Where("state = ?", "pending").Update("next_attempt_at", time.Now().UTC().Add(-time.Minute))
	m.fail = false
	if _, e = s.DispatchOnce(ctx); e != nil || m.content != frozen || m.uuid != uid {
		t.Fatal(e, "retry content changed")
	}
	var delivery Delivery
	if e = s.DB.Where("kind = ?", "summary").First(&delivery).Error; e != nil || delivery.State != "sent" || delivery.MessageID != "om_summary" {
		t.Fatal(delivery, e)
	}
	var r Report
	_ = json.Unmarshal(raw, &r)
	if e = s.QueueDetail(ctx, delivery.ID, r.Items[0].ID, "wrong_chat", "om_summary"); !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
	if e = s.QueueDetail(ctx, delivery.ID, r.Items[0].ID, "oc_test", "om_summary"); e != nil {
		t.Fatal("group participant must not need Codrive membership", e)
	}
	for i := 0; i < 2; i++ {
		if e = s.QueueDetail(ctx, delivery.ID, r.Items[0].ID, "oc_test", "om_summary"); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.DispatchOnce(ctx); e != nil || m.replies != 1 || m.parent != "om_summary" {
		t.Fatal(e, m)
	}
	var n int64
	s.DB.Model(&Delivery{}).Where("kind = ?", "detail").Count(&n)
	if n != 1 {
		t.Fatal(n)
	}
}
func TestDuplicateAcrossRunsAndSilentBaseline(t *testing.T) {
	s, _, m := testService(t)
	ctx := context.Background()
	for _, name := range []string{"release-report.json", "baseline-report.json"} {
		if _, _, e := s.Accept(ctx, fixture(t, name)); e != nil {
			t.Fatal(e)
		}
		if e := s.Prepare(ctx); e != nil {
			t.Fatal(e)
		}
	}
	raw := strings.Replace(string(fixture(t, "release-report.json")), "example-release-20261117-01", "another-run", 1)
	if _, _, e := s.Accept(ctx, []byte(raw)); e != nil {
		t.Fatal(e)
	}
	if e := s.Prepare(ctx); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 4; i++ {
		if _, e := s.DispatchOnce(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if m.sends != 1 {
		t.Fatal(m.sends)
	}
}
func TestStaleAttemptDoesNotResendOutsideDedupWindow(t *testing.T) {
	s, _, m := testService(t)
	ctx := context.Background()
	s.Accept(ctx, fixture(t, "release-report.json"))
	s.Prepare(ctx)
	old := time.Now().UTC().Add(-time.Hour)
	s.DB.Model(&Delivery{}).Where("kind = ?", "summary").Updates(map[string]any{"state": "sending", "lease_until": old, "first_attempt_at": old})
	s.DispatchOnce(ctx)
	var d Delivery
	s.DB.First(&d)
	if d.State != "unknown" || m.sends != 0 {
		t.Fatal(d, m.sends)
	}
}

func TestOversizedSummarySplitsWithoutLosingClaims(t *testing.T) {
	s, _, m := testService(t)
	var report Report
	_ = json.Unmarshal(fixture(t, "release-report.json"), &report)
	item := report.Items[0]
	report.Items = []Item{}
	for n := 0; n < 10; n++ {
		x := item
		x.ID = item.ID + string(rune('a'+n))
		x.Summary = strings.Repeat("长", 2000)
		x.Unknowns = []string{strings.Repeat("长", 2000)}
		x.Source.URL = "https://example.com/" + strings.Repeat("a", 2000)
		report.Items = append(report.Items, x)
	}
	raw, _ := json.Marshal(report)
	if _, _, e := s.Accept(context.Background(), raw); e != nil {
		t.Fatal(e)
	}
	if e := s.Prepare(context.Background()); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 10; n++ {
		if _, e := s.DispatchOnce(context.Background()); e != nil {
			t.Fatal(e)
		}
	}
	if m.sends < 2 {
		t.Fatal("large report did not split", m.sends)
	}
	var count int64
	s.DB.Model(&ItemClaim{}).Count(&count)
	if count != 10 {
		t.Fatal("lost claims", count)
	}
}

func TestUncertainSendExhaustionNeedsReconciliation(t *testing.T) {
	s, _, m := testService(t)
	ctx := context.Background()
	m.fail = true
	if _, _, e := s.Accept(ctx, fixture(t, "release-report.json")); e != nil {
		t.Fatal(e)
	}
	if e := s.Prepare(ctx); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 5; n++ {
		s.DB.Model(&Delivery{}).Where("state='pending'").Update("next_attempt_at", time.Now().UTC().Add(-time.Minute))
		if _, e := s.DispatchOnce(ctx); e == nil {
			t.Fatal("uncertain send hidden")
		}
	}
	var d Delivery
	s.DB.First(&d)
	if d.State != "unknown" {
		t.Fatal("uncertain remote result treated as safely failed", d.State, d.LastError)
	}
}

func TestDetailStorageFailureIsRetryable(t *testing.T) {
	s, _, _ := testService(t)
	db, _ := s.DB.DB()
	db.Close()
	e := s.QueueDetail(context.Background(), "job", "item", "chat", "message")
	if e == nil || errors.Is(e, ErrForbidden) {
		t.Fatal("storage outage became authorization denial", e)
	}
}
