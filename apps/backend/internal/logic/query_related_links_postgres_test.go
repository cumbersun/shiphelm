package logic

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/columnresolver"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func relatedLinksTestTx(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	var name string
	if err = db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

func relatedLinksLeaf(field, op string, value any) any {
	return map[string]any{"field": field, "operator": op, "value": value}
}
func relatedLinksAnd(children ...any) any {
	return map[string]any{"logic": "and", "children": children}
}

func TestQueryRelatedLinksSameEntityPostgres(t *testing.T) {
	tx := relatedLinksTestTx(t)
	if err := tx.Exec(`
CREATE TEMP TABLE projects(id text,name text,status text,priority text,space_id text,business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirements(id text,title text,status text,priority text,project_id text,business_id text,lead_business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business(requirement_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE project_business(project_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE requirement_relations(requirement_id text,target_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE project_relations(project_id text,target_id text,deleted_at timestamptz) ON COMMIT DROP;
INSERT INTO projects SELECT 'o-'||id,'来源','closed','P1','s','allowed',NULL FROM unnest(ARRAY['a','b','c','d','e','f','g','h','i','j','k']) id;
INSERT INTO projects VALUES
('t-good','目标','closed','P1','s','allowed',NULL),('t-bad-priority','目标','closed','P2','s','allowed',NULL),
('t-bad-status','目标','executing','P1','s','allowed',NULL),('t-null','目标','closed',NULL,'s','allowed',NULL),
('t-deleted','目标','closed','P1','s','allowed',now()),('t-cross','目标','closed','P1','other','allowed',NULL),
('t-chain','目标','closed','P1','s','allowed',NULL),('t-private','目标','closed','P1','s','blocked',NULL),
('space-s','','closed',NULL,'s','allowed',NULL),('space-other','','closed',NULL,'other','allowed',NULL);
INSERT INTO requirements SELECT id,name,CASE WHEN status='closed' THEN 'DONE' ELSE 'ACTIVE' END,priority,CASE WHEN space_id='other' THEN 'space-other' ELSE 'space-s' END,business_id,NULL,deleted_at FROM projects WHERE id NOT LIKE 'space-%';
INSERT INTO requirement_relations VALUES
('o-a','t-good',NULL),('t-bad-priority','o-a',NULL),
('o-b','t-bad-priority',NULL),('t-bad-status','o-b',NULL),
('o-d','t-deleted',NULL),('o-e','t-good',NULL),('t-good','o-e',NULL),('o-e','o-e',NULL),
('o-f','t-null',NULL),('o-g','t-bad-status',NULL),('t-bad-status','t-chain',NULL),
('o-h','t-good',now()),('o-i','t-cross',NULL),('o-j','o-j',NULL),('o-k','t-private',NULL);
INSERT INTO project_relations SELECT * FROM requirement_relations;
`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("related requirement column uses visible direct neighbors", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_business_ids": []string{"allowed"},
			"authorized_space_ids":    []string{"s", "other"},
		})
		logic := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
		items := []map[string]any{{"id": "o-a"}, {"id": "o-d"}, {"id": "o-e"}, {"id": "o-g"}, {"id": "o-h"}, {"id": "o-i"}, {"id": "o-j"}, {"id": "o-k"}}
		req := &QuerySearchRequest{Entity: "requirement", SpaceID: "s"}
		if err := logic.loadRelatedRequirementColumn(req, items); err != nil {
			t.Fatal(err)
		}
		expected := [][]string{{"t-bad-priority", "t-good"}, nil, {"t-good"}, {"t-bad-status"}, nil, {"t-cross"}, nil, nil}
		for i, item := range items {
			if !reflect.DeepEqual(item["relatedRequirementIds"], expected[i]) {
				t.Errorf("requirement %s: related IDs = %v, want %v", item["id"], item["relatedRequirementIds"], expected[i])
			}
		}
		resource, _ := getQueryResource("requirement")
		dicts, err := queryengine.BuildColumnDicts(ctx, resource.Entity, items, resource.Fields, columnresolver.NewRegistry(tx), nil)
		if err != nil {
			t.Fatal(err)
		}
		wantTitles := map[string]string{"t-bad-priority": "目标", "t-good": "目标", "t-bad-status": "目标", "t-cross": "目标"}
		if !reflect.DeepEqual(dicts["related_requirements"], wantTitles) {
			t.Fatalf("related requirement titles = %v, want %v", dicts["related_requirements"], wantTitles)
		}
	})
	t.Run("related requirement column does not reveal unauthorized spaces", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_business_ids": []string{"allowed"},
			"authorized_space_ids":    []string{"s"},
		})
		logic := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
		item := map[string]any{"id": "o-i"}
		req := &QuerySearchRequest{Entity: "requirement", SpaceID: "s"}
		if err := logic.loadRelatedRequirementColumn(req, []map[string]any{item}); err != nil {
			t.Fatal(err)
		}
		if got := item["relatedRequirementIds"]; !reflect.DeepEqual(got, []string(nil)) {
			t.Fatalf("unauthorized related requirements = %v", got)
		}
	})
	for _, entity := range []string{"requirement", "project"} {
		resource, _ := getQueryResource(entity)
		key, status := "related_requirements", "completed"
		if entity == "project" {
			key, status = "related_projects", "closed"
		}
		predicate := relatedLinksAnd(relatedLinksLeaf("status", "equals", status), relatedLinksLeaf("priority", "equals", "P1"))
		query := func(ctx context.Context, node QueryFilterNode, spaces []string) []string {
			t.Helper()
			state := newQueryBuildState(resource)
			state.request = &QuerySearchRequest{SpaceIDs: spaces}
			l := NewSearchQueryLogic(ctx, &svc.ServiceContext{})
			if err := l.validateRequestKeys(&QuerySearchRequest{Filter: node}, state); err != nil {
				t.Fatal(err)
			}
			sql, args, err := l.buildFilterSQL(&node, state)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err = tx.Raw("SELECT "+resource.Alias+".id FROM "+resource.Table+" "+resource.Alias+" WHERE "+resource.Alias+".id LIKE 'o-%' AND "+sql+" ORDER BY "+resource.Alias+".id", args...).Scan(&ids).Error; err != nil {
				t.Fatal(err)
			}
			return ids
		}
		for _, tc := range []struct{ op, want string }{{"any", "o-a,o-e,o-i,o-k"}, {"none", "o-b,o-c,o-d,o-f,o-g,o-h,o-j"}, {"all", "o-e,o-i,o-k"}, {"is_empty", "o-c,o-d,o-h,o-j"}, {"is_not_empty", "o-a,o-b,o-e,o-f,o-g,o-i,o-k"}} {
			var value any = predicate
			if strings.HasPrefix(tc.op, "is_") {
				value = nil
			}
			node := QueryFilterNode{Field: key, Operator: tc.op, Value: value}
			if got := strings.Join(query(context.Background(), node, nil), ","); got != tc.want {
				t.Errorf("%s/%s got %s want %s", entity, tc.op, got, tc.want)
			}
			raw, _ := json.Marshal(node)
			var reopened QueryFilterNode
			if err := json.Unmarshal(raw, &reopened); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(query(context.Background(), node, nil), query(context.Background(), reopened, nil)) {
				t.Fatal("roundtrip changed")
			}
		}
		node := QueryFilterNode{Field: key, Operator: "all", Value: predicate}
		if got := strings.Join(query(context.Background(), node, []string{"s"}), ","); got != "o-e,o-k" {
			t.Error("space " + entity + ": " + got)
		}
		if got := strings.Join(query(context.Background(), node, []string{"s", "other"}), ","); got != "o-e,o-i,o-k" {
			t.Error("multi space " + entity + ": " + got)
		}
		allowed := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"allowed"}})
		if got := strings.Join(query(allowed, node, []string{"s"}), ","); got != "o-e" {
			t.Error("ACL " + entity + ": " + got)
		}
		denied := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			var value any = predicate
			if strings.HasPrefix(op, "is_") {
				value = nil
			}
			want := 0
			if op == "none" || op == "is_empty" {
				want = 11
			}
			if got := query(denied, QueryFilterNode{Field: key, Operator: op, Value: value}, nil); len(got) != want {
				t.Errorf("denied %s/%s: %v", entity, op, got)
			}
		}
		mixed := QueryFilterNode{Logic: "or", Children: []QueryFilterNode{{Field: key, Operator: "all", Value: predicate}, {Field: key, Operator: "is_empty"}}}
		if got := strings.Join(query(context.Background(), mixed, nil), ","); got != "o-c,o-d,o-e,o-h,o-i,o-j,o-k" {
			t.Error("parent OR " + entity + ": " + got)
		}
		table, ownerColumn := "requirement_relations", "requirement_id"
		if entity == "project" {
			table, ownerColumn = "project_relations", "project_id"
		}
		if err := tx.Exec("UPDATE " + table + " SET deleted_at=now() WHERE (" + ownerColumn + "='o-e' AND target_id='t-good') OR (" + ownerColumn + "='t-good' AND target_id='o-e')").Error; err != nil {
			t.Fatal(err)
		}
		if got := query(context.Background(), QueryFilterNode{Field: key, Operator: "is_empty"}, nil); !strings.Contains(","+strings.Join(got, ",")+",", ",o-e,") {
			t.Fatalf("unlinked %s still has targets: %v", entity, got)
		}
	}
}

func TestQueryRelatedLinksFeedbackPostgres(t *testing.T) {
	tx := relatedLinksTestTx(t)
	if err := tx.Exec(`
CREATE TEMP TABLE projects(id text,space_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirements(id text,status text,priority text,project_id text,business_id text,lead_business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE bugs(id text,status text,severity text,space_id text,requirement_id text,primary_business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business(requirement_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE bug_business(bug_id text,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE space_business(space_id text,business_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE feedback_tickets(id text,space_id text,feedback_type text,stage text,is_suspended bool) ON COMMIT DROP;
CREATE TEMP TABLE feedback_links(feedback_id text,requirement_id text,bug_id text,source text,deleted_at timestamptz) ON COMMIT DROP;
INSERT INTO projects VALUES ('s','s',NULL),('other','other',NULL);
INSERT INTO requirements VALUES
('t-good','DONE','P1','s','allowed',NULL,NULL),('t-bad-priority','DONE','P2','s','allowed',NULL,NULL),
('t-bad-status','ACTIVE','P1','s','allowed',NULL,NULL),('t-null','DONE',NULL,'s','allowed',NULL,NULL),
('t-deleted','DONE','P1','s','allowed',NULL,now()),('t-cross','DONE','P1','other','allowed',NULL,NULL),
('t-private','DONE','P1','s','blocked',NULL,NULL);
INSERT INTO bugs SELECT id,CASE WHEN status='DONE' THEN 'closed' ELSE 'open' END,CASE WHEN priority='P1' THEN 'P0' WHEN priority='P2' THEN 'P1' ELSE NULL END,CASE WHEN id='t-cross' THEN 'other' ELSE 's' END,CASE WHEN id='t-private' THEN 't-private' ELSE 't-good' END,business_id,deleted_at FROM requirements;
INSERT INTO bugs VALUES ('t-legacy','closed','P0',NULL,'t-good','allowed',NULL);
INSERT INTO space_business VALUES ('s','allowed',NULL);
INSERT INTO feedback_tickets SELECT 'r-'||id,'s',CASE WHEN id='j' THEN 'issue' ELSE 'suggestion' END,CASE WHEN id='e' THEN 'closed' ELSE 'processing' END,id='e' FROM unnest(ARRAY['a','b','c','d','e','f','g','h','i','j','k','l']) id;
INSERT INTO feedback_tickets SELECT replace(id,'r-','b-'),space_id,CASE WHEN feedback_type='issue' THEN 'suggestion' ELSE 'issue' END,stage,is_suspended FROM feedback_tickets;
INSERT INTO feedback_links VALUES
('r-a','t-good',NULL,'existing',NULL),('r-a','t-bad-priority',NULL,'created',NULL),
('r-b','t-bad-priority',NULL,'existing',NULL),('r-b','t-bad-status',NULL,'created',NULL),
('r-d','t-deleted',NULL,'existing',NULL),('r-e','t-good',NULL,'existing',NULL),('r-e','t-good',NULL,'created',NULL),
('r-f','t-null',NULL,'existing',NULL),('r-g','t-cross',NULL,'existing',NULL),('r-h','t-good',NULL,'existing',now()),
('r-i','t-private',NULL,'existing',NULL),('r-j','t-good',NULL,'existing',NULL),('r-k','t-good','t-good','existing',NULL),('r-l','t-good',NULL,'created',NULL);
INSERT INTO feedback_links SELECT replace(feedback_id,'r-','b-'),bug_id,CASE WHEN feedback_id='r-l' THEN 't-legacy' ELSE requirement_id END,source,deleted_at FROM feedback_links;
`).Error; err != nil {
		t.Fatal(err)
	}
	resource, _ := getQueryResource("feedback")
	query := func(ctx context.Context, node QueryFilterNode, prefix string, spaces []string) []string {
		t.Helper()
		state := newQueryBuildState(resource)
		state.request = &QuerySearchRequest{SpaceIDs: spaces}
		l := NewSearchQueryLogic(ctx, &svc.ServiceContext{})
		if err := l.validateRequestKeys(&QuerySearchRequest{Filter: node}, state); err != nil {
			t.Fatal(err)
		}
		sql, args, err := l.buildFilterSQL(&node, state)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		if err = tx.Raw("SELECT f.id FROM feedback_tickets f WHERE f.id LIKE '"+prefix+"-%' AND "+sql+" ORDER BY f.id", args...).Scan(&ids).Error; err != nil {
			t.Fatal(err)
		}
		return ids
	}
	for _, kind := range []string{"requirement", "bug"} {
		prefix, key, status, priorityField, priority := "r", "linked_requirements", "completed", "priority", "P1"
		if kind == "bug" {
			prefix, key, status, priorityField, priority = "b", "linked_bugs", "closed", "severity", "P0"
		}
		predicate := relatedLinksAnd(relatedLinksLeaf("status", "equals", status), relatedLinksLeaf(priorityField, "equals", priority))
		for _, tc := range []struct{ op, want string }{{"any", "a,e,i,l"}, {"none", "b,c,d,f,g,h,j,k"}, {"all", "e,i,l"}, {"is_empty", "c,d,g,h,j,k"}, {"is_not_empty", "a,b,e,f,i,l"}} {
			var value any = predicate
			if strings.HasPrefix(tc.op, "is_") {
				value = nil
			}
			node := QueryFilterNode{Field: key, Operator: tc.op, Value: value}
			ids := query(context.Background(), node, prefix, nil)
			for i := range ids {
				ids[i] = strings.TrimPrefix(ids[i], prefix+"-")
			}
			if got := strings.Join(ids, ","); got != tc.want {
				t.Errorf("%s/%s got %s want %s", kind, tc.op, got, tc.want)
			}
			raw, _ := json.Marshal(node)
			var reopened QueryFilterNode
			if err := json.Unmarshal(raw, &reopened); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(query(context.Background(), node, prefix, nil), query(context.Background(), reopened, prefix, nil)) {
				t.Fatal("roundtrip changed")
			}
		}
		node := QueryFilterNode{Field: key, Operator: "all", Value: predicate}
		if got := strings.Join(query(context.Background(), node, prefix, []string{"s", "other"}), ","); got != prefix+"-e,"+prefix+"-i,"+prefix+"-l" {
			t.Error("same space: " + got)
		}
		allowed := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"allowed"}})
		if got := strings.Join(query(allowed, node, prefix, []string{"s"}), ","); got != prefix+"-e,"+prefix+"-l" {
			t.Error("ACL: " + got)
		}
		denied := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			var value any = predicate
			if strings.HasPrefix(op, "is_") {
				value = nil
			}
			want := 0
			if op == "none" || op == "is_empty" {
				want = 12
			}
			if got := query(denied, QueryFilterNode{Field: key, Operator: op, Value: value}, prefix, nil); len(got) != want {
				t.Errorf("denied %s/%s: %v", kind, op, got)
			}
		}
	}
	mixed := QueryFilterNode{Logic: "or", Children: []QueryFilterNode{
		{Field: "linked_requirements", Operator: "any", Value: relatedLinksAnd(relatedLinksLeaf("status", "equals", "completed"), relatedLinksLeaf("priority", "equals", "P1"))},
		{Field: "linked_bugs", Operator: "any", Value: relatedLinksAnd(relatedLinksLeaf("status", "equals", "closed"), relatedLinksLeaf("severity", "equals", "P0"))},
	}}
	for _, prefix := range []string{"r", "b"} {
		if got := strings.Join(query(context.Background(), mixed, prefix, nil), ","); got != prefix+"-a,"+prefix+"-e,"+prefix+"-i,"+prefix+"-l" {
			t.Error("feedback OR: " + got)
		}
		both := mixed
		both.Logic = "and"
		if got := query(context.Background(), both, prefix, nil); len(got) != 0 {
			t.Fatalf("feedback target types mixed in AND: %v", got)
		}
		if err := tx.Exec("UPDATE feedback_links SET deleted_at=now() WHERE feedback_id=?", prefix+"-e").Error; err != nil {
			t.Fatal(err)
		}
		key := "linked_requirements"
		if prefix == "b" {
			key = "linked_bugs"
		}
		if got := query(context.Background(), QueryFilterNode{Field: key, Operator: "is_empty"}, prefix, nil); !strings.Contains(strings.Join(got, ","), prefix+"-e") {
			t.Fatalf("feedback unlink ignored: %v", got)
		}
	}
	// BUG native space overrides requirement space; legacy fallback must match feedback.
	if err := tx.Exec("UPDATE bugs SET requirement_id='t-cross' WHERE id='t-legacy'").Error; err != nil {
		t.Fatal(err)
	}
	if got := query(context.Background(), QueryFilterNode{Field: "linked_bugs", Operator: "is_empty"}, "b", nil); !strings.Contains(strings.Join(got, ","), "b-l") {
		t.Fatal("legacy foreign requirement counted")
	}
}
