package repo

import (
	"context"
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestGroupBusinessScopeInheritsUntilBindingsAreReplaced(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	if err := db.Exec(`INSERT INTO business (id, status, parent_id, deleted_at) VALUES
		('inactive-child', 'INACTIVE', 'P', NULL),
		('deleted-child', 'ACTIVE', 'P', CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO user_group_members (user_group_id, user_id) VALUES ('g1', 'user-1')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO business_user_group_permissions (id, user_group_id, business_id) VALUES ('bind-p', 'g1', 'P')`).Error; err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	scope := NewBusinessScopeRepo(db)
	requireScope := func(want []string) {
		t.Helper()
		ids, err := scope.GetBusinessIDsByUserID(ctx, "user-1")
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Fatalf("authorized ids = %v, want %v", ids, want)
		}
	}
	requireScope([]string{"C1", "C2", "P"})

	err := NewBusinessUserGroupPermissionRepository(db).ReplaceBindings(ctx, nil, "g1", []UserGroupBusinessBinding{
		{BusinessID: "C1"},
	}, "editor-1")
	if err != nil {
		t.Fatal(err)
	}
	requireScope([]string{"C1"})
}

func TestReplaceBindingsRemovesExpandingParentGrant(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	if err := db.Exec(`INSERT INTO business_user_group_permissions
		(id, user_group_id, business_id, permission_group_id, granted_by, created_at, updated_at) VALUES
		('bind-p', 'g1', 'P', 'pg-1', 'granter-1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewBusinessUserGroupPermissionRepository(db)

	err := repository.ReplaceBindings(context.Background(), nil, "g1", []UserGroupBusinessBinding{
		{BusinessID: "C1", PermissionGroupID: "pg-1"},
		{BusinessID: "C2", PermissionGroupID: "pg-1"},
	}, "editor-1")
	if err != nil {
		t.Fatal(err)
	}

	var parentActive int64
	if err := db.Raw(`SELECT COUNT(*) FROM business_user_group_permissions
		WHERE id = 'bind-p' AND deleted_at IS NULL`).Scan(&parentActive).Error; err != nil {
		t.Fatal(err)
	}
	if parentActive != 0 {
		t.Fatal("parent grant omitted from replacement must be soft deleted")
	}
	for _, businessID := range []string{"C1", "C2"} {
		var count int64
		if err := db.Raw(`SELECT COUNT(*) FROM business_user_group_permissions
			WHERE user_group_id = 'g1' AND business_id = ? AND deleted_at IS NULL`, businessID).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("child binding %s = %d, want 1", businessID, count)
		}
	}
}

func TestReplaceBindingsClearsExpandingParentGrant(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	if err := db.Exec(`INSERT INTO business_user_group_permissions
		(id, user_group_id, business_id, created_at, updated_at) VALUES
		('bind-p', 'g1', 'P', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewBusinessUserGroupPermissionRepository(db).ReplaceBindings(context.Background(), nil, "g1", nil, "editor-1"); err != nil {
		t.Fatal(err)
	}
	var active int64
	if err := db.Raw(`SELECT COUNT(*) FROM business_user_group_permissions
		WHERE user_group_id = 'g1' AND deleted_at IS NULL`).Scan(&active).Error; err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("active bindings after clearing = %d, want 0", active)
	}
}

func TestReplaceBindingsStillRemovesLeafGrant(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	if err := db.Exec(`INSERT INTO business_user_group_permissions
		(id, user_group_id, business_id, created_at, updated_at) VALUES
		('bind-c1', 'g1', 'C1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		('bind-l', 'g1', 'L', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewBusinessUserGroupPermissionRepository(db)

	err := repository.ReplaceBindings(context.Background(), nil, "g1", []UserGroupBusinessBinding{
		{BusinessID: "L"},
	}, "editor-1")
	if err != nil {
		t.Fatal(err)
	}

	var childActive int64
	if err := db.Raw(`SELECT COUNT(*) FROM business_user_group_permissions
		WHERE id = 'bind-c1' AND deleted_at IS NULL`).Scan(&childActive).Error; err != nil {
		t.Fatal(err)
	}
	if childActive != 0 {
		t.Fatal("leaf child grant should still be removable")
	}
	var leafActive int64
	if err := db.Raw(`SELECT COUNT(*) FROM business_user_group_permissions
		WHERE id = 'bind-l' AND deleted_at IS NULL`).Scan(&leafActive).Error; err != nil {
		t.Fatal(err)
	}
	if leafActive != 1 {
		t.Fatal("remaining leaf grant should stay")
	}
}

func TestCountActiveLeafBusinessesInSpace(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	if err := db.Exec(`INSERT INTO space_business (space_id, business_id) VALUES ('space-1', 'P'), ('space-1', 'C1'), ('space-1', 'C2'), ('space-1', 'L')`).Error; err != nil {
		t.Fatal(err)
	}
	repository := NewBusinessUserGroupPermissionRepository(db)

	leaves, err := repository.CountActiveLeafBusinessesInSpace(context.Background(), nil, "space-1", []string{"C1", "L"})
	if err != nil {
		t.Fatal(err)
	}
	if leaves != 2 {
		t.Fatalf("leaf count = %d, want 2", leaves)
	}
	parents, err := repository.CountActiveLeafBusinessesInSpace(context.Background(), nil, "space-1", []string{"P", "C1"})
	if err != nil {
		t.Fatal(err)
	}
	if parents != 1 {
		t.Fatalf("parent plus child count = %d, want 1", parents)
	}
}

func openGroupLeafDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE business (id TEXT PRIMARY KEY, name TEXT, status TEXT, parent_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE user_group_members (user_group_id TEXT, user_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE business_user_group_permissions (
			id TEXT PRIMARY KEY, user_group_id TEXT, business_id TEXT, permission_group_id TEXT,
			granted_by TEXT, granted_at DATETIME, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE space_business (space_id TEXT, business_id TEXT, deleted_at DATETIME)`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func seedGroupLeafBusinesses(t *testing.T, db *gorm.DB) {
	t.Helper()
	err := db.Exec(`INSERT INTO business (id, name, status, parent_id) VALUES
		('P', '交易', 'ACTIVE', NULL),
		('C1', '现货', 'ACTIVE', 'P'),
		('C2', '合约', 'ACTIVE', 'P'),
		('L', '钱包', 'ACTIVE', NULL)`).Error
	if err != nil {
		t.Fatal(err)
	}
}
