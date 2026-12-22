package migrations

import (
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestProjectCollaborationMigrationConstraints(t *testing.T) {
	data, err := os.ReadFile("20261109_project_collaboration_members.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open("file:collaboration-migration?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE projects (id UUID PRIMARY KEY)`, `CREATE TABLE business (id UUID PRIMARY KEY, name TEXT)`, `CREATE TABLE users (id UUID PRIMARY KEY)`,
		`INSERT INTO projects VALUES ('p')`, `INSERT INTO business VALUES ('a','业务线 A'), ('b','业务线 B')`, `INSERT INTO users VALUES ('u')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	migration := strings.ReplaceAll(string(data), "DEFAULT now()", "DEFAULT CURRENT_TIMESTAMP")
	migration = strings.ReplaceAll(migration, "'[]'::jsonb", "'[]'")
	migration = strings.ReplaceAll(migration, "jsonb_typeof(roles)", "json_type(roles)")
	migration = strings.ReplaceAll(migration, "ALTER TABLE project_collaboration_businesses\n    ADD COLUMN IF NOT EXISTS business_name_snapshot TEXT NOT NULL DEFAULT '';", "")
	for i := 0; i < 2; i++ {
		if err := db.Exec(migration).Error; err != nil {
			t.Fatalf("migration run %d: %v", i+1, err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO project_collaboration_businesses(project_id,business_id,roles) VALUES ('p','a','[{"roleKey":"PD","users":["u"]}]'), ('p','b','[]')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO project_collaboration_businesses(project_id,business_id) VALUES ('p','a')`).Error; err == nil {
		t.Fatal("duplicate business accepted")
	}
	if err := db.Exec(`INSERT INTO project_collaboration_businesses(project_id,business_id,roles) VALUES ('p','missing','{}')`).Error; err == nil {
		t.Fatal("invalid business or non-array roles accepted")
	}
	if err := db.Exec(`DELETE FROM project_collaboration_businesses WHERE project_id='p' AND business_id='a'`).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("project_collaboration_businesses").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("deletion affected other business: count=%d err=%v", count, err)
	}
}
