package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestQuerySelectionCapabilitiesAndValues(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, entity := range []string{"project", "requirement", "mission", "bug", "feedback"} {
		r, _ := getQueryResource(entity)
		for _, f := range r.Fields {
			if f.Related != nil || !f.Capability.Filterable || (f.DataType != fieldtype.FieldEnum && f.DataType != fieldtype.FieldUser && f.DataType != fieldtype.FieldRelation) || f.Key == "involved_roles" {
				continue
			}
			t.Run(entity+"/"+f.Key, func(t *testing.T) {
				for _, op := range []string{"equals", "not_equals", "in", "all_not_in", "is_empty", "is_not_empty"} {
					var v any = "00000000-0000-0000-0000-000000000001"
					if op == "in" || op == "all_not_in" {
						v = []any{v, v}
					}
					if strings.HasPrefix(op, "is_") {
						v = nil
					}
					if _, _, e := l.buildFilterSQL(&QueryFilterNode{Field: f.Key, Operator: op, Value: v}, newQueryBuildState(r)); e != nil {
						t.Errorf("%s: %v", op, e)
					}
				}
			})
		}
	}
	r, _ := getQueryResource("mission")
	for _, v := range []any{nil, "", true, []any{"a", "b"}} {
		if _, _, e := l.buildFilterSQL(&QueryFilterNode{Field: "assignee_user", Operator: "equals", Value: v}, newQueryBuildState(r)); e == nil {
			t.Errorf("accepted scalar %#v", v)
		}
	}
	for _, v := range []any{nil, "a", []any{}, []any{""}, []any{nil}, []any{true}} {
		if _, _, e := l.buildFilterSQL(&QueryFilterNode{Field: "assignee_user", Operator: "in", Value: v}, newQueryBuildState(r)); e == nil {
			t.Errorf("accepted list %#v", v)
		}
	}
	_, args, e := l.buildFilterSQL(&QueryFilterNode{Field: "assignee_user", Operator: "in", Value: []any{" a ", "a", "b"}}, newQueryBuildState(r))
	if e != nil || !reflect.DeepEqual(args, []any{"a", "b"}) {
		t.Fatalf("dedupe: %v %v", args, e)
	}
}
func TestQuerySelectionUsersUseCorrelatedExists(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, target := range []struct{ entity, key string }{{"requirement", "user"}, {"requirement", "pd"}, {"bug", "assignee_user"}, {"project", "collaborator_business"}} {
		r, _ := getQueryResource(target.entity)
		state := newQueryBuildState(r)
		sql, _, e := l.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: "not_equals", Value: "00000000-0000-0000-0000-000000000001"}, state)
		if e != nil || !strings.Contains(sql, "NOT EXISTS (") {
			t.Errorf("%s/%s: %s %v", target.entity, target.key, sql, e)
		}
	}
}

func TestQuerySelectionPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	var database string
	if e = db.Raw("SELECT current_database()").Scan(&database).Error; e != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	fixture := `
 CREATE TEMP TABLE requirements(id text,project_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE projects(id text) ON COMMIT DROP;
 CREATE TEMP TABLE bugs(id text,requirement_id uuid,client_type text) ON COMMIT DROP;
 CREATE TEMP TABLE missions(id text,status text,assignee_user_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE mission_members(mission_id text,user_id uuid,member_type text,deleted_at timestamptz,created_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE users(id uuid,username text) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_participants(requirement_id text,user_id uuid,role_id uuid,member_type text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE bug_work_items(bug_id text,work_item_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,assignee_user_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE business(id uuid,name text,parent_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE project_business(project_id text,business_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE feedback_tickets(id text,stage text,feedback_type text) ON COMMIT DROP;
 CREATE TEMP TABLE feedback_participants(feedback_id text,user_id uuid,role_code text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE tags(id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_tags(requirement_id text,tag_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 INSERT INTO requirements SELECT x,NULL::uuid FROM unnest(ARRAY['a','b','c','d','e','f','g']) x;
 INSERT INTO projects SELECT id FROM requirements;
 INSERT INTO bugs SELECT id,NULL::uuid, CASE id WHEN 'a' THEN 'be, android,be' WHEN 'b' THEN 'android' WHEN 'd' THEN ' , ' WHEN 'e' THEN 'be2' WHEN 'f' THEN 'be' WHEN 'g' THEN 'be,android,ios' END FROM requirements;
 INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000001','甲'),('00000000-0000-0000-0000-000000000002','乙');
 INSERT INTO roles VALUES ('00000000-0000-0000-0000-000000000011','PD',NULL),('00000000-0000-0000-0000-000000000012','QC',NULL);
 INSERT INTO requirement_participants VALUES
 ('a','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','OWNER',NULL),
 ('a','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000011','PARTICIPANT',NULL),
 ('a','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','OWNER',NULL),
 ('b','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000011','OWNER',NULL),
 ('d','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','OWNER',now()),
 ('e','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','WATCHER',NULL),
 ('f',NULL,'00000000-0000-0000-0000-000000000011','OWNER',NULL),
 ('g','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000012','OWNER',NULL);
 INSERT INTO requirement_participants VALUES ('a','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000012','PARTICIPANT',NULL);
 INSERT INTO work_items VALUES
 ('00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000001',NULL),
 ('00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000002',NULL),
 ('00000000-0000-0000-0000-000000000023','00000000-0000-0000-0000-000000000001',now()),
 ('00000000-0000-0000-0000-000000000024',NULL,NULL);
 INSERT INTO bug_work_items VALUES ('a','00000000-0000-0000-0000-000000000021'),('a','00000000-0000-0000-0000-000000000022'),('b','00000000-0000-0000-0000-000000000022'),('d','00000000-0000-0000-0000-000000000023'),('e','00000000-0000-0000-0000-000000000024'),('f','00000000-0000-0000-0000-000000000022'),('f','00000000-0000-0000-0000-000000000022');
 INSERT INTO business VALUES ('00000000-0000-0000-0000-000000000001','甲',NULL,NULL),('00000000-0000-0000-0000-000000000002','乙',NULL,NULL),('00000000-0000-0000-0000-000000000003','已删除',NULL,now());
 INSERT INTO project_business VALUES ('a','00000000-0000-0000-0000-000000000001'),('a','00000000-0000-0000-0000-000000000002'),('b','00000000-0000-0000-0000-000000000002'),('d','00000000-0000-0000-0000-000000000003'),('e',NULL),('f','00000000-0000-0000-0000-000000000002'),('f','00000000-0000-0000-0000-000000000002');
 INSERT INTO feedback_tickets SELECT id,'processing','suggestion' FROM requirements;
 INSERT INTO feedback_participants SELECT requirement_id,user_id,CASE WHEN member_type='WATCHER' THEN 'QC' ELSE 'PD' END,deleted_at FROM requirement_participants WHERE requirement_id<>'g';
 INSERT INTO missions VALUES ('a','open','00000000-0000-0000-0000-000000000001'),('b','closed','00000000-0000-0000-0000-000000000002'),('c',NULL,NULL),('d','',NULL);
 INSERT INTO mission_members SELECT id,assignee_user_id,'OWNER',NULL,now() FROM missions WHERE assignee_user_id IS NOT NULL;
 INSERT INTO tags VALUES ('00000000-0000-0000-0000-000000000001',NULL),('00000000-0000-0000-0000-000000000002',NULL),('00000000-0000-0000-0000-000000000003',now());
 INSERT INTO requirement_tags VALUES ('a','00000000-0000-0000-0000-000000000001',NULL),('a','00000000-0000-0000-0000-000000000002',NULL),('b','00000000-0000-0000-0000-000000000002',NULL),('d','00000000-0000-0000-0000-000000000001',now()),('e','00000000-0000-0000-0000-000000000003',NULL);
 `
	if e = tx.Exec(fixture).Error; e != nil {
		t.Fatal(e)
	}
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	targets := []struct{ entity, key, match, negative, empty, nonempty string }{
		{"requirement", "user", "a,g", "b,c,d,e,f", "c,d,e,f", "a,b,g"},
		{"requirement", "pd", "a", "b,c,d,e,f,g", "c,d,e,f,g", "a,b"},
		{"bug", "assignee_user", "a", "b,c,d,e,f,g", "c,d,e,g", "a,b,f"},
		{"project", "collaborator_business", "a", "b,c,d,e,f,g", "c,d,e,g", "a,b,f"},
		{"feedback", "current_assignees", "a", "b,c,d,e,f,g", "c,d,e,f,g", "a,b"},
		{"requirement", "tags", "a", "b,c,d,e,f,g", "c,d,e,f,g", "a,b"},
		{"mission", "assignee_user", "a", "b,c,d", "c,d", "a,b"},
		{"mission", "status", "a", "b,d", "c,d", "a,b"},
	}
	for _, target := range targets {
		r, _ := getQueryResource(target.entity)
		for _, op := range []string{"equals", "not_equals", "in", "all_not_in", "is_empty", "is_not_empty"} {
			t.Run(target.entity+"/"+target.key+"/"+op, func(t *testing.T) {
				var value any = "00000000-0000-0000-0000-000000000001"
				if target.key == "status" {
					value = "open"
				}
				want := target.match
				if op == "in" || op == "all_not_in" {
					value = []any{value, value}
				}
				if op == "not_equals" || op == "all_not_in" {
					want = target.negative
				}
				if op == "is_empty" {
					value = nil
					want = target.empty
				}
				if op == "is_not_empty" {
					value = nil
					want = target.nonempty
				}
				state := newQueryBuildState(r)
				where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: op, Value: value}, state)
				if err != nil {
					t.Fatal(err)
				}
				from := r.Table + " " + r.Alias
				for _, join := range state.joins {
					from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
				}
				var ids []string
				if err = tx.Raw("SELECT "+r.Alias+".id FROM "+from+" WHERE "+where+" ORDER BY "+r.Alias+".id", args...).Scan(&ids).Error; err != nil {
					t.Fatal(err)
				}
				if strings.Join(ids, ",") != want {
					t.Errorf("got %v want %s; %s", ids, want, where)
				}
			})
		}
	}
	// Two selected IDs distinguish any-match, contains-all and exact-set.
	for _, target := range []struct{ entity, key, all, exactSingle string }{
		{"requirement", "user", "a", "g"},
		{"requirement", "pd", "a", ""},
		{"bug", "assignee_user", "a", ""},
		{"feedback", "current_assignees", "a", ""},
		{"project", "collaborator_business", "a", ""},
		{"requirement", "tags", "a", ""},
	} {
		r, _ := getQueryResource(target.entity)
		for _, op := range []string{"contains_all", "not_contains_all", "set_equals"} {
			for _, single := range []bool{false, true} {
				t.Run("collection/"+target.entity+"/"+target.key+"/"+op+fmt.Sprint(single), func(t *testing.T) {
					values := []any{"00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000001"}
					want := target.all
					if single {
						values = values[:1]
						if op == "set_equals" {
							want = target.exactSingle
						} else if target.key == "user" {
							want = "a,g"
						}
					}
					if op == "not_contains_all" {
						matched := "," + want + ","
						rest := []string{}
						for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
							if !strings.Contains(matched, ","+id+",") {
								rest = append(rest, id)
							}
						}
						want = strings.Join(rest, ",")
					}
					where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: op, Value: values}, newQueryBuildState(r))
					if err != nil {
						t.Fatal(err)
					}
					var ids []string
					if err = tx.Raw("SELECT "+r.Alias+".id FROM "+r.Table+" "+r.Alias+" WHERE "+where+" ORDER BY "+r.Alias+".id", args...).Scan(&ids).Error; err != nil {
						t.Fatal(err)
					}
					if strings.Join(ids, ",") != want {
						t.Fatalf("got %v want %s", ids, want)
					}
				})
			}
		}
	}
	for _, target := range []struct {
		key, op, want string
		values        []any
	}{
		{"client_type", "in", "a,b,f,g", []any{"be", "android"}},
		{"client_type", "all_not_in", "c,d,e", []any{"be", "android"}},
		{"client_type", "contains_all", "a,g", []any{"be", "android", "be"}},
		{"client_type", "not_contains_all", "b,c,d,e,f", []any{"be", "android"}},
		{"client_type", "set_equals", "a", []any{"android", "be"}},
		{"client_type", "is_empty", "c,d", nil},
		{"involved_roles", "in", "a,b,f", []any{"PD"}},
		{"involved_roles", "all_not_in", "c,d,e,g", []any{"PD"}},
		{"involved_roles", "contains_all", "a", []any{"PD", "QC"}},
		{"involved_roles", "not_contains_all", "b,c,d,e,f,g", []any{"PD", "QC"}},
		{"involved_roles", "set_equals", "b,f", []any{"PD", "PD"}},
		{"involved_roles", "is_empty", "c,d,e", nil},
	} {
		t.Run("collection/tokens/"+target.key+"/"+target.op, func(t *testing.T) {
			entity := "bug"
			if target.key == "involved_roles" {
				entity = "requirement"
			}
			r, _ := getQueryResource(entity)
			var value any = target.values
			if target.values == nil {
				value = nil
			}
			where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: target.op, Value: value}, newQueryBuildState(r))
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			if err = tx.Raw("SELECT "+r.Alias+".id FROM "+r.Table+" "+r.Alias+" WHERE "+where+" ORDER BY "+r.Alias+".id", args...).Scan(&ids).Error; err != nil {
				t.Fatal(err)
			}
			if strings.Join(ids, ",") != target.want {
				t.Fatalf("got %v want %s", ids, target.want)
			}
		})
	}

}
