package repo

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestProjectCollaborationIsolationAndEmptyRoles(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:collaboration-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, avatar_url TEXT)`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT NOT NULL, business_id TEXT NOT NULL, business_name_snapshot TEXT NOT NULL DEFAULT '', roles TEXT NOT NULL DEFAULT '[]', created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL, PRIMARY KEY(project_id,business_id))`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := NewProjectCollaborationRepository(db)
	ctx := context.Background()
	if err := r.AddBusiness(ctx, "p", "a", []CollaborationRole{{RoleKey: "PD", Users: []string{"u"}}, {RoleKey: "DEV"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.AddBusiness(ctx, "p", "b", []CollaborationRole{{RoleKey: "PD", Users: []string{"u"}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.ReplaceRole(ctx, "p", "a", "PD", nil); err != nil {
		t.Fatal(err)
	}
	// Re-selecting an existing business must not restore manually removed owners.
	if err := r.AddBusiness(ctx, "p", "a", []CollaborationRole{{RoleKey: "PD", Users: []string{"u"}}}); err != nil {
		t.Fatal(err)
	}
	lines, err := r.List(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || len(lines[0].Roles) != 2 || len(lines[0].Roles[0].Users) != 0 || len(lines[1].Roles[0].Users) != 1 {
		t.Fatalf("unexpected isolated groups: %#v", lines)
	}
	if err := r.DeleteRole(ctx, "p", "a", "DEV"); err != nil {
		t.Fatal(err)
	}
	lines, err = r.List(ctx, "p")
	if err != nil || len(lines[0].Roles) != 1 || len(lines[1].Roles) != 1 {
		t.Fatalf("role deletion was not isolated: %#v, %v", lines, err)
	}
	if err := r.DeleteBusiness(ctx, "p", "a"); err != nil {
		t.Fatal(err)
	}
	lines, err = r.List(ctx, "p")
	if err != nil || len(lines) != 1 || lines[0].BusinessID != "b" || len(lines[0].Roles[0].Users) != 1 {
		t.Fatalf("other business changed: %#v, %v", lines, err)
	}
	for i := 0; i < 2; i++ {
		if err := r.AddRoleMembers(ctx, "p", "b", "PD", []string{"v"}); err != nil {
			t.Fatal(err)
		}
	}
	lines, err = r.List(ctx, "p")
	if err != nil || len(lines[0].Roles[0].Users) != 2 {
		t.Fatalf("append lost or duplicated a member: %+v %v", lines, err)
	}
	if err := r.AddRoleMembers(ctx, "p", "a", "PD", nil); err != ErrCollaborationBusinessNotFound {
		t.Fatalf("removed business: %v", err)
	}

}

func TestProjectCollaborationLinkedWrites(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`CREATE TABLE project_business (project_id TEXT NOT NULL, business_id TEXT NOT NULL CHECK (business_id <> 'invalid'), created_at DATETIME NOT NULL, PRIMARY KEY(project_id,business_id))`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT NOT NULL, business_id TEXT NOT NULL, business_name_snapshot TEXT NOT NULL, roles TEXT NOT NULL, created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL, PRIMARY KEY(project_id,business_id))`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := NewProjectCollaborationRepository(db)
	if err := store.AddLinkedBusiness(ctx, "project", "manual", nil, "Manual"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddLinkedBusiness(ctx, "project", "invalid", nil, "Invalid"); err == nil {
		t.Fatal("expected link insertion failure")
	}
	check := func(table, business string, want int64) {
		t.Helper()
		var count int64
		err := db.Table(table).Where("project_id = ? AND business_id = ?", "project", business).Count(&count).Error
		if err != nil || count != want {
			t.Fatalf("%s %s: count=%d want=%d err=%v", table, business, count, want, err)
		}
	}
	for _, table := range []string{"project_business", "project_collaboration_businesses"} {
		check(table, "manual", 1)
		check(table, "invalid", 0)
	}
	if err := store.DeleteLinkedBusiness(ctx, "project", "manual"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"project_business", "project_collaboration_businesses"} {
		check(table, "manual", 0)
	}
}
