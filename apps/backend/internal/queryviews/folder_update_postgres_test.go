package queryviews

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestFolderUpdatePostgres(t *testing.T) {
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
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	fixture, e := os.ReadFile("testdata/fixture.sql")
	must(e)
	must(db.Exec(string(fixture)).Error)
	migration, e := os.ReadFile("../../sql/migrations/add_query_view_management.sql")
	must(e)
	must(db.Exec(string(migration)).Error)
	scopeMigration, scopeErr := os.ReadFile("../../sql/migrations/add_query_view_folder_scopes.sql")
	must(scopeErr)
	must(db.Exec(string(scopeMigration)).Error)

	ctx := context.Background()
	store := Store{DB: db}
	space, otherSpace, user := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO spaces VALUES(?),(?)`, space, otherSpace).Error)
	must(db.Exec(`INSERT INTO users VALUES(?)`, user).Error)
	businesses := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	for _, b := range businesses {
		must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'业务线','ACTIVE')`, b).Error)
		must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, space, b).Error)
	}
	must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, otherSpace, businesses[0]).Error)
	admin := Actor{ID: user, Admin: true}
	root, e := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: businesses[0], Name: "来源"}, admin)
	must(e)
	target, e := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: businesses[1], Name: "目标"}, admin)
	must(e)
	foreign, e := store.CreateFolder(ctx, Folder{SpaceID: otherSpace, BusinessID: businesses[0], Name: "其他空间"}, admin)
	must(e)
	child, e := store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: root.ID, Name: "晨会"}, admin)
	must(e)
	view := uuid.NewString()
	must(db.Exec(`INSERT INTO query_views(id,name,space_id,created_by) VALUES(?,'归档视图',?,?)`, view, space, user).Error)
	must(db.Exec(`INSERT INTO query_view_settings(view_id,folder_id,settings,revision) VALUES(?,?,'{}',1)`, view, child.ID).Error)
	str := func(v string) *string { return &v }
	cases := []struct {
		name  string
		patch FolderUpdate
		actor Actor
	}{
		{"source permission", FolderUpdate{Name: "改名", ParentID: str(target.ID)}, Actor{ID: user, Managed: businesses[1:2]}},
		{"destination permission", FolderUpdate{Name: "改名", ParentID: str(target.ID)}, Actor{ID: user, Managed: businesses[:1]}},
		{"cross space", FolderUpdate{Name: "改名", ParentID: str(foreign.ID)}, admin},
		{"third level", FolderUpdate{Name: "改名", ParentID: str(child.ID)}, admin},
		{"level conversion", FolderUpdate{Name: "改名", ParentID: str("")}, admin},
		{"business mismatch", FolderUpdate{Name: "改名", ParentID: str(target.ID), BusinessID: str(businesses[0])}, admin},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, e := store.UpdateFolder(ctx, child.ID, c.patch, c.actor); e == nil {
				t.Fatal("invalid move accepted")
			}
			f, e := store.Folder(ctx, child.ID)
			must(e)
			if f.Name != child.Name || f.ParentID != root.ID || f.BusinessID != businesses[0] {
				t.Fatalf("partial mutation: %+v", f)
			}
		})
	}
	f, e := store.UpdateFolder(ctx, child.ID, FolderUpdate{Name: "  新晨会  ", ParentID: str(target.ID), BusinessID: str(businesses[1])}, Actor{ID: user, Managed: businesses[:2]})
	must(e)
	if f.Name != "新晨会" || f.ParentID != target.ID || f.BusinessID != businesses[1] {
		t.Fatalf("bad move: %+v", f)
	}
	settings, e := store.Settings(ctx, view)
	must(e)
	if settings.FolderID != child.ID || settings.Revision != 1 {
		t.Fatalf("lost archive/revision: %+v", settings)
	}
	_, e = store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: root.ID, Name: "新晨会"}, admin)
	must(e)
	if _, e = store.UpdateFolder(ctx, child.ID, FolderUpdate{Name: "新晨会", ParentID: str(root.ID)}, admin); e == nil {
		t.Fatal("duplicate name accepted")
	}
	f, e = store.Folder(ctx, child.ID)
	must(e)
	if f.ParentID != target.ID {
		t.Fatal("move failed to roll back")
	}
	if _, e = store.UpdateFolder(ctx, target.ID, FolderUpdate{Name: "目标", BusinessID: str(businesses[0])}, admin); e == nil {
		t.Fatal("duplicate business root accepted")
	}
	_, e = store.UpdateFolder(ctx, target.ID, FolderUpdate{Name: "新目录", BusinessID: str(businesses[2])}, admin)
	must(e)
	f, e = store.Folder(ctx, child.ID)
	must(e)
	if f.BusinessID != businesses[2] || f.ParentID != target.ID {
		t.Fatalf("stale descendant: %+v", f)
	}
	settings, e = store.Settings(ctx, view)
	must(e)
	if settings.Revision != 1 || settings.FolderID != child.ID {
		t.Fatalf("bad settings: %+v", settings)
	}
	must(store.RenameFolder(ctx, child.ID, "兼容改名", admin))
	f, e = store.Folder(ctx, child.ID)
	must(e)
	if f.BusinessID != businesses[2] || f.ParentID != target.ID {
		t.Fatal("legacy rename moved folder")
	}
}
