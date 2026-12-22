package queryviews

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestPMOMaintainsSpaceRoot(t *testing.T) {
	if !CanMaintainFolder(Actor{ID: "pmo", Managed: []string{"business"}}, Folder{BusinessID: "business"}) {
		t.Fatal("space PMO must retain maintenance of existing space folders")
	}
}

func TestPersonalFolderPermissions(t *testing.T) {
	f := Folder{Scope: "personal", OwnerID: "owner", ReadUserIDs: []string{"reader"}, WriteUserIDs: []string{"editor"}}
	for _, tc := range []struct {
		id                          string
		admin, read, edit, maintain bool
	}{
		{"owner", false, true, true, true}, {"reader", false, true, false, false}, {"editor", false, true, true, false},
		{"stranger", false, false, false, false}, {"admin", true, false, false, false},
	} {
		a := Actor{ID: tc.id, Admin: tc.admin, Managed: []string{"business"}}
		p := FolderViewPermissions(a, f)
		if CanReadFolder(a, f) != tc.read || p.CanEdit != tc.edit || CanMaintainFolder(a, f) != tc.maintain || p.CanChangeVisibility {
			t.Fatalf("%s: %+v", tc.id, p)
		}
	}
	if !CanMaintainFolder(Actor{ID: "a", ManagedSpaces: []string{"space"}}, Folder{SpaceID: "space"}) {
		t.Fatal("space admin blocked")
	}
	if CanMaintainFolder(Actor{ID: "a", ManagedSpaces: []string{"other"}}, Folder{SpaceID: "space"}) {
		t.Fatal("foreign space admin allowed")
	}
}

func TestPersonalFolderPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"testdata/fixture.sql", "../../sql/migrations/add_query_view_management.sql"} {
		raw, e := os.ReadFile(path)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	legacySpace, legacyBusiness, legacyFolder := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, legacySpace).Error)
	must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'历史业务线','ACTIVE')`, legacyBusiness).Error)
	must(db.Exec(`INSERT INTO query_view_folders(id,space_id,business_id,name) VALUES(?,?,?,'历史目录')`, legacyFolder, legacySpace, legacyBusiness).Error)
	for i := 0; i < 2; i++ {
		raw, e := os.ReadFile("../../sql/migrations/add_query_view_folder_scopes.sql")
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	legacy, e := (Store{DB: db}).Folder(context.Background(), legacyFolder)
	must(e)
	if legacy.Scope != "space" || legacy.ID != legacyFolder || legacy.BusinessID != legacyBusiness || legacy.OwnerID != "" {
		t.Fatalf("migration changed historical placement: %+v", legacy)
	}
	owner, reader, editor, stranger, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() { db.Exec(`UPDATE query_view_folders SET deleted_at=now() WHERE space_id=?`, space) })
	must(db.Exec(`INSERT INTO users VALUES(?),(?),(?),(?)`, owner, reader, editor, stranger).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, space).Error)
	store := Store{DB: db}
	ctx := context.Background()
	a := Actor{ID: owner}
	root, e := store.CreateFolder(ctx, Folder{SpaceID: space, Name: "私人目录", Scope: "personal", OwnerID: stranger, ReadUserIDs: []string{reader}, WriteUserIDs: []string{editor}}, a)
	must(e)
	if root.OwnerID != owner {
		t.Fatal("owner spoofed")
	}
	child, e := store.CreateFolder(ctx, Folder{SpaceID: space, Name: "子目录", ParentID: root.ID, Scope: "space", ReadUserIDs: []string{stranger}}, a)
	must(e)
	if child.Scope != "personal" || child.OwnerID != owner || !CanReadFolder(Actor{ID: reader}, child) || CanReadFolder(Actor{ID: stranger}, child) {
		t.Fatalf("inheritance: %+v", child)
	}
	for _, f := range []Folder{{SpaceID: space, Name: "空间越权"}, {SpaceID: space, Name: "三级", ParentID: child.ID, Scope: "personal"}} {
		if _, e = store.CreateFolder(ctx, f, a); e == nil {
			t.Fatal("invalid create accepted")
		}
	}
	if _, e = store.CreateFolder(ctx, Folder{SpaceID: space, Name: "越权子目录", ParentID: root.ID, Scope: "personal"}, Actor{ID: editor}); !errors.Is(e, ErrForbidden) {
		t.Fatalf("editor creates folder: %v", e)
	}
	// Same names in different personal owners are independent, but siblings remain unique.
	_, e = store.CreateFolder(ctx, Folder{SpaceID: space, Name: root.Name, Scope: "personal"}, Actor{ID: stranger})
	must(e)
	if _, e = store.CreateFolder(ctx, Folder{SpaceID: space, Name: root.Name, Scope: "personal"}, a); e == nil {
		t.Fatal("duplicate root accepted")
	}
	noUsers := []string{}
	if _, e = store.UpdateFolder(ctx, child.ID, FolderUpdate{Name: child.Name, ReadUserIDs: &noUsers}, a); e == nil {
		t.Fatal("child ACL override accepted")
	}
	_, e = store.UpdateFolder(ctx, root.ID, FolderUpdate{Name: root.Name, ReadUserIDs: &noUsers, WriteUserIDs: &noUsers}, a)
	must(e)
	child, e = store.Folder(ctx, child.ID)
	must(e)
	if CanReadFolder(Actor{ID: reader}, child) || FolderViewPermissions(Actor{ID: editor}, child).CanEdit {
		t.Fatal("revocation did not reach child")
	}
	catalog, e := store.Catalog(ctx, space, Actor{ID: reader})
	must(e)
	if len(catalog.Folders) != 0 {
		t.Fatalf("private names leaked: %+v", catalog.Folders)
	}
	spaceRoot, e := store.CreateFolder(ctx, Folder{SpaceID: space, Name: "空间目录"}, Actor{ID: editor, ManagedSpaces: []string{space}})
	must(e)
	view := uuid.NewString()
	must(db.Exec(`INSERT INTO query_views(id,created_by) VALUES(?,?)`, view, owner).Error)
	must(writeSettings(db, view, Settings{FolderID: child.ID, ViewType: "condition"}))
	settings, e := store.Settings(ctx, view)
	must(e)
	settings.FolderID = spaceRoot.ID
	settings.Ownership = "personal"
	moved, e := store.SaveSettings(ctx, view, space, settings, a, true)
	must(e)
	if moved.Ownership != "personal" {
		t.Fatal("moving a view changed its ownership")
	}
}
