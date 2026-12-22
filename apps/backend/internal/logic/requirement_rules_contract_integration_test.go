package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	reqsource "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// This test creates tables, so the DSN must name a dedicated empty test database.
func TestRequirementRulesRepositorySnapshotIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_CONTRACT_DSN")
	if dsn == "" {
		t.Skip("REQ3436_CONTRACT_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	fixture, err := os.ReadFile("testdata/requirement_rules_contract.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(fixture))
	migration, err := os.ReadFile("../../sql/migrations/20260915_requirement_template_task_rules.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	exec(string(migration))
	ctx := context.Background()
	conn := sqlx.NewSqlConn("postgres", dsn)
	roleID := uuid.NewString()
	exec("INSERT INTO roles(id,role_key) VALUES($1,'PD')", roleID)
	rules := fmt.Sprintf(`[{"ruleKey":"pd-design","title":"方案设计","roleId":%q,"taskKind":"delivery"}]`, roleID)
	input := repo.RequirementTemplateWriteInput{TemplateKey: "contract", Name: "contract", Version: 1, Status: "PUBLISHED", Phases: []repo.RequirementTemplatePhaseWriteInput{{PhaseCode: "RESEARCH", PhaseName: "设计", PhaseOrder: 1, Nodes: []repo.RequirementTemplateNodeWriteInput{{RoleID: roleID, Category: "PD", NodeCode: "design", Title: "需求设计", Series: "P", NodeType: "TASK", SortOrder: 1, DefaultTaskRules: rules, StatusText: "需求设计"}}}}}
	templates := repo.NewModelRequirementTemplateRepository(conn)
	tpl, err := templates.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON := func(got, want string) {
		t.Helper()
		var a, b any
		if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
			t.Fatal(got, want)
		}
		aa, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		if string(aa) != string(bb) {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	assertJSON(tpl.Phases[0].Nodes[0].DefaultTaskRules, rules)
	sc := &svc.ServiceContext{}
	sc.RequirementPhasesModel = model.NewRequirementPhasesModel(conn)
	sc.RequirementNodesModel = model.NewRequirementNodesModel(conn)
	l := &LifecycleAPILogic{ctx: ctx, svcCtx: sc}
	reqID := uuid.NewString()
	if err = l.ensureRequirementWorkflowStructureFromTemplate(reqID, tpl, map[string]types.LifecycleCardState{}, nil); err != nil {
		t.Fatal(err)
	}
	nodes, err := sc.RequirementNodesModel.FindByRequirement(ctx, reqID)
	if err != nil || len(nodes) != 1 {
		t.Fatal(nodes, err)
	}
	assertJSON(nodes[0].DefaultTaskRules.String, rules)
	input.Phases[0].Nodes[0].DefaultTaskRules = "[]"
	if _, err = templates.Replace(ctx, tpl.ID, input); err != nil {
		t.Fatal(err)
	}
	fresh, err := templates.FindByID(ctx, tpl.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(fresh.Phases[0].Nodes[0].DefaultTaskRules, "[]")
	saved, err := sc.RequirementNodesModel.FindOne(ctx, nodes[0].Id)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(saved.DefaultTaskRules.String, rules)

	// Exercise the real resolver JOINs against mixed legacy/new values, not a standalone CASE.
	for i, status := range []any{"需求设计", "UI设计", "设计中", nil, "发布中"} {
		id := uuid.NewString()
		nodeID := uuid.NewString()
		code := fmt.Sprintf("legacy-%d", i)
		exec("INSERT INTO requirement_template_nodes(id,template_phase_id,node_code,status_text) VALUES($1,$2,$3,$4)", uuid.NewString(), fresh.Phases[0].ID, code, status)
		exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,node_code) VALUES($1,$2,$3,$4)", nodeID, id, saved.RequirementPhaseId, code)
		state := "IN_PROGRESS"
		if i == 4 {
			state = "DONE"
		}
		exec("INSERT INTO requirements(id,status,current_visible_node_id,template_id) VALUES($1,$2,$3,$4)", id, state, nodeID, tpl.ID)
	}
	resolved, err := (reqsource.CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	from := " FROM requirements r"
	for _, j := range resolved.Joins {
		from += fmt.Sprintf(" %s JOIN %s %s ON %s", j.Type, j.Table, j.Alias, j.On)
	}
	for _, tc := range []struct {
		predicate string
		want      int
	}{{" = '设计中'", 3}, {" <> '设计中'", 1}, {" NOT IN ('设计中')", 1}, {" IS NULL", 1}} {
		var count int
		if err = db.QueryRow("SELECT count(*)" + from + " WHERE " + resolved.Expression + tc.predicate).Scan(&count); err != nil || count != tc.want {
			t.Fatalf("%s: %d %v", tc.predicate, count, err)
		}
	}
	rows, err := db.Query("SELECT r.id" + from + " WHERE " + resolved.Expression + " = '设计中' ORDER BY r.id LIMIT 2 OFFSET 2")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for rows.Next() {
		n++
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if n != 1 {
		t.Fatal("page count", n)
	}
	rows, err = db.Query("SELECT " + resolved.Expression + ", count(*)" + from + " GROUP BY " + resolved.Expression)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	groups := map[string]int{}
	for rows.Next() {
		var s sql.NullString
		var count int
		if err = rows.Scan(&s, &count); err != nil {
			t.Fatal(err)
		}
		groups[s.String] = count
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if groups["设计中"] != 3 || groups[""] != 1 || groups["completed"] != 1 || len(groups) != 3 {
		t.Fatal(groups)
	}
}
