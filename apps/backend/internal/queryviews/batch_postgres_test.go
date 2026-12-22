package queryviews

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func batchFixture(t testing.TB) (Store, []string) {
	t.Helper()
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if !strings.HasSuffix(name, "_test") {
		t.Fatal("refusing non-test database")
	}
	for _, path := range []string{"testdata/fixture.sql", "../../sql/migrations/add_query_view_management.sql", "../../sql/migrations/add_query_view_folder_scopes.sql"} {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(raw)).Error; e != nil {
			t.Fatal(e)
		}
	}
	owner, editor, reader, space, root, child := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec("INSERT INTO users(id) VALUES(?),(?),(?)", owner, editor, reader).Error)
	must(db.Exec("INSERT INTO spaces(id) VALUES(?)", space).Error)
	must(db.Exec(`INSERT INTO query_view_folders(id,space_id,name,scope,owner_id,read_user_ids,write_user_ids) VALUES(?,?,'root','personal',?,jsonb_build_array(?::text),jsonb_build_array(?::text))`, root, space, owner, reader, editor).Error)
	must(db.Exec(`INSERT INTO query_view_folders(id,space_id,parent_id,name,scope) VALUES(?,?,?,'child','personal')`, child, space, root).Error)
	ids := make([]string, 100)
	for i := range ids {
		ids[i] = uuid.NewString()
		must(db.Exec("INSERT INTO query_views(id,created_by) VALUES(?,?)", ids[i], owner).Error)
		must(db.Exec(`INSERT INTO query_view_settings(view_id,folder_id,settings,revision) VALUES(?,?,?,?)`, ids[i], child, `{"viewType":"fixed","itemIds":["item"],"columnNames":{"name":"标题"}}`, i+1).Error)
	}
	return Store{DB: db}, ids
}

func TestBatchSettingsPostgresMatchesSingleReads(t *testing.T) {
	store, ids := batchFixture(t)
	legacy := uuid.NewString()
	ids = append(ids, legacy)
	settings, folders, err := store.BatchSettings(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		before, err := store.Settings(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, settings[id]) {
			t.Fatalf("settings changed for %s", id)
		}
		if before.FolderID != "" {
			folder, err := store.Folder(context.Background(), before.FolderID)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(folder, folders[before.FolderID]) {
				t.Fatal("inherited ACL changed")
			}
		}
	}
	childID := settings[ids[0]].FolderID
	previous := folders[childID]
	reader, writer := previous.ReadUserIDs[0], previous.WriteUserIDs[0]
	if err := store.DB.Exec(`UPDATE query_view_folders SET read_user_ids='[]'::jsonb,write_user_ids='[]'::jsonb WHERE id=(SELECT parent_id FROM query_view_folders WHERE id=?)`, childID).Error; err != nil {
		t.Fatal(err)
	}
	_, refreshed, err := store.BatchSettings(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if CanReadFolder(Actor{ID: reader}, refreshed[childID]) || FolderViewPermissions(Actor{ID: writer}, refreshed[childID]).CanEdit {
		t.Fatal("revoked grants survived a subsequent batch read")
	}

}

// The same 100-view fixture measures real PostgreSQL reads before/after batching.
func BenchmarkViewSettingsReads(b *testing.B) {
	store, ids := batchFixture(b)
	var queries atomic.Int64
	store.DB.Callback().Row().After("gorm:row").Register("benchmark:count", func(*gorm.DB) { queries.Add(1) })
	for _, batch := range []bool{false, true} {
		name := "individual"
		if batch {
			name = "batch"
		}
		b.Run(name, func(b *testing.B) {
			queries.Store(0)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if batch {
					if _, _, err := store.BatchSettings(context.Background(), ids); err != nil {
						b.Fatal(err)
					}
				} else {
					for _, id := range ids {
						s, err := store.Settings(context.Background(), id)
						if err != nil {
							b.Fatal(err)
						}
						if _, err = store.Folder(context.Background(), s.FolderID); err != nil {
							b.Fatal(err)
						}
					}
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(queries.Load())/float64(b.N), "sql/op")
		})
	}
}
