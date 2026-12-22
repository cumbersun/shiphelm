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

func TestQueryRelatedPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	if err = db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err = tx.Exec(`
 CREATE TEMP TABLE requirements(id text,project_id text,priority text,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE projects(id text,space_id text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE space_business(space_id text,business_id text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE bugs(id text,requirement_id text,status text,severity text,deleted_at timestamptz,space_id text,primary_business_id text) ON COMMIT DROP;
 INSERT INTO projects SELECT id,'s',NULL FROM unnest(ARRAY['a','b','c','d','e','f']) id;
 INSERT INTO requirements SELECT id,NULL,NULL,'ACTIVE',NULL FROM projects;
 INSERT INTO bugs(id,requirement_id,status,severity,deleted_at) VALUES
 ('a1','a','open','P0',NULL),('a2','a','closed','P1',NULL),
 ('b1','b','closed','P0',NULL),('b2','b','open','P1',NULL),
 ('d1','d','open','P0',now()),
 ('e1','e','open','P0',NULL),('e2','e','open','P0',NULL),
 ('f1','f','open',NULL,NULL);
 UPDATE bugs SET space_id='s';
 INSERT INTO requirements VALUES
 ('a1','a','P1','ACTIVE',NULL),('a2','a','P2','DONE',NULL),
 ('b1','b','P1','DONE',NULL),('b2','b','P2','ACTIVE',NULL),
 ('d1','d','P1','ACTIVE',now()),
 ('e1','e','P1','ACTIVE',NULL),('e2','e','P1','ACTIVE',NULL),
 ('f1','f',NULL,'ACTIVE',NULL);
 `).Error; err != nil {
		t.Fatal(err)
	}
	leaf := func(field, value string) any {
		return map[string]any{"field": field, "operator": "equals", "value": value}
	}
	for _, entity := range []string{"requirement", "project"} {
		r, _ := getQueryResource(entity)
		key := "related_bugs"
		children := []any{leaf("status", "open"), leaf("severity", "P0")}
		if entity == "project" {
			key = "related_requirements"
			children = []any{leaf("status", "in_progress"), leaf("priority", "P1")}
		}
		for _, target := range []struct{ op, want string }{{"any", "a,e"}, {"none", "b,c,d,f"}, {"all", "e"}, {"is_empty", "c,d"}, {"is_not_empty", "a,b,e,f"}} {
			t.Run(entity+"/"+target.op, func(t *testing.T) {
				var value any = map[string]any{"logic": "and", "children": children}
				if strings.HasPrefix(target.op, "is_") {
					value = nil
				}
				l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
				where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: key, Operator: target.op, Value: value}, newQueryBuildState(r))
				if err != nil {
					t.Fatal(err)
				}
				var ids []string
				if err = tx.Raw("SELECT "+r.Alias+".id FROM "+r.Table+" "+r.Alias+" WHERE "+r.Alias+".id IN ('a','b','c','d','e','f') AND "+where+" ORDER BY "+r.Alias+".id", args...).Scan(&ids).Error; err != nil {
					t.Fatal(err)
				}
				if strings.Join(ids, ",") != target.want {
					t.Fatalf("got %v want %s", ids, target.want)
				}
			})
		}
		// Requested space scope applies to related children, including multi-space requests.
		for _, spaceIDs := range [][]string{{"s"}, {"other"}, {"other", "s"}} {
			l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			state := newQueryBuildState(r)
			state.request = &QuerySearchRequest{SpaceIDs: spaceIDs}
			where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: key, Operator: "all", Value: map[string]any{"logic": "and", "children": children}}, state)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err = tx.Raw("SELECT "+r.Alias+".id FROM "+r.Table+" "+r.Alias+" WHERE "+r.Alias+".id IN ('a','b','c','d','e','f') AND "+where+" ORDER BY "+r.Alias+".id", args...).Scan(&ids).Error; err != nil {
				t.Fatal(err)
			}
			want := "e"
			if len(spaceIDs) == 1 && spaceIDs[0] == "other" {
				want = ""
			}
			if strings.Join(ids, ",") != want {
				t.Fatalf("space %s/%v got %v want %s", entity, spaceIDs, ids, want)
			}
		}
		// No visible child scope: ANY and nonempty ALL are false; NONE/empty are true.
		denied := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
		l := NewSearchQueryLogic(denied, &svc.ServiceContext{})
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			var value any = map[string]any{"logic": "and", "children": children}
			if strings.HasPrefix(op, "is_") {
				value = nil
			}
			where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: key, Operator: op, Value: value}, newQueryBuildState(r))
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err = tx.Raw("SELECT COUNT(*) FROM "+r.Table+" "+r.Alias+" WHERE "+r.Alias+".id IN ('a','b','c','d','e','f') AND "+where, args...).Scan(&count).Error; err != nil {
				t.Fatal(err)
			}
			want := 0
			if op == "none" || op == "is_empty" {
				want = 6
			}
			if count != want {
				t.Fatalf("denied %s/%s count %d want %d", entity, op, count, want)
			}
		}
	}
}
