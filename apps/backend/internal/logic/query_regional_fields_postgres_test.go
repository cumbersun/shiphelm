package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

// Match the deployed varchar node pointer, including NULL and empty values.
func TestRegionalFieldsPostgresQueryContract(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated test PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatalf("requires test database: %s %v", name, err)
	}
	resource, err := getQueryResource("requirement")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ key, value string }{
		{"current_node", "开发"}, {"workflow_template", "product"}, {"regional_publicity", "yes"}, {"regional_operations", "yes"}, {"regional_source", "customer"}, {"regional_collaboration_team", "研发"}, {"regional_planned_completion_date", "2026-11-18"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(tx.Exec(`CREATE TEMP TABLE requirements(id uuid PRIMARY KEY,current_visible_node_id varchar,template_id uuid,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid PRIMARY KEY,title text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_templates(id uuid PRIMARY KEY,template_key text,name text,deleted_at timestamptz,status text,version int) ON COMMIT DROP;
 INSERT INTO requirement_nodes VALUES ('00000000-0000-0000-0000-000000000001','开发',NULL);
 INSERT INTO requirement_templates VALUES ('00000000-0000-0000-0000-000000000002','product','普通需求',NULL,'PUBLISHED',1);
 INSERT INTO requirements VALUES ('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000002','ACTIVE','{"lifecycle":{"regionalInfo":{"publicity":"yes","operations":"yes","source":"customer","collaborationTeam":"研发","plannedCompletionDate":"2026-11-18"}}}',NULL);
 INSERT INTO requirements(id,status) VALUES ('00000000-0000-0000-0000-000000000004','ACTIVE');
 INSERT INTO requirements(id,current_visible_node_id,status) VALUES ('00000000-0000-0000-0000-000000000005','','ACTIVE');`).Error)
			l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{DefaultDB: tx})
			field := newQueryBuildState(resource).fieldMap[tc.key]
			if field == nil {
				t.Fatal("missing field")
			}
			resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
			must(err)
			var values []string
			must(tx.Raw("SELECT COALESCE((" + resolved.Expression + ")::text,'') FROM requirements r ORDER BY " + resolved.Expression + " ASC NULLS LAST").Scan(&values).Error)
			if len(values) != 3 || values[0] != tc.value {
				t.Fatalf("sort/projection: %v", values)
			}
			for _, op := range []string{"equals", "is_empty"} {
				var value any = tc.value
				if op == "is_empty" {
					value = nil
				}
				sql, args, err := l.buildFilterSQL(&QueryFilterNode{Field: tc.key, Operator: op, Value: value}, newQueryBuildState(resource))
				must(err)
				var count int64
				must(tx.Table("requirements r").Where(sql, args...).Count(&count).Error)
				want := int64(1)
				if op == "is_empty" {
					want = 2
				}
				if count != want {
					t.Fatalf("%s count=%d want=%d", op, count, want)
				}
			}
			if field.Capability.Groupable {
				for _, mode := range []string{"", "combination"} {
					result, err := l.Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: mode, GroupBy: []QueryGroupBy{{Key: tc.key}}})
					must(err)
					var total int64
					for _, group := range result.Groups {
						total += group.Count
						if mode == "combination" {
							sql, args, err := l.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement"}, resource, []QueryGroupPath{{Key: tc.key, Value: group.Value}})
							must(err)
							var count int64
							must(tx.Table("requirements r").Where(sql, args...).Count(&count).Error)
							if count != group.Count {
								t.Fatalf("group count %d != details %d", group.Count, count)
							}
						}
					}
					if total != 3 || len(result.Groups) != 2 {
						t.Fatalf("lost/duplicate groups: %+v", result.Groups)
					}
				}
			}
			if tc.key == "current_node" {
				for _, change := range []string{
					"UPDATE requirements SET status='DONE'",
					"UPDATE requirements SET status='ACTIVE'; UPDATE requirement_nodes SET deleted_at=now()",
					"ALTER TABLE requirements ALTER COLUMN current_visible_node_id TYPE uuid USING NULLIF(current_visible_node_id,'')::uuid",
				} {
					must(tx.Exec(change).Error)
					var count int64
					must(tx.Table("requirements r").Where(resolved.Expression + " IS NOT NULL").Count(&count).Error)
					if count != 0 {
						t.Fatalf("completed/deleted node leaked: %d", count)
					}
				}
			}

		})
	}
}
