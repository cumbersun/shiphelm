package logic

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestBugSearchCallerSpacePostgres(t *testing.T) {
	dsn := os.Getenv("ISH_BUG_SPACE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated ish_bug_space_test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name != "ish_bug_space_test" {
		t.Fatal("isolated database required", err)
	}
	defer func() {
		if err := db.Exec(`DROP TABLE IF EXISTS bug_work_items,work_items,bug_business,requirements,requirement_business,business,space_business,bugs`).Error; err != nil {
			t.Error(err)
		}
	}()
	if err := db.AutoMigrate(&model.Bugs{}); err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{
		`ALTER TABLE bugs ALTER COLUMN watchers TYPE jsonb USING watchers::jsonb`,
		`CREATE TABLE bug_work_items(bug_id text,work_item_id text)`,
		`CREATE TABLE work_items(id text,assignee_user_id text,deleted_at timestamptz)`,
		`CREATE TABLE bug_business(bug_id text,business_id text)`,
		`CREATE TABLE requirements(id text,business_id text,deleted_at timestamptz)`,
		`CREATE TABLE requirement_business(requirement_id text,business_id text)`,
		`CREATE TABLE business(id text,name text,deleted_at timestamptz)`,
		`CREATE TABLE space_business(space_id text,business_id text,deleted_at timestamptz)`,
		`INSERT INTO business(id,name) VALUES('shared','Shared'),('foreign','Foreign')`,
		`INSERT INTO space_business(space_id,business_id) VALUES('space-a','shared'),('space-b','shared')`,
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	for i, fixture := range []struct{ space, business, creator, status string }{
		{"space-a", "shared", "other", "new"},
		{"space-b", "shared", "other", "new"},
		{"", "shared", "other", "new"}, // NULL 空间按既有业务线规则回退。
		{"space-a", "", "actor-1", "new"},
		{"space-b", "", "actor-1", "new"},
		{"space-a", "shared", "other", "closed"},
		{"", "foreign", "other", "new"},
		{"space-a", "foreign", "other", "new"},
	} {
		row := model.Bugs{Id: fmt.Sprintf("11111111-1111-4111-8111-%012d", i+1), BugNo: fmt.Sprintf("BUG-%d", i+1),
			Title: "synthetic space fixture", Status: fixture.status, Severity: "major", PrimaryBusinessId: fixture.business,
			CreatedBy: sql.NullString{String: fixture.creator, Valid: true}, SpaceId: sql.NullString{String: fixture.space, Valid: fixture.space != ""},
			CreatedAt: now.Add(time.Duration(i) * time.Second), UpdatedAt: now}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &svc.ServiceContext{DefaultDB: db, BusinessScopeRepo: repo.NewBusinessScopeRepo(db)}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(raw)), db)
	for _, tc := range []struct {
		name, space string
		want        []string
	}{
		{"page A excludes B despite shared business", "space-a", []string{"BUG-1", "BUG-3", "BUG-4"}},
		{"page B excludes A despite shared business", "space-b", []string{"BUG-2", "BUG-3", "BUG-5"}},
		{"Lark no space spans visible spaces", "", []string{"BUG-1", "BUG-2", "BUG-3", "BUG-4", "BUG-5"}},
		{"existing read guard rejects untrusted narrowing", "hidden", []string{"BUG-1", "BUG-2", "BUG-3", "BUG-4", "BUG-5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
				"authorized_space_ids": []string{"space-a", "space-b"}, "authorized_business_ids": []string{"shared"},
			})
			ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, tc.space)
			l := NewAgentMCPLogic(ctx, service)
			for _, mode := range []string{"paged", "legacy-unpaged", "summary"} {
				req := &types.AgentBugSearchRequest{OpenOnly: true, OrderBy: "created_at_asc", SummaryOnly: mode == "summary"}
				if mode == "paged" {
					req.Page, req.PageSize = 1, 2
				}
				var got []string
				for {
					response, err := l.SearchBugs(req)
					if err != nil {
						t.Fatalf("%s: %v", mode, err)
					}
					if response.Total != len(tc.want) || response.OpenCount != len(tc.want) {
						t.Fatalf("%s scope totals differ: %+v", mode, response)
					}
					for _, item := range response.Items {
						got = append(got, item.BugNo)
					}
					if response.HasMore == nil || !*response.HasMore {
						break
					}
					if req.Page > len(tc.want) {
						t.Fatal("pagination did not terminate")
					}
					req.Page++
				}
				if mode != "summary" && !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("%s: got %v, want %v", mode, got, tc.want)
				}
			}
		})
	}
}
