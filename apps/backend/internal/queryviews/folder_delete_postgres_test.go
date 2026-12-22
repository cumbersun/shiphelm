package queryviews

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresFolderDeleteCascade(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	if err := db.Raw(`SELECT current_database()`).Scan(&database).Error; err != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("requires isolated *_test database", err)
	}
	for _, path := range []string{"testdata/fixture.sql", "../../sql/migrations/add_query_view_management.sql", "../../sql/migrations/add_query_view_folder_scopes.sql"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(data)).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ childOnly, personalFolder bool }{{}, {childOnly: true}, {childOnly: true, personalFolder: true}} {
		childOnly := tc.childOnly
		name := "root includes descendants"
		if childOnly {
			name = "child moves all views to parent and preserves navigation"
		}
		if tc.personalFolder {
			name = "personal " + name
		}
		t.Run(name, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			user, space := uuid.NewString(), uuid.NewString()
			root, child, sibling := uuid.NewString(), uuid.NewString(), uuid.NewString()
			views := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
			must(tx.Exec(`INSERT INTO users(id) VALUES(?)`, user).Error)
			must(tx.Exec(`INSERT INTO spaces(id) VALUES(?)`, space).Error)
			must(tx.Exec(`INSERT INTO query_view_folders(id,space_id,scope,name) VALUES(?,?,'space','根目录')`, root, space).Error)
			for i, folder := range []string{child, sibling} {
				must(tx.Exec(`INSERT INTO query_view_folders(id,space_id,scope,parent_id,name) VALUES(?,?,'space',?,?)`, folder, space, root, []string{"子目录", "兄弟目录"}[i]).Error)
			}
			if tc.personalFolder {
				must(tx.Exec(`UPDATE query_view_folders SET scope='personal',owner_id=? WHERE id IN ?`, user, []string{root, child, sibling}).Error)
			}
			for i, folder := range []string{root, child, sibling} {
				must(tx.Exec(`INSERT INTO query_views(id,name,scope,created_by) VALUES(?,'待删除视图','space',?)`, views[i], user).Error)
				must(tx.Exec(`INSERT INTO query_view_settings(view_id,folder_id) VALUES(?,?)`, views[i], folder).Error)
				must(tx.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name) VALUES(?,?,'快捷筛选')`, uuid.NewString(), views[i]).Error)
				must(tx.Exec(`INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES(?,'view',?),(?,'folder',?)`, user, views[i], user, folder).Error)
				must(tx.Exec(`INSERT INTO user_view_pins(user_id,view_id) VALUES(?,?)`, user, views[i]).Error)
			}
			personal, personalOwner := uuid.NewString(), uuid.NewString()
			must(tx.Exec(`INSERT INTO users(id) VALUES(?)`, personalOwner).Error)
			must(tx.Exec(`INSERT INTO query_views(id,name,scope,visibility,created_by,filter) VALUES(?,'个人视图','personal','custom',?,'{"logic":"or"}')`, personal, personalOwner).Error)
			must(tx.Exec(`INSERT INTO query_view_settings(view_id,folder_id,settings,revision) VALUES(?,?,jsonb_build_object('folderId',?::text,'description','保留配置'),7)`, personal, child, child).Error)
			must(tx.Exec(`INSERT INTO query_view_members(id,view_id,user_id,permission) VALUES(?,?,?,'write')`, uuid.NewString(), personal, user).Error)
			must(tx.Exec(`INSERT INTO view_spaces(view_id,space_id) VALUES(?,?)`, personal, space).Error)
			must(tx.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name) VALUES(?,?,'个人筛选')`, uuid.NewString(), personal).Error)
			must(tx.Exec(`INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES(?,'view',?)`, user, personal).Error)
			must(tx.Exec(`INSERT INTO user_view_pins(user_id,view_id) VALUES(?,?)`, user, personal).Error)
			id := root
			removed := views
			if childOnly {
				id, removed = child, views[1:2]
			}
			if childOnly {
				must(tx.Exec(`CREATE FUNCTION pg_temp.reject_child_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced child failure'; END $$`).Error)
				must(tx.Exec(`CREATE TRIGGER reject_child_delete BEFORE UPDATE ON query_view_folders FOR EACH ROW EXECUTE FUNCTION pg_temp.reject_child_delete()`).Error)
				err := (Store{DB: tx}).DeleteFolder(context.Background(), id, Actor{ID: user, Admin: true})
				if err == nil || !strings.Contains(err.Error(), "forced child failure") {
					t.Fatalf("expected child rollback, got %v", err)
				}
				var preserved int64
				must(tx.Raw(`SELECT count(*) FROM query_view_settings WHERE view_id IN ? AND folder_id=?`, []string{views[1], personal}, child).Scan(&preserved).Error)
				if preserved != 2 {
					t.Fatal("failed child deletion committed moved views")
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_favorites WHERE kind='folder' AND target_id=?`, child).Scan(&preserved).Error)
				if preserved != 1 {
					t.Fatal("failed child deletion removed folder favorite")
				}
				must(tx.Exec(`DROP TRIGGER reject_child_delete ON query_view_folders`).Error)
			}
			must((Store{DB: tx}).DeleteFolder(context.Background(), id, Actor{ID: user, Admin: true}))
			var n int64
			if childOnly {
				for _, query := range []string{
					`SELECT count(*) FROM query_views WHERE id=? AND deleted_at IS NULL`,
					`SELECT count(*) FROM query_view_quick_filters WHERE view_id=? AND deleted_at IS NULL`,
					`SELECT count(*) FROM query_view_favorites WHERE kind='view' AND target_id=?`,
					`SELECT count(*) FROM user_view_pins WHERE view_id=?`,
				} {
					for _, view := range append(views, personal) {
						must(tx.Raw(query, view).Scan(&n).Error)
						if n != 1 {
							t.Fatalf("child deletion changed view/navigation: %s", query)
						}
					}
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_settings WHERE view_id IN ? AND folder_id=? AND settings->>'folderId'=?`, []string{views[1], personal}, root, root).Scan(&n).Error)
				if n != 2 {
					t.Fatal("child views were not moved to parent in both folder representations")
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_settings WHERE (view_id=? AND revision=2) OR (view_id=? AND revision=8 AND settings->>'description'='保留配置')`, views[1], personal).Scan(&n).Error)
				if n != 2 {
					t.Fatal("moving views lost configuration or did not invalidate drafts")
				}
				must(tx.Raw(`SELECT count(*) FROM query_views WHERE id=? AND scope='personal' AND visibility='custom' AND filter='{"logic":"or"}'::jsonb`, personal).Scan(&n).Error)
				if n != 1 {
					t.Fatal("moving personal view changed its scope, visibility or filter")
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_members WHERE view_id=? AND permission='write' AND deleted_at IS NULL`, personal).Scan(&n).Error)
				if n != 1 {
					t.Fatal("moving personal view changed its ACL")
				}

				must(tx.Raw(`SELECT count(*) FROM query_view_folders WHERE id IN ? AND deleted_at IS NULL`, []string{root, sibling}).Scan(&n).Error)
				if n != 2 {
					t.Fatal("child deletion affected parent or sibling folder")
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_folders WHERE id=? AND deleted_at IS NOT NULL`, child).Scan(&n).Error)
				if n != 1 {
					t.Fatal("child folder was not deleted")
				}
				must(tx.Raw(`SELECT count(*) FROM query_view_favorites WHERE kind='folder' AND target_id=?`, child).Scan(&n).Error)
				if n != 0 {
					t.Fatal("deleted child folder remains favorited")
				}
				return
			}
			must(tx.Raw(`SELECT count(*) FROM query_views WHERE id IN ? AND deleted_at IS NULL`, removed).Scan(&n).Error)
			if n != 0 {
				t.Fatalf("folder deletion left %d active views", n)
			}
			must(tx.Raw(`SELECT count(*) FROM query_view_quick_filters WHERE view_id IN ? AND deleted_at IS NULL`, removed).Scan(&n).Error)
			if n != 0 {
				t.Fatal("quick filters were not deleted")
			}
			must(tx.Raw(`SELECT count(*) FROM query_view_favorites WHERE kind='view' AND target_id IN ?`, removed).Scan(&n).Error)
			if n != 0 {
				t.Fatal("deleted views remain favorited")
			}
			must(tx.Raw(`SELECT count(*) FROM user_view_pins WHERE view_id IN ?`, removed).Scan(&n).Error)
			if n != 0 {
				t.Fatal("deleted views remain pinned")
			}
			must(tx.Raw(`SELECT count(*) FROM query_view_favorites WHERE kind='folder' AND target_id IN (SELECT id FROM query_view_folders WHERE deleted_at IS NOT NULL)`).Scan(&n).Error)
			if n != 0 {
				t.Fatal("deleted folders remain favorited")
			}
			for _, query := range []string{
				`SELECT count(*) FROM query_views WHERE id=? AND scope='personal' AND visibility='custom' AND deleted_at IS NULL AND filter='{"logic":"or"}'::jsonb`,
				`SELECT count(*) FROM query_view_members WHERE view_id=? AND permission='write' AND deleted_at IS NULL`,
				`SELECT count(*) FROM view_spaces WHERE view_id=?`,
				`SELECT count(*) FROM query_view_quick_filters WHERE view_id=? AND deleted_at IS NULL`,
				`SELECT count(*) FROM query_view_favorites WHERE kind='view' AND target_id=?`,
				`SELECT count(*) FROM user_view_pins WHERE view_id=?`,
				`SELECT count(*) FROM query_view_settings WHERE view_id=? AND folder_id IS NULL AND settings->>'folderId'='' AND settings->>'description'='保留配置' AND revision=8`,
			} {
				must(tx.Raw(query, personal).Scan(&n).Error)
				if n != 1 {
					t.Fatalf("personal view or its configuration/navigation changed: %s", query)
				}
			}
		})
	}
	for _, tc := range []struct {
		name                                                                                    string
		personal, admin, owner, directoryManager, empty, rollback, forbidden, spaceWithPersonal bool
	}{
		{name: "folder access is required", forbidden: true},
		{name: "directory manager deletes contained space views", directoryManager: true},
		{name: "system administrator can delete space views", admin: true},
		{name: "system administrator cannot delete another creator's personal view", admin: true, personal: true, forbidden: true},
		{name: "personal creator can delete own view", personal: true, owner: true},
		{name: "empty folder can be deleted", directoryManager: true, empty: true},
		{name: "late failure rolls back views and navigation", admin: true, rollback: true},
		{name: "space folder retains own personal view", owner: true, directoryManager: true, spaceWithPersonal: true},
		{name: "late failure rolls back personal view detachment", admin: true, spaceWithPersonal: true, rollback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			owner, user, space, folder, view := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			if tc.owner {
				user = owner
			}
			must(tx.Exec(`INSERT INTO users(id) VALUES(?) ON CONFLICT DO NOTHING`, owner).Error)
			must(tx.Exec(`INSERT INTO users(id) VALUES(?) ON CONFLICT DO NOTHING`, user).Error)
			must(tx.Exec(`INSERT INTO spaces(id) VALUES(?)`, space).Error)
			must(tx.Exec(`INSERT INTO query_view_folders(id,space_id,scope,owner_id,name) VALUES(?,?,'personal',?,'权限测试')`, folder, space, user).Error)
			if !tc.personal {
				must(tx.Exec(`UPDATE query_view_folders SET scope='space' WHERE id=?`, folder).Error)
			}
			if !tc.empty {
				scope := "space"
				if tc.personal || tc.spaceWithPersonal {
					scope = "personal"
				}
				must(tx.Exec(`INSERT INTO query_views(id,name,scope,created_by) VALUES(?,'受保护视图',?,?)`, view, scope, owner).Error)
				must(tx.Exec(`INSERT INTO query_view_settings(view_id,folder_id) VALUES(?,?)`, view, folder).Error)
				must(tx.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name) VALUES(?,?,'快捷筛选')`, uuid.NewString(), view).Error)
				must(tx.Exec(`INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES(?,'view',?),(?,'folder',?)`, user, view, user, folder).Error)
				must(tx.Exec(`INSERT INTO user_view_pins(user_id,view_id) VALUES(?,?)`, user, view).Error)
			}
			if tc.rollback {
				must(tx.Exec(`CREATE FUNCTION pg_temp.reject_folder_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced folder failure'; END $$`).Error)
				must(tx.Exec(`CREATE TRIGGER reject_folder_delete BEFORE UPDATE ON query_view_folders FOR EACH ROW EXECUTE FUNCTION pg_temp.reject_folder_delete()`).Error)
			}
			actor := Actor{ID: user, Admin: tc.admin}
			if tc.directoryManager {
				actor.ManagedSpaces = []string{space}
			}
			err := (Store{DB: tx}).DeleteFolder(context.Background(), folder, actor)
			if tc.forbidden {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("expected permission denial, got %v", err)
				}
			} else if tc.rollback {
				if err == nil || !strings.Contains(err.Error(), "forced folder failure") {
					t.Fatalf("expected late failure, got %v", err)
				}
			} else {
				must(err)
			}
			var active int64
			must(tx.Raw(`SELECT count(*) FROM query_view_folders WHERE id=? AND deleted_at IS NULL`, folder).Scan(&active).Error)
			preserved := tc.forbidden || tc.rollback
			if (active == 1) != preserved {
				t.Fatal("folder state does not match atomic operation result")
			}
			if (preserved || tc.spaceWithPersonal) && !tc.empty {
				for _, query := range []string{
					`SELECT count(*) FROM query_views WHERE id=? AND deleted_at IS NULL`,
					`SELECT count(*) FROM query_view_quick_filters WHERE view_id=? AND deleted_at IS NULL`,
					`SELECT count(*) FROM query_view_favorites WHERE kind='view' AND target_id=?`,
					`SELECT count(*) FROM user_view_pins WHERE view_id=?`,
				} {
					must(tx.Raw(query, view).Scan(&active).Error)
					if active != 1 {
						t.Fatal("failed deletion changed view or navigation data")
					}
				}
				if preserved {
					must(tx.Raw(`SELECT count(*) FROM query_view_settings WHERE view_id=? AND folder_id=?`, view, folder).Scan(&active).Error)
				} else {
					must(tx.Raw(`SELECT count(*) FROM query_view_settings WHERE view_id=? AND folder_id IS NULL AND settings->>'folderId'='' AND revision=2`, view).Scan(&active).Error)
				}
				if active != 1 {
					t.Fatal("personal view placement did not match transaction outcome")
				}
			}
		})
	}
}
