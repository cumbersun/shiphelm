package competitormonitor

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func postgresDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("COMPETITOR_MONITOR_TEST_DSN")
	if dsn == "" {
		t.Skip("COMPETITOR_MONITOR_TEST_DSN is unset")
	}
	cfg, e := pgx.ParseConfig(dsn)
	if e != nil {
		t.Fatal("invalid test DSN")
	}
	adminSQL := stdlib.OpenDB(*cfg)
	admin, e := gorm.Open(postgres.New(postgres.Config{Conn: adminSQL}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	schema := "competitor_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if e = admin.Exec(`CREATE SCHEMA "` + schema + `"`).Error; e != nil {
		t.Fatal(e)
	}
	cfg.RuntimeParams["search_path"] = schema
	conn := stdlib.OpenDB(*cfg)
	db, e := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { conn.Close(); admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`); adminSQL.Close() })
	migration, e := os.ReadFile("../../sql/migrations/20261117_competitor_monitor_notifications.sql")
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e = db.Exec(string(migration)).Error; e != nil {
			t.Fatal(e)
		}
	}
	return db
}

func TestPostgresNotificationMigrationMakesTenantColumnOptionalForInserts(t *testing.T) {
	db := postgresDB(t)
	if err := db.Exec("ALTER TABLE competitor_monitor_deliveries ALTER COLUMN tenant_id DROP DEFAULT").Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20261117_competitor_monitor_notifications.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	report := StoredReport{ID: uuid.NewString(), MonitorID: uuid.NewString(), RunID: "migration-probe", Body: "{}", Digest: "probe"}
	if err := db.Create(&report).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO competitor_monitor_deliveries (id, report_id, kind, chat_id, item_ids, state) VALUES (?, ?, 'summary', 'oc_test', '[]', 'pending')", uuid.NewString(), report.ID).Error; err != nil {
		t.Fatal(err)
	}
}

func TestPostgresReportTransactionConcurrentDedupAndThread(t *testing.T) {
	db := postgresDB(t)
	cfg := Config{Enabled: true, ServiceToken: "service", AppID: "app", Monitors: []Monitor{testMonitor()}}
	messenger := &fakeMessenger{}
	s := New(db, func() Config { return cfg }, messenger)
	s.Directory = &fakeDirectory{}
	ctx := context.Background()
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, e := s.Accept(ctx, fixture(t, "release-report.json")); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.Prepare(ctx); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	var reports, deliveries, claims int64
	db.Model(&StoredReport{}).Count(&reports)
	db.Model(&Delivery{}).Count(&deliveries)
	db.Model(&ItemClaim{}).Count(&claims)
	if reports != 1 || deliveries != 1 || claims != 1 {
		t.Fatal(reports, deliveries, claims)
	}
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.DispatchOnce(ctx); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	var d Delivery
	db.Where("kind='summary'").First(&d)
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.QueueDetail(ctx, d.ID, "9ace073420ac819dac3f159aa85a2718c7605a7034050f399dc46d0a71a71b49", "oc_test", "om_summary"); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.DispatchOnce(ctx); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	db.Model(&Delivery{}).Where("kind='detail'").Count(&deliveries)
	if deliveries != 1 || messenger.sends != 1 || messenger.replies != 1 {
		t.Fatal(deliveries, messenger)
	}
	// A database failure after claim insertion rolls back report preparation too.
	second := strings.Replace(string(fixture(t, "release-report.json")), "example-release-20261117-01", "second-run", 1)
	second = strings.ReplaceAll(second, "9ace073420ac819dac3f159aa85a2718c7605a7034050f399dc46d0a71a71b49", "a-new-change")
	saved, _, e := s.Accept(ctx, []byte(second))
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(`ALTER TABLE competitor_monitor_deliveries ADD CONSTRAINT block_insert CHECK (kind <> 'summary') NOT VALID`).Error; e != nil {
		t.Fatal(e)
	}
	if e = s.Prepare(ctx); e == nil {
		t.Fatal("expected insertion failure")
	}
	var r StoredReport
	db.First(&r, "id=?", saved.ID)
	db.Model(&ItemClaim{}).Count(&claims)
	if r.Prepared || claims != 1 {
		t.Fatal("transaction partially committed", r.Prepared, claims)
	}
}
func TestPostgresExactOwnerAndSpaceIsolation(t *testing.T) {
	testExactPDOwnerAndSpaceIsolation(t, postgresDB(t))
}

func TestSQLiteExactPDOwnerAndSpaceIsolation(t *testing.T) {
	service, _, _ := testService(t)
	testExactPDOwnerAndSpaceIsolation(t, service.DB)
}

func testExactPDOwnerAndSpaceIsolation(t *testing.T, db *gorm.DB) {
	t.Helper()
	m := testMonitor()
	root := uuid.NewString()
	foreign := uuid.NewString()
	childOwner := uuid.NewString()
	parentOwner := uuid.NewString()
	inactive := uuid.NewString()
	ddl := `CREATE TABLE business(id UUID PRIMARY KEY,name TEXT,parent_id UUID,status TEXT,deleted_at TIMESTAMPTZ);
 CREATE TABLE space_business(space_id UUID,business_id UUID,deleted_at TIMESTAMPTZ);
 CREATE TABLE users(id UUID PRIMARY KEY,username TEXT,status TEXT,deleted_at TIMESTAMPTZ,user_key TEXT);
 CREATE TABLE resource_pool_profiles(user_id UUID,in_sync_scope BOOLEAN,employment_status TEXT,lark_user_id TEXT);
 CREATE TABLE resource_pool_businesses(user_id UUID,space_id UUID,business_id UUID);
 CREATE TABLE roles(id TEXT PRIMARY KEY,role_key TEXT,status TEXT,deleted_at TIMESTAMPTZ);
 CREATE TABLE user_roles(id UUID PRIMARY KEY,user_id UUID,role_id TEXT,created_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);
 INSERT INTO roles VALUES ('product','PD','ACTIVE',NULL),('engineering','RD','ACTIVE',NULL);
 CREATE TABLE resource_pool_business_owners(user_id UUID,business_id UUID);`
	if e := db.Exec(ddl).Error; e != nil {
		t.Fatal(e)
	}
	child := m.BusinessRoutes[0].BusinessID
	db.Exec(`INSERT INTO business VALUES (?, 'Root',NULL,'ACTIVE',NULL),(?,'衍生品',?,'ACTIVE',NULL)`, root, child, root)
	db.Exec(`INSERT INTO space_business VALUES (?,?,NULL),(?,?,NULL)`, m.SpaceID, root, m.SpaceID, child)
	for n, u := range []string{childOwner, parentOwner, inactive, uuid.NewString(), uuid.NewString()} {
		status := "ACTIVE"
		if n == 2 {
			status = "INACTIVE"
		}
		business := child
		if n == 1 {
			business = root
		}
		db.Exec(`INSERT INTO users VALUES (?,?,'active',NULL,?)`, u, u, u)
		db.Exec(`INSERT INTO resource_pool_profiles (user_id,lark_user_id,in_sync_scope,employment_status) VALUES (?,'hankin-be',TRUE,?)`, u, status)
		db.Exec(`INSERT INTO resource_pool_businesses VALUES (?,?,?)`, u, m.SpaceID, business)
		if n != 4 { // The last PD is a member without an Owner binding.
			db.Exec(`INSERT INTO resource_pool_business_owners VALUES (?,?)`, u, business)
		}
		db.Exec(`INSERT INTO user_roles VALUES (?,?,'product','2026-01-01',NULL)`, uuid.NewString(), u)
		if n == 3 { // A former PD now has an effective RD role.
			db.Exec(`INSERT INTO user_roles VALUES (?,?,'engineering','2026-02-01',NULL)`, uuid.NewString(), u)
		}
	}
	d := SQLDirectory{DB: db}
	route, e := d.Resolve(context.Background(), m, "trading.derivatives")
	if e != nil || len(route.Owners) != 1 || route.Owners[0].UserID != childOwner {
		t.Fatal(route, e)
	}
	report, e := Decode(fixture(t, "release-report.json"), m)
	if e != nil {
		t.Fatal(e)
	}
	content, e := RenderSummary(report, "delivery", report.Items[:1], []Routing{route})
	if e != nil {
		t.Fatal(e)
	}
	_, elements := cardParts(t, content)
	if text := visible(elements); !strings.Contains(text, "<at id=hankin-be></at>") || strings.Contains(text, "无法 @") {
		t.Fatalf("expected resource-pool user_id in card, got %s", text)
	}

	other := m
	other.SpaceID = foreign
	route, e = d.Resolve(context.Background(), other, "trading.derivatives")
	if e != nil || len(route.Owners) != 0 || route.BusinessID != "" {
		t.Fatal(route, e)
	}
	db.Exec(`DELETE FROM resource_pool_business_owners WHERE user_id=?`, childOwner)
	route, e = d.Resolve(context.Background(), m, "trading.derivatives")
	if e != nil || len(route.Owners) != 0 {
		t.Fatal("inherited parent Owner", route, e)
	}
}

func TestPostgresRequirementSourceAtomicCreationAndConcurrentReplay(t *testing.T) {
	db := postgresDB(t)
	if e := db.Exec(`CREATE TABLE requirements(id UUID PRIMARY KEY); CREATE TABLE users(id UUID PRIMARY KEY);`).Error; e != nil {
		t.Fatal(e)
	}
	migration, e := os.ReadFile("../../sql/migrations/20261119_competitor_monitor_requirements.sql")
	if e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 2; n++ {
		if e = db.Exec(string(migration)).Error; e != nil {
			t.Fatal(e)
		}
	}
	actor := uuid.NewString()
	db.Exec("INSERT INTO users VALUES (?)", actor)
	cfg := Config{Enabled: true, ServiceToken: "service", AppID: "app", FrontendURL: "https://codrive.example.com", Monitors: []Monitor{testMonitor()}}
	s := New(db, func() Config { return cfg }, &fakeMessenger{})
	s.Directory = &fakeDirectory{}
	ctx := context.Background()
	if _, _, e = s.Accept(ctx, fixture(t, "release-report.json")); e != nil {
		t.Fatal(e)
	}
	if e = s.Prepare(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DispatchOnce(ctx); e != nil {
		t.Fatal(e)
	}
	var parent Delivery
	db.Where("kind='summary'").First(&parent)
	ref := RequirementReference{DeliveryID: parent.ID, ItemID: "9ace073420ac819dac3f159aa85a2718c7605a7034050f399dc46d0a71a71b49"}
	run := func(block bool) error {
		return db.Transaction(func(tx *gorm.DB) error {
			service := New(tx, func() Config { return cfg }, nil)
			_, err := service.CreateRequirementInTransaction(ctx, ref, actor, func(string) error { return nil }, func(string) (string, error) {
				id := uuid.NewString()
				e := tx.Exec("INSERT INTO requirements VALUES (?)", id).Error
				return id, e
			})
			if err != nil {
				return err
			}
			if block {
				return fmt.Errorf("force rollback")
			}
			return nil
		})
	}
	if run(true) == nil {
		t.Fatal("rollback not exercised")
	}
	var n int64
	db.Table("requirements").Count(&n)
	if n != 0 {
		t.Fatal("creation escaped transaction")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := run(false); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	for _, table := range []string{"requirements", "competitor_monitor_requirements"} {
		db.Table(table).Count(&n)
		if n != 1 {
			t.Fatal(table, n)
		}
	}
	db.Model(&Delivery{}).Where("kind='requirement'").Count(&n)
	if n != 0 {
		t.Fatal("unexpected requirement reply intents", n)
	}
	if found, err := s.DispatchOnce(ctx); found || err != nil {
		t.Fatalf("unexpected dispatch after requirement creation: found = %t, err = %v", found, err)
	}
}
