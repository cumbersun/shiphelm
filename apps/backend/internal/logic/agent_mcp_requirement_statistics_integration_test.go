package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRequirementStatisticsPostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_STATISTICS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	var name string
	if err = db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("requires test database", err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ddl, err := os.ReadFile("testdata/agent_requirement_statistics.sql")
	must(t, err)
	must(t, tx.Exec(string(ddl)).Error)
	projectA, projectB := uuid.NewString(), uuid.NewString()
	must(t, tx.Exec("INSERT INTO projects(id,space_id) VALUES(?,'33333333-3333-4333-8333-333333333333'),(?,'44444444-4444-4444-8444-444444444444')", projectA, projectB).Error)
	must(t, tx.Exec("INSERT INTO business(id,name) VALUES('11111111-1111-4111-8111-111111111111','业务A'),('22222222-2222-4222-8222-222222222222','不可见业务')").Error)
	insert := func(status, complexity, biz, project, day string) string {
		t.Helper()
		id := uuid.NewString()
		must(t, tx.Exec("INSERT INTO requirements(id,status,extra,info_review_complexity,lead_business_id,business_id,project_id,created_by,updated_at,released_date) VALUES(?,?,'{}',?,?,?,?,'other',now(),?::date)", id, status, complexity, biz, biz, project, day).Error)
		return id
	}
	for i := 0; i < 153; i++ {
		insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-11-01")
	}
	for _, label := range []string{"预发测试中", "线上验收"} {
		id := insert("ACTIVE", "L3", "11111111-1111-4111-8111-111111111111", projectB, "2026-11-01")
		phase, template, tp := uuid.NewString(), uuid.NewString(), uuid.NewString()
		must(t, tx.Exec("UPDATE requirements SET template_id=? WHERE id=?", template, id).Error)
		must(t, tx.Exec("INSERT INTO requirement_phases(id,phase_code,phase_order) VALUES(?,'phase',1)", phase).Error)
		must(t, tx.Exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,node_code,status,sort_order,skip_task_generation) VALUES(?,?,?,'node','pending',1,true)", uuid.NewString(), id, phase).Error)
		must(t, tx.Exec("INSERT INTO requirement_template_phases(id,template_id,phase_code) VALUES(?,?,'phase')", tp, template).Error)
		must(t, tx.Exec("INSERT INTO requirement_template_nodes(template_phase_id,node_code,status_text) VALUES(?,'node',?)", tp, label).Error)
	}
	insert("DONE", "L2", "22222222-2222-4222-8222-222222222222", projectB, "2026-11-01")
	insert("DONE", "L1", "11111111-1111-4111-8111-111111111111", projectA, "2026-11-01")
	insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-10-01")
	deleted := insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-11-01")
	must(t, tx.Exec("UPDATE requirements SET deleted_at=now() WHERE id=?", deleted).Error)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer")
	ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, "33333333-3333-4333-8333-333333333333")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"11111111-1111-4111-8111-111111111111"}, "authorized_space_ids": []string{"33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"}})
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
	var req types.AgentRequirementListRequest
	must(t, json.Unmarshal([]byte(`{"summary_only":true,"all_visible_spaces":true,"complexities":["L2","L3"],"workflow_statuses":["预发测试中","发布中","completed"],"group_by":["lead_business","complexity","workflow_status"],"released_date_from":"2026-10-23","released_date_to":"2026-11-05","limit":1}`), &req))
	result, err := logic.SearchRequirements(&req)
	must(t, err)
	if result.Total != 155 || len(result.Requirements) != 0 || result.Truncated {
		t.Fatalf("all visible aggregate must be 155 with no rows: %+v", result)
	}
	raw, err := json.Marshal(result)
	must(t, err)
	var view struct {
		Summary struct {
			Groups []struct {
				Count      int `json:"count"`
				Dimensions map[string]struct {
					Key   string `json:"key"`
					Label string `json:"label"`
				} `json:"dimensions"`
			} `json:"groups"`
		} `json:"summary"`
	}
	must(t, json.Unmarshal(raw, &view))
	counts := map[string]int{}
	for _, g := range view.Summary.Groups {
		counts[g.Dimensions["workflow_status"].Key] += g.Count
		if g.Dimensions["lead_business"].Label != "业务A" {
			t.Fatal(string(raw))
		}
	}
	if counts["completed"] != 153 || counts["发布中"] != 1 || counts["预发测试中"] != 1 {
		t.Fatal(string(raw))
	}
	var oracle int64
	must(t, tx.Raw("SELECT count(*) FROM requirements WHERE deleted_at IS NULL AND lead_business_id='11111111-1111-4111-8111-111111111111' AND info_review_complexity IN ('L2','L3') AND released_date BETWEEN '2026-10-23' AND '2026-11-05'").Scan(&oracle).Error)
	if int(oracle) != result.Total {
		t.Fatalf("oracle %d result %d", oracle, result.Total)
	}
	t.Run("default space narrowing and explicit space", func(t *testing.T) {
		scoped := req
		scoped.AllVisibleSpaces = false
		got, err := logic.SearchRequirements(&scoped)
		must(t, err)
		if got.Total != 153 {
			t.Fatalf("default page scope lost: %d", got.Total)
		}
		scoped.SpaceID = agentRequirementListString("44444444-4444-4444-8444-444444444444")
		got, err = logic.SearchRequirements(&scoped)
		must(t, err)
		if got.Total != 2 {
			t.Fatalf("explicit scope: %d", got.Total)
		}
	})
	t.Run("multiple explicit spaces", func(t *testing.T) {
		scoped := req
		scoped.AllVisibleSpaces = false
		scoped.SpaceIDs = []string{"33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"}
		got, err := logic.SearchRequirements(&scoped)
		must(t, err)
		if got.Total != 155 {
			t.Fatal(got.Total)
		}
	})
	t.Run("empty scope never grants cross-space access", func(t *testing.T) {
		emptyCtx := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
		got, err := NewAgentMCPLogic(emptyCtx, &svc.ServiceContext{DefaultDB: tx}).SearchRequirements(&req)
		must(t, err)
		if got.Total != 0 || len(got.Requirements) != 0 {
			t.Fatalf("permission leak: %+v", got)
		}
	})
	t.Run("missing scope and database fail closed", func(t *testing.T) {
		unscoped := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer")
		for _, sc := range []*svc.ServiceContext{{DefaultDB: tx}, {}} {
			if _, err := NewAgentMCPLogic(unscoped, sc).SearchRequirements(&req); err == nil {
				t.Fatal("statistics silently ignored missing dependencies")
			}
		}
	})
	t.Run("business filter and zero matches", func(t *testing.T) {
		filtered := req
		filtered.LeadBusinessIDs = []string{"22222222-2222-4222-8222-222222222222"}
		got, err := logic.SearchRequirements(&filtered)
		must(t, err)
		if got.Total != 0 {
			t.Fatal("inaccessible filter widened permissions")
		}
		filtered.LeadBusinessIDs = []string{"11111111-1111-4111-8111-111111111111"}
		got, err = logic.SearchRequirements(&filtered)
		must(t, err)
		if got.Total != 155 {
			t.Fatal(got.Total)
		}
	})
	t.Run("participant duplicates and null business counted once", func(t *testing.T) {
		id := insert("DONE", "L2", "", projectB, "2026-11-01")
		must(t, tx.Exec("INSERT INTO requirement_participants(requirement_id,user_id) VALUES(?,'viewer'),(?,'viewer')", id, id).Error)
		got, err := logic.SearchRequirements(&req)
		must(t, err)
		if got.Total != 156 {
			t.Fatal(got.Total)
		}
		found := false
		for _, group := range got.Summary.Groups {
			if group.Dimensions["lead_business"].Key == "" {
				found = true
				if group.Count != 1 || group.Dimensions["lead_business"].Label != "未归属" {
					t.Fatal(group)
				}
			}
		}
		if !found {
			t.Fatal("unassigned business omitted")
		}
		must(t, tx.Exec("DELETE FROM requirement_participants WHERE requirement_id=?", id).Error)
		must(t, tx.Exec("DELETE FROM requirements WHERE id=?", id).Error)
	})
	t.Run("business read config uses role table", func(t *testing.T) {
		must(t, tx.Exec("INSERT INTO requirement_business_line(requirement_id,business_id,business_type) SELECT id,lead_business_id,'LEAD' FROM requirements").Error)
		sc := &svc.ServiceContext{DefaultDB: tx}
		sc.Config.RequirementBusinessReadFromTable = "requirement_business_line"
		got, err := NewAgentMCPLogic(ctx, sc).SearchRequirements(&req)
		must(t, err)
		if got.Total != 155 {
			t.Fatal(got.Total)
		}
		for _, group := range got.Summary.Groups {
			if group.Dimensions["lead_business"].Label != "业务A" {
				t.Fatal(group)
			}
		}
	})

	t.Run("generic field filter and grouping", func(t *testing.T) {
		var generic types.AgentRequirementListRequest
		must(t, json.Unmarshal([]byte(`{"summary_only":true,"all_visible_spaces":true,"filter":{"logic":"AND","children":[{"field":"priority","operator":"equals","value":"P1"},{"field":"info_review_complexity","operator":"equals","value":"L1"}]},"group_by":["priority","info_review_complexity"]}`), &generic))
		got, err := logic.SearchRequirements(&generic)
		must(t, err)
		if got.Total != 1 || len(got.Requirements) != 0 {
			t.Fatalf("generic filtering lost: %+v", got)
		}
	})
	t.Run("lead and initiator are separate reporting perspectives", func(t *testing.T) {
		id := insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-11-01")
		must(t, tx.Exec("UPDATE requirements SET business_id='22222222-2222-4222-8222-222222222222' WHERE id=?", id).Error)
		defer tx.Exec("DELETE FROM requirements WHERE id=?", id)
		for _, dimension := range []string{"lead_business", "initiator_business"} {
			filtered := req
			filtered.GroupBy = []string{dimension}
			filtered.InitiatorBusinessIDs = []string{"22222222-2222-4222-8222-222222222222"}
			got, err := logic.SearchRequirements(&filtered)
			must(t, err)
			if got.Total != 1 || len(got.Summary.Groups) != 1 {
				t.Fatalf("business perspective total: %+v", got)
			}
			want := "业务A"
			if dimension == "initiator_business" {
				want = "不可见业务"
			}
			if got.Summary.Groups[0].Dimensions[dimension].Label != want {
				t.Fatal(got.Summary.Groups)
			}
		}
	})
	t.Run("generic creation time is independent of release date", func(t *testing.T) {
		id := insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-09-01")
		defer tx.Exec("DELETE FROM requirements WHERE id=?", id)
		filtered := types.AgentRequirementListRequest{SummaryOnly: true, AllVisibleSpaces: true,
			GroupBy: []string{"priority"}, Filter: &types.AgentRequirementStatisticsFilter{
				Field: "created_at", Operator: "between", Value: []any{"2026-10-23", "2026-11-05"},
			}}
		for _, tc := range []struct {
			at   string
			want int
		}{{"2026-10-22T16:00:00Z", 1}, {"2026-11-05T15:59:59.999999Z", 1}, {"2026-11-05T16:00:00Z", 0}} {
			must(t, tx.Exec("UPDATE requirements SET created_at=?::timestamptz WHERE id=?", tc.at, id).Error)
			got, err := logic.SearchRequirements(&filtered)
			must(t, err)
			if got.Total != tc.want {
				t.Fatalf("creation filter %s: want %d got %d", tc.at, tc.want, got.Total)
			}
		}
	})
	t.Run("multi value grouping counts each requirement once", func(t *testing.T) {
		must(t, tx.Exec("CREATE TEMP TABLE tags(id uuid,name text,deleted_at timestamptz) ON COMMIT DROP; CREATE TEMP TABLE requirement_tags(requirement_id uuid,tag_id uuid,deleted_at timestamptz) ON COMMIT DROP").Error)
		id := insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-11-01")
		defer tx.Exec("DELETE FROM requirements WHERE id=?", id)
		for _, name := range []string{"标签甲", "标签乙"} {
			tag := uuid.NewString()
			must(t, tx.Exec("INSERT INTO tags(id,name) VALUES(?,?)", tag, name).Error)
			must(t, tx.Exec("INSERT INTO requirement_tags(requirement_id,tag_id) VALUES(?,?),(?,?)", id, tag, id, tag).Error)
		}
		filtered := req
		filtered.GroupBy = []string{"tags"}
		filtered.Filter = &types.AgentRequirementStatisticsFilter{Field: "tags", Operator: "is_not_empty"}
		got, err := logic.SearchRequirements(&filtered)
		must(t, err)
		if got.Total != 1 || len(got.Summary.Groups) != 1 || got.Summary.Groups[0].Count != 1 {
			t.Fatalf("multi-value group double counted: %+v", got)
		}
		label := got.Summary.Groups[0].Dimensions["tags"].Label
		if !strings.Contains(label, "标签甲") || !strings.Contains(label, "标签乙") {
			t.Fatal(label)
		}
	})
	t.Run("historical stage entry independent of current status", func(t *testing.T) {
		must(t, tx.Exec("CREATE TEMP TABLE activity_outbox(event_payload jsonb,created_at timestamptz DEFAULT now()) ON COMMIT DROP").Error)
		id := insert("DONE", "L2", "11111111-1111-4111-8111-111111111111", projectA, "2026-09-01")
		payload := func(stage, at string) string {
			b, _ := json.Marshal(CreateActivityEventCommand{ObjectType: "requirement", ObjectID: id, EventType: "requirement_status_changed", Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", OldValue: "开发中", NewValue: stage}}}})
			var m map[string]any
			json.Unmarshal(b, &m)
			m["occurredAt"] = at
			b, _ = json.Marshal(m)
			return string(b)
		}
		for _, pair := range [][2]string{{"预发测试中", "2026-10-30T10:00:00+08:00"}, {"预发测试中", "2026-11-01T10:00:00+08:00"}, {"发布中", "2026-11-02T10:00:00+08:00"}, {"已完成", "2026-11-03T10:00:00+08:00"}, {"测试中", "2026-10-01T10:00:00+08:00"}} {
			must(t, tx.Exec("INSERT INTO activity_outbox(event_payload) VALUES(?::jsonb)", payload(pair[0], pair[1])).Error)
		}
		var historical types.AgentRequirementListRequest
		must(t, json.Unmarshal([]byte(`{"summary_only":true,"all_visible_spaces":true,"complexities":["L2","L3"],"entered_stages":{"from":"2026-10-23","to":"2026-11-05","statuses":["预发测试中","发布中","completed"]},"group_by":["lead_business","entered_workflow_status"]}`), &historical))
		probe := &captureSQLLogger{}
		historicalLogic := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx.Session(&gorm.Session{Logger: probe})})
		got, err := historicalLogic.SearchRequirements(&historical)
		must(t, err)
		if len(probe.statements) != 1 {
			t.Fatalf("history totals and groups must share one database snapshot, got %d statements", len(probe.statements))
		}
		if got.Total != 1 || len(got.Summary.Groups) != 3 {
			t.Fatalf("historical unique total / per-stage groups: %+v", got)
		}
		for _, group := range got.Summary.Groups {
			if group.Count != 1 {
				t.Fatal("repeat stage entry counted twice", group)
			}
		}
		must(t, tx.Exec("DELETE FROM activity_outbox").Error)
		for _, tc := range []struct {
			at   string
			want int
		}{
			{"2026-10-22T15:59:59.999999Z", 0},
			{"2026-10-22T16:00:00Z", 1},
			{"2026-11-05T15:59:59.999999Z", 1},
			{"2026-11-05T16:00:00Z", 0},
		} {
			must(t, tx.Exec("INSERT INTO activity_outbox(event_payload) VALUES(?::jsonb)", payload("已完成", tc.at)).Error)
			got, err := logic.SearchRequirements(&historical)
			must(t, err)
			if got.Total != tc.want {
				t.Fatalf("UTC+8 boundary %s: want %d got %d", tc.at, tc.want, got.Total)
			}
			must(t, tx.Exec("DELETE FROM activity_outbox").Error)
		}
		// A display-name alias change within the same stage is not a fresh entry.
		must(t, tx.Exec("INSERT INTO activity_outbox(event_payload) VALUES(jsonb_set(?::jsonb, '{detail,changes,0,oldValue}', '\"线上验收\"'::jsonb))", payload("发布中", "2026-11-03T10:00:00+08:00")).Error)
		got, err = logic.SearchRequirements(&historical)
		must(t, err)
		if got.Total != 0 {
			t.Fatal("same normalized stage counted as a transition", got)
		}
		// Reopening a node is not proof that the requirement changed workflow
		// stage. Production has node-only records without a before/after snapshot.
		must(t, tx.Exec("INSERT INTO activity_outbox(event_payload) VALUES(?::jsonb)", `{"objectType":"requirement","objectId":"`+id+`","eventType":"requirement_node_reopened","occurredAt":"2026-11-03T10:00:00+08:00","detail":{"changes":[{"field":"node","oldValue":"done","newValue":"需求发布"}]}}`).Error)
		got, err = logic.SearchRequirements(&historical)
		must(t, err)
		if got.Total != 0 || !strings.Contains(got.Summary.CountBasis, "没有明确状态快照") {
			t.Fatal("node-only history was guessed as a stage entry", got)
		}
	})

}

// A larger, skewed history with real permission predicates catches plans that
// repeatedly expand JSON for every visible requirement. It never uses prod data.
func TestRequirementStatisticsHistoryVolumePostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_STATISTICS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	var name string
	if err = db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("requires test database", err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ddl, err := os.ReadFile("testdata/agent_requirement_statistics.sql")
	must(err)
	must(tx.Exec(string(ddl)).Error)
	must(tx.Exec(`INSERT INTO projects(id,space_id) VALUES ('33333333-3333-4333-8333-333333333333','33333333-3333-4333-8333-333333333333');
 INSERT INTO business(id,name) VALUES ('11111111-1111-4111-8111-111111111111','可见'),('22222222-2222-4222-8222-222222222222','不可见');
 INSERT INTO requirements(id,status,priority,extra,info_review_complexity,business_id,lead_business_id,project_id,created_by)
 SELECT md5(i::text)::uuid,'DONE','P1','{}','L2',
 CASE WHEN i%2=1 THEN '11111111-1111-4111-8111-111111111111' ELSE '22222222-2222-4222-8222-222222222222' END,
 CASE WHEN i%2=1 THEN '11111111-1111-4111-8111-111111111111' ELSE '22222222-2222-4222-8222-222222222222' END,
 '33333333-3333-4333-8333-333333333333','other' FROM generate_series(1,6000) i;
 CREATE TEMP TABLE activity_outbox(event_payload jsonb) ON COMMIT DROP;
 INSERT INTO activity_outbox(event_payload)
 SELECT jsonb_build_object('objectType','requirement','objectId',r.id::text,'eventType','requirement_status_changed',
 'occurredAt','2026-11-01T10:00:00+08:00','detail',jsonb_build_object('changes',jsonb_build_array(
 jsonb_build_object('field','status','oldValue','开发中','newValue',stage))))
 FROM requirements r CROSS JOIN generate_series(1,8) repeats CROSS JOIN unnest(ARRAY['预发测试中','发布中','DONE']) stage;
 ANALYZE requirements; ANALYZE activity_outbox;
 SET LOCAL statement_timeout='3s'`).Error)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"11111111-1111-4111-8111-111111111111"}})
	probe := &captureSQLLogger{}
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx.Session(&gorm.Session{Logger: probe})})
	var req types.AgentRequirementListRequest
	must(json.Unmarshal([]byte(`{"summary_only":true,"all_visible_spaces":true,"complexities":["L2","L3"],"entered_stages":{"from":"2026-10-23","to":"2026-11-05","statuses":["预发测试中","发布中","completed"]}}`), &req))
	for _, groups := range [][]string{nil, {"lead_business", "complexity", "entered_workflow_status"}, {"initiator_business", "entered_workflow_status"}, {"priority", "entered_workflow_status"}} {
		req.GroupBy = groups
		must(tx.SavePoint("volume_query").Error)
		started := time.Now()
		got, err := logic.SearchRequirements(&req)
		if err != nil {
			must(tx.RollbackTo("volume_query").Error)
			var plan []string
			must(tx.Raw("EXPLAIN " + probe.statements[len(probe.statements)-1]).Scan(&plan).Error)
			t.Log(strings.Join(plan, "\n"))
			t.Fatal(err)
		}
		t.Logf("6000 requirements / 144000 events / groups=%v elapsed=%s", groups, time.Since(started))
		if got.Total != 3000 || len(got.Requirements) != 0 {
			t.Fatalf("wrong permission-filtered total: %+v", got)
		}
		if len(groups) > 0 && len(got.Summary.Groups) != 3 {
			t.Fatalf("wrong history group count: %+v", got.Summary)
		}
		for _, group := range got.Summary.Groups {
			if group.Count != 3000 {
				t.Fatal(group)
			}
		}
	}
}
