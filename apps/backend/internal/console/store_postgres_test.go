package console

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func fixture(t *testing.T) (*Store, []string) {
	t.Helper()
	dsn := os.Getenv("CONSOLE_TEST_DSN")
	if dsn == "" {
		t.Skip("CONSOLE_TEST_DSN required; isolated schema is created and removed")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	schema := "console_test_" + uuid.New().String()[:8]
	if err = db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	pool := stdlib.OpenDB(*cfg)
	pool.SetMaxOpenConns(8)
	db, err = gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close(); raw.Exec("DROP SCHEMA " + schema + " CASCADE"); raw.Close() })
	if err = db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY,username text,user_key text,avatar_url text,status text,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20261112_console.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	for i, id := range ids {
		if err = db.Exec("INSERT INTO users(id,username,user_key,status) VALUES(?,?,?,'ACTIVE')", id, []string{"Admin A", "Admin B", "Member"}[i], id).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &Store{DB: db}, ids
}
func requireReason(t *testing.T, err error, reason string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Reason != reason {
		t.Fatalf("expected %s got %v", reason, err)
	}
}
func TestPostgresMembershipLifecycle(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if _, err := s.Bootstrap(ctx, ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	_, err := s.Bootstrap(ctx, ids[1], false, "")
	requireReason(t, err, "ALREADY_INITIALIZED")
	a, _ := s.Member(ctx, ids[0])
	_, err = s.Save(ctx, ids[0], ids[0], Mutation{Role: "member", Status: "active", ExpectedVersion: a.Version}, false, "")
	requireReason(t, err, "LAST_ADMIN_REQUIRED")
	m, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active"}, true, "")
	requireReason(t, err, "MEMBER_EXISTS")
	same, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}, ExpectedVersion: m.Version}, false, "")
	if err != nil || same.Version != m.Version {
		t.Fatalf("no-op %v %v", same, err)
	}
	_, err = s.Save(ctx, ids[2], ids[1], Mutation{Role: "admin", Status: "active"}, true, "")
	requireReason(t, err, "ADMIN_REQUIRED")
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "disabled", ExpectedVersion: 99}, false, "")
	requireReason(t, err, "VERSION_CONFLICT")
	m, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "disabled", ExpectedVersion: m.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Current(ctx, ids[2])
	requireReason(t, err, "CONSOLE_ACCESS_DENIED")
	var status string
	s.DB.Raw("SELECT status FROM users WHERE id=?", ids[2]).Scan(&status)
	if status != "ACTIVE" {
		t.Fatal("product account changed")
	}
	var count int64
	s.DB.Table("console_audit_logs").Count(&count)
	if count != 3 {
		t.Fatalf("audit count %d", count)
	}
	// A failed audit write must roll back the entire member update.
	s.DB.Exec("ALTER TABLE console_audit_logs ADD CONSTRAINT reject_audit CHECK (action <> 'member.enabled')")
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ExpectedVersion: m.Version}, false, "")
	if err == nil {
		t.Fatal("expected audit failure")
	}
	after, _ := s.Member(ctx, ids[2])
	if after.Version != m.Version || after.Status != "disabled" {
		t.Fatal("audit failure did not roll back")
	}
}
func TestPostgresConcurrentAdminChanges(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	s.Bootstrap(ctx, ids[0], false, "")
	if _, err := s.Save(ctx, ids[0], ids[1], Mutation{Role: "admin", Status: "active"}, true, ""); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Save(ctx, ids[i], ids[1-i], Mutation{Role: "member", Status: "active", ExpectedVersion: 1}, false, "")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("expected one success got %d", success)
	}
	var count int64
	s.DB.Table("console_members").Where("role='admin' AND status='active'").Count(&count)
	if count != 1 {
		t.Fatalf("admins %d", count)
	}
}

func TestPostgresAPIContract(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if _, err := s.Bootstrap(ctx, ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true, ""); err != nil {
		t.Fatal(err)
	}
	invoke := func(actor, op, path string, vars map[string]string) (int, map[string]any) {
		r := httptest.NewRequest("GET", path, nil).WithContext(context.WithValue(ctx, ctxkey.UserIDKey, actor))
		if vars != nil {
			r = pathvar.WithVars(r, vars)
		}
		w := httptest.NewRecorder()
		s.Handler(op)(w, r)
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return w.Code, body
	}
	for _, op := range []string{"members", "users", "audits", "audit"} {
		code, _ := invoke(ids[2], op, "/", nil)
		if code != 403 {
			t.Fatalf("member %s status %d", op, code)
		}
	}
	if err := s.AuthorizeModule(ctx, ids[2], "help"); err != nil {
		t.Fatal(err)
	}
	requireReason(t, s.AuthorizeModule(ctx, ids[2], "announcements"), "MODULE_FORBIDDEN")
	requireReason(t, s.AuthorizeModule(ctx, ids[0], "access"), "UNKNOWN_MODULE")
	code, body := invoke(ids[0], "audits", "/api/console/audit-logs", nil)
	if code != 200 {
		t.Fatalf("audit %v", body)
	}
	data := body["data"].(map[string]any)
	items := data["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items=%v", items)
	}
	id := items[0].(map[string]any)["id"].(string)
	code, body = invoke(ids[0], "audit", "/", map[string]string{"id": id})
	if code != 200 {
		t.Fatalf("detail=%v", body)
	}
	detail := body["data"].(map[string]any)
	if detail["afterState"].(map[string]any)["role"] != "member" || detail["actorLabel"] != "Admin A" {
		t.Fatalf("detail mismatch=%v", detail)
	}
	if err := s.DB.Exec("UPDATE users SET username='Renamed' WHERE id=?", ids[0]).Error; err != nil {
		t.Fatal(err)
	}
	_, body = invoke(ids[0], "audit", "/", map[string]string{"id": id})
	if body["data"].(map[string]any)["actorLabel"] != "Admin A" {
		t.Fatal("historical label lost")
	}
	code, body = invoke(ids[0], "users", "/api/console/users/search?q=Member", nil)
	if code != 200 || len(body["data"].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("user search %v", body)
	}
	code, body = invoke(ids[0], "users", "/api/console/users/search", nil)
	if code != 200 || len(body["data"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatal("empty search leaked users")
	}
	if err := s.DB.Exec("UPDATE users SET deleted_at=now() WHERE id=?", ids[0]).Error; err != nil {
		t.Fatal(err)
	}
	code, _ = invoke(ids[0], "me", "/", nil)
	if code != 403 {
		t.Fatal("deleted account allowed")
	}
	if _, err := s.Bootstrap(ctx, ids[1], true, "original admin account unavailable"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Bootstrap(ctx, ids[2], true, "must fail")
	requireReason(t, err, "ADMIN_EXISTS")
}

func TestPostgresMCPStatisticsModuleAccess(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if _, err := s.Bootstrap(ctx, ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	member, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	requireReason(t, s.AuthorizeModule(ctx, ids[2], "mcp-statistics"), "MODULE_FORBIDDEN")
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"mcp-statistics"}, ExpectedVersion: member.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AuthorizeModule(ctx, ids[2], "mcp-statistics"); err != nil {
		t.Fatal(err)
	}
}
