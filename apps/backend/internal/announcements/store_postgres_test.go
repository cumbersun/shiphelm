// @description Isolated PostgreSQL acceptance of publication and lifecycle transactions.
package announcements

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/console"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Store, []string) {
	t.Helper()
	dsn := os.Getenv("ANNOUNCEMENTS_TEST_DSN")
	if dsn == "" {
		t.Skip("ANNOUNCEMENTS_TEST_DSN required")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	schema := "ann_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err = root.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgx.ParseConfig(dsn)
	cfg.RuntimeParams["search_path"] = schema
	pool := stdlib.OpenDB(*cfg)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close(); root.Exec("DROP SCHEMA " + schema + " CASCADE"); p, _ := root.DB(); p.Close() })
	if err = db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY,username text,user_key text,avatar_url text,status text,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"20261112_console.sql", "20261116_console_announcements.sql"} {
		b, e := os.ReadFile("../../sql/migrations/" + f)
		if e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 2; i++ {
			if e = db.Exec(string(b)).Error; e != nil {
				t.Fatal(e)
			}
		}
	}
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	for i, id := range ids {
		if err = db.Exec("INSERT INTO users VALUES(?,?,?,'','ACTIVE',NULL)", id, []string{"Admin", "Reader", "Operator"}[i], id).Error; err != nil {
			t.Fatal(err)
		}
	}
	cs := console.Store{DB: db}
	if _, err = cs.Bootstrap(context.Background(), ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = cs.Save(context.Background(), ids[0], ids[2], console.Mutation{Role: "member", Status: "active", ModuleKeys: []string{"announcements"}}, true, ""); err != nil {
		t.Fatal(err)
	}
	return &Store{DB: db}, ids
}
func reason(t *testing.T, err error, want string) {
	t.Helper()
	var e *console.Error
	if !errors.As(err, &e) || e.Reason != want {
		t.Fatalf("want %s got %v", want, err)
	}
}
func draft(t *testing.T, s *Store, actor string) Announcement {
	t.Helper()
	end := time.Now().Add(time.Hour)
	a, e := s.Mutate(context.Background(), actor, "", "create", Mutation{OperationID: uuid.NewString(), Content: Content{Title: "版本更新", Type: "release", Body: "## 新功能\n敏感正文", AudienceMode: "all", BannerEnabled: true, BannerText: "更新", BannerExpiresAt: &end}}, "")
	if e != nil {
		t.Fatal(e)
	}
	return a
}
func TestPostgresPublishLifecycle(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a := draft(t, s, ids[2])
	p, e := s.Preview(ctx, ids[2], a.ID, a.Version)
	if e != nil || p.RecipientCount != 3 {
		t.Fatalf("%+v %v", p, e)
	}
	in := Mutation{ExpectedVersion: a.Version, OperationID: uuid.NewString(), PreviewToken: p.Token}
	pub, e := s.Mutate(ctx, ids[2], a.ID, "publish", in, "")
	if e != nil || pub.Status != "published" || pub.RecipientCount != 3 {
		t.Fatalf("%+v %v", pub, e)
	}
	again, e := s.Mutate(ctx, ids[2], a.ID, "publish", in, "")
	if e != nil || again.Version != pub.Version {
		t.Fatalf("idempotency %+v %v", again, e)
	}
	in.ExpectedVersion++
	_, e = s.Mutate(ctx, ids[2], a.ID, "publish", in, "")
	reason(t, e, "IDEMPOTENCY_CONFLICT")
	source := pub.SourceVersion
	stopped, e := s.Mutate(ctx, ids[0], a.ID, "stop-banner", Mutation{ExpectedVersion: pub.Version, OperationID: uuid.NewString()}, "")
	if e != nil || stopped.SourceVersion != source || stopped.ContentRevision != pub.ContentRevision {
		t.Fatalf("stop %+v %v", stopped, e)
	}
	withdrawn, e := s.Mutate(ctx, ids[2], a.ID, "withdraw", Mutation{ExpectedVersion: stopped.Version, OperationID: uuid.NewString()}, "")
	if e != nil || withdrawn.SourceVersion != source || withdrawn.ContentRevision <= pub.ContentRevision {
		t.Fatalf("withdraw %+v %v", withdrawn, e)
	}
	_, e = s.Mutate(ctx, ids[2], a.ID, "update", Mutation{ExpectedVersion: withdrawn.Version, OperationID: uuid.NewString(), Content: a.Content}, "")
	reason(t, e, "INVALID_STATE")
	copy, e := s.Mutate(ctx, ids[2], a.ID, "copy", Mutation{OperationID: uuid.NewString()}, "")
	if e != nil || copy.ID == a.ID || copy.Status != "draft" || copy.SourceVersion != 0 {
		t.Fatalf("copy %+v %v", copy, e)
	}
	var count int64
	s.DB.Table("console_audit_logs").Where("resource_type='announcement'").Count(&count)
	if count != 5 {
		t.Fatalf("audit count %d", count)
	}
}
func TestPostgresAudienceVersionPermissionAndRollback(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a := draft(t, s, ids[0])
	p, e := s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Exec("UPDATE users SET status='DISABLED' WHERE id=?", ids[1])
	_, e = s.Mutate(ctx, ids[0], a.ID, "publish", Mutation{ExpectedVersion: a.Version, PreviewToken: p.Token, OperationID: uuid.NewString()}, "")
	reason(t, e, "AUDIENCE_CHANGED")
	_, e = s.Mutate(ctx, ids[1], a.ID, "copy", Mutation{OperationID: uuid.NewString()}, "")
	reason(t, e, "CONSOLE_ACCESS_DENIED")
	s.DB.Exec("DELETE FROM console_member_modules WHERE user_id=?", ids[2])
	_, e = s.Preview(ctx, ids[2], a.ID, a.Version)
	reason(t, e, "MODULE_FORBIDDEN")
	_, e = s.Preview(ctx, ids[0], a.ID, 99)
	reason(t, e, "VERSION_CONFLICT")
	p, e = s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Exec(`CREATE FUNCTION reject_announcement_audit() RETURNS trigger AS $$ BEGIN IF NEW.resource_type='announcement' THEN RAISE EXCEPTION 'audit unavailable'; END IF; RETURN NEW; END; $$ LANGUAGE plpgsql`)
	s.DB.Exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON console_audit_logs FOR EACH ROW EXECUTE FUNCTION reject_announcement_audit()`)
	_, e = s.Mutate(ctx, ids[0], a.ID, "publish", Mutation{ExpectedVersion: a.Version, PreviewToken: p.Token, OperationID: uuid.NewString()}, "")
	if e == nil {
		t.Fatal("audit failure accepted")
	}
	got, e := s.Get(ctx, a.ID)
	if e != nil || got.Status != "draft" {
		t.Fatalf("rollback %+v %v", got, e)
	}
	var count int64
	s.DB.Table("console_announcement_recipients").Count(&count)
	if count != 0 {
		t.Fatal("partial delivery")
	}
}
func TestPostgresConcurrentPublish(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a := draft(t, s, ids[0])
	p, e := s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	in := Mutation{ExpectedVersion: a.Version, PreviewToken: p.Token, OperationID: uuid.NewString()}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.Mutate(ctx, ids[0], a.ID, "publish", in, ""); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	s.DB.Table("console_announcement_recipients").Count(&count)
	if count != 3 {
		t.Fatal(count)
	}
}

func TestPostgresUnchangedDraftDoesNotCreateAudit(t *testing.T) {
	s, ids := fixture(t)
	a := draft(t, s, ids[0])
	ctx := context.Background()
	var before int64
	s.DB.Table("console_audit_logs").Where("resource_id=?", a.ID).Count(&before)
	saved, e := s.Mutate(ctx, ids[0], a.ID, "update", Mutation{Content: a.Content, ExpectedVersion: a.Version, OperationID: uuid.NewString()}, "")
	var after int64
	s.DB.Table("console_audit_logs").Where("resource_id=?", a.ID).Count(&after)
	if e != nil || saved.Version != a.Version || after != before {
		t.Fatal(saved.Version, a.Version, before, after, e)
	}
	first := auditSnapshot(a)
	a.Body = "changed"
	second := auditSnapshot(a)
	if first["contentHash"] == second["contentHash"] {
		t.Fatal("audit must identify content revisions without storing full body")
	}
}

func TestPostgresPublishRechecksPermissionExpiryAndReceiptFailure(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a := draft(t, s, ids[2])
	p, e := s.Preview(ctx, ids[2], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	publish := func(actor, token string) error {
		_, e := s.Mutate(ctx, actor, a.ID, "publish", Mutation{ExpectedVersion: a.Version, PreviewToken: token, OperationID: uuid.NewString()}, "")
		return e
	}
	s.DB.Exec("DELETE FROM console_member_modules WHERE user_id=?", ids[2])
	reason(t, publish(ids[2], p.Token), "MODULE_FORBIDDEN")
	p, e = s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Exec("UPDATE console_announcement_publish_previews SET expires_at=? WHERE token=?", time.Now().Add(-time.Minute), p.Token)
	reason(t, publish(ids[0], p.Token), "PREVIEW_EXPIRED")
	p, e = s.Preview(ctx, ids[0], a.ID, a.Version)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Exec(`CREATE FUNCTION reject_receipt() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'receipt unavailable'; END; $$ LANGUAGE plpgsql`)
	s.DB.Exec(`CREATE TRIGGER fail_receipt BEFORE INSERT ON console_announcement_recipients FOR EACH ROW EXECUTE FUNCTION reject_receipt()`)
	if e = publish(ids[0], p.Token); e == nil {
		t.Fatal("recipient insert failure accepted")
	}
	current, e := s.Get(ctx, a.ID)
	if e != nil || current.Status != "draft" || current.Version != a.Version {
		t.Fatal(current, e)
	}
	var n int64
	s.DB.Table("console_announcement_recipients").Count(&n)
	if n != 0 {
		t.Fatal(n)
	}
}
