/*
 * @file internal/queryviews/store_postgres_test.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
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

func TestPostgresOrganizationCopyAndRevision(t *testing.T) {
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

	must(db.Exec(string(migration)).Error)
	store := Store{DB: db}
	ctx := context.Background()
	user, other, space, business := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO users VALUES(?),(?)`, user, other).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, space).Error)
	must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'业务线','ACTIVE')`, business).Error)
	must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, space, business).Error)
	admin := Actor{ID: user, Admin: true}
	pmo := Actor{ID: other, Managed: []string{business}}
	root, e := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: business, Name: "平台"}, admin)
	must(e)
	child, e := store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: root.ID, Name: "迭代"}, pmo)
	must(e)
	if _, e = store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: root.ID, Name: "迭代"}, pmo); e == nil {
		t.Fatal("duplicate sibling accepted")
	}
	if _, e = store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: child.ID, Name: "三级"}, admin); e == nil {
		t.Fatal("third level accepted")
	}
	view := uuid.NewString()
	must(db.Exec(`INSERT INTO query_views(id,name,entity,scope,visibility,space_id,filter,group_by,sort,columns,page_size,created_by,created_at,updated_at) VALUES(?,'回归','requirement','space','custom',?,'{}','[]','[]','[]',20,?,now(),now())`, view, space, user).Error)
	must(db.Exec(`INSERT INTO query_view_members(id,view_id,user_id,permission) VALUES(?,?,?,'read')`, uuid.NewString(), view, other).Error)
	must(db.Exec(`INSERT INTO view_spaces(view_id,space_id) VALUES(?,?)`, view, space).Error)
	must(db.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name,combine_logic,filter,created_by) VALUES(?,?,'待处理','AND','{}',?)`, uuid.NewString(), view, user).Error)
	must(db.Exec(`INSERT INTO query_view_settings(view_id,settings,revision) VALUES(?, jsonb_build_object('sourceSpaceId',?::text),0)`, view, "cross-space").Error)
	settings, e := store.SaveSettings(ctx, view, space, Settings{FolderID: child.ID, ViewType: "fixed", ItemIDs: []string{"item-a"}, ColumnWidths: map[string]int{"name": 160}}, admin, true)
	must(e)
	if _, e = store.SaveSettings(ctx, view, space, Settings{FolderID: child.ID, ViewType: "fixed"}, admin, true); e != ErrConflict {
		t.Fatalf("stale write=%v", e)
	}
	must(store.SetFavorite(ctx, "folder", child.ID, true, admin))
	must(store.SetFavorite(ctx, "view", view, true, admin))
	copied, e := store.CopyFolder(ctx, child.ID, pmo)
	must(e)
	var copiedView string
	must(db.Raw(`SELECT view_id FROM query_view_settings WHERE folder_id=?`, copied.ID).Scan(&copiedView).Error)
	if copiedView != "" {
		t.Fatal("directory copy copied independently protected views")
	}
	privateFolder, e := store.CreateFolder(ctx, Folder{SpaceID: space, Scope: "personal", Name: "禁止写入"}, Actor{ID: other})
	must(e)
	var before int64
	must(db.Raw(`SELECT count(*) FROM query_views WHERE created_by=?`, user).Scan(&before).Error)
	if _, e = store.CopyView(ctx, view, "", privateFolder.ID, admin); !errors.Is(e, ErrForbidden) {
		t.Fatalf("explicit copy bypassed folder ACL: %v", e)
	}
	var after int64
	must(db.Raw(`SELECT count(*) FROM query_views WHERE created_by=?`, user).Scan(&after).Error)
	if before != after {
		t.Fatal("rejected copy persisted a view")
	}
	copiedView, e = store.CopyView(ctx, view, "", copied.ID, admin)
	must(e)
	clone, e := store.Settings(ctx, copiedView)
	must(e)
	if clone.SourceSpaceID != "cross-space" || clone.ViewType != "fixed" || len(clone.ItemIDs) != 1 || clone.ColumnWidths["name"] != 160 {
		t.Fatalf("lost settings: %+v", clone)
	}
	var count int64
	must(db.Raw(`SELECT count(*) FROM query_view_members WHERE view_id=? AND user_id=? AND permission='read'`, copiedView, other).Scan(&count).Error)
	if count != 1 {
		t.Fatal("lost ACL")
	}
	must(db.Raw(`SELECT count(*) FROM query_view_favorites WHERE target_id IN (?,?)`, copied.ID, copiedView).Scan(&count).Error)
	if count != 0 {
		t.Fatal("inherited favorites")
	}
	must(db.Raw(`SELECT count(*) FROM query_view_quick_filters WHERE view_id=?`, copiedView).Scan(&count).Error)
	if count != 1 {
		t.Fatal("lost quick filters")
	}
	failed := settings
	failed.Description = "should roll back"
	_, e = store.SaveSettingsWithMutation(ctx, view, space, failed, admin, true, func(tx *gorm.DB) error {
		if e := tx.Exec(`UPDATE query_views SET name='should roll back' WHERE id=?`, view).Error; e != nil {
			return e
		}
		return errors.New("simulated dependency failure")
	})
	if e == nil {
		t.Fatal("expected rollback")
	}
	unchanged, e := store.Settings(ctx, view)
	must(e)
	if unchanged.Revision != settings.Revision || unchanged.Description != "" {
		t.Fatal("settings committed after failure")
	}
	var unchangedName string
	must(db.Raw(`SELECT name FROM query_views WHERE id=?`, view).Scan(&unchangedName).Error)
	if unchangedName != "回归" {
		t.Fatal("view mutation did not roll back")
	}
	must(store.DeleteFolder(ctx, child.ID, pmo))
	must(db.Raw(`SELECT count(*) FROM query_views WHERE id=? AND deleted_at IS NULL`, view).Scan(&count).Error)
	if count != 1 {
		t.Fatal("child deletion removed its view")
	}
	must(store.DeleteFolder(ctx, root.ID, admin))
	must(db.Raw(`SELECT count(*) FROM query_views WHERE id IN (?,?) AND deleted_at IS NULL`, view, copiedView).Scan(&count).Error)
	if count != 0 {
		t.Fatal("root deletion retained descendant views")
	}
}
