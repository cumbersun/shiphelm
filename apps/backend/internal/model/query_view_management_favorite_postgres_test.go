package model

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/queryviews"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresCreateManagedViewFolderFavorites(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var database string
	must(db.Raw(`SELECT current_database()`).Scan(&database).Error)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	for _, path := range []string{"../queryviews/testdata/fixture.sql", "../../sql/migrations/add_query_view_management.sql", "../../sql/migrations/add_query_view_folder_scopes.sql"} {
		raw, err := os.ReadFile(path)
		must(err)
		must(db.Exec(string(raw)).Error)
	}
	ctx := context.Background()
	store := queryviews.Store{DB: db}
	creator, first, second, outsider, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO users VALUES(?),(?),(?),(?)`, creator, first, second, outsider).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, space).Error)
	actor := queryviews.Actor{ID: creator, Admin: true}
	root, err := store.CreateFolder(ctx, queryviews.Folder{SpaceID: space, Name: "新建收藏"}, actor)
	must(err)
	child, err := store.CreateFolder(ctx, queryviews.Folder{SpaceID: space, ParentID: root.ID, Name: "二级目录"}, actor)
	must(err)
	other, err := store.CreateFolder(ctx, queryviews.Folder{SpaceID: space, Name: "其他目录"}, actor)
	must(err)
	// A folder favorite applies for every subscriber, including someone other than the creator.
	must(store.SetFavorite(ctx, "folder", root.ID, true, queryviews.Actor{ID: first}))
	must(store.SetFavorite(ctx, "folder", child.ID, true, queryviews.Actor{ID: second}))
	must(store.SetFavorite(ctx, "folder", other.ID, true, queryviews.Actor{ID: outsider}))
	writer := NewQueryViewModel(sqlx.NewSqlConnFromDB(sqlDB)).(*defaultQueryViewModel)
	create := func(folder string) string {
		t.Helper()
		id, now := uuid.NewString(), time.Now().UTC()
		must(writer.CreateManagedWithMembers(ctx, &QueryView{Id: id, Name: "后续新建", Entity: "requirement", Scope: "space", Visibility: "all", Filter: "{}", GroupBy: "[]", Sort: "[]", Columns: "[]", CreatedBy: creator, CreatedAt: now, UpdatedAt: now}, nil, folder, "{}"))
		return id
	}
	count := func(user, view string) int64 {
		t.Helper()
		var n int64
		must(db.Raw(`SELECT count(*) FROM query_view_favorites WHERE user_id=? AND kind='view' AND target_id=?`, user, view).Scan(&n).Error)
		return n
	}
	rootView, childView := create(root.ID), create(child.ID)
	if count(first, rootView) != 1 || count(first, childView) != 1 || count(second, childView) != 1 {
		t.Fatal("new views did not receive all folder subscribers' favorites")
	}
	if count(second, rootView) != 0 || count(creator, childView) != 0 || count(outsider, childView) != 0 {
		t.Fatal("automatic favorites leaked to unrelated users or folders")
	}
	must(store.SetFavorite(ctx, "view", childView, false, queryviews.Actor{ID: first}))
	next := create(child.ID)
	if count(first, childView) != 0 || count(second, childView) != 1 || count(first, next) != 1 {
		t.Fatal("creating another view restored an individually removed favorite or changed another user")
	}
	catalog, err := store.Catalog(ctx, space, queryviews.Actor{ID: first, Admin: true})
	must(err)
	for _, favorite := range catalog.Favorites {
		if favorite.Kind == "view" && favorite.ID == childView {
			t.Fatal("catalog restored individually removed favorite")
		}
	}
	must(store.SetFavorite(ctx, "folder", child.ID, false, queryviews.Actor{ID: first}))
	later := create(child.ID)
	if count(first, later) != 0 || count(second, later) != 1 {
		t.Fatal("folder unsubscribe did not stop future automatic favorites")
	}
	if n := count(first, create("")); n != 0 {
		t.Fatal("unfiled view was automatically favorited")
	}
}
