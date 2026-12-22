package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRuleMemberLinkageIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id text,role_id uuid,node_code text,title text,status text,skip_task_generation bool,default_task_rules jsonb,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,work_item_type text,title text,assignee_user_id text,status text,extra jsonb,created_at timestamptz,updated_at timestamptz,started_at timestamptz,completed_at timestamptz,deleted_at timestamptz,task_kind text,task_sub_type text,source_task_rule_key text,release_tag text) ON COMMIT DROP;
 CREATE TEMP TABLE task_artifacts(id uuid,work_item_id text,artifact_type text,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_tasks(id uuid,work_item_id text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_assets(id uuid,requirement_task_id uuid,deleted_at timestamptz) ON COMMIT DROP;`)
	pd, qc := uuid.NewString(), uuid.NewString()
	node, req, user := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO roles VALUES(?,'PD',NULL),(?,'QC',NULL)", pd, qc)
	rules, _ := json.Marshal([]templaterules.Rule{{RuleKey: "pd-design", Title: "方案设计", RoleID: pd, TaskKind: "delivery"}, {RuleKey: "pd-accept", Title: "PD验收", RoleID: pd, TaskKind: "operation", TaskSubType: "review"}, {RuleKey: "qc-test", Title: "测试", RoleID: qc, TaskKind: "delivery"}})
	exec("INSERT INTO requirement_nodes VALUES(?,?,?,'test','测试验证','pending',false,?,NULL)", node, req, qc, string(rules))
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: tx}}
	both := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{user}}, {RoleKey: "QC", Users: []string{user}}}
	onlyQC := both[1:]
	count := func(want int64) {
		t.Helper()
		var got int64
		if err := tx.Raw("SELECT count(*) FROM work_items WHERE deleted_at IS NULL").Scan(&got).Error; err != nil || got != want {
			t.Fatalf("count=%d want=%d err=%v", got, want, err)
		}
	}
	if err = l.syncTasksFromMembersDelta(req, nil, both); err != nil {
		t.Fatal(err)
	}
	count(3)
	// Same-role watchers followed by enabling UI must not change task assignments.
	watcher := types.CreateLifecycleProjectMemberRoleGroup{RoleKey: "PD", MemberType: "WATCHER", Users: []string{uuid.NewString()}}
	for _, oldMembers := range [][]types.CreateLifecycleProjectMemberRoleGroup{
		append(append([]types.CreateLifecycleProjectMemberRoleGroup{}, both...), watcher),
		append([]types.CreateLifecycleProjectMemberRoleGroup{watcher}, both...),
	} {
		newMembers := append(append([]types.CreateLifecycleProjectMemberRoleGroup{}, both...), types.CreateLifecycleProjectMemberRoleGroup{RoleKey: "UI"})
		if err = l.syncTasksFromMembersDelta(req, oldMembers, newMembers); err != nil {
			t.Fatal(err)
		}
		count(3)
	}
	if err = l.syncTasksFromMembersDelta(req, nil, both); err != nil {
		t.Fatal(err)
	}
	count(3)
	var titles []string
	tx.Raw("SELECT title FROM work_items WHERE task_kind='operation'").Scan(&titles)
	if len(titles) != 1 || titles[0] != "PD验收" {
		t.Fatal(titles)
	}
	// Same node and same user, different rules resolve to different roles.
	var roles []string
	if err = tx.Raw(`SELECT r.role_key FROM work_items wi JOIN requirement_nodes rn ON rn.id::text=wi.requirement_node_id JOIN roles r ON r.id::text=` + taskRoleIDSQL + ` ORDER BY wi.source_task_rule_key`).Scan(&roles).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(roles) != "[PD PD QC]" {
		t.Fatal(roles)
	}
	manual := uuid.NewString()
	exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,work_item_type,status) VALUES(?,?,?,?,'requirement','completed')", manual, req, node, user)
	if err = l.syncTasksFromMembersDelta(req, both, onlyQC); err != nil {
		t.Fatal(err)
	}
	count(2) // QC and manual remain.
	if err = l.syncTasksFromMembersDelta(req, onlyQC, both); err != nil {
		t.Fatal(err)
	}
	count(4) // Removed default tasks can be restored.
	exec("UPDATE work_items SET status='completed' WHERE source_task_rule_key='pd-accept'")
	exec("SAVEPOINT removal")
	if err = l.syncTasksFromMembersDelta(req, both, onlyQC); err == nil {
		t.Fatal("completed rule task must block member removal")
	}
	exec("ROLLBACK TO SAVEPOINT removal")
	count(4)
	exec("UPDATE work_items SET status='pending' WHERE source_task_rule_key='pd-accept'")
	artifactID := uuid.NewString()
	var designID string
	tx.Raw("SELECT id::text FROM work_items WHERE source_task_rule_key='pd-design' AND deleted_at IS NULL").Scan(&designID)
	exec("INSERT INTO task_artifacts VALUES(?,?,'FINAL','ACTIVE',NULL)", artifactID, designID)
	if err = l.syncTasksFromMembersDelta(req, both, onlyQC); err == nil {
		t.Fatal("final artifact must block member removal")
	}
	count(4)
	// An explicit empty rule list does not fall back to the node's QC role.
	exec("INSERT INTO requirement_nodes VALUES(?,?,?,'empty','空规则','pending',false,'[]',NULL)", uuid.NewString(), req, qc)
	if err = l.syncTasksFromMembersDelta(req, nil, both); err != nil {
		t.Fatal(err)
	}
	count(4)
}
