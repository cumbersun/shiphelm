package repo

import (
	"context"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func TestWorkbenchConfiguredSpaceExclusionCoversTaskAndBugOrigins(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost user=test dbname=test", PreferSimpleProtocol: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	scoped := NewWorkbenchBoardRepository(db, "configured-space").(*workbenchBoardRepository)
	for name, query := range map[string]*gorm.DB{"task": scoped.boardItemsQuery(context.Background(), "user", time.Now()), "bug": scoped.boardBugsQuery(context.Background(), "user", time.Now())} {
		stmt := query.Find(&[]WorkbenchBoardRow{}).Statement
		sql := stmt.SQL.String()
		if !strings.Contains(sql, "b.space_id") || !strings.Contains(sql, "NOT IN") {
			t.Fatalf("%s missing canonical space exclusion: %s", name, sql)
		}
		found := false
		for _, v := range stmt.Vars {
			if v == "configured-space" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s missing excluded ID", name)
		}
	}
}
