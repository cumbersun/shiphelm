//go:build integration

package repo

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestResourcePoolFoundationMigrationAndReportOnPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("RESOURCE_POOL_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("RESOURCE_POOL_POSTGRES_TEST_DSN is not set")
	}
	combinedBytes, err := os.ReadFile("../../sql/migrations/20260930_resource_pool_foundation.sql")
	if err != nil {
		t.Fatal(err)
	}
	combinedSQL := string(combinedBytes)
	dataRoleMigrationBytes, err := os.ReadFile("../../sql/migrations/add_resource_pool_data_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	sectionNames := []string{"FOUNDATION", "MULTIPLE_MODULES", "ROLE_MIGRATION_REPORT", "USER_ROLES"}
	previousStart := -1
	for _, name := range sectionNames {
		start := strings.Index(combinedSQL, "-- BEGIN SECTION: "+name+"\n")
		if start < 0 || start <= previousStart {
			t.Fatalf("combined SQL section %q is missing or out of order", name)
		}
		previousStart = start
	}
	foundationSQL := resourcePoolSQLSection(t, combinedSQL, "FOUNDATION")
	multipleModulesSQL := resourcePoolSQLSection(t, combinedSQL, "MULTIPLE_MODULES")
	reportSectionSQL := resourcePoolSQLSection(t, combinedSQL, "ROLE_MIGRATION_REPORT")
	userRolesSQL := resourcePoolSQLSection(t, combinedSQL, "USER_ROLES")

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	schema := "resource_pool_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedSchema := `"` + schema + `"`
	if err := db.Exec("CREATE SCHEMA " + quotedSchema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DROP SCHEMA " + quotedSchema + " CASCADE").Error
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})

	setup := `
CREATE TABLE SCHEMA.users (
    id UUID PRIMARY KEY,
    user_key VARCHAR(128),
    username VARCHAR(128),
    avatar_url TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    deleted_at TIMESTAMPTZ
);
CREATE TABLE SCHEMA.spaces (id UUID PRIMARY KEY);
CREATE TABLE SCHEMA.business (
    id UUID PRIMARY KEY,
    name VARCHAR(128) NOT NULL DEFAULT '',
    parent_id UUID,
    status VARCHAR(16) NOT NULL DEFAULT 'ACTIVE',
    deleted_at TIMESTAMPTZ
);
CREATE TABLE SCHEMA.space_business (space_id UUID NOT NULL, business_id UUID NOT NULL, deleted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE SCHEMA.business_user_group_permissions (user_group_id UUID NOT NULL, business_id UUID NOT NULL, deleted_at TIMESTAMPTZ);
CREATE TABLE SCHEMA.roles (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), role_key VARCHAR(64) NOT NULL UNIQUE, name VARCHAR(128) NOT NULL, description TEXT, status VARCHAR(16) NOT NULL DEFAULT 'ACTIVE', sort_order INT NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), deleted_at TIMESTAMPTZ);
CREATE TABLE SCHEMA.user_roles (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL, role_id UUID NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), deleted_at TIMESTAMPTZ);
CREATE TABLE SCHEMA.user_groups (id UUID PRIMARY KEY, space_id UUID, deleted_at TIMESTAMPTZ);
CREATE TABLE SCHEMA.user_group_members (id UUID PRIMARY KEY, user_group_id UUID NOT NULL, user_id UUID NOT NULL, deleted_at TIMESTAMPTZ);
CREATE TABLE SCHEMA.role_assignments (id UUID PRIMARY KEY, role_type VARCHAR(32) NOT NULL, resource_id UUID, user_group_id UUID NOT NULL, deleted_at TIMESTAMPTZ);
`
	if err := db.Exec(strings.ReplaceAll(setup, "SCHEMA", quotedSchema)).Error; err != nil {
		t.Fatal(err)
	}
	migration := strings.ReplaceAll(foundationSQL, "public.", quotedSchema+".")
	for i := 0; i < 2; i++ {
		if err := db.Exec(migration).Error; err != nil {
			t.Fatalf("foundation migration run %d: %v", i+1, err)
		}
	}
	multipleModulesMigration := strings.ReplaceAll(multipleModulesSQL, "public.", quotedSchema+".")
	for i := 0; i < 2; i++ {
		if err := db.Exec(multipleModulesMigration).Error; err != nil {
			t.Fatalf("multiple-modules migration run %d: %v", i+1, err)
		}
	}
	dataRoleMigration := strings.ReplaceAll(string(dataRoleMigrationBytes), "public.", quotedSchema+".")
	for i := 0; i < 2; i++ {
		if i == 1 {
			if err := db.Exec("UPDATE " + quotedSchema + ".roles SET status = 'INACTIVE', deleted_at = now() WHERE role_key = 'DATA'").Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Exec(dataRoleMigration).Error; err != nil {
			t.Fatalf("DATA role migration run %d: %v", i+1, err)
		}
	}
	var dataRole struct {
		RoleKey    string
		Name       string
		Status     string
		NotDeleted bool
	}
	if err := db.Raw("SELECT role_key, name, status, deleted_at IS NULL AS not_deleted FROM " + quotedSchema + ".roles WHERE role_key = 'DATA'").Scan(&dataRole).Error; err != nil {
		t.Fatal(err)
	}
	if dataRole.RoleKey != "DATA" || dataRole.Name != "DATA" || dataRole.Status != "ACTIVE" || !dataRole.NotDeleted {
		t.Fatalf("DATA role = %+v, want active canonical role", dataRole)
	}
	var createdRoleCatalog bool
	if err := db.Raw(`SELECT to_regclass(?) IS NOT NULL`, schema+`.resource_pool_roles`).Scan(&createdRoleCatalog).Error; err != nil {
		t.Fatal(err)
	}
	if createdRoleCatalog {
		t.Fatal("foundation migration must not create resource_pool_roles")
	}
	var createdRoleColumns int64
	if err := db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = ? AND table_name = 'resource_pool_profiles' AND column_name IN ('synced_role_code', 'role_overridden', 'override_role_code')`, schema).Scan(&createdRoleColumns).Error; err != nil {
		t.Fatal(err)
	}
	if createdRoleColumns != 0 {
		t.Fatalf("foundation migration created %d duplicate role columns", createdRoleColumns)
	}

	userID, spaceID, businessID := uuid.New(), uuid.New(), uuid.New()
	for _, stmt := range []string{
		`INSERT INTO ` + quotedSchema + `.users (id) VALUES (?)`,
		`INSERT INTO ` + quotedSchema + `.spaces (id) VALUES (?)`,
		`INSERT INTO ` + quotedSchema + `.business (id) VALUES (?)`,
	} {
		var arg uuid.UUID
		switch {
		case strings.Contains(stmt, ".users"):
			arg = userID
		case strings.Contains(stmt, ".spaces"):
			arg = spaceID
		default:
			arg = businessID
		}
		if err := db.Exec(stmt, arg).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Exec(`INSERT INTO `+quotedSchema+`.resource_pool_profiles (user_id) VALUES (?)`, userID).Error; err != nil {
		t.Fatal(err)
	}

	day := "2026-09-30"
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.resource_pool_sync_runs
		(trigger, status, scheduled_day) VALUES ('scheduled', 'succeeded', ?)`, day).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.resource_pool_sync_runs
		(trigger, status, scheduled_day) VALUES ('scheduled', 'queued', ?)`, day).Error; err == nil {
		t.Fatal("one non-failed scheduled run per business day must be enforced")
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.resource_pool_sync_runs
		(trigger, status, scheduled_day) VALUES ('scheduled', 'failed', ?)`, day).Error; err != nil {
		t.Fatalf("failed run should not reserve scheduled day: %v", err)
	}

	if err := db.Exec(`INSERT INTO `+quotedSchema+`.business_modules
		(space_id, business_id, name) VALUES (?, ?, 'Payments')`, spaceID, businessID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.business_modules
		(space_id, business_id, name) VALUES (?, ?, 'payments')`, spaceID, businessID).Error; err == nil {
		t.Fatal("active module names must be unique case-insensitively")
	}

	rolePM, roleDEV := uuid.New(), uuid.New()
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.roles (id, role_key, name) VALUES (?, 'PM', 'PM'), (?, 'DEV', 'DEV')`, rolePM, roleDEV).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.user_roles (user_id, role_id) VALUES (?, ?), (?, ?)`, userID, rolePM, userID, roleDEV).Error; err != nil {
		t.Fatal(err)
	}
	reportSQL := strings.ReplaceAll(reportSectionSQL, "public.", quotedSchema+".")
	var conflict struct {
		ReportType  string    `gorm:"column:report_type"`
		UserID      uuid.UUID `gorm:"column:user_id"`
		MappedRoles *string   `gorm:"column:mapped_roles"`
		Conflict    bool      `gorm:"column:has_conflicting_roles"`
	}
	reportQuery := "SELECT * FROM (" + strings.TrimSuffix(strings.TrimSpace(reportSQL), ";") + ") AS report WHERE report_type = 'role_inventory' AND user_id = ?"
	if err := db.Raw(reportQuery, userID).Scan(&conflict).Error; err != nil {
		t.Fatalf("role migration report: %v", err)
	}
	if conflict.ReportType != "role_inventory" || !conflict.Conflict || conflict.MappedRoles == nil || !strings.Contains(*conflict.MappedRoles, "PM") || !strings.Contains(*conflict.MappedRoles, "DEV") {
		t.Fatalf("report must preserve multi-role conflict, got %+v", conflict)
	}

	// Simulate a database that still has the old role catalog and profile mirror.
	legacyRoleSetup := `
CREATE TABLE SCHEMA.resource_pool_roles (
    code VARCHAR(32) PRIMARY KEY,
    display_name VARCHAR(64) NOT NULL,
    legacy_codes TEXT[] NOT NULL DEFAULT '{}',
    sort_order INT NOT NULL
);
INSERT INTO SCHEMA.resource_pool_roles (code, display_name, legacy_codes, sort_order)
VALUES ('Design', 'Design', ARRAY[]::TEXT[], 130), ('QC', 'QC', ARRAY['QCO'], 120);
ALTER TABLE SCHEMA.resource_pool_profiles
    ADD COLUMN synced_role_code VARCHAR(32),
    ADD COLUMN role_overridden BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN override_role_code VARCHAR(32),
    ADD CONSTRAINT fk_resource_pool_profiles_synced_role
        FOREIGN KEY (synced_role_code) REFERENCES SCHEMA.resource_pool_roles(code),
    ADD CONSTRAINT fk_resource_pool_profiles_override_role
        FOREIGN KEY (override_role_code) REFERENCES SCHEMA.resource_pool_roles(code),
    ADD CONSTRAINT ck_resource_pool_profiles_override_role
        CHECK (role_overridden OR override_role_code IS NULL);
UPDATE SCHEMA.resource_pool_profiles
   SET synced_role_code = 'Design', role_overridden = true
 WHERE user_id = 'USER_ID';
`
	legacyRoleSetup = strings.ReplaceAll(legacyRoleSetup, "SCHEMA", quotedSchema)
	legacyRoleSetup = strings.ReplaceAll(legacyRoleSetup, "USER_ID", userID.String())
	if err := db.Exec(legacyRoleSetup).Error; err != nil {
		t.Fatalf("create legacy role schema: %v", err)
	}

	// The forward migration replaces the profile role mirror with user_roles.
	migrationUserID := uuid.New()
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.users (id) VALUES (?)`, migrationUserID).Error; err != nil {
		t.Fatal(err)
	}
	roleQC := uuid.New()
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.roles (id, role_key, name) VALUES (?, 'QCO', 'Quality Control')`, roleQC).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.user_roles (user_id, role_id) VALUES (?, ?)`, migrationUserID, rolePM).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.resource_pool_profiles (user_id, synced_role_code, role_overridden, override_role_code) VALUES (?, 'QC', false, NULL)`, migrationUserID).Error; err != nil {
		t.Fatal(err)
	}
	roleMigration := strings.ReplaceAll(userRolesSQL, "public.", quotedSchema+".")
	roleMigration = strings.ReplaceAll(roleMigration, "table_schema = 'public'", "table_schema = '"+schema+"'")
	for i := 0; i < 2; i++ {
		if err := db.Exec(roleMigration).Error; err != nil {
			t.Fatalf("user_roles migration run %d: %v", i+1, err)
		}
	}
	var activeRoles []struct {
		RoleID uuid.UUID `gorm:"column:role_id"`
	}
	if err := db.Raw(`SELECT role_id FROM `+quotedSchema+`.user_roles WHERE user_id = ? AND deleted_at IS NULL`, migrationUserID).Scan(&activeRoles).Error; err != nil {
		t.Fatal(err)
	}
	if len(activeRoles) != 1 || activeRoles[0].RoleID != roleQC {
		t.Fatalf("migrated active roles = %+v, want only the QCO role %s", activeRoles, roleQC)
	}
	var clearedCount int64
	if err := db.Raw(`SELECT count(*) FROM `+quotedSchema+`.user_roles WHERE user_id = ? AND deleted_at IS NULL`, userID).Scan(&clearedCount).Error; err != nil {
		t.Fatal(err)
	}
	if clearedCount != 0 {
		t.Fatalf("explicitly cleared profile retained %d active roles", clearedCount)
	}
	var removedCatalog bool
	if err := db.Raw(`SELECT to_regclass(?) IS NULL`, schema+`.resource_pool_roles`).Scan(&removedCatalog).Error; err != nil {
		t.Fatal(err)
	}
	if !removedCatalog {
		t.Fatal("resource_pool_roles table still exists after migration")
	}
	var remainingRoleColumns int64
	if err := db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema = ? AND table_name = 'resource_pool_profiles' AND column_name IN ('synced_role_code', 'role_overridden', 'override_role_code')`, schema).Scan(&remainingRoleColumns).Error; err != nil {
		t.Fatal(err)
	}
	if remainingRoleColumns != 0 {
		t.Fatalf("resource_pool_profiles still has %d duplicate role columns", remainingRoleColumns)
	}

	// The current read model also needs the subsequent Owner migration.
	ownerSQL, err := os.ReadFile("../../sql/migrations/20261014_resource_pool_business_owners.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec(strings.ReplaceAll(string(ownerSQL), "public.", quotedSchema+".")).Error; err != nil {
			t.Fatalf("Owner migration run %d: %v", i+1, err)
		}
	}

	appqcSQL, err := os.ReadFile("../../sql/migrations/20261030_resource_pool_appqc_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec(strings.ReplaceAll(string(appqcSQL), "public.", quotedSchema+".")).Error; err != nil {
			t.Fatal(err)
		}
	}
	var appqcCount int64
	if err := db.Raw("SELECT count(*) FROM " + quotedSchema + ".roles WHERE role_key = 'APPQC' AND status = 'ACTIVE' AND deleted_at IS NULL").Scan(&appqcCount).Error; err != nil || appqcCount != 1 {
		t.Fatalf("APPQC migration: count=%d err=%v", appqcCount, err)
	}

	// Keep the repository's unqualified table references inside the isolated test schema.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("SET search_path TO " + quotedSchema).Error; err != nil {
		t.Fatal(err)
	}
	requestEvents, err := os.ReadFile("../../../event-consumer/migrations/001_event_consumer.sql")
	if err != nil {
		t.Fatal(err)
	}
	requestEventsTable, _, found := strings.Cut(string(requestEvents), "CREATE INDEX IF NOT EXISTS idx_request_events_env_status_id")
	if !found {
		t.Fatal("request_events migration missing")
	}
	if err := db.Exec(requestEventsTable).Error; err != nil {
		t.Fatal(err)
	}
	syncUserID, groupID := uuid.New(), uuid.New()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO users (id) VALUES (?)`, []any{syncUserID}},
		{`INSERT INTO user_groups (id, space_id) VALUES (?, ?)`, []any{groupID, spaceID}},
		{`INSERT INTO user_group_members (id, user_group_id, user_id) VALUES (?, ?, ?)`, []any{uuid.New(), groupID, syncUserID}},
		{`INSERT INTO space_business (space_id, business_id) VALUES (?, ?)`, []any{spaceID, businessID}},
		{`INSERT INTO business_user_group_permissions (user_group_id, business_id) VALUES (?, ?)`, []any{groupID, businessID}},
	} {
		if err := db.Exec(statement.query, statement.args...).Error; err != nil {
			t.Fatalf("seed local user-business mapping: %v", err)
		}
	}
	syncRunID := uuid.New()
	if err := db.Exec(`INSERT INTO resource_pool_sync_runs (id, trigger, status) VALUES (?, 'manual', 'running')`, syncRunID).Error; err != nil {
		t.Fatalf("seed sync run for snapshot: %v", err)
	}
	openIDMigration, err := os.ReadFile("../../sql/migrations/20261026_resource_pool_lark_open_id.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(strings.ReplaceAll(string(openIDMigration), "public.", quotedSchema+".")).Error; err != nil {
		t.Fatalf("lark open_id migration: %v", err)
	}
	if _, _, err := NewResourcePoolProfileRepository(db).ApplySnapshot(context.Background(), syncRunID, []ResourcePoolSnapshotEntry{{
		UserID: syncUserID, LarkUserID: "lark-user-sync", LarkOpenID: "ou_sync", LarkTenantID: "tenant", EmploymentStatus: "ACTIVE",
	}}); err != nil {
		t.Fatalf("apply snapshot with local business mapping: %v", err)
	}
	var queued int64
	if err := db.Table("request_events").Where("path = ? AND status = ?", "/internal/v1/resource-pool/people/"+syncUserID.String()+"/snapshot", "completed").Count(&queued).Error; err != nil || queued != 1 {
		t.Fatalf("synced resource pool person event: count=%d err=%v", queued, err)
	}
	var storedOpenID string
	if err := db.Raw(`SELECT lark_open_id FROM resource_pool_profiles WHERE user_id = ?`, syncUserID).Scan(&storedOpenID).Error; err != nil {
		t.Fatalf("read stored lark_open_id: %v", err)
	}
	if storedOpenID != "ou_sync" {
		t.Fatalf("lark_open_id = %q, want ou_sync", storedOpenID)
	}
	people, err := NewResourcePoolPeopleRepository(db).ListPeople(context.Background(), ResourcePoolPeopleQuery{
		GroupBy: []ResourcePoolGroupDimension{ResourcePoolGroupDimensionBusiness},
	})
	if err != nil {
		t.Fatalf("list people from the migrated schema: %v", err)
	}
	if len(people.List) != 1 || people.List[0].UserID != syncUserID.String() {
		t.Fatalf("people result = %+v, want synced user %s", people.List, syncUserID)
	}
	// Feedback must use the same current TS role and all module bindings.
	tsRoleID, moduleID := uuid.New(), uuid.New()
	for _, seed := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO roles(id, role_key, name) VALUES (?, 'TS', 'TS')`, []any{tsRoleID}},
		{`INSERT INTO user_roles(user_id, role_id) VALUES (?, ?)`, []any{syncUserID, tsRoleID}},
		{`INSERT INTO business_modules(id, space_id, business_id, name) VALUES (?, ?, ?, 'Feedback TS module')`, []any{moduleID, spaceID, businessID}},
		{`INSERT INTO resource_pool_profile_modules(user_id, module_id) VALUES (?, ?)`, []any{syncUserID, moduleID}},
	} {
		if err := db.Exec(seed.sql, seed.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	feedbackPeople, err := NewFeedbackResourcePoolPeopleReader(db).ListPeople(context.Background(), ResourcePoolPeopleQuery{SpaceID: spaceID.String(), BusinessIDs: []string{businessID.String()}})
	if err != nil || len(feedbackPeople.List) != 1 {
		t.Fatalf("feedback current-role read: %+v %v", feedbackPeople, err)
	}
	matched := feedbackPeople.List[0]
	if matched.Role == nil || *matched.Role != "TS" || matched.Module == nil || matched.Module.ID != moduleID.String() {
		t.Fatalf("feedback TS/module projection: %+v", matched)
	}

	var defaults []ResourcePoolBusiness
	if err := db.Where("user_id = ?", syncUserID).Find(&defaults).Error; err != nil {
		t.Fatal(err)
	}
	if len(defaults) != 1 || defaults[0].SpaceID != spaceID || defaults[0].BusinessID != businessID || defaults[0].UpdatedBy != nil {
		t.Fatalf("default bindings = %+v, want local group business %s in space %s with no manual editor", defaults, businessID, spaceID)
	}
	testResourcePoolIndependentOwners(t, db, syncUserID, spaceID, businessID)
}

func resourcePoolSQLSection(t *testing.T, script, name string) string {
	t.Helper()
	beginMarker := "-- BEGIN SECTION: " + name + "\n"
	endMarker := "\n-- END SECTION: " + name
	start := strings.Index(script, beginMarker)
	if start < 0 {
		t.Fatalf("SQL section %q start marker not found", name)
	}
	section := script[start+len(beginMarker):]
	end := strings.Index(section, endMarker)
	if end < 0 {
		t.Fatalf("SQL section %q end marker not found", name)
	}
	return strings.TrimSpace(section[:end])
}

// Exercise real recursive SQL, independent writes, response serialization and legacy root preservation.
func testResourcePoolIndependentOwners(t *testing.T, db *gorm.DB, userID, spaceID, rootID uuid.UUID) {
	t.Helper()
	childID, leafID, siblingID := uuid.New(), uuid.New(), uuid.New()
	for _, seed := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO business(id, name, parent_id) VALUES (?, 'CEX', ?), (?, '三级', ?), (?, '跟单', ?)`, []any{childID, rootID, leafID, childID, siblingID, rootID}},
		{`INSERT INTO space_business(space_id, business_id) VALUES (?, ?), (?, ?), (?, ?)`, []any{spaceID, childID, spaceID, leafID, spaceID, siblingID}},
		{`UPDATE resource_pool_businesses SET business_id = ? WHERE user_id = ?`, []any{leafID, userID}},
		{`INSERT INTO resource_pool_business_owners(user_id, business_id) VALUES (?, ?)`, []any{userID, rootID}},
	} {
		if err := db.Exec(seed.query, seed.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	reader := NewResourcePoolPeopleRepository(db)
	editor := NewResourcePoolPeopleEditorRepository(db)
	read := func() ResourcePoolPerson {
		result, err := reader.ListPeople(context.Background(), ResourcePoolPeopleQuery{})
		if err != nil || len(result.List) != 1 {
			t.Fatalf("read people: %+v %v", result, err)
		}
		person := result.List[0]
		if len(person.OwnerBusinesses) != 2 {
			t.Fatalf("candidates must contain only first two levels: %+v", person.OwnerBusinesses)
		}
		return person
	}
	assertOwners := func(person ResourcePoolPerson, rootOwner, childOwner bool) {
		t.Helper()
		got := map[string]bool{}
		for _, business := range person.OwnerBusinesses {
			got[business.ID] = business.IsOwner
		}
		_, hasRoot := got[rootID.String()]
		_, hasChild := got[childID.String()]
		if !hasRoot || !hasChild || got[rootID.String()] != rootOwner || got[childID.String()] != childOwner || person.IsOwner != (rootOwner || childOwner) {
			t.Fatalf("independent owner response: %+v, want root=%v child=%v", person, rootOwner, childOwner)
		}
		encoded, err := json.Marshal(person)
		if err != nil || !strings.Contains(string(encoded), `"ownerBusinesses"`) {
			t.Fatalf("owner response contract: %s %v", encoded, err)
		}
	}
	person := read()
	if person.Businesses[0].IsOwner {
		t.Fatal("historical root Owner must not be inherited by the bound leaf")
	}
	assertOwners(person, true, false)
	// An unrelated business edit retains the historical root, without inferring a child owner.
	if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{BusinessIDsSet: true, BusinessIDs: []uuid.UUID{leafID}}); err != nil {
		t.Fatal(err)
	}
	person = read()
	assertOwners(person, true, false)
	for _, selection := range [][]uuid.UUID{{childID}, {rootID, childID}, {rootID}, {}} {
		if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{OwnerBusinessIDsSet: true, OwnerBusinessIDs: selection}); err != nil {
			t.Fatal(err)
		}
		person = read()
		selected := map[uuid.UUID]bool{}
		for _, id := range selection {
			selected[id] = true
		}
		assertOwners(person, selected[rootID], selected[childID])
	}
	for _, invalid := range []uuid.UUID{siblingID, leafID} {
		if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{OwnerBusinessIDsSet: true, OwnerBusinessIDs: []uuid.UUID{invalid}}); err != ErrResourcePoolOwnerBusinessMismatch {
			t.Fatalf("unbound/third-level owner should be rejected: %v", err)
		}
	}
	if _, err := editor.UpdatePerson(context.Background(), userID, person.Version-1, ResourcePoolPeopleEditorPatch{OwnerBusinessIDsSet: true}); err != ErrResourcePoolPeopleConflict {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{OwnerBusinessIDsSet: true, OwnerBusinessIDs: []uuid.UUID{rootID, childID}}); err != nil {
		t.Fatal(err)
	}
	person = read()
	if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{BusinessIDsSet: true, BusinessIDs: []uuid.UUID{siblingID}}); err != nil {
		t.Fatal(err)
	}
	person = read()
	var removedChildCount int64
	if err := db.Raw(`SELECT count(*) FROM resource_pool_business_owners WHERE user_id = ? AND business_id = ?`, userID, childID).Scan(&removedChildCount).Error; err != nil || removedChildCount != 0 {
		t.Fatalf("removed child binding remains: %d %v", removedChildCount, err)
	}
	rootRetained := false
	for _, b := range person.OwnerBusinesses {
		if b.ID == rootID.String() {
			rootRetained = b.IsOwner
		}
	}
	if !rootRetained {
		t.Fatal("historical root owner removed with child binding")
	}
	role := "APPQC"
	if _, err := editor.UpdatePerson(context.Background(), userID, person.Version, ResourcePoolPeopleEditorPatch{RoleSet: true, RoleKey: &role}); err != nil {
		t.Fatal(err)
	}
	filtered, err := reader.ListPeople(context.Background(), ResourcePoolPeopleQuery{Role: "APPQC", GroupBy: []ResourcePoolGroupDimension{ResourcePoolGroupDimensionRole}})
	if err != nil || len(filtered.List) != 1 || filtered.List[0].Role == nil || *filtered.List[0].Role != "APPQC" || len(filtered.Groups) != 1 || filtered.Groups[0].Key != "APPQC" {
		t.Fatalf("APPQC edit/filter/group: %+v %v", filtered, err)
	}
}

func TestFeedback8929OwnerAndReviewerSQL(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_8929_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	ddl := `CREATE TEMP TABLE users(id uuid,deleted_at timestamptz,status text);
 CREATE TEMP TABLE business(id uuid,parent_id uuid,deleted_at timestamptz,status text);
 CREATE TEMP TABLE space_business(business_id uuid,space_id uuid,deleted_at timestamptz);
 CREATE TEMP TABLE resource_pool_profiles(user_id uuid,in_sync_scope bool,employment_status text);
 CREATE TEMP TABLE resource_pool_businesses(user_id uuid,space_id uuid,business_id uuid);
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz,status text);
 CREATE TEMP TABLE user_roles(id uuid,user_id uuid,role_id uuid,deleted_at timestamptz,created_at timestamptz);
 CREATE TEMP TABLE resource_pool_profile_modules(user_id uuid,module_id uuid,position int);
 CREATE TEMP TABLE business_modules(id uuid,space_id uuid,business_id uuid,deleted_at timestamptz,status text);
 CREATE TEMP TABLE resource_pool_business_owners(user_id uuid,business_id uuid);`
	if err := tx.Exec(ddl).Error; err != nil {
		t.Fatal(err)
	}
	space, other, root, child := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := tx.Exec("INSERT INTO business VALUES(?,NULL,NULL,'ACTIVE'),(?,?,NULL,'ACTIVE')", root, child, root).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO space_business VALUES(?,?,NULL),(?,?,NULL)", root, space, child, space).Error; err != nil {
		t.Fatal(err)
	}
	owner, reviewer, foreign, inactive := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, v := range []struct{ id, role, space, status string }{{owner, "QC", space, "active"}, {reviewer, "TS", space, "active"}, {foreign, "TS", other, "active"}, {inactive, "TS", space, "inactive"}} {
		rid := uuid.NewString()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO users VALUES(?,NULL,?)", []any{v.id, v.status}},
			{"INSERT INTO resource_pool_profiles VALUES(?,TRUE,'ACTIVE')", []any{v.id}},
			{"INSERT INTO resource_pool_businesses VALUES(?,?,?)", []any{v.id, v.space, root}},
			{"INSERT INTO roles VALUES(?,?,NULL,'ACTIVE')", []any{rid, v.role}},
			{"INSERT INTO user_roles VALUES(?,?,?,NULL,now())", []any{uuid.NewString(), v.id, rid}},
		} {
			if err := tx.Exec(q.sql, q.args...).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Exec("INSERT INTO resource_pool_business_owners VALUES(?,?)", owner, root).Error; err != nil {
		t.Fatal(err)
	}
	got, err := NewFeedbackResourcePoolPeopleReader(tx).ListPeople(context.Background(), ResourcePoolPeopleQuery{SpaceID: space, BusinessIDs: []string{child}})
	if err != nil {
		t.Fatal(err)
	}
	foundOwner := false
	for _, p := range got.List {
		if p.UserID == foreign || p.UserID == inactive || p.UserID == reviewer {
			t.Fatal("out-of-scope reviewer", p)
		}
		for _, b := range p.Businesses {
			if p.UserID == owner && b.ID == child && b.IsOwner {
				foundOwner = true
			}
		}
	}
	if !foundOwner {
		t.Fatalf("owner=%v list=%v", foundOwner, got.List)
	}

	// The nearest valid Owner is selected independently for each role. A child
	// QC must not suppress root PMO fallback or include the root QC as well.
	childQC, secondChildQC, rootPMO, inactiveChildPMO, ordinaryPD := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, v := range []struct{ id, role, status, ownerBusiness string }{
		{childQC, "QC", "active", child},
		{secondChildQC, "QC", "active", child},
		{rootPMO, "PMO", "active", root},
		{inactiveChildPMO, "PMO", "inactive", child},
		{ordinaryPD, "PD", "active", ""},
	} {
		rid := uuid.NewString()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO users VALUES(?,NULL,?)", []any{v.id, v.status}},
			{"INSERT INTO resource_pool_profiles VALUES(?,TRUE,'ACTIVE')", []any{v.id}},
			{"INSERT INTO resource_pool_businesses VALUES(?,?,?)", []any{v.id, space, child}},
			{"INSERT INTO roles VALUES(?,?,NULL,'ACTIVE')", []any{rid, v.role}},
			{"INSERT INTO user_roles VALUES(?,?,?,NULL,now())", []any{uuid.NewString(), v.id, rid}},
		} {
			if err := tx.Exec(q.sql, q.args...).Error; err != nil {
				t.Fatal(err)
			}
		}
		if v.ownerBusiness != "" {
			if err := tx.Exec("INSERT INTO resource_pool_business_owners VALUES(?,?)", v.id, v.ownerBusiness).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	assertOwners := func(want map[string]string) {
		t.Helper()
		people, err := NewFeedbackResourcePoolPeopleReader(tx).ListPeople(context.Background(), ResourcePoolPeopleQuery{SpaceID: space, BusinessIDs: []string{child}})
		if err != nil {
			t.Fatal(err)
		}
		actual := map[string]string{}
		for _, p := range people.List {
			for _, b := range p.Businesses {
				if b.ID == child && b.IsOwner && p.Role != nil {
					actual[p.UserID] = *p.Role
				}
			}
		}
		if len(actual) != len(want) {
			t.Fatalf("nearest Owners got=%v want=%v", actual, want)
		}
		for id, role := range want {
			if actual[id] != role {
				t.Fatalf("nearest Owners got=%v want=%v", actual, want)
			}
		}
	}
	assertOwners(map[string]string{childQC: "QC", secondChildQC: "QC", rootPMO: "PMO"})
	if err := tx.Exec("UPDATE users SET status='inactive' WHERE id IN (?,?)", childQC, secondChildQC).Error; err != nil {
		t.Fatal(err)
	}
	assertOwners(map[string]string{owner: "QC", rootPMO: "PMO"})
	if err := tx.Exec("UPDATE users SET status='inactive' WHERE id IN (?,?)", owner, rootPMO).Error; err != nil {
		t.Fatal(err)
	}
	assertOwners(map[string]string{})
}
