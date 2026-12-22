package announcements

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestGroupsWindowQuery(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	id := uuid.NewString()
	for _, tc := range []struct {
		name, query       string
		summary, targeted bool
	}{
		{"list", "", false, false}, {"summary", "", true, false},
		{"search", "正文", false, false}, {"target", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			// Require the inclusive window predicate in SQL and no LIMIT after ORDER BY.
			expect := mock.ExpectQuery(`SELECT .* FROM console_announcements a .*a.published_at >= \$[0-9]+.*ORDER BY a.published_at DESC,a.id DESC$`)
			if tc.query != "" {
				expect.WithArgs(tc.query, "me", start)
			} else if tc.targeted {
				expect.WithArgs("me", start, id)
			} else {
				expect.WithArgs("me", start)
			}
			rows := sqlmock.NewRows([]string{"id", "status", "published_at"})
			count := notifications.MaxGroups + 1
			if tc.targeted {
				count = 1
			}
			for i := 0; i < count; i++ {
				rows.AddRow(uuid.NewString(), "published", start)
			}
			expect.WillReturnRows(rows)
			var targets []notifications.Target
			if tc.targeted {
				targets = []notifications.Target{{ID: "announcement:" + id}}
			}
			groups, _, err := (&Store{DB: db}).Groups(notifications.WithWindowStart(context.Background(), start), "me", targets, tc.query, tc.summary)
			if err != nil || len(groups) != count {
				t.Fatalf("groups=%d want=%d error=%v", len(groups), count, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPostgresReaderWindowAndCapacity(t *testing.T) {
	s, users := fixture(t)
	start := time.Now().UTC().Truncate(time.Millisecond).Add(-notifications.Retention)
	ctx := notifications.WithWindowStart(context.Background(), start)
	inside, boundary, outside := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, id := range []string{inside, boundary, outside} {
		at := start.Add(time.Duration(1-i) * time.Millisecond)
		if err := s.DB.Exec(`INSERT INTO console_announcements(id,title,type,body,audience_mode,status,created_by,updated_by,created_at,updated_at,published_at) VALUES(?,'窗口测试','release','搜索正文','selected','published',?,?,?,?,?)`, id, users[0], users[0], at, at, at).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Exec(`INSERT INTO console_announcement_recipients(announcement_id,user_id,published_at) VALUES(?,?,?)`, id, users[1], at).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, summary := range []bool{false, true} {
		groups, matches, err := s.Groups(ctx, users[1], nil, "搜索正文", summary)
		if err != nil || len(groups) != 2 {
			t.Fatalf("summary=%v count=%d err=%v", summary, len(groups), err)
		}
		for _, g := range groups {
			if g.AnnouncementID == outside || (!summary && !matches[g.ID]) {
				t.Fatalf("unexpected group %+v", g)
			}
		}
	}
	for _, id := range []string{inside, boundary, outside} {
		groups, _, err := s.Groups(ctx, users[1], []notifications.Target{{ID: "announcement:" + id}}, "", false)
		want := 1
		if id == outside {
			want = 0
		}
		if err != nil || len(groups) != want {
			t.Fatalf("target %s count=%d want=%d err=%v", id, len(groups), want, err)
		}
	}
	if err := s.DB.Exec(`UPDATE console_announcements SET banner_enabled=true,banner_text='窗口横幅',banner_expires_at=?`, time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	banner, err := s.Banner(ctx, users[1])
	if err != nil || banner == nil || banner.ID != inside {
		t.Fatalf("eligible banner=%+v err=%v", banner, err)
	}
	// An unexpired banner must not link to an article excluded by the reader window.
	banner, err = s.Banner(notifications.WithWindowStart(ctx, start.Add(2*time.Millisecond)), users[1])
	if err != nil || banner != nil {
		t.Fatalf("out-of-window banner=%+v err=%v", banner, err)
	}
	// All rows stay inside this test's disposable schema; no real recipients are touched.
	if err := s.DB.Exec(`INSERT INTO console_announcements(id,title,type,body,audience_mode,status,created_by,updated_by,created_at,updated_at,published_at) SELECT md5('capacity-'||n::text)::uuid,'容量测试','release','搜索正文','selected','published',?,?,?, ?, ? FROM generate_series(1,5001) n`, users[0], users[0], start, start, start).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Exec(`INSERT INTO console_announcement_recipients(announcement_id,user_id,published_at) SELECT id,?,published_at FROM console_announcements WHERE title='容量测试'`, users[1]).Error; err != nil {
		t.Fatal(err)
	}
	groups, _, err := s.Groups(ctx, users[1], nil, "", false)
	if err != nil || len(groups) != 5003 {
		t.Fatalf("capacity count=%d err=%v", len(groups), err)
	}
}
