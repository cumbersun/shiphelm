package announcements

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func TestPostgresReaderIsolationAndWithdrawal(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a := draft(t, s, ids[0])
	a.Content.AudienceMode = "selected"
	a.Content.RecipientIDs = []string{ids[1]}
	a, e := s.Mutate(ctx, ids[0], a.ID, "update", Mutation{Content: a.Content, ExpectedVersion: a.Version, OperationID: uuid.NewString()}, "")
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	a, e = s.Mutate(ctx, ids[0], a.ID, "publish", Mutation{ExpectedVersion: a.Version, PreviewToken: p.Token, OperationID: uuid.NewString()}, "")
	if e != nil {
		t.Fatal(e)
	}
	groups, m, e := s.Groups(ctx, ids[1], nil, "敏感正文", false)
	if e != nil || len(groups) != 1 || !m[groups[0].ID] {
		t.Fatalf("%+v %v %v", groups, m, e)
	}
	outsiders, _, e := s.Groups(ctx, ids[0], nil, "", false)
	if e != nil || len(outsiders) != 0 {
		t.Fatal(outsiders, e)
	}
	b, e := s.Banner(ctx, ids[1])
	if e != nil || b == nil {
		t.Fatal(e)
	}
	if e = s.Dismiss(ctx, ids[1], a.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.Dismiss(ctx, ids[1], a.ID); e != nil {
		t.Fatal(e)
	}
	b, e = s.Banner(ctx, ids[1])
	if e != nil || b != nil {
		t.Fatal(b, e)
	}
	group := groups[0]
	a, e = s.Mutate(ctx, ids[0], a.ID, "withdraw", Mutation{ExpectedVersion: a.Version, OperationID: uuid.NewString()}, "")
	if e != nil {
		t.Fatal(e)
	}
	groups, m, e = s.Groups(ctx, ids[1], []notifications.Target{{ID: group.ID}}, "敏感正文", false)
	if e != nil || len(groups) != 1 || m[group.ID] || groups[0].Version != group.Version {
		t.Fatal(groups, m, e)
	}
	detail, e := s.ReaderDetail(ctx, ids[1], a.ID)
	if e != nil || detail.Body != "" || detail.Summary != "" || detail.BannerText != "" {
		t.Fatal(detail, e)
	}
	page, _, _, e := notifications.SnapshotPage([]notifications.Group{group}, groups, 0, 50)
	if e != nil || len(page) != 1 || strings.Contains(page[0].Preview, "敏感") {
		t.Fatal(page, e)
	}
	s.DB.Exec("UPDATE users SET status='DISABLED' WHERE id=?", ids[1])
	_, e = s.ReaderDetail(ctx, ids[1], a.ID)
	reason(t, e, "NOT_FOUND")
}

func TestPostgresScaleAndBannerOrder(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if e := s.DB.Exec(`INSERT INTO users(id,username,user_key,status) SELECT md5('scale-'||n::text)::uuid,'Scale '||n::text,'scale-'||n::text,'ACTIVE' FROM generate_series(1,10000) n`).Error; e != nil {
		t.Fatal(e)
	}
	publish := func() Announcement {
		a := draft(t, s, ids[0])
		start := time.Now()
		p, e := s.Preview(ctx, ids[0], a.ID, a.Version)
		if e != nil {
			t.Fatal(e)
		}
		a, e = s.Mutate(ctx, ids[0], a.ID, "publish", Mutation{ExpectedVersion: a.Version, PreviewToken: p.Token, OperationID: uuid.NewString()}, "")
		if e != nil || a.RecipientCount != 10003 {
			t.Fatal(a.RecipientCount, e)
		}
		t.Logf("10003 recipients preview + publication: %s", time.Since(start))
		return a
	}
	first := publish()
	second := publish()
	b, e := s.Banner(ctx, ids[1])
	if e != nil || b == nil || b.ID != second.ID {
		t.Fatal(b, e)
	}
	if e = s.Dismiss(ctx, ids[1], second.ID); e != nil {
		t.Fatal(e)
	}
	b, e = s.Banner(ctx, ids[1])
	if e != nil || b == nil || b.ID != first.ID {
		t.Fatal(b, e)
	}
	b, e = s.Banner(ctx, ids[2])
	if e != nil || b == nil || b.ID != second.ID {
		t.Fatal("dismiss leaked to another user", b, e)
	}
	s.DB.Exec("UPDATE console_announcements SET banner_expires_at=? WHERE id=?", time.Now().Add(-time.Minute), first.ID)
	b, e = s.Banner(ctx, ids[1])
	if e != nil || b != nil {
		t.Fatal(b, e)
	}
	late := uuid.NewString()
	s.DB.Exec("INSERT INTO users VALUES(?,'Late','late','','ACTIVE',NULL)", late)
	_, e = s.ReaderDetail(ctx, late, first.ID)
	reason(t, e, "NOT_FOUND")
	s.DB.Exec("UPDATE users SET status='DISABLED' WHERE id=?", ids[1])
	_, e = s.ReaderDetail(ctx, ids[1], first.ID)
	reason(t, e, "NOT_FOUND")
	s.DB.Exec("UPDATE users SET status='ACTIVE' WHERE id=?", ids[1])
	if _, e = s.ReaderDetail(ctx, ids[1], first.ID); e != nil {
		t.Fatal(e)
	}
}
