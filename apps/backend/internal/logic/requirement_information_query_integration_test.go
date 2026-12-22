package logic

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func requirementInformationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("REQ8254_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ8254_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	requirementInformationExec(t, tx, `
CREATE TEMP TABLE requirements(id uuid PRIMARY KEY, extra jsonb DEFAULT '{}', deleted_at timestamptz,
 info_review_requirement_type text, info_review_complexity text, info_review_client_types text[], info_review_sites text[]);
CREATE TEMP TABLE roles(id uuid PRIMARY KEY, role_key text);
CREATE TEMP TABLE requirement_participants(requirement_id uuid, role_id uuid, user_id uuid, member_type text, deleted_at timestamptz);
CREATE TEMP TABLE requirement_phases(id uuid PRIMARY KEY, requirement_id uuid, phase_code text, deleted_at timestamptz);
CREATE TEMP TABLE requirement_nodes(id uuid PRIMARY KEY, requirement_id uuid, requirement_phase_id uuid, role_id uuid,
 status text, skip_task_generation boolean DEFAULT false, default_task_rules jsonb, deleted_at timestamptz);
CREATE TEMP TABLE work_items(id uuid PRIMARY KEY, requirement_id text, requirement_node_id text,
 work_item_type text, task_kind text, task_sub_type text, review_result text, deleted_at timestamptz);
CREATE INDEX ON requirement_nodes(requirement_id);
CREATE INDEX ON work_items(requirement_id, requirement_node_id);`)
	return tx
}

func requirementInformationExec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func TestRequirementInformationReviewProjectionIntegration(t *testing.T) {
	db := requirementInformationTestDB(t)
	ctx := context.Background()
	role, hiddenRole := uuid.NewString(), uuid.NewString()
	requirementInformationExec(t, db, "INSERT INTO roles VALUES(?, 'DEV'), (?, 'PD')", role, hiddenRole)
	type nodeFixture struct {
		status                                  string
		results                                 []string
		hidden, forceVisible, ruleRole, deleted bool
	}
	cases := []struct {
		name  string
		nodes []nodeFixture
		want  string
	}{
		{"no external review", nil, "unreviewed"},
		{"pending saved pass", []nodeFixture{{status: "pending", results: []string{"passed"}}}, "passed"},
		{"pending without result", []nodeFixture{{status: "pending", results: []string{""}}}, "unreviewed"},
		{"active without tasks", []nodeFixture{{status: "active"}}, "unreviewed"},
		{"all passed", []nodeFixture{{status: "active", results: []string{"passed", "passed"}}}, "passed"},
		{"partial pass", []nodeFixture{{status: "active", results: []string{"passed", ""}}}, "unreviewed"},
		{"failed wins", []nodeFixture{{status: "active", results: []string{"", "failed", "passed"}}}, "failed"},
		{"legacy result", []nodeFixture{{status: "done", results: []string{"passed", "legacy"}}}, "unreviewed"},
		{"done passes", []nodeFixture{{status: "done", results: []string{"passed"}}}, "passed"},
		{"terminated retains failed", []nodeFixture{{status: "terminated", results: []string{"failed"}}}, "failed"},
		{"skipped ignores failure", []nodeFixture{{status: "skipped", results: []string{"failed"}}}, "unreviewed"},
		{"skipped prevents full pass", []nodeFixture{{status: "done", results: []string{"passed"}}, {status: "skipped", results: []string{"failed"}}}, "unreviewed"},
		{"other node missing tasks", []nodeFixture{{status: "done", results: []string{"passed"}}, {status: "pending"}}, "unreviewed"},
		{"failure despite missing tasks", []nodeFixture{{status: "pending"}, {status: "active", results: []string{"failed"}}}, "failed"},
		{"multiple passed", []nodeFixture{{status: "done", results: []string{"passed"}}, {status: "active", results: []string{"passed"}}}, "passed"},
		{"hidden failure ignored", []nodeFixture{{status: "active", results: []string{"passed"}}, {status: "active", results: []string{"failed"}, hidden: true}}, "passed"},
		{"rule role makes node visible", []nodeFixture{{status: "active", results: []string{"failed"}, hidden: true, ruleRole: true}}, "failed"},
		{"skip task generation visible", []nodeFixture{{status: "active", results: []string{"failed"}, hidden: true, forceVisible: true}}, "failed"},
		{"deleted node ignored", []nodeFixture{{status: "active", results: []string{"passed"}}, {status: "active", results: []string{"failed"}, deleted: true}}, "passed"},
		{"unknown status maps to pending", []nodeFixture{{status: "legacy", results: []string{"passed"}}}, "passed"},
	}
	expected := map[string]string{}
	ids := []string{}
	for _, tt := range cases {
		id, phase := uuid.NewString(), uuid.NewString()
		ids = append(ids, id)
		requirementInformationExec(t, db, `INSERT INTO requirements(id,extra) VALUES(?, '{"lifecycle":{"enabledRoleKeys":[" dev "]}}')`, id)
		requirementInformationExec(t, db, "INSERT INTO requirement_phases VALUES(?,?,'REVIEW',NULL)", phase, id)
		cards := []types.LifecyclePhaseCard{}
		items := []*model.WorkItems{}
		for _, nf := range tt.nodes {
			nid, nodeRole := uuid.NewString(), role
			if nf.hidden {
				nodeRole = hiddenRole
			}
			rules := "null"
			if nf.ruleRole {
				rules = fmt.Sprintf(`[{"ruleKey":"dev-review","title":"Review","roleId":"%s","taskKind":"operation","taskSubType":"review"}]`, role)
			}
			var deleted any
			if nf.deleted {
				deleted = "2026-10-01T00:00:00Z"
			}
			requirementInformationExec(t, db, "INSERT INTO requirement_nodes VALUES(?,?,?,?,?,?,?::jsonb,?)", nid, id, phase, nodeRole, nf.status, nf.forceVisible, rules, deleted)
			if !nf.deleted {
				keys := []string{"PD"}
				if !nf.hidden || nf.ruleRole {
					keys = append(keys, "DEV")
				}
				roles := []types.CardRole{}
				for _, key := range keys {
					roles = append(roles, types.CardRole{RoleKey: key})
				}
				card := types.LifecyclePhaseCard{RequirementNodeID: nid, Status: requirementNodeStatusToLifecycle(nf.status), SkipTaskGeneration: nf.forceVisible, Roles: roles}
				card.Visible = ShouldShowRequirementFlowCard(card, map[string]bool{"DEV": true}, nil)
				cards = append(cards, card)
			}
			for _, result := range nf.results {
				var saved any
				if result != "" {
					saved = result
				}
				requirementInformationExec(t, db, "INSERT INTO work_items VALUES(?,?,?,'requirement','operation','review',?,NULL)", uuid.NewString(), id, nid, saved)
				items = append(items, &model.WorkItems{RequirementId: id, RequirementNodeId: nid, WorkItemType: "requirement", TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true}, ReviewResult: sql.NullString{String: result, Valid: result != ""}})
			}
			// AI reviews, deleted tasks and non-review operations never contribute.
			requirementInformationExec(t, db, `INSERT INTO work_items VALUES
              (?, ?, ?, 'review','operation','review','failed',NULL),
              (?, ?, ?, 'requirement','operation','release','failed',NULL),
              (?, ?, ?, 'requirement','delivery',NULL,'failed',NULL),
              (?, ?, ?, 'requirement','operation','review','failed',now()),
              (?, 'another-requirement', ?, 'requirement','operation','review','failed',NULL)`,
				uuid.NewString(), id, nid, uuid.NewString(), id, nid, uuid.NewString(), id, nid, uuid.NewString(), id, nid, uuid.NewString(), nid)
		}
		goResult := resolveRequirementReviewResult(id, []types.LifecyclePhase{{PhaseCode: "REVIEW", Cards: cards}}, items)
		if goResult != tt.want {
			t.Fatalf("%s detail=%s want=%s", tt.name, goResult, tt.want)
		}
		expected[id] = goResult
	}
	l := &BatchAPILogic{ctx: ctx, svcCtx: &svc.ServiceContext{DefaultDB: db}}
	results, err := l.loadRequirementReviewResults(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(results, expected) {
		t.Fatalf("SQL/list projection=%v detail=%v", results, expected)
	}
	for _, value := range []string{"passed", "failed", "unreviewed"} {
		got := requirementInformationFilterIDs(t, db, QueryFilterNode{Field: "review_result", Operator: "equals", Value: value})
		want := []string{}
		for id, result := range expected {
			if result == value {
				want = append(want, id)
			}
		}
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("filter %s got=%v want=%v", value, got, want)
		}
	}
	resolved, _ := (queryrequirement.ReviewResultResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	from := requirementInformationFrom(resolved)
	var grouped []struct {
		Value string
		Count int
	}
	if err := db.Raw("SELECT " + resolved.Expression + " AS value, COUNT(DISTINCT r.id) AS count" + from + " GROUP BY " + resolved.Expression).Scan(&grouped).Error; err != nil {
		t.Fatal(err)
	}
	total := 0
	expectedCounts := map[string]int{}
	for _, result := range expected {
		expectedCounts[result]++
	}
	for _, group := range grouped {
		total += group.Count
		if group.Count != expectedCounts[group.Value] {
			t.Fatalf("group %s count=%d want=%d", group.Value, group.Count, expectedCounts[group.Value])
		}
	}
	if total != len(ids) {
		t.Fatalf("groups duplicated requirements: total=%d want=%d", total, len(ids))
	}
	// The projection works with aliases other than r and remains one row per ID.
	custom, _ := (queryrequirement.ReviewResultResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "custom_req"})
	var count int64
	query := strings.Replace(requirementInformationFrom(custom), "requirements AS r", "requirements AS custom_req", 1)
	if err := db.Raw("SELECT COUNT(*)" + query).Scan(&count).Error; err != nil || count != int64(len(ids)) {
		t.Fatalf("custom alias count=%d err=%v", count, err)
	}
}

func requirementInformationFrom(resolved *queryengine.ResolvedField) string {
	from := " FROM requirements AS r"
	for _, join := range resolved.Joins {
		from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
	}
	return from
}

func requirementInformationFilterIDs(t *testing.T, db *gorm.DB, filter QueryFilterNode) []string {
	t.Helper()
	state := newQueryBuildState(queryrequirement.RequirementResource)
	logic := &SearchQueryLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
	req := &QuerySearchRequest{Entity: "requirement", Filter: filter}
	if err := logic.validateRequestKeys(req, state); err != nil {
		t.Fatal(err)
	}
	condition, args, err := logic.buildFilterSQL(&filter, state)
	if err != nil {
		t.Fatal(err)
	}
	from := requirementInformationFrom(&queryengine.ResolvedField{Joins: state.joinList()})
	ids := []string{}
	if err := db.Raw("SELECT DISTINCT r.id::text"+from+" WHERE "+condition+" ORDER BY r.id::text", args...).Scan(&ids).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestRequirementInformationFiltersSortAndGroupsIntegration(t *testing.T) {
	db := requirementInformationTestDB(t)
	ids := []string{}
	for i := 0; i < 5; i++ {
		ids = append(ids, fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1))
	}
	requirementInformationExec(t, db, `INSERT INTO requirements(id,info_review_requirement_type,info_review_complexity,info_review_client_types,info_review_sites) VALUES
      (?, '其它','L1',ARRAY['web','BE'],ARRAY['MAIN','AU']),
      (?, '平台配置/研发基建/统一化','L2',ARRAY['APP'],ARRAY['AU']),
      (?, '其它','L3',ARRAY['web','H5'],ARRAY[]::text[]),
      (?, NULL,'L4',ARRAY[]::text[],NULL),
      (?, '',NULL,NULL,ARRAY[]::text[])`, ids[0], ids[1], ids[2], ids[3], ids[4])
	cases := []struct {
		key, op string
		value   any
		matches []int
	}{
		{"info_review_requirement_type", "equals", "其它", []int{0, 2}},
		{"info_review_requirement_type", "not_equals", "其它", []int{1, 3, 4}},
		{"info_review_complexity", "in", []any{"L2", "L3"}, []int{1, 2}},
		{"info_review_complexity", "is_empty", nil, []int{4}},
		{"info_review_complexity", "is_not_empty", nil, []int{0, 1, 2, 3}},
		{"info_review_client_types", "equals", "web", []int{0, 2}},
		{"info_review_client_types", "not_equals", "web", []int{1, 3, 4}},
		{"info_review_client_types", "in", []any{"BE", "APP"}, []int{0, 1}},
		{"info_review_client_types", "all_not_in", []any{"web", "BE"}, []int{1, 3, 4}},
		{"info_review_client_types", "is_empty", nil, []int{3, 4}},
		{"info_review_client_types", "is_not_empty", nil, []int{0, 1, 2}},
		{"info_review_sites", "equals", "AU", []int{0, 1}},
		{"info_review_sites", "is_empty", nil, []int{2, 3, 4}},
	}
	for _, tt := range cases {
		t.Run(tt.key+"/"+tt.op, func(t *testing.T) {
			got := requirementInformationFilterIDs(t, db, QueryFilterNode{Field: tt.key, Operator: tt.op, Value: tt.value})
			want := []string{}
			for _, i := range tt.matches {
				want = append(want, ids[i])
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got=%v want=%v", got, want)
			}
		})
	}
	combined := QueryFilterNode{Logic: "AND", Children: []QueryFilterNode{
		{Field: "info_review_complexity", Operator: "in", Value: []any{"L1", "L2"}},
		{Field: "info_review_client_types", Operator: "equals", Value: "web"},
	}}
	if got := requirementInformationFilterIDs(t, db, combined); !reflect.DeepEqual(got, ids[:1]) {
		t.Fatalf("combined=%v", got)
	}
	fields := newQueryBuildState(queryrequirement.RequirementResource).fieldMap
	complexity, _ := fields["info_review_complexity"].Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	for _, dir := range []string{"ASC", "DESC"} {
		got := []string{}
		from := requirementInformationFrom(complexity)
		if err := db.Raw("SELECT r.id::text" + from + " ORDER BY " + complexity.Expression + " " + dir + " NULLS LAST, r.id").Scan(&got).Error; err != nil {
			t.Fatal(err)
		}
		want := append([]string{}, ids...)
		if dir == "DESC" {
			want = []string{ids[3], ids[2], ids[1], ids[0], ids[4]}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("sort %s=%v want=%v", dir, got, want)
		}
	}
	clients, _ := fields["info_review_client_types"].Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	var groups []struct {
		Value sql.NullString
		Count int
	}
	if err := db.Raw("SELECT " + clients.Expression + " AS value,COUNT(DISTINCT r.id) AS count" + requirementInformationFrom(clients) + " GROUP BY " + clients.Expression).Scan(&groups).Error; err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, g := range groups {
		counts[g.Value.String] = g.Count
	}
	if !reflect.DeepEqual(counts, map[string]int{"web": 2, "BE": 1, "APP": 1, "H5": 1, "": 2}) {
		t.Fatalf("client groups=%v", counts)
	}
	// Sorting a multi-value field must not add its unnest JOIN or duplicate rows across pages.
	pageIDs := []string{}
	for offset := 0; offset < len(ids); offset += 2 {
		page := []string{}
		if err := db.Raw("SELECT r.id::text FROM requirements r ORDER BY "+clients.SortExpression+" ASC NULLS LAST,r.id LIMIT 2 OFFSET ?", offset).Scan(&page).Error; err != nil {
			t.Fatal(err)
		}
		pageIDs = append(pageIDs, page...)
	}
	sort.Strings(pageIDs)
	if !reflect.DeepEqual(pageIDs, ids) {
		t.Fatalf("paginated client sort=%v", pageIDs)
	}
	// Preserve null, empty array and actual multi-value storage without writes from query operations.
	var saved pq.StringArray
	if err := db.Raw("SELECT info_review_client_types FROM requirements WHERE id=?", ids[0]).Row().Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]string(saved), []string{"web", "BE"}) {
		t.Fatalf("query changed saved clients=%v", saved)
	}
}
