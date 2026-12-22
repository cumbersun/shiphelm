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

func TestPostgresFolderFavoriteBatch(t *testing.T) {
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
	for _, path := range []string{"testdata/fixture.sql", "../../sql/migrations/add_query_view_management.sql", "../../sql/migrations/add_query_view_folder_scopes.sql"} {
		data, err := os.ReadFile(path)
		must(err)
		must(db.Exec(string(data)).Error)
	}
	user, other, space := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO users VALUES(?),(?)`, user, other).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, space).Error)
	actor := Actor{ID: user, Admin: true}
	store, ctx := Store{DB: db}, context.Background()
	root, err := store.CreateFolder(ctx, Folder{SpaceID: space, Name: "收藏测试"}, actor)
	must(err)
	child, err := store.CreateFolder(ctx, Folder{SpaceID: space, ParentID: root.ID, Name: "子目录"}, actor)
	must(err)
	view, sibling, outside := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{view, sibling, outside} {
		must(db.Exec(`INSERT INTO query_views(id,name,created_by) VALUES(?,'视图',?)`, id, user).Error)
	}
	must(db.Exec(`INSERT INTO query_view_settings(view_id,folder_id) VALUES(?,?),(?,?)`, view, child.ID, sibling, root.ID).Error)

	count := func(userID string, ids ...string) int64 {
		t.Helper()
		var n int64
		must(db.Raw(`SELECT count(*) FROM query_view_favorites WHERE user_id=? AND target_id IN ?`, userID, ids).Scan(&n).Error)
		return n
	}
	must(store.SetFavorite(ctx, "folder", root.ID, true, actor))
	if n := count(user, root.ID, child.ID, view, sibling); n != 4 {
		t.Fatalf("folder favorite did not persist descendants: got %d, want 4", n)
	}
	must(store.SetFavorite(ctx, "folder", root.ID, true, actor))
	must(store.SetFavorite(ctx, "view", view, false, actor))
	if count(user, view) != 0 || count(user, root.ID, child.ID, sibling) != 3 {
		t.Fatal("individual view unfavorite changed siblings or parents")
	}
	catalog, err := store.Catalog(ctx, space, actor)
	must(err)
	for _, favorite := range catalog.Favorites {
		if favorite.ID == view {
			t.Fatal("catalog restored independently removed favorite")
		}
	}
	must(store.SetFavorite(ctx, "folder", child.ID, false, actor))
	if count(user, child.ID, view) != 0 || count(user, root.ID, sibling) != 2 {
		t.Fatal("child unfavorite affected unrelated descendants or parent")
	}
	must(store.SetFavorite(ctx, "view", outside, true, actor))
	must(store.SetFavorite(ctx, "view", view, true, Actor{ID: other}))
	must(store.SetFavorite(ctx, "folder", root.ID, true, actor))
	if count(user, root.ID, child.ID, view, sibling) != 4 {
		t.Fatal("re-favorite did not include all current descendants")
	}
	must(store.SetFavorite(ctx, "folder", root.ID, false, actor))
	if count(user, root.ID, child.ID, view, sibling) != 0 {
		t.Fatal("folder unfavorite did not remove descendant favorites")
	}
	if count(user, outside) != 1 || count(other, view) != 1 {
		t.Fatal("folder mutation affected another tree or user")
	}
	must(store.SetFavorite(ctx, "folder", root.ID, false, actor))
	// Legacy folder-only records are expanded once without changing the schema.
	must(db.Exec(`INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES(?,'folder',?)`, user, root.ID).Error)
	backfill, err := os.ReadFile("../../sql/migrations/backfill_query_view_folder_favorites.sql")
	must(err)
	must(db.Exec(string(backfill)).Error)
	must(db.Exec(string(backfill)).Error)
	if count(user, root.ID, child.ID, view, sibling) != 4 {
		t.Fatal("legacy backfill lost inherited favorites")
	}
	lateView := uuid.NewString()
	must(db.Exec(`INSERT INTO query_views(id,name,created_by) VALUES(?,'后续新建',?)`, lateView, user).Error)
	must(db.Exec(`INSERT INTO query_view_settings(view_id,folder_id) VALUES(?,?)`, lateView, child.ID).Error)
	if count(user, lateView) != 0 {
		t.Fatal("new content was implicitly favorited")
	}
	must(store.SetFavorite(ctx, "folder", root.ID, true, actor))
	if count(user, lateView) != 1 {
		t.Fatal("batch re-favorite omitted current content")
	}
}
