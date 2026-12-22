package repo

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
)

func TestResourcePoolPeopleEditorStoresMultipleModules(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID := uuid.New()
	businessA, businessB := uuid.New(), uuid.New()
	moduleA, moduleB := uuid.New(), uuid.New()
	now := time.Now().UTC()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status", "is_owner", "module_id", "version", "last_seen_sync_id", "created_at", "updated_at", "updated_by"}).
			AddRow(userID.String(), nil, nil, true, "ACTIVE", false, nil, int64(2), nil, now, now, nil))
	mock.ExpectQuery(`SELECT business_id FROM resource_pool_businesses WHERE user_id = \$1 ORDER BY created_at ASC, business_id ASC`).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"business_id"}).AddRow(businessA.String()).AddRow(businessB.String()))
	mock.ExpectQuery(`SELECT id, business_id FROM "business_modules" WHERE id IN \(\$1,\$2\) AND deleted_at IS NULL`).
		WithArgs(moduleA.String(), moduleB.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "business_id"}).AddRow(moduleA.String(), businessA.String()).AddRow(moduleB.String(), businessB.String()))
	mock.ExpectExec(`DELETE FROM resource_pool_profile_modules WHERE user_id = \$1`).
		WithArgs(userID.String()).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO resource_pool_profile_modules \(user_id, module_id, position, created_at, updated_at, updated_by\) VALUES \(\$1, \$2, \$3, \$4, \$5, \$6\)`).
		WithArgs(userID.String(), moduleA.String(), 0, sqlmock.AnyArg(), sqlmock.AnyArg(), nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO resource_pool_profile_modules \(user_id, module_id, position, created_at, updated_at, updated_by\) VALUES \(\$1, \$2, \$3, \$4, \$5, \$6\)`).
		WithArgs(userID.String(), moduleB.String(), 1, sqlmock.AnyArg(), sqlmock.AnyArg(), nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status", "is_owner", "module_id", "version", "last_seen_sync_id", "created_at", "updated_at", "updated_by"}).
			AddRow(userID.String(), nil, nil, true, "ACTIVE", false, moduleA.String(), int64(3), nil, now, now, nil))
	mock.ExpectCommit()

	profile, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 2, ResourcePoolPeopleEditorPatch{
		ModulesSet: true,
		ModuleIDs:  []uuid.UUID{moduleA, moduleB},
	})
	if err != nil {
		t.Fatalf("UpdatePerson() error = %v", err)
	}
	if len(profile.ModuleIDs) != 2 || profile.ModuleIDs[0] != moduleA || profile.ModuleIDs[1] != moduleB {
		t.Fatalf("ModuleIDs = %v, want [%s %s]", profile.ModuleIDs, moduleA, moduleB)
	}
	if profile.ModuleID == nil || *profile.ModuleID != moduleA {
		t.Fatalf("legacy ModuleID = %v, want first selected module %s", profile.ModuleID, moduleA)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolPeopleEditorReactivatesPreviouslyAssignedRole(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID, roleID, historicalRoleRowID := uuid.New(), uuid.New(), uuid.New()
	roleKey := "QCO"
	now := time.Now().UTC()
	profileColumns := []string{"user_id", "is_owner", "module_id", "version", "created_at", "updated_at"}
	profileRow := func(version int64) *sqlmock.Rows {
		return sqlmock.NewRows(profileColumns).AddRow(userID.String(), false, nil, version, now, now)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(2))
	mock.ExpectQuery(`SELECT id FROM users WHERE id = \$1 FOR UPDATE`).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(userID.String()))
	mock.ExpectQuery(`(?s)SELECT id FROM roles.*WHERE UPPER\(TRIM\(role_key\)\) = UPPER\(TRIM\(\$1\)\) AND deleted_at IS NULL AND status = 'ACTIVE'.*LIMIT 1`).
		WithArgs("QC", "QC").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(roleID.String()))
	mock.ExpectExec(`UPDATE user_roles SET deleted_at = NOW\(\), updated_at = NOW\(\) WHERE user_id = \$1`).
		WithArgs(userID.String()).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectQuery(`SELECT id FROM user_roles WHERE user_id = \$1 AND role_id = \$2 ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE`).
		WithArgs(userID.String(), roleID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(historicalRoleRowID.String()))
	mock.ExpectExec(`UPDATE user_roles SET deleted_at = NULL, updated_at = NOW\(\) WHERE id = \$1`).
		WithArgs(historicalRoleRowID.String()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(3))
	mock.ExpectQuery(`SELECT module_id FROM resource_pool_profile_modules WHERE user_id = \$1 ORDER BY position ASC, module_id ASC`).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"module_id"}))
	mock.ExpectCommit()

	_, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 2, ResourcePoolPeopleEditorPatch{
		RoleSet: true,
		RoleKey: &roleKey,
	})
	if err != nil {
		t.Fatalf("UpdatePerson() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolPeopleEditorRejectsRoleOutsidePrdCatalogBeforeWriting(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	roleKey := "UNLISTED_ROLE"
	_, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), uuid.New(), 1, ResourcePoolPeopleEditorPatch{
		RoleSet: true,
		RoleKey: &roleKey,
	})
	if err != ErrResourcePoolRoleNotFound {
		t.Fatalf("UpdatePerson() error = %v, want %v", err, ErrResourcePoolRoleNotFound)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolPeopleEditorClearsModulesWhenBusinessLinesChange(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID := uuid.New()
	now := time.Now().UTC()
	moduleID := uuid.New()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status", "is_owner", "module_id", "version", "last_seen_sync_id", "created_at", "updated_at", "updated_by"}).
			AddRow(userID.String(), nil, nil, true, "ACTIVE", false, moduleID.String(), int64(2), nil, now, now, nil))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_businesses WHERE user_id = $1 ORDER BY created_at ASC, business_id ASC`)).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"business_id"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_business_owners WHERE user_id = $1 ORDER BY business_id ASC`)).
		WithArgs(userID.String()).WillReturnRows(sqlmock.NewRows([]string{"business_id"}))
	mock.ExpectExec(`DELETE FROM "resource_pool_businesses" WHERE user_id = \$1`).
		WithArgs(userID.String()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM "resource_pool_business_owners" WHERE user_id = \$1`).
		WithArgs(userID.String()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM resource_pool_profile_modules WHERE user_id = \$1`).
		WithArgs(userID.String()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status", "is_owner", "module_id", "version", "last_seen_sync_id", "created_at", "updated_at", "updated_by"}).
			AddRow(userID.String(), nil, nil, true, "ACTIVE", false, nil, int64(3), nil, now, now, nil))
	mock.ExpectCommit()

	profile, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 2, ResourcePoolPeopleEditorPatch{
		BusinessIDsSet: true,
		BusinessIDs:    []uuid.UUID{},
	})
	if err != nil {
		t.Fatalf("UpdatePerson() error = %v", err)
	}
	if profile.ModuleID != nil || profile.ModuleIDs == nil || len(profile.ModuleIDs) != 0 {
		t.Fatalf("module selection = legacy %v, modules %v; want all cleared", profile.ModuleID, profile.ModuleIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolPeopleEditorResolvesLegacyRoleCasingOnWrite(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID, legacyRoleID := uuid.New(), uuid.New()
	roleKey := "Design"
	now := time.Now().UTC()
	profileColumns := []string{"user_id", "is_owner", "module_id", "version", "created_at", "updated_at"}
	profileRow := func(version int64) *sqlmock.Rows {
		return sqlmock.NewRows(profileColumns).AddRow(userID.String(), false, nil, version, now, now)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(2))
	mock.ExpectQuery(`SELECT id FROM users WHERE id = \$1 FOR UPDATE`).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(userID.String()))
	// The catalog row keeps the legacy DESIGN spelling (see the options preference
	// test); writing the canonical key must still resolve it.
	mock.ExpectQuery(`(?s)SELECT id FROM roles.*UPPER\(TRIM\(role_key\)\).*LIMIT 1`).
		WithArgs("Design", "Design").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(legacyRoleID.String()))
	mock.ExpectExec(`UPDATE user_roles SET deleted_at = NOW\(\), updated_at = NOW\(\) WHERE user_id = \$1`).
		WithArgs(userID.String()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM user_roles WHERE user_id = \$1 AND role_id = \$2 ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE`).
		WithArgs(userID.String(), legacyRoleID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(`INSERT INTO user_roles \(id, user_id, role_id\) VALUES \(\$1, \$2, \$3\)`).
		WithArgs(sqlmock.AnyArg(), userID.String(), legacyRoleID.String()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(3))
	mock.ExpectQuery(`SELECT module_id FROM resource_pool_profile_modules WHERE user_id = \$1 ORDER BY position ASC, module_id ASC`).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"module_id"}))
	mock.ExpectCommit()

	if _, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 2, ResourcePoolPeopleEditorPatch{
		RoleSet: true,
		RoleKey: &roleKey,
	}); err != nil {
		t.Fatalf("UpdatePerson() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
