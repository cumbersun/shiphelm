package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestV2WorkloadPostgres(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated req6943_test required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Error)})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != "req6943_test" {
		t.Fatal("dedicated test database required")
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.AutoMigrate(&model.Mission{}, &model.MissionBusiness{}, &model.MissionMember{}))
	must(tx.Exec("ALTER TABLE missions ALTER COLUMN estimate_days TYPE numeric(10,2) USING estimate_days::numeric").Error)
	// AutoMigrate infers text from Go strings; the deployed Mission identity columns are UUID.
	must(tx.Exec(`ALTER TABLE missions ALTER COLUMN id TYPE uuid USING id::uuid, ALTER COLUMN space_id TYPE uuid USING space_id::uuid, ALTER COLUMN iteration_id TYPE uuid USING NULLIF(iteration_id,'')::uuid;
	ALTER TABLE mission_business ALTER COLUMN mission_id TYPE uuid USING mission_id::uuid, ALTER COLUMN business_id TYPE uuid USING business_id::uuid;
	ALTER TABLE mission_members ALTER COLUMN mission_id TYPE uuid USING mission_id::uuid, ALTER COLUMN user_id TYPE uuid USING user_id::uuid;
 ALTER TABLE users ALTER COLUMN id TYPE uuid USING id::uuid;
 ALTER TABLE artifacts_owner_bindings ALTER COLUMN artifact_id TYPE uuid USING artifact_id::uuid, ALTER COLUMN owner_id TYPE uuid USING owner_id::uuid;
 ALTER TABLE task_owner_bindings ALTER COLUMN task_id TYPE uuid USING task_id::uuid, ALTER COLUMN owner_id TYPE uuid USING owner_id::uuid;
 ALTER TABLE task_artifacts ALTER COLUMN id TYPE uuid USING id::uuid, ALTER COLUMN task_id TYPE uuid USING NULLIF(task_id,'')::uuid;`).Error)

	must(tx.Exec(`
 CREATE TABLE IF NOT EXISTS mission_acceptance_records(mission_id uuid PRIMARY KEY,reviewer_id uuid,result text);
 CREATE TABLE IF NOT EXISTS projects(id uuid PRIMARY KEY,space_id uuid,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS requirements(id uuid PRIMARY KEY,title text,summary text,requirement_no text,project_id uuid,priority text,status text,lead_business_id uuid,business_id uuid,iteration_id uuid,created_by text,pm_user_id uuid,proposer_user_id uuid,extra jsonb DEFAULT '{}',deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS work_items(id uuid PRIMARY KEY,requirement_id varchar,requirement_node_id varchar,work_item_no text,work_item_type text,title text,description text,assignee_user_id varchar,status text,created_at timestamptz,started_at timestamptz,completed_at timestamptz,updated_at timestamptz,planned_start_at timestamptz,planned_end_at timestamptz,estimate_days numeric,extra jsonb DEFAULT '{}',created_by text,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS bugs(id uuid PRIMARY KEY,bug_no text,title text,space_id uuid,primary_business_id varchar,requirement_id uuid,project_id uuid,assignee_user_id varchar,discoverer_id varchar,created_by text,watchers jsonb DEFAULT '[]',status text,severity text,bug_type text,client_type text,discovery_method text,discovery_phase text,iteration_id uuid,created_at timestamptz,updated_at timestamptz,closed_at timestamptz,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS bug_work_items(bug_id uuid,work_item_id uuid);
	 CREATE TABLE IF NOT EXISTS bug_business(bug_id uuid,business_id uuid);
	 CREATE TABLE IF NOT EXISTS requirement_business(requirement_id uuid,business_id uuid);
	 CREATE TABLE IF NOT EXISTS requirement_participants(requirement_id uuid,user_id uuid,deleted_at timestamptz);
	 CREATE TABLE IF NOT EXISTS requirement_nodes(id uuid,requirement_id uuid,deleted_at timestamptz);
	 CREATE TABLE IF NOT EXISTS requirement_node_members(requirement_node_id uuid,user_id uuid,deleted_at timestamptz);
 `).Error)
	actor, space, hidden, req, project, biz := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO users(id,username) VALUES(?,'统计经办人')", actor).Error)
	must(tx.Exec("INSERT INTO projects(id,space_id) VALUES(?,?)", project, space).Error)
	must(tx.Exec("INSERT INTO requirements(id,project_id,priority,lead_business_id,created_by) VALUES(?,?,'P1',?,?)", req, project, biz, actor).Error)
	now := time.Date(2026, 11, 6, 15, 59, 0, 0, time.UTC)
	for i := 0; i < 153; i++ {
		status := "pending"
		if i < 50 {
			status = "completed"
		}
		if i == 50 {
			status = "skipped"
		}
		if i == 51 {
			status = "future_unknown"
		}
		var estimate any = 0.0
		if i%3 == 0 {
			estimate = nil
		}
		var completed any
		if status == "completed" {
			completed = now.Add(-24 * time.Hour)
		}
		must(tx.Exec("INSERT INTO work_items(id,requirement_id,work_item_no,work_item_type,title,status,assignee_user_id,created_at,updated_at,planned_end_at,estimate_days,completed_at) VALUES(?,?,?,'review','统计',?,?,?,?,'2026-11-05',?,?)", uuid.NewString(), req, "WI-"+uuid.NewString(), status, actor, now.Add(-10*24*time.Hour), now, estimate, completed).Error)
	}
	// A requirement in an unauthorized second space must not leak.
	must(tx.Exec("INSERT INTO projects(id,space_id) VALUES(?,?)", hidden, hidden).Error)
	must(tx.Exec("INSERT INTO requirements(id,project_id,priority,created_by) VALUES(?,?,'P0',?)", hidden, hidden, hidden).Error)
	must(tx.Exec("INSERT INTO work_items(id,requirement_id,work_item_no,title,status,created_at,updated_at) VALUES(?,?,'WI-hidden','secret','pending',?,?)", hidden, hidden, now, now).Error)
	sameSpaceHidden := uuid.NewString()
	must(tx.Exec("INSERT INTO requirements(id,project_id,priority,created_by) VALUES(?,?,'P0',?)", sameSpaceHidden, project, hidden).Error)
	must(tx.Exec("INSERT INTO work_items(id,requirement_id,work_item_no,title,status,created_at,updated_at) VALUES(?,?,'WI-hidden-same-space','secret','pending',?,?)", sameSpaceHidden, sameSpaceHidden, now, now).Error)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, space)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{space}, "authorized_business_ids": []string{biz}})
	service := &svc.ServiceContext{DefaultDB: tx}
	service.MissionsModel = model.NewMissionModel(tx)
	l := NewAgentMCPLogic(ctx, service)
	l.now = func() time.Time { return now }
	stats, err := l.QueryWorkload(&AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, GroupBy: []string{"state"}})
	must(err)
	summary := stats["summary"].(map[string]any)
	if missionCount(summary["total"]) != 153 || missionCount(summary["completed"]) != 50 || missionCount(summary["completion_denominator"]) != 151 || missionCount(summary["unknown"]) != 1 {
		t.Fatalf("incorrect counts: %v", summary)
	}
	detail := AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, Mode: "detail", Limit: 10}
	seen := map[string]bool{}
	for {
		page, e := l.QueryWorkload(&detail)
		must(e)
		if missionCount(page["total"]) != 153 {
			t.Fatal(page)
		}
		for _, r := range page["items"].([]map[string]any) {
			id := r["id"].(string)
			if seen[id] {
				t.Fatal("duplicate page row")
			}
			seen[id] = true
		}
		if page["has_more"] != true {
			break
		}
		detail.Cursor = page["next_cursor"].(string)
	}
	if len(seen) != 153 {
		t.Fatalf("lost rows %d", len(seen))
	}
	for _, g := range stats["groups"].([]map[string]any) {
		d := g["down_drill"].(AgentWorkloadRequest)
		page, e := l.QueryWorkload(&d)
		must(e)
		if missionCount(page["total"]) != missionCount(g["total"]) {
			t.Fatal("group drill mismatch", g, page)
		}
	}
	for _, g := range stats["age_buckets"].([]map[string]any) {
		d := g["down_drill"].(AgentWorkloadRequest)
		page, e := l.QueryWorkload(&d)
		must(e)
		if missionCount(page["total"]) != missionCount(g["count"]) {
			t.Fatal("age drill mismatch")
		}
	}
	bad := AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, Mode: "detail", Limit: 10, Cursor: detail.Cursor, Keyword: "different"}
	if _, e := l.QueryWorkload(&bad); e == nil {
		t.Fatal("filter-changing cursor accepted")
	}
	// Owner missions use a separate bounded query, not FindBoardMissions full load.
	for i := 0; i < 13; i++ {
		id := uuid.NewString()
		must(tx.Exec("INSERT INTO missions(id,space_id,title,status,priority,mission_no,created_at,updated_at) VALUES(?,?,'独立任务','pending','P2',nextval('mission_no_seq'),?,?)", id, space, now, now).Error)
		must(tx.Exec("INSERT INTO mission_members(id,mission_id,user_id,member_type,created_at,updated_at) VALUES(?,?,?,'OWNER',?,?)", uuid.NewString(), id, actor, now, now).Error)
	}
	b := types.AgentWorkbenchBoardRequest{}
	b.ResourceTypes = []string{"mission"}
	b.Status = "pending"
	b.PageSize = 5
	board, err := l.QueryWorkbenchBoard(&b)
	must(err)
	if board.Columns[0].Count != 13 || len(board.Columns[0].Rows) != 5 || board.Columns[0].Rows[0].WorkItemID != "" {
		t.Fatal("mission board identity/page", board)
	}
	b.Cursor = board.Columns[0].NextCursor
	board, err = l.QueryWorkbenchBoard(&b)
	must(err)
	if len(board.Columns[0].Rows) != 5 {
		t.Fatal("mission next page", board)
	}
	combined, e := l.QueryWorkload(&AgentWorkloadRequest{GroupBy: []string{"assignee_user"}, Trend: &AgentMissionTrend{Field: "created_at", Bucket: "week", From: "2026-10-01", To: "2026-11-30"}})
	must(e)
	if missionCount(combined["summary"].(map[string]any)["total"]) != 166 {
		t.Fatal("combined count", combined)
	}
	groups := combined["groups"].([]map[string]any)
	if len(groups) != 1 || groups[0]["dimensions"].(map[string]any)["assignee_user"].(map[string]any)["label"] != "统计经办人" {
		t.Fatal("missing person label", groups)
	}
	for _, period := range combined["trend"].(map[string]any)["items"].([]map[string]any) {
		d := period["down_drill"].(AgentWorkloadRequest)
		page, e := l.QueryWorkload(&d)
		must(e)
		if missionCount(page["total"]) != missionCount(period["total"]) {
			t.Fatal("trend drill mismatch", period, page)
		}
	}
	// Returned arguments must remain valid JSON inputs: omit empty optional maps rather than null.
	raw, e := json.Marshal(combined["down_drill"])
	must(e)
	var wire map[string]any
	must(json.Unmarshal(raw, &wire))
	if _, exists := wire["resource_filters"]; exists {
		t.Fatal("empty filters leaked", string(raw))
	}

	service.WorkbenchBoardRepo = repo.NewWorkbenchBoardRepository(tx)
	for i := 0; i < 7; i++ {
		must(tx.Exec("INSERT INTO bugs(id,bug_no,title,space_id,status,severity,assignee_user_id,created_at,updated_at) VALUES(?,?,'独立缺陷',?,'new','major',?,?,?)", uuid.NewString(), fmt.Sprintf("BUG-%d", i+1), space, actor, now, now).Error)
	}
	bugReq := types.AgentWorkbenchBoardRequest{ResourceTypes: []string{"bug"}, Status: "pending", PageSize: 3}
	bugSeen := map[string]bool{}
	for {
		board, e := l.QueryWorkbenchBoard(&bugReq)
		must(e)
		col := board.Columns[0]
		if col.Count != 7 || len(col.Rows) > 3 {
			t.Fatal("unbounded bug page", col)
		}
		for _, row := range col.Rows {
			if row.WorkItemID != "" || row.BugID == "" || row.EntityType != "bug" || bugSeen[row.BugID] {
				t.Fatal("bug identity/repetition", row)
			}
			bugSeen[row.BugID] = true
		}
		if col.NextCursor == "" {
			break
		}
		bugReq.Cursor = col.NextCursor
	}
	if len(bugSeen) != 7 {
		t.Fatal("missing bug page", len(bugSeen))
	}
	mixedReq := types.AgentWorkbenchBoardRequest{ResourceTypes: []string{"mission", "bug"}, Status: "pending", PageSize: 5}
	mixedSeen := map[string]bool{}
	for {
		board, e := l.QueryWorkbenchBoard(&mixedReq)
		must(e)
		col := board.Columns[0]
		if col.Count != 20 || len(col.Rows) > 5 {
			t.Fatal("mixed page total", col)
		}
		for _, row := range col.Rows {
			key := row.EntityType + row.EntityID
			if mixedSeen[key] {
				t.Fatal("mixed duplicate", key)
			}
			mixedSeen[key] = true
		}
		if col.NextCursor == "" {
			break
		}
		mixedReq.Cursor = col.NextCursor
	}
	if len(mixedSeen) != 20 {
		t.Fatal("lost mixed rows", len(mixedSeen))
	}

	// Production-sized candidate set, real authorization, strict database time budget.
	must(tx.Exec(`INSERT INTO work_items(id,requirement_id,work_item_no,work_item_type,title,status,assignee_user_id,created_at,updated_at,planned_end_at,estimate_days)
	 SELECT md5(?||i::text)::uuid,CASE WHEN i%2=0 THEN ? ELSE ? END,'WI-'||(10000+i),'review','批量统计','pending',?,?::timestamptz-interval '10 days',?::timestamptz,'2026-11-05'::timestamptz,0.1 FROM generate_series(1,6000)i`, actor, req, sameSpaceHidden, actor, now, now).Error)
	must(tx.Exec("ANALYZE work_items; SET LOCAL statement_timeout='3s'").Error)
	capture := &captureSQLLogger{}
	service.DefaultDB = tx.Session(&gorm.Session{Logger: capture})
	started := time.Now()
	volume, e := l.QueryWorkload(&AgentWorkloadRequest{GroupBy: []string{"entity_type", "status"}, Trend: &AgentMissionTrend{Field: "created_at", Bucket: "week", From: "2026-10-01", To: "2026-11-30"}})
	must(e)
	if missionCount(volume["summary"].(map[string]any)["total"]) != 3166 {
		t.Fatal("volume permission/count regression", volume["summary"])
	}
	aggregateStatements := 0
	for _, statement := range capture.statements {
		if strings.Contains(statement, "WITH visible_tasks AS MATERIALIZED") {
			aggregateStatements++
		}
	}
	if aggregateStatements != 1 {
		t.Fatalf("summary/groups/trend/buckets need one shared scan, got %d", aggregateStatements)
	}
	payload, e := json.Marshal(volume)
	must(e)
	t.Logf("6000 additional WI / authorized total=3166 / one aggregate SQL / elapsed=%s / response_bytes=%d", time.Since(started), len(payload))
	// Selective detail drills must stay bounded and retain the same permission
	// set under the same database budget, including cursor and empty buckets.
	drill := AgentWorkloadRequest{Mode: "detail", AgeBucket: "8_30", Limit: 100}
	first, e := l.QueryWorkload(&drill)
	must(e)
	if missionCount(first["total"]) != 3101 || len(first["items"].([]map[string]any)) != 100 || first["has_more"] != true {
		t.Fatal("volume age drill mismatch")
	}
	ids := map[string]bool{}
	for _, row := range first["items"].([]map[string]any) {
		ids[fmt.Sprint(row["entity_type"], row["id"])] = true
	}
	drill.Cursor = first["next_cursor"].(string)
	second, e := l.QueryWorkload(&drill)
	must(e)
	if missionCount(second["total"]) != 3101 || len(second["items"].([]map[string]any)) != 100 {
		t.Fatal("volume age cursor mismatch")
	}
	for _, row := range second["items"].([]map[string]any) {
		if ids[fmt.Sprint(row["entity_type"], row["id"])] {
			t.Fatal("volume drill duplicated cursor boundary")
		}
	}
	empty, e := l.QueryWorkload(&AgentWorkloadRequest{Mode: "detail", AgeBucket: "31_90", Limit: 100})
	must(e)
	if missionCount(empty["total"]) != 0 || len(empty["items"].([]map[string]any)) != 0 || empty["has_more"] != false {
		t.Fatal("empty age drill changed contract")
	}

	beforeMIS := len(capture.statements)
	_, e = l.SearchMissions(&AgentMissionListRequest{SummaryOnly: true, GroupBy: []string{"assignee_user"}, Trend: &AgentMissionTrend{Field: "created_at", Bucket: "week", From: "2026-10-01", To: "2026-11-30"}})
	must(e)
	sharedMIS := 0
	for _, statement := range capture.statements[beforeMIS:] {
		if strings.Contains(statement, "WITH visible_tasks AS MATERIALIZED") {
			sharedMIS++
		}
	}
	if sharedMIS != 1 {
		t.Fatalf("MIS statistics repeated its base instead of sharing one aggregate SQL: %d", sharedMIS)
	}

	testWorkloadBugLinkedVolume(t, tx, l, actor, hidden, space, biz, now)

}
