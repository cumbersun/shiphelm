package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAgentMissionPostgres(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL req6943_test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(6)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var name string
	must(db.Raw("SELECT current_database()").Scan(&name).Error)
	if name != "req6943_test" {
		t.Fatal("requires dedicated req6943_test database")
	}
	must(db.AutoMigrate(&model.Mission{}, &model.MissionBusiness{}, &model.MissionMember{}, &model.ArtifactOwnerBinding{}, &model.TaskOwnerBinding{}))
	must(db.Exec(`ALTER TABLE missions ALTER COLUMN estimate_days TYPE numeric(10,2) USING estimate_days::numeric;
 CREATE SEQUENCE IF NOT EXISTS public.mission_no_seq;
 CREATE UNIQUE INDEX IF NOT EXISTS req6943_members_identity ON mission_members(mission_id,user_id,member_type);
 CREATE TABLE IF NOT EXISTS public.users(id text PRIMARY KEY,user_key text DEFAULT '',username text DEFAULT '',avatar_url text,department text,status text DEFAULT 'ACTIVE',last_login_at timestamptz,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by text,updated_by text,deleted_at timestamptz,extra jsonb DEFAULT '{}');
 CREATE TABLE IF NOT EXISTS public.audit_logs(id uuid DEFAULT gen_random_uuid() PRIMARY KEY,resource_type text,resource_id text,action_type text,actor_id text,actor_name text,actor_ip text,prev_state jsonb,context jsonb,created_at timestamptz DEFAULT now());
 CREATE TABLE IF NOT EXISTS public.spaces(id text PRIMARY KEY,name text,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS public.business(id text PRIMARY KEY,parent_id text,name text,description text DEFAULT '',status text DEFAULT 'ACTIVE',iteration_mode text DEFAULT 'none',created_by text,updated_by text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS public.space_business(space_id text,business_id text,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS public.iterations(id text PRIMARY KEY,name text,iteration_type text,deleted_at timestamptz);
 CREATE TABLE IF NOT EXISTS public.task_artifacts(id text PRIMARY KEY,task_id text,status text,artifact_type text,deleted_at timestamptz);
 TRUNCATE public.missions,public.mission_members,public.mission_business,public.users,public.audit_logs,public.spaces,public.business,public.space_business,public.artifacts_owner_bindings,public.task_owner_bindings,public.task_artifacts;
 `).Error)
	actor, biz, space, other, hiddenBiz := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO users(id,username) VALUES(?,'本人'),(?,'同事')", actor, other).Error)
	must(db.Exec("INSERT INTO spaces(id,name) VALUES(?,'本轮隔离空间')", space).Error)
	must(db.Exec("INSERT INTO business(id,name) VALUES(?,'可见业务'),(?,'不可见业务')", biz, hiddenBiz).Error)
	must(db.Exec("INSERT INTO space_business(space_id,business_id) VALUES(?,?),(?,?)", space, biz, space, hiddenBiz).Error)
	service := &svc.ServiceContext{DefaultDB: db}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	service.BusinessRepo = repo.NewBusinessRepository(db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, space)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{space}, "authorized_business_ids": []string{biz}})
	l := NewAgentMCPLogic(ctx, service)
	l.now = func() time.Time { return time.Date(2026, 11, 6, 15, 59, 59, 0, time.UTC) }
	request := func(tool string, args any) *types.AgentWriteRequest {
		encoded, _ := json.Marshal(args)
		return &types.AgentWriteRequest{Arguments: encoded, MCPContext: types.AgentMCPContext{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), SourceApp: "agent-mcp", RequestID: uuid.NewString(), MCPTool: tool}}
	}
	createReq := request("codrive.mission.create", map[string]any{"title": "创建与回读", "lead_business_id": biz, "planned_start_at": "2026-11-06", "planned_end_at": "2026-11-08"})
	createReq.MCPContext.IdempotencyKey = "req6943-create"
	created, err := l.WriteMission("create", "", createReq)
	must(err)
	if !created.OK {
		t.Fatal(created)
	}
	result := created.Result.(map[string]any)
	id := result["id"].(string)
	if result["priority"] != "P2" || result["status"] != "pending" || result["assigneeUserId"] != actor || result["estimateDays"] != float64(3) {
		t.Fatalf("default result %+v", result)
	}
	if _, err := l.GetMission(result["missionNo"].(string)); err != nil {
		t.Fatal("MIS-number read", err)
	}
	byNumber, err := l.SearchMissions(&AgentMissionListRequest{Keyword: result["missionNo"].(string)})
	must(err)
	if missionCount(byNumber["total"]) != 1 {
		t.Fatal("MIS-number search missed created mission", byNumber)
	}
	// Exact request retry replays the existing task and persists the new action_id audit.
	replayReq := request("codrive.mission.create", map[string]any{"title": "创建与回读", "lead_business_id": biz, "planned_start_at": "2026-11-06", "planned_end_at": "2026-11-08"})
	replayReq.MCPContext.IdempotencyKey = "req6943-create"
	replay, err := l.WriteMission("create", "", replayReq)
	must(err)
	if replay.Result.(map[string]any)["id"] != id {
		t.Fatal("duplicate task created")
	}
	action, err := l.GetActionResult(replayReq.MCPContext.ActionID)
	must(err)
	if action.Status != "succeeded" {
		t.Fatal(action)
	}
	update := func(patch map[string]any, version string) (*types.AgentActionResponse, error) {
		return l.WriteMission("update", id, request("codrive.mission.update", map[string]any{"mission_id": id, "expected_updated_at": version, "patch": patch}))
	}
	version := result["updatedAt"].(string)
	_, err = update(map[string]any{"priority": "P1", "lead_business_id": uuid.NewString()}, version)
	if err == nil {
		t.Fatal("invalid business accepted")
	}
	unchanged, err := l.GetMission(id)
	must(err)
	if unchanged["priority"] != "P2" {
		t.Fatal("failed patch partially committed")
	}
	changed, err := update(map[string]any{"estimate_days": nil, "member_changes": []map[string]any{{"operation": "add", "member_type": "WATCHER", "user_ids": []string{other}}}}, version)
	must(err)
	if changed.Result.(map[string]any)["estimateDays"] != nil {
		t.Fatal("estimate clear was not persisted")
	}
	_, err = update(map[string]any{"priority": "P1"}, version)
	if !errors.Is(err, ErrObjectVersionConflict) {
		t.Fatal("stale confirmed version accepted", err)
	}
	// A viewer with only business visibility cannot edit another person's mission.
	viewerCtx := context.WithValue(ctx, ctxkey.UserIDKey, other)
	viewer := NewAgentMCPLogic(viewerCtx, service)
	next := changed.Result.(map[string]any)
	_, err = viewer.WriteMission("update", id, request("codrive.mission.update", map[string]any{"mission_id": id, "expected_updated_at": next["updatedAt"], "patch": map[string]any{"priority": "P1"}}))
	if !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatal("read visibility gave edit permission", err)
	}
	// Exercise the same persisted task through the Agent adapter under each trusted
	// server-side role. No shared-environment credentials or grants are changed.
	for _, tc := range []struct {
		name, user, member string
		permissions        map[string]interface{}
		readable, editable bool
	}{
		{"creator", actor, "", nil, true, true},
		{"owner", other, "OWNER", nil, true, true},
		{"participant", other, "PARTICIPANT", nil, true, false},
		{"watcher with business", other, "WATCHER", map[string]interface{}{"authorized_space_ids": []string{space}, "authorized_business_ids": []string{biz}}, true, false},
		{"watcher without scope", other, "WATCHER", nil, false, false},
		{"business reader", other, "", map[string]interface{}{"authorized_space_ids": []string{space}, "authorized_business_ids": []string{biz}}, true, false},
		{"unrelated reader", other, "", nil, false, false},
		{"system administrator", other, "", map[string]interface{}{"is_system_admin": true}, true, true},
		{"task space administrator", other, "", map[string]interface{}{"managed_space_ids": []string{space}}, true, true},
		{"other space administrator", other, "", map[string]interface{}{"managed_space_ids": []string{uuid.NewString()}}, false, false},
	} {
		t.Run("persisted permission matrix/"+tc.name, func(t *testing.T) {
			must(db.Exec("DELETE FROM mission_members WHERE mission_id=? AND user_id=?", id, other).Error)
			// A task has exactly one OWNER. Transfer only our local fixture owner
			// before testing the assignee; duplicate owners would test bad data.
			must(db.Exec("DELETE FROM mission_members WHERE mission_id=? AND member_type='OWNER'", id).Error)
			ownerID := actor
			if tc.member == "OWNER" {
				ownerID = other
			}
			must(db.Exec("INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES(?,?,?,'OWNER')", uuid.NewString(), id, ownerID).Error)
			if tc.member != "" && tc.member != "OWNER" {
				must(db.Exec("INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES(?,?,?,?)", uuid.NewString(), id, other, tc.member).Error)
			}
			caseCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.user)
			caseCtx = context.WithValue(caseCtx, ctxkey.CallerSpaceIDKey, space)
			caseCtx = context.WithValue(caseCtx, ctxkey.PermissionDataKey, tc.permissions)
			candidate := NewAgentMCPLogic(caseCtx, service)
			_, readErr := candidate.GetMission(id)
			if tc.readable && readErr != nil {
				t.Fatalf("expected readable: %v", readErr)
			}
			if !tc.readable && !errors.Is(readErr, ErrMissionPermissionDenied) {
				t.Fatalf("expected read denial: %v", readErr)
			}
			before, getErr := l.GetMission(id)
			must(getErr)
			response, writeErr := candidate.WriteMission("update", id, request("codrive.mission.update", map[string]any{"mission_id": id, "expected_updated_at": before["updatedAt"], "patch": map[string]any{"title": "permission matrix " + tc.name}}))
			if tc.editable && (writeErr != nil || response == nil || !response.OK) {
				t.Fatalf("expected permitted update: %v", writeErr)
			}
			if !tc.editable && !errors.Is(writeErr, ErrMissionPermissionDenied) {
				t.Fatalf("expected write denial: %v", writeErr)
			}
			after, getErr := l.GetMission(id)
			must(getErr)
			if !tc.editable && (after["title"] != before["title"] || after["updatedAt"] != before["updatedAt"]) {
				t.Fatal("denied update changed persisted task")
			}
		})
	}
	// Restore only our fixture memberships and use the latest successful version.
	must(db.Exec("DELETE FROM mission_members WHERE mission_id=? AND user_id=?", id, other).Error)
	next, err = l.GetMission(id)
	must(err)
	// Final artifact protection, then normal permitted deletion, each through the actual transaction.
	artifact := uuid.NewString()
	must(db.Exec("INSERT INTO task_artifacts(id,status,artifact_type) VALUES(?,'ACTIVE','FINAL')", artifact).Error)
	must(db.Exec("INSERT INTO artifacts_owner_bindings(id,artifact_id,owner_type,owner_id) VALUES(?,?,'mission',?)", uuid.NewString(), artifact, id).Error)
	deleteReq := request("codrive.mission.delete", map[string]any{"mission_id": id, "expected_updated_at": next["updatedAt"]})
	_, err = l.WriteMission("delete", id, deleteReq)
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatal("protected mission deleted", err)
	}
	must(db.Exec("UPDATE task_artifacts SET deleted_at=now() WHERE id=?", artifact).Error)
	_, err = l.WriteMission("delete", id, request("codrive.mission.delete", map[string]any{"mission_id": id, "expected_updated_at": next["updatedAt"]}))
	must(err)
	if _, err := l.GetMission(id); !errors.Is(err, model.ErrMissionNotFound) {
		t.Fatal("soft-deleted mission readable", err)
	}
	// More than one detail page; multiple members must not multiply aggregate counts.
	for i := 0; i < 153; i++ {
		mid := uuid.NewString()
		status := "pending"
		end := "2026-11-05"
		if i%3 == 1 {
			status = "in_progress"
			end = "2026-11-06"
		}
		if i%3 == 2 {
			status = "completed"
			end = "2026-11-07"
		}
		must(db.Exec("INSERT INTO missions(id,space_id,mission_no,title,priority,status,planned_start_at,planned_end_at,created_by,created_at,updated_at,completed_at,estimate_days) VALUES(?,?,?,?,?,?,(?::date::timestamp AT TIME ZONE 'UTC'),(?::date::timestamp AT TIME ZONE 'UTC'),?,'2026-11-06 01:00:00+08','2026-11-06 01:00:00+08',CASE WHEN ?='completed' THEN '2026-11-06 02:00:00+08'::timestamptz ELSE NULL END,2)", mid, space, fmt.Sprint(1000+i), "统计样本", "P2", status, "2026-11-01", end, actor, status).Error)
		must(db.Exec("INSERT INTO mission_business(mission_id,business_id,business_type) VALUES(?,?,'LEAD')", mid, biz).Error)
		for _, role := range []string{"OWNER", "PARTICIPANT", "WATCHER"} {
			must(db.Exec("INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES(?,?,?,?)", uuid.NewString(), mid, actor, role).Error)
		}
	}
	hidden := uuid.NewString()
	must(db.Exec("INSERT INTO missions(id,space_id,mission_no,title,status,priority,created_by) VALUES(?,?,'9999','统计样本','pending','P0',?)", hidden, space, other).Error)
	must(db.Exec("INSERT INTO mission_business(mission_id,business_id,business_type) VALUES(?,?,'LEAD')", hidden, hiddenBiz).Error)
	statsReq := &AgentMissionListRequest{Keyword: "统计样本", SummaryOnly: true, GroupBy: []string{"assignee_user"}}
	stats, err := l.SearchMissions(statsReq)
	must(err)
	summary := stats["summary"].(map[string]any)
	for key, want := range map[string]int64{"total": 153, "pending": 51, "in_progress": 51, "completed": 51, "overdue": 51, "due_today": 51, "open": 102} {
		if missionCount(summary[key]) != want {
			t.Fatalf("%s got %v want %d", key, summary[key], want)
		}
	}
	amount, err := strconv.ParseFloat(fmt.Sprint(summary["open_estimate_days"]), 64)
	must(err)
	if amount != 204 {
		t.Fatalf("member joins multiplied estimates: %v", amount)
	}
	if !strings.Contains(fmt.Sprint(summary["groups"]), "本人") {
		t.Fatal("group label missing", summary["groups"])
	}
	for _, risk := range []string{"overdue", "due_today", "open"} {
		detail, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "统计样本", Risk: risk, Limit: 10})
		must(err)
		if missionCount(detail["total"]) != missionCount(summary[risk]) {
			t.Fatalf("risk %s detail=%v summary=%v", risk, detail["total"], summary[risk])
		}
	}
	first, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "统计样本", Limit: 100})
	must(err)
	if len(first["items"].([]map[string]any)) != 100 {
		t.Fatal("wrong first page")
	}
	cursor := first["next_cursor"].(string)
	second, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "统计样本", Limit: 100, Cursor: cursor})
	must(err)
	if len(second["items"].([]map[string]any)) != 53 {
		t.Fatal("wrong second page")
	}
	if _, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "different", Cursor: cursor}); err == nil {
		t.Fatal("cursor reused across filters")
	}
	trend, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "统计样本", SummaryOnly: true, Trend: &AgentMissionTrend{Field: "completed_at", Bucket: "day", From: "2026-11-06", To: "2026-11-06"}})
	must(err)
	if missionCount(trend["summary"].(map[string]any)["total"]) != 51 {
		t.Fatal("completed trend uses wrong date field", trend)
	}
	// Empty denominator, nullable estimates, zero estimates and historical unassigned tasks.
	empty, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "没有任何匹配结果", SummaryOnly: true})
	must(err)
	if empty["summary"].(map[string]any)["completion_rate"] != nil {
		t.Fatal("empty completion rate must be null", empty)
	}
	for i := 0; i < 2; i++ {
		boundaryID := uuid.NewString()
		var estimate any
		if i == 1 {
			estimate = 0
		}
		must(db.Exec("INSERT INTO missions(id,space_id,mission_no,title,status,priority,created_by,estimate_days) VALUES(?,?,?,'边界样本','pending','P1',?,?)", boundaryID, space, fmt.Sprint(2000+i), actor, estimate).Error)
		must(db.Exec("INSERT INTO mission_business(mission_id,business_id,business_type) VALUES(?,?,'LEAD')", boundaryID, biz).Error)
	}
	boundary, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "边界样本", SummaryOnly: true})
	must(err)
	for key, want := range map[string]int64{"total": 2, "unscheduled": 2, "unassigned": 2, "open_missing_estimate_count": 1, "overdue": 0} {
		if missionCount(boundary["summary"].(map[string]any)[key]) != want {
			t.Fatalf("boundary %s: %v", key, boundary)
		}
	}
	// The returned drill-down can be reused verbatim, including an unfiltered summary.
	allStats, err := l.SearchMissions(&AgentMissionListRequest{SummaryOnly: true})
	must(err)
	drillJSON, err := json.Marshal(allStats["summary"].(map[string]any)["down_drill"])
	must(err)
	var drill AgentMissionListRequest
	must(json.Unmarshal(drillJSON, &drill))
	drilled, err := l.SearchMissions(&drill)
	must(err)
	if missionCount(drilled["total"]) != missionCount(allStats["summary"].(map[string]any)["total"]) {
		t.Fatal("unfiltered drill mismatch", drilled)
	}
	// Local midnight switches calendar risks, not the timestamp at UTC midnight.
	l.now = func() time.Time { return time.Date(2026, 11, 6, 16, 0, 0, 0, time.UTC) }
	afterMidnight, err := l.SearchMissions(&AgentMissionListRequest{Keyword: "统计样本", SummaryOnly: true})
	must(err)
	if missionCount(afterMidnight["summary"].(map[string]any)["overdue"]) != 102 || missionCount(afterMidnight["summary"].(map[string]any)["due_today"]) != 0 {
		t.Fatal("UTC+8 date boundary", afterMidnight)
	}
	// Multi-space links use each row's actual space, even when query.SpaceID is empty.
	cross, err := l.SearchMissions(&AgentMissionListRequest{AllVisibleSpaces: true, Keyword: "统计样本", Limit: 1})
	must(err)
	link, err := url.Parse(cross["items"].([]map[string]any)[0]["url"].(string))
	must(err)
	if link.Query().Get("spaceId") != space {
		t.Fatal("multi-space link lost space", link)
	}
	if _, err := l.SearchMissions(&AgentMissionListRequest{SpaceID: uuid.NewString()}); err == nil {
		t.Fatal("unauthorized space accepted")
	}
	// Persisted completion is final and cannot be deleted or reopened.
	completeCreated, err := l.WriteMission("create", "", request("codrive.mission.create", map[string]any{"title": "完成保护样本", "lead_business_id": biz}))
	must(err)
	completeData := completeCreated.Result.(map[string]any)
	completeID := completeData["id"].(string)
	completed, err := l.WriteMission("update", completeID, request("codrive.mission.update", map[string]any{"mission_id": completeID, "expected_updated_at": completeData["updatedAt"], "patch": map[string]any{"status": "completed"}}))
	must(err)
	completedData := completed.Result.(map[string]any)
	if completedData["completedAt"] == nil {
		t.Fatal("completion time not persisted")
	}
	_, err = l.WriteMission("delete", completeID, request("codrive.mission.delete", map[string]any{"mission_id": completeID, "expected_updated_at": completedData["updatedAt"]}))
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatal("completed mission deleted", err)
	}
	_, err = l.WriteMission("update", completeID, request("codrive.mission.update", map[string]any{"mission_id": completeID, "expected_updated_at": completedData["updatedAt"], "patch": map[string]any{"status": "pending"}}))
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatal("completed mission reopened", err)
	}
	// Migration catalog is repeatable, without permission-group grants.
	must(db.Exec(`CREATE TABLE IF NOT EXISTS permission_items(id uuid DEFAULT gen_random_uuid(),item_key text UNIQUE,name text,api_path text,http_method text,resource_type text,operation_type text,description text,deleted_at timestamptz,updated_at timestamptz DEFAULT now());
CREATE TABLE IF NOT EXISTS audit_rules(id uuid DEFAULT gen_random_uuid(),method text,path_pattern text,enabled bool,resource_type text,action_type text,description text,priority int,field_extractors jsonb,display_fields jsonb,prev_state_config jsonb,updated_at timestamptz DEFAULT now(),UNIQUE(method,path_pattern));`).Error)
	migration, err := os.ReadFile("../../sql/migrations/add_agent_mission_capabilities.sql")
	must(err)
	for i := 0; i < 2; i++ {
		must(db.Exec(string(migration)).Error)
	}
	var permissions, rules int64
	must(db.Table("permission_items").Where("item_key IN ?", []string{"AGENT_MISSION_LIST", "AGENT_MISSION_GET", "AGENT_MISSION_CREATE", "AGENT_MISSION_UPDATE", "AGENT_MISSION_DELETE"}).Count(&permissions).Error)
	must(db.Table("audit_rules").Where("action_type IN ?", []string{"AGENT_MISSION_CREATE", "AGENT_MISSION_UPDATE", "AGENT_MISSION_DELETE"}).Count(&rules).Error)
	if permissions != 5 || rules != 3 {
		t.Fatalf("migration duplicated catalog: %d %d", permissions, rules)
	}
	// Audit persistence failure must roll back the business object too.
	must(db.Exec(`CREATE OR REPLACE FUNCTION req6943_reject_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test audit failure'; END $$;
CREATE TRIGGER req6943_reject_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION req6943_reject_audit();`).Error)
	_, auditErr := l.WriteMission("create", "", request("codrive.mission.create", map[string]any{"title": "审计失败必须回滚", "lead_business_id": biz}))
	must(db.Exec("DROP TRIGGER req6943_reject_audit ON audit_logs; DROP FUNCTION req6943_reject_audit()").Error)
	if auditErr == nil {
		t.Fatal("audit failure accepted")
	}
	var rolledBack int64
	must(db.Model(&model.Mission{}).Where("title=?", "审计失败必须回滚").Count(&rolledBack).Error)
	if rolledBack != 0 {
		t.Fatal("audit failure committed mission")
	}
	// Raw source row is absent from all further aggregate results after deletion.
	var active int64
	must(db.Model(&model.Mission{}).Where("id=? AND deleted_at IS NULL", id).Count(&active).Error)
	if active != 0 {
		t.Fatal("deleted task remained active")
	}
}
