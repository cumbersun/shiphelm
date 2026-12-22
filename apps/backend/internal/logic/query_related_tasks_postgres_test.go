package logic

import (
	"context"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQueryRelatedTasksPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err = db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err = tx.Exec(`
CREATE TEMP TABLE projects(id text,space_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirements(id text,project_id text,deleted_at timestamptz,business_id text,lead_business_id text) ON COMMIT DROP;
CREATE TEMP TABLE bugs(id text,space_id text,primary_business_id text,deleted_at timestamptz,requirement_id text) ON COMMIT DROP;
CREATE TEMP TABLE space_business(space_id text,business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE work_items(id text,requirement_id text,work_item_type text,status text,assignee_user_id text,title text,estimate_days numeric,planned_end_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business(requirement_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE bug_business(bug_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE bug_work_items(bug_id text,work_item_id text) ON COMMIT DROP;
INSERT INTO projects SELECT id,CASE WHEN id='h' THEN 'other' ELSE 's' END,NULL FROM unnest(ARRAY['a','b','c','d','e','f','g','h','i']) id;
INSERT INTO requirements(id,project_id,deleted_at) SELECT id,id,CASE WHEN id='i' THEN now() ELSE NULL END FROM projects;
INSERT INTO bugs(id,space_id,primary_business_id,deleted_at) SELECT id,space_id,NULL,CASE WHEN id='i' THEN now() ELSE NULL END FROM projects;
INSERT INTO work_items(id,requirement_id,work_item_type,status,assignee_user_id,deleted_at) VALUES
('a1','a','requirement','completed','u1',NULL),('a2','a','requirement','pending','u2',NULL),
('b1','b','requirement','completed','u2',NULL),('b2','b','requirement','pending','u1',NULL),
('d1','d','requirement','completed','u1',now()),
('e1','e','requirement','completed','u1',NULL),('e2','e','requirement','completed','u1',NULL),
('f1','f','requirement','completed',NULL,NULL),
('g1','g','review','completed','u1',NULL),('g2','g','bug','completed','u1',NULL),
('h1','h','requirement','completed','u1',NULL),('i1','i','requirement','completed','u1',NULL);
INSERT INTO work_items(id,requirement_id,work_item_type,status,assignee_user_id,deleted_at)
SELECT 'bug-'||id,requirement_id,CASE WHEN work_item_type='requirement' THEN 'bug' ELSE 'review' END,status,assignee_user_id,deleted_at FROM work_items;
INSERT INTO bug_work_items SELECT requirement_id,id FROM work_items WHERE id LIKE 'bug-%';
INSERT INTO bug_work_items VALUES ('a','bug-a1');
-- A task without a binding does not belong to the BUG, even if requirement_id matches.
INSERT INTO work_items(id,requirement_id,work_item_type,status,assignee_user_id) VALUES ('orphan','c','bug','completed','u1');
UPDATE requirements SET business_id='allowed' WHERE id IN ('a','e');
UPDATE bugs SET primary_business_id='allowed' WHERE id IN ('a','e');
UPDATE work_items SET title='实施任务',estimate_days=2,planned_end_at='2026-10-23 10:00:00+08';
`).Error; err != nil {
		t.Fatal(err)
	}
	predicate := map[string]any{"logic": "and", "children": []any{
		map[string]any{"field": "status", "operator": "equals", "value": "completed"},
		map[string]any{"field": "assignee_user", "operator": "equals", "value": "u1"},
		map[string]any{"field": "estimate_days", "operator": "between", "value": []any{1, 3}},
		map[string]any{"field": "planned_end_at", "operator": "between", "value": []any{"2026-10-23", "2026-10-23"}},
	}}
	for _, entity := range []string{"requirement", "bug"} {
		resource, _ := getQueryResource(entity)
		key := "workflow_tasks"
		if entity == "bug" {
			key = "repair_tasks"
		}
		query := func(ctx context.Context, op string, spaces []string) []string {
			t.Helper()
			state := newQueryBuildState(resource)
			state.request = &QuerySearchRequest{SpaceIDs: spaces}
			var value any = predicate
			if strings.HasPrefix(op, "is_") {
				value = nil
			}
			where, args, err := NewSearchQueryLogic(ctx, &svc.ServiceContext{}).buildFilterSQL(&QueryFilterNode{Field: key, Operator: op, Value: value}, state)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err = tx.Raw("SELECT "+resource.Alias+".id FROM "+resource.Table+" "+resource.Alias+" WHERE "+where+" ORDER BY "+resource.Alias+".id", args...).Scan(&ids).Error; err != nil {
				t.Fatal(err)
			}
			return ids
		}
		for _, tc := range []struct{ op, want string }{{"any", "a,e,h"}, {"none", "b,c,d,f,g,i"}, {"all", "e,h"}, {"is_empty", "c,d,g,i"}, {"is_not_empty", "a,b,e,f,h"}} {
			if got := strings.Join(query(context.Background(), tc.op, nil), ","); got != tc.want {
				t.Errorf("%s/%s got %s want %s", entity, tc.op, got, tc.want)
			}
		}
		if got := strings.Join(query(context.Background(), "any", []string{"s"}), ","); got != "a,e" {
			t.Errorf("space %s: %s", entity, got)
		}
		if got := strings.Join(query(context.Background(), "all", []string{"other", "s"}), ","); got != "e,h" {
			t.Errorf("multi space %s: %s", entity, got)
		}
		allowed := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"allowed"}})
		if got := strings.Join(query(allowed, "any", nil), ","); got != "a,e" {
			t.Errorf("business ANY %s: %s", entity, got)
		}
		if got := strings.Join(query(allowed, "all", nil), ","); got != "e" {
			t.Errorf("business ALL %s: %s", entity, got)
		}
		denied := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
		for _, op := range []string{"any", "all", "is_not_empty", "none", "is_empty"} {
			want := 0
			if op == "none" || op == "is_empty" {
				want = 9
			}
			if got := query(denied, op, nil); len(got) != want {
				t.Errorf("denied %s/%s got %v", entity, op, got)
			}
		}
	}
	// Duplicate links do not multiply parent rows; unlinking removes membership.
	if err = tx.Exec("DELETE FROM bug_work_items WHERE bug_id='e'").Error; err != nil {
		t.Fatal(err)
	}
	resource, _ := getQueryResource("bug")
	where, args, err := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{}).buildFilterSQL(&QueryFilterNode{Field: "repair_tasks", Operator: "is_empty"}, newQueryBuildState(resource))
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = tx.Raw("SELECT count(*) FROM bugs b WHERE b.id='e' AND "+where, args...).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("unlink: count %d err %v", count, err)
	}
}
