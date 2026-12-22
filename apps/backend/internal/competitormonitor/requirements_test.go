package competitormonitor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func sourceFixture(t *testing.T) (*Service, RequirementReference) {
	t.Helper()
	return sentRequirementSource(t, fixture(t, "release-report.json"))
}

func sentRequirementSource(t *testing.T, raw []byte) (*Service, RequirementReference) {
	t.Helper()
	s, _, _ := testService(t)
	if e := s.DB.AutoMigrate(&RequirementLink{}); e != nil {
		t.Fatal(e)
	}
	c := s.Config()
	c.FrontendURL = "https://codrive.example.com"
	c.Monitors[0].BusinessRoutes[0].TaxonomyKeys = []string{"trading.derivatives", "growth.activities"}
	s.Config = func() Config { return c }
	ctx := context.Background()
	if _, _, e := s.Accept(ctx, raw); e != nil {
		t.Fatal(e)
	}
	if e := s.Prepare(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DispatchOnce(ctx); e != nil {
		t.Fatal(e)
	}
	var d Delivery
	if err := s.DB.Where("kind='summary' AND state='sent'").First(&d).Error; err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(d.ItemIDs), &ids); err != nil || len(ids) == 0 {
		t.Fatalf("invalid item membership in sent test card: %q (%v)", d.ItemIDs, err)
	}
	return s, RequirementReference{DeliveryID: d.ID, ItemID: ids[0]}
}

func TestRequirementPrefillFromOriginalUsesOnlySelectedRecord(t *testing.T) {
	for _, fixtureName := range []string{"release-report.json", "activity-report.json"} {
		t.Run(fixtureName, func(t *testing.T) {
			r, err := Decode(fixture(t, fixtureName), testMonitor())
			if err != nil {
				t.Fatal(err)
			}
			item := r.Items[0]
			r.OriginalTitle = "原始报告"
			item.Original = &OriginalExcerpt{Title: "所选条目的原文标题", Summary: "所选条目的原文摘要。", Confidence: "高"}
			item.Confidence = "medium"
			item.Unknowns = []string{"当前条目生效范围待确认"}
			other := item
			other.ID = strings.Repeat("b", 64)
			other.Original = &OriginalExcerpt{Title: "另一条目", Summary: "另一项原文摘要。"}
			other.Unknowns = []string{"另一条目的独立待确认"}
			r.Unknowns = []string{item.Unknowns[0], other.Unknowns[0]}
			r.Items = []Item{item, other}
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			s, ref := sentRequirementSource(t, raw)
			for _, selected := range r.Items {
				ref.ItemID = selected.ID
				p, err := s.RequirementPrefill(context.Background(), ref)
				if err != nil {
					t.Fatal(err)
				}
				if p.Title != "【竞品监控】"+selected.Original.Title || !strings.Contains(p.Description, selected.Original.Summary) {
					t.Errorf("prefill did not use selected original: %+v", p)
				}
				confidence := selected.Original.Confidence
				if confidence == "" {
					confidence = "未知"
				}
				if !strings.Contains(p.Description, "置信度：</strong>"+confidence+"</p>") {
					t.Errorf("missing original confidence %s: %s", confidence, p.Description)
				}
				for _, note := range r.Unknowns {
					expected := 0
					if note == selected.Unknowns[0] {
						expected = 1
					}
					if got := strings.Count(p.Description, note); got != expected {
						t.Errorf("found %q %d times, want %d", note, got, expected)
					}
				}
				if r.MonitorTask == "activity_monitor" {
					detail, err := RenderDetailForDelivery(r, selected, ref.DeliveryID, s.Config().FrontendURL)
					if err != nil || !strings.Contains(detail, "原文置信度："+confidence) {
						t.Errorf("activity detail did not identify source confidence %s: %v", confidence, err)
					}
				}
			}
		})
	}
}
func TestRequirementPrefillUsesSnapshotAndSelectedItem(t *testing.T) {
	s, ref := sourceFixture(t)
	p, e := s.RequirementPrefill(context.Background(), ref)
	if e != nil {
		t.Fatal(e)
	}
	if p.SpaceID != testMonitor().SpaceID || !strings.Contains(p.Description, "before") && !strings.Contains(p.Description, "兼容基线") || !strings.Contains(p.Description, "尚未验证") {
		t.Fatal(p)
	}
	bad := ref
	bad.ItemID = "foreign"
	if _, e = s.RequirementPrefill(context.Background(), bad); !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
	var r StoredReport
	s.DB.First(&r)
	r.Body = strings.ReplaceAll(r.Body, "合约下单滑点信息展示", "<script>alert(1)</script>")
	s.DB.Model(&r).Update("body", r.Body)
	p, e = s.RequirementPrefill(context.Background(), ref)
	if e != nil || strings.Contains(p.Description, "<script>") {
		t.Fatal(p, e)
	}
}
func TestRequirementLinkAtomicDedupWithoutThreadReply(t *testing.T) {
	s, ref := sourceFixture(t)
	s.Directory = &fakeDirectory{fail: true}
	if _, err := s.RequirementPrefill(context.Background(), ref); err == nil {
		t.Fatal("expected the display prefill to depend on the directory")
	}
	cfg := s.Config()
	cfg.FrontendURL = ""
	s.Config = func() Config { return cfg }
	calls := 0
	create := func(spaceID string) (string, error) {
		if spaceID != testMonitor().SpaceID {
			t.Fatalf("unexpected creation space %q", spaceID)
		}
		calls++
		return "requirement-1", nil
	}
	var got RequirementLink
	run := func(fail bool) error {
		return s.DB.Transaction(func(db *gorm.DB) error {
			tx := *s
			tx.DB = db
			var e error
			got, e = tx.CreateRequirementInTransaction(context.Background(), ref, "user", func(string) error { return nil }, create)
			if e != nil {
				return e
			}
			if fail {
				return errors.New("rollback")
			}
			return nil
		})
	}
	if run(true) == nil {
		t.Fatal("expected rollback")
	}
	var n int64
	s.DB.Model(&RequirementLink{}).Count(&n)
	if n != 0 {
		t.Fatal("partial link committed")
	}
	if e := run(false); e != nil {
		t.Fatal(e)
	}
	before := calls
	if e := run(false); e != nil || calls != before || got.RequirementID != "requirement-1" {
		t.Fatal(e, calls, got)
	}
	if e := s.DB.Model(&Delivery{}).Where("kind='requirement'").Count(&n).Error; e != nil || n != 0 {
		t.Fatalf("requirement reply intents = %d, err = %v", n, e)
	}
	if found, e := s.DispatchOnce(context.Background()); found || e != nil {
		t.Fatalf("unexpected dispatch after requirement creation: found = %t, err = %v", found, e)
	}
	denied := func(string) error { return ErrForbidden }
	if _, e := s.CreateRequirementInTransaction(context.Background(), ref, "foreign", denied, create); !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
}
func TestRequirementDetailButtonCarriesOnlySourceIdentity(t *testing.T) {
	s, ref := sourceFixture(t)
	var row StoredReport
	s.DB.First(&row)
	var r Report
	json.Unmarshal([]byte(row.Body), &r)
	card, e := RenderDetailForDelivery(r, r.Items[0], ref.DeliveryID, s.Config().FrontendURL)
	if e != nil || !strings.Contains(card, "competitorDeliveryId=") || !strings.Contains(card, "competitorItemId=") || strings.Contains(card, "requirement_entry_unavailable") {
		t.Fatal(card, e)
	}
}

func TestDispatchSkipsLegacyRequirementRepliesAndSendsDetail(t *testing.T) {
	s, ref := sourceFixture(t)
	ctx := context.Background()
	var parent Delivery
	if err := s.DB.First(&parent, "id = ?", ref.DeliveryID).Error; err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	for _, state := range []string{"pending", "sending"} {
		job := Delivery{
			ID: "legacy-" + state, ReportID: parent.ReportID, ParentID: parent.ID, ChatID: parent.ChatID,
			Kind: "requirement", State: state, Payload: "legacy requirement reply", ItemIDs: parent.ItemIDs,
			CreatedAt: past, NextAttemptAt: past, LeaseUntil: &past,
		}
		if err := s.DB.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.QueueDetail(ctx, ref.DeliveryID, ref.ItemID, parent.ChatID, parent.MessageID); err != nil {
		t.Fatal(err)
	}
	if found, err := s.DispatchOnce(ctx); !found || err != nil {
		t.Fatalf("expected detail dispatch: found = %t, err = %v", found, err)
	}
	messenger := s.Messenger.(*fakeMessenger)
	if messenger.replies != 1 || messenger.parent != parent.MessageID || !strings.Contains(messenger.content, "competitorItemId=") {
		t.Fatalf("unexpected thread reply: parent = %s, card = %s", messenger.parent, messenger.content)
	}
	if found, err := s.DispatchOnce(ctx); found || err != nil {
		t.Fatalf("unexpected dispatch of legacy replies: found = %t, err = %v", found, err)
	}
}
