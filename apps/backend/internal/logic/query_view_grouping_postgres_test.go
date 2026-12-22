/** @file query_view_grouping_postgres_test.go @module query-views @description 三级组合归组与精确明细的 PostgreSQL 契约。 @owner hankin */
package logic

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestViewGroupingPostgresCombinationContract(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated test PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection.SetMaxOpenConns(1)
	defer connection.Close()
	var database string
	db.Raw("SELECT current_database()").Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	schema := "vg_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE requirements(id uuid PRIMARY KEY, project_id uuid, priority text, extra jsonb, deleted_at timestamptz);
CREATE TABLE projects(id uuid PRIMARY KEY, space_id uuid, status text, deleted_at timestamptz);
CREATE TABLE tags(id uuid PRIMARY KEY,name text,deleted_at timestamptz);
CREATE TABLE requirement_tags(requirement_id uuid,tag_id uuid,deleted_at timestamptz);
CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,work_item_type text,status text,assignee_user_id uuid,deleted_at timestamptz);`).Error)
	must(db.Exec("ALTER TABLE requirements ADD title text, ADD created_at timestamptz, ADD COLUMN IF NOT EXISTS extra jsonb; ALTER TABLE projects ADD name text, ADD created_at timestamptz, ADD approval_date date, ADD planned_delivery_date date;").Error)
	space, project := uuid.NewString(), uuid.NewString()
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	tags := []string{uuid.NewString(), uuid.NewString()}
	must(db.Exec("INSERT INTO projects(id,space_id,status) VALUES(?,?,'in_progress')", project, space).Error)
	for _, id := range ids {
		must(db.Exec("INSERT INTO requirements(id,project_id,priority) VALUES(?,?,'P1')", id, project).Error)
	}
	for i, tag := range tags {
		must(db.Exec("INSERT INTO tags(id,name) VALUES(?,?)", tag, fmt.Sprintf("标签%d", i)).Error)
	}
	for _, tag := range tags {
		must(db.Exec("INSERT INTO requirement_tags(requirement_id,tag_id) VALUES(?,?)", ids[0], tag).Error)
	}
	must(db.Exec("INSERT INTO requirement_tags(requirement_id,tag_id) VALUES(?,?)", ids[1], tags[0]).Error)
	for _, status := range []string{"pending", "completed", "completed"} {
		must(db.Exec("INSERT INTO work_items(id,requirement_id,work_item_type,status) VALUES(?,?,'requirement',?)", uuid.NewString(), ids[0], status).Error)
	}
	// Deleted child values never enter the group; no child becomes the empty combination.
	must(db.Exec("INSERT INTO work_items(id,requirement_id,work_item_type,status,deleted_at) VALUES(?,?,'requirement','in_progress',now())", uuid.NewString(), ids[0]).Error)
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true, "authorized_space_ids": []string{space}})
	service := &svc.ServiceContext{DefaultDB: db}
	logic := NewSearchQueryLogic(context.Background(), service)
	response, err := logic.Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: "view_project__status"}, {Key: "tags"}, {Key: "view_task__status"}}})
	must(err)
	resource, _ := getQueryResource("requirement")
	seen := map[string]bool{}
	total := int64(0)
	var visit func([]QueryGroupNode, []QueryGroupPath)
	visit = func(nodes []QueryGroupNode, path []QueryGroupPath) {
		for _, node := range nodes {
			next := append(append([]QueryGroupPath{}, path...), QueryGroupPath{Key: node.Key, Value: node.Value})
			if len(node.Children) > 0 {
				visit(node.Children, next)
				continue
			}
			condition, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement", SpaceIDs: []string{space}}, resource, next)
			must(err)
			var rows []struct{ ID string }
			must(db.Raw("SELECT r.id FROM requirements r WHERE "+condition, args...).Scan(&rows).Error)
			if int64(len(rows)) != node.Count {
				t.Fatalf("count %d != leaf rows %d", node.Count, len(rows))
			}
			for _, row := range rows {
				if seen[row.ID] {
					t.Fatalf("requirement appears twice: %s", row.ID)
				}
				seen[row.ID] = true
			}
			total += node.Count
		}
	}
	visit(response.Groups, nil)
	if total != 3 || len(seen) != 3 || response.Groups[0].Count != 3 {
		t.Fatalf("lost/duplicate groups: %+v", response)
	}
	if response.Dicts["tags"][tags[0]] != "标签0" {
		t.Fatalf("missing tag dictionary: %+v", response.Dicts)
	}
	if response.Dicts["view_task__status"]["pending"] != "待处理" {
		t.Fatalf("sibling group dictionaries lost: %+v", response.Dicts)
	}
	t.Run("new scalar groups preserve counts and exact leaf membership", func(t *testing.T) {
		must(db.Exec("UPDATE requirements SET title = '同名需求', created_at = '2026-11-16 00:00:00+00', extra = '{\"lifecycle\":{\"actualProposer\":\"外部提出人\"}}'::jsonb WHERE id IN (?, ?)", ids[0], ids[1]).Error)
		must(db.Exec("UPDATE projects SET name = '分组验证项目', approval_date = '2026-11-01', planned_delivery_date = '2026-11-10'").Error)
		for _, key := range []string{"title", "created_at", "actual_proposer", "view_project__name", "view_project__project_cycle_days", "view_project__requirement_count"} {
			t.Run(key, func(t *testing.T) {
				response, err := logic.Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: key}}})
				must(err)
				var total int64
				for _, group := range response.Groups {
					predicate, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement", SpaceIDs: []string{space}}, resource, []QueryGroupPath{{Key: key, Value: group.Value}})
					must(err)
					var count int64
					must(db.Table("requirements r").Where(predicate, args...).Count(&count).Error)
					if count != group.Count {
						t.Fatalf("%s count %d != details %d", key, group.Count, count)
					}
					total += count
				}
				if total != 3 {
					t.Fatalf("%s lost records: %d", key, total)
				}
				if key == "title" && (len(response.Groups) != 2 || response.Groups[0].Count != 2) {
					t.Fatalf("equal titles must share one group, null another: %+v", response.Groups)
				}
			})
		}
	})
	denied, err := NewSearchQueryLogic(ctx, service).Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: "tags"}}})
	must(err)
	if len(denied.Groups) != 0 {
		t.Fatal("empty authorized business range must not leak requirements")
	}

	t.Run("groups collaboration team at the second level and opens the exact rows", func(t *testing.T) {
		teamKey := "regional_collaboration_team"
		teams := []string{"分站团队", "主站（外部团队）", ""}
		for i, team := range teams {
			if err := db.Exec("UPDATE requirements SET extra=jsonb_build_object('lifecycle',jsonb_build_object('regionalInfo',jsonb_build_object('collaborationTeam',?::text))) WHERE id=?", team, ids[i]).Error; err != nil {
				t.Fatal(err)
			}
		}
		groups, err := logic.Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: "priority"}, {Key: teamKey}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(groups.Groups) != 1 || len(groups.Groups[0].Children) != len(teams) {
			t.Fatalf("unexpected team groups: %+v", groups.Groups)
		}
		for _, group := range groups.Groups[0].Children {
			values, err := viewGroupValues(group.Value)
			if err != nil || len(values) > 1 || group.Count != 1 {
				t.Fatalf("unexpected team group: %+v, %v", group, err)
			}
			team := ""
			if len(values) == 1 {
				team = values[0]
			}
			want := slices.Index(teams, team)
			path := []QueryGroupPath{{Key: "priority", Value: groups.Groups[0].Value}, {Key: teamKey, Value: group.Value}}
			condition, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement", SpaceIDs: []string{space}}, resource, path)
			if err != nil {
				t.Fatal(err)
			}
			var rows []string
			if err := db.Raw("SELECT r.id FROM requirements r WHERE "+condition, args...).Scan(&rows).Error; err != nil || want < 0 || !slices.Equal(rows, []string{ids[want]}) {
				t.Fatalf("team %q opened rows %v: %v", team, rows, err)
			}
		}
	})

	t.Run("person groups including unassigned and distinct parent counts", func(t *testing.T) {
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(db.Exec(`CREATE TABLE roles(id uuid PRIMARY KEY,role_key text,deleted_at timestamptz);
CREATE TABLE requirement_participants(requirement_id uuid,role_id uuid,user_id uuid,member_type text,deleted_at timestamptz);
CREATE TABLE users(id uuid PRIMARY KEY,user_key text,username text,deleted_at timestamptz);`).Error)
		ui, pd, alice, bob := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		must(db.Exec("INSERT INTO roles(id,role_key) VALUES (?,'UI'),(?,'PD')", ui, pd).Error)
		must(db.Exec("INSERT INTO users(id,username) VALUES (?,'Alice'),(?,'Bob')", alice, bob).Error)
		must(db.Exec("INSERT INTO requirement_participants(requirement_id,role_id,user_id) VALUES (?,?,?),(?,?,?),(?,?,?),(?,?,?),(?,?,?)",
			ids[0], ui, alice, ids[0], ui, bob, ids[0], ui, bob, ids[1], ui, alice, ids[2], pd, bob).Error)

		must(db.Exec("INSERT INTO requirement_participants(requirement_id,user_id,member_type) VALUES (?,?,'WATCHER')", ids[1], bob).Error)
		for _, key := range []string{"user", "watcher", "involved_roles"} {
			response, err := logic.Groups(&QueryGroupsRequest{Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: key}}})
			must(err)
			for _, group := range response.Groups {
				predicate, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement", SpaceIDs: []string{space}}, resource, []QueryGroupPath{{Key: key, Value: group.Value}})
				must(err)
				var count int64
				must(db.Table("requirements r").Where(predicate, args...).Count(&count).Error)
				if count != group.Count {
					t.Fatalf("%s count %d != details %d", key, group.Count, count)
				}
			}
			if key == "user" && (len(response.Groups) != 2 || response.Groups[0].Count != 2 || response.Groups[1].Count != 2) {
				t.Fatalf("participants must deduplicate repeated role membership: %+v", response.Groups)
			}
			if key == "watcher" && (len(response.Groups) != 2 || response.Groups[0].Count != 1 || response.Groups[1].Count != 2 || response.Dicts[key][bob] != "Bob") {
				t.Fatalf("watcher and empty membership: %+v", response)
			}
		}

		single, err := logic.Groups(&QueryGroupsRequest{
			Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: "ui"}},
		})
		must(err)
		if len(single.Groups) != 3 ||
			!slices.Equal(single.Groups[0].Value.([]string), []string{alice}) || single.Groups[0].Count != 2 ||
			!slices.Equal(single.Groups[1].Value.([]string), []string{bob}) || single.Groups[1].Count != 1 ||
			len(single.Groups[2].Value.([]string)) != 0 || single.Groups[2].Count != 1 {
			t.Fatalf("expected Alice (2), Bob (1), unassigned (1) in that order, got %+v", single.Groups)
		}

		for _, filter := range []QueryFilterNode{{}, {Field: "ui", Operator: "is_not_empty"}} {
			response, err := logic.Groups(&QueryGroupsRequest{
				Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, Filter: filter,
				GroupBy: []QueryGroupBy{{Key: "view_project__status"}, {Key: "priority"}, {Key: "ui"}},
			})
			must(err)
			want := map[string][]string{alice: {ids[0], ids[1]}, bob: {ids[0]}}
			total := int64(2)
			if filter.Field == "" {
				want[""] = []string{ids[2]}
				total++
			}
			if len(response.Groups) != 1 || len(response.Groups[0].Children) != 1 {
				t.Fatalf("unexpected parent groups: %+v", response.Groups)
			}
			parent := response.Groups[0]
			priority := parent.Children[0]
			if parent.Count != total || priority.Count != total || len(priority.Children) != len(want) {
				t.Fatalf("expected %d unique items in each parent and %d UI groups, got %+v", total, len(want), parent)
			}
			if response.Dicts["ui"][alice] != "Alice" || response.Dicts["ui"][bob] != "Bob" {
				t.Fatalf("missing UI display names: %+v", response.Dicts)
			}
			for _, group := range priority.Children {
				values := group.Value.([]string)
				if len(values) > 1 {
					t.Fatalf("expected one UI person per group, got %v", values)
				}
				person := strings.Join(values, "")
				expected, ok := want[person]
				if !ok || group.Count != int64(len(expected)) {
					t.Fatalf("unexpected UI group: %+v", group)
				}
				delete(want, person)
				path := []QueryGroupPath{{Key: parent.Key, Value: parent.Value}, {Key: priority.Key, Value: priority.Value}, {Key: group.Key, Value: group.Value}}
				condition, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement", SpaceIDs: []string{space}}, resource, path)
				must(err)
				var found []string
				must(db.Raw("SELECT r.id FROM requirements r WHERE "+condition, args...).Scan(&found).Error)
				if len(found) != len(expected) {
					t.Fatalf("UI %q leaf IDs %v, expected %v", person, found, expected)
				}
				for _, id := range expected {
					if !slices.Contains(found, id) {
						t.Fatalf("UI %q leaf IDs %v, missing %v", person, found, id)
					}
				}
			}
		}

		must(db.Exec("INSERT INTO requirement_participants(requirement_id,role_id,user_id) VALUES (?,?,?),(?,?,?)",
			ids[0], pd, alice, ids[0], pd, bob).Error)
		byPeople, err := logic.Groups(&QueryGroupsRequest{
			Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: "pd"}, {Key: "ui"}},
		})
		must(err)
		wantParents := []struct {
			value    []string
			count    int64
			children int
		}{{[]string{alice}, 1, 2}, {[]string{bob}, 2, 3}, {nil, 1, 1}}
		if len(byPeople.Groups) != len(wantParents) {
			t.Fatalf("expected PD groups for Alice, Bob and unassigned, got %+v", byPeople.Groups)
		}
		for i, want := range wantParents {
			group := byPeople.Groups[i]
			if !slices.Equal(group.Value.([]string), want.value) || group.Count != want.count || len(group.Children) != want.children {
				t.Fatalf("unexpected PD group or duplicate parent count: %+v", group)
			}
		}
		path := []QueryGroupPath{{Key: "pd", Value: []string{bob}}, {Key: "ui", Value: []string{alice}}}
		condition, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: "requirement"}, resource, path)
		must(err)
		var found []string
		must(db.Raw("SELECT r.id FROM requirements r WHERE "+condition, args...).Scan(&found).Error)
		if !slices.Equal(found, []string{ids[0]}) {
			t.Fatalf("expected the requirement that belongs to both people groups, got %v", found)
		}

		must(db.Exec("UPDATE work_items SET assignee_user_id = ? WHERE status = 'pending'", alice).Error)
		must(db.Exec("UPDATE work_items SET assignee_user_id = ? WHERE status = 'completed'", bob).Error)
		assigneeKey := "view_task__assignee_user"
		related, err := logic.Groups(&QueryGroupsRequest{
			Entity: "requirement", GroupMode: "combination", SpaceIDs: []string{space}, GroupBy: []QueryGroupBy{{Key: assigneeKey}},
		})
		must(err)
		if len(related.Groups) != 3 ||
			!slices.Equal(related.Groups[0].Value.([]string), []string{alice}) || related.Groups[0].Count != 1 ||
			!slices.Equal(related.Groups[1].Value.([]string), []string{bob}) || related.Groups[1].Count != 1 ||
			len(related.Groups[2].Value.([]string)) != 0 || related.Groups[2].Count != 2 {
			t.Fatalf("expected individual related task assignees and an empty group, got %+v", related.Groups)
		}
	})
}
