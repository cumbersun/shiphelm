package logic

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQueryRelatedNodesPostgres(t *testing.T) {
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
CREATE TEMP TABLE requirements(id text,project_id text,business_id text,lead_business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business(requirement_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE requirement_nodes(id text,requirement_id text,title text,node_code text,status text,assignee_user_id text,planned_start_at timestamptz,planned_end_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE work_items(id text,requirement_id text,requirement_node_id text,work_item_type text,assignee_user_id text,planned_start_at timestamptz,planned_end_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE users(id uuid,deleted_at timestamptz) ON COMMIT DROP;
INSERT INTO projects SELECT id,CASE WHEN id='k' THEN 'other' ELSE 's' END,NULL FROM unnest(ARRAY['a','b','c','d','e','f','g','h','i','j','k','m','n']) id;
INSERT INTO requirements SELECT id,id,CASE WHEN id IN ('a','g','i') THEN 'allowed' END,NULL,CASE WHEN id='j' THEN now() END FROM projects;
INSERT INTO requirement_nodes(id,requirement_id,title,node_code,status,assignee_user_id,deleted_at)
SELECT id||'1',id,'开发','DEV',CASE WHEN id='g' THEN 'skipped' WHEN id='h' THEN 'terminated' WHEN id='i' THEN 'done' ELSE 'active' END,'00000000-0000-0000-0000-000000000003',CASE WHEN id='d' THEN now() END FROM projects WHERE id<>'c';
INSERT INTO requirement_nodes(id,requirement_id,title,node_code,status) VALUES ('b2','b','测试','TEST','done');
-- Raw node dates must never substitute for missing/aggregated task dates.
UPDATE requirement_nodes SET planned_start_at='2026-09-01 10:00+08',planned_end_at='2026-09-30 10:00+08';
INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000001',NULL),('00000000-0000-0000-0000-000000000002',NULL),('00000000-0000-0000-0000-000000000003',now());
INSERT INTO work_items VALUES
('a1','a','a1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-02 10:00+08',NULL),
('a2','a','a1','review','00000000-0000-0000-0000-000000000002','2026-08-20 10:00+08','2026-08-21 10:00+08',NULL),
('b1','b','b1','requirement','00000000-0000-0000-0000-000000000002','2026-08-01 10:00+08','2026-08-02 10:00+08',NULL),
('b2','b','b2','requirement','00000000-0000-0000-0000-000000000001','2026-08-20 10:00+08','2026-08-21 10:00+08',NULL),
('d1','d','d1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('e-deleted','e','e1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',now()),
('f1','f','f1','requirement',NULL,'2026-08-03 10:00+08',NULL,NULL),
('g1','g','g1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('h1','h','h1','bug','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('i1','i','i1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('i-duplicate','i','i1','requirement','00000000-0000-0000-0000-000000000001',NULL,NULL,NULL),
('i-deleted-user','i','i1','requirement','00000000-0000-0000-0000-000000000003','2026-08-10 10:00+08','2026-08-30 10:00+08',NULL),
('j1','j','j1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('k1','k','k1','requirement','00000000-0000-0000-0000-000000000001','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL),
('m-wrong-owner','a','m1','requirement','00000000-0000-0000-0000-000000000001','2026-01-01 10:00+08','2026-12-31 10:00+08',NULL),
('n-missing-user','n','n1','review','00000000-0000-0000-0000-000000000099','2026-08-01 10:00+08','2026-08-21 10:00+08',NULL);
`).Error; err != nil {
		t.Fatal(err)
	}
	leaf := func(field, op string, value any) any {
		return map[string]any{"field": field, "operator": op, "value": value}
	}
	group := func(logic string, children ...any) any { return map[string]any{"logic": logic, "children": children} }
	u1, u2 := "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	predicate := group("and", leaf("title", "equals", "开发"), leaf("schedule_users", "equals", u1), leaf("schedule_end_at", "gte", "2026-08-20"))
	resource, _ := getQueryResource("requirement")
	query := func(ctx context.Context, node QueryFilterNode, spaces []string) []string {
		t.Helper()
		state := newQueryBuildState(resource)
		state.request = &QuerySearchRequest{SpaceIDs: spaces}
		if err := NewSearchQueryLogic(ctx, &svc.ServiceContext{}).validateRequestKeys(&QuerySearchRequest{Filter: node}, state); err != nil {
			t.Fatal(err)
		}
		sql, args, err := NewSearchQueryLogic(ctx, &svc.ServiceContext{}).buildFilterSQL(&node, state)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		if err = tx.Raw("SELECT r.id FROM requirements r WHERE "+sql+" ORDER BY r.id", args...).Scan(&ids).Error; err != nil {
			t.Fatal(err)
		}
		return ids
	}
	check := func(op string, value any, want string) {
		t.Helper()
		node := QueryFilterNode{Field: "related_nodes", Operator: op, Value: value}
		if got := strings.Join(query(context.Background(), node, nil), ","); got != want {
			t.Errorf("%s %#v got %s want %s", op, value, got, want)
		}
		raw, _ := json.Marshal(node)
		var reopened QueryFilterNode
		if err := json.Unmarshal(raw, &reopened); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(query(context.Background(), node, nil), query(context.Background(), reopened, nil)) {
			t.Fatal("saved node predicate changed")
		}
	}
	check("any", predicate, "a,g,h,i,k")
	check("all", predicate, "a,g,h,i,k")
	check("none", predicate, "b,c,d,e,f,j,m,n")
	check("is_empty", nil, "c,d,j")
	check("is_not_empty", nil, "a,b,e,f,g,h,i,k,m,n")
	check("any", leaf("schedule_end_at", "is_empty", nil), "e,f,m")
	check("all", leaf("schedule_end_at", "is_empty", nil), "e,f,m")
	check("any", leaf("schedule_start_at", "is_empty", nil), "e,m")
	check("any", leaf("schedule_end_at", "lte", "2026-08-21"), "a,b,g,h,k,n")
	check("any", leaf("schedule_users", "contains_all", []any{u1, u2}), "a")
	check("any", leaf("schedule_users", "set_equals", []any{u1, u1}), "b,g,h,i,k")
	check("any", leaf("schedule_users", "is_empty", nil), "e,f,m,n")
	check("any", leaf("schedule_users", "is_not_empty", nil), "a,b,g,h,i,k")
	check("any", leaf("schedule_users", "not_equals", u1), "b,e,f,m,n")
	check("any", leaf("schedule_users", "in", []any{u2}), "a,b")
	check("any", leaf("schedule_users", "all_not_in", []any{u1, u2}), "e,f,m,n")
	check("any", leaf("schedule_users", "not_contains_all", []any{u1, u2}), "b,e,f,g,h,i,k,m,n")
	check("any", leaf("assignee_user", "equals", "00000000-0000-0000-0000-000000000003"), "a,b,e,f,g,h,i,k,m,n")
	check("any", leaf("status", "equals", "skipped"), "g")
	check("any", leaf("status", "equals", "terminated"), "h")
	check("any", group("or", leaf("status", "equals", "skipped"), leaf("status", "equals", "terminated")), "g,h")
	// Owner permission and space scope apply before all quantifier variants.
	node := QueryFilterNode{Field: "related_nodes", Operator: "all", Value: predicate}
	if got := strings.Join(query(context.Background(), node, []string{"s"}), ","); got != "a,g,h,i" {
		t.Error("space: " + got)
	}
	if got := strings.Join(query(context.Background(), node, []string{"s", "other"}), ","); got != "a,g,h,i,k" {
		t.Error("multi space: " + got)
	}
	allowed := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"allowed"}})
	if got := strings.Join(query(allowed, node, nil), ","); got != "a,g,i" {
		t.Error("business: " + got)
	}
	denied := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
	for _, op := range []string{"any", "all", "none", "is_empty", "is_not_empty"} {
		var value any = predicate
		if strings.HasPrefix(op, "is_") {
			value = nil
		}
		want := 0
		if op == "none" || op == "is_empty" {
			want = 13
		}
		if got := query(denied, QueryFilterNode{Field: "related_nodes", Operator: op, Value: value}, nil); len(got) != want {
			t.Errorf("denied %s %v", op, got)
		}
	}
	// AND/OR at the parent level retains a distinct child predicate scope.
	mixed := QueryFilterNode{Logic: "or", Children: []QueryFilterNode{{Field: "related_nodes", Operator: "any", Value: predicate}, {Field: "related_nodes", Operator: "any", Value: leaf("schedule_start_at", "is_empty", nil)}}}
	if got := strings.Join(query(context.Background(), mixed, nil), ","); got != "a,e,g,h,i,k,m" {
		t.Error("parent group: " + got)
	}
	// An unplanned task still contributes its resolvable owner without dates.
	if err = tx.Exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,assignee_user_id) VALUES ('e-unplanned','e','e1','review',?)", u2).Error; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(query(context.Background(), QueryFilterNode{Field: "related_nodes", Operator: "any", Value: leaf("schedule_users", "equals", u2)}, nil), ","); got != "a,b,e" {
		t.Errorf("unplanned owner: %s", got)
	}
	if got := strings.Join(query(context.Background(), QueryFilterNode{Field: "related_nodes", Operator: "any", Value: leaf("schedule_end_at", "is_empty", nil)}, nil), ","); got != "e,f,m" {
		t.Errorf("unplanned dates: %s", got)
	}
	// Rollback updates the current node; completed historical status no longer matches.
	if err = tx.Exec("UPDATE requirement_nodes SET status='active' WHERE id='i1'").Error; err != nil {
		t.Fatal(err)
	}
	if got := query(context.Background(), QueryFilterNode{Field: "related_nodes", Operator: "any", Value: leaf("status", "equals", "done")}, nil); strings.Join(got, ",") != "b" {
		t.Fatalf("rollback current status: %v", got)
	}
}
