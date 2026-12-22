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

func TestPostgresFolderChildBusiness(t *testing.T) {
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
	user, space, foreignSpace := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO users VALUES(?)`, user).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?),(?)`, space, foreignSpace).Error)
	root, child, target, inactive, foreign := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'父业务线','ACTIVE'),(?,'其他空间','ACTIVE')`, root, foreign).Error)
	must(db.Exec(`INSERT INTO business(id,name,status,parent_id) VALUES(?,'子业务线','ACTIVE',?),(?,'另一子业务线','ACTIVE',?),(?,'停用子业务线','INACTIVE',?)`, child, root, target, root, inactive, root).Error)
	must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?),(?,?)`, space, root, foreignSpace, foreign).Error)
	store, ctx, actor := Store{DB: db}, context.Background(), Actor{ID: user, Admin: true}
	catalog, err := store.Catalog(ctx, space, actor)
	must(err)
	found := false
	for _, b := range catalog.Businesses {
		if b.ID == child {
			found = true
		}
		if b.ID == inactive || b.ID == foreign {
			t.Fatal("unavailable business leaked into catalog")
		}
	}
	if !found {
		t.Fatal("catalog omitted active child business under current space")
	}
	folder, err := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: child, Name: "子业务线"}, actor)
	must(err)
	if folder.BusinessID != child || folder.ParentID != "" {
		t.Fatal("child business must still create a root folder")
	}
	updated, err := store.UpdateFolder(ctx, folder.ID, FolderUpdate{Name: "另一子业务线", BusinessID: &target}, actor)
	must(err)
	if updated.BusinessID != target {
		t.Fatal("editing failed to retain child business")
	}
	for _, id := range []string{inactive, foreign} {
		if _, err := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: id, Name: "无效"}, actor); err == nil {
			t.Fatal("invalid business accepted")
		}
	}
	if _, err := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: child, Name: "越权"}, Actor{ID: user}); err != ErrForbidden {
		t.Fatalf("ordinary user allowed: %v", err)
	}
	if _, err := store.UpdateFolder(ctx, folder.ID, FolderUpdate{Name: "停用项", BusinessID: &inactive}, actor); err == nil {
		t.Fatal("editing accepted inactive child business")
	}
	unchanged, err := store.Folder(ctx, folder.ID)
	must(err)
	if unchanged.BusinessID != target || unchanged.Name != updated.Name {
		t.Fatal("rejected edit partially changed folder")
	}
	must(db.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, root).Error)
	disabledCatalog, err := store.Catalog(ctx, space, actor)
	must(err)
	for _, b := range disabledCatalog.Businesses {
		if b.ID == root || b.ID == child || b.ID == target || b.ID == inactive {
			t.Fatal("inactive root or its children remained selectable")
		}
	}
	if _, err := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: root, Name: "已停用一级业务线"}, actor); err == nil {
		t.Fatal("inactive root accepted")
	}

	if _, err := store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: child, Name: "父级停用"}, actor); err == nil {
		t.Fatal("child of inactive parent accepted")
	}
	must(db.Exec(`UPDATE business SET status='ACTIVE' WHERE id=?`, root).Error)
	_, err = store.CreateFolder(ctx, Folder{SpaceID: space, BusinessID: child, Name: "PMO创建"}, Actor{ID: user, ManagedSpaces: []string{space}})
	must(err)

	t.Run("view_business_membership", func(t *testing.T) {
		groupID, grantID := uuid.NewString(), uuid.NewString()
		must(db.Exec(`INSERT INTO user_groups(id,space_id) VALUES(?,?)`, groupID, space).Error)
		must(db.Exec(`INSERT INTO user_group_members(id,user_group_id,user_id) VALUES(?,?,?)`, uuid.NewString(), groupID, user).Error)
		must(db.Exec(`INSERT INTO business_user_group_permissions(id,user_group_id,business_id) VALUES(?,?,?)`, grantID, groupID, root).Error)

		parentView, childView, siblingView := uuid.NewString(), uuid.NewString(), uuid.NewString()
		for _, pair := range [][2]string{{parentView, root}, {childView, child}, {siblingView, target}} {
			must(db.Exec(`INSERT INTO query_views(id) VALUES(?)`, pair[0]).Error)
			must(db.Exec(`INSERT INTO query_view_settings(view_id,settings)
				VALUES(?,jsonb_build_object('readBusinessIds',jsonb_build_array(?::text)))`, pair[0], pair[1]).Error)
		}
		checkRead := func(view string, want bool) {
			t.Helper()
			ids, err := store.ReadableBusinessViewIDs(ctx, user, view)
			if err != nil {
				t.Fatal(err)
			}
			if (len(ids) != 0) != want {
				t.Fatalf("readable view IDs = %v, want access %v to %s", ids, want, view)
			}
		}
		checkRead(parentView, true)
		checkRead(childView, true)
		checkRead(siblingView, true)
		must(db.Exec(`UPDATE business_user_group_permissions SET deleted_at=now() WHERE id=?`, grantID).Error)
		must(db.Exec(`INSERT INTO business_user_group_permissions(id,user_group_id,business_id) VALUES(?,?,?)`, uuid.NewString(), groupID, child).Error)
		checkRead(parentView, false)
		checkRead(childView, true)
		checkRead(siblingView, false)
	})
}
