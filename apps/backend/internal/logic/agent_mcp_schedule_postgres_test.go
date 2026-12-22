package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

// 仅连接操作者显式提供的本地库；所有数据位于事务临时表，绝不写业务表。
func TestREQ10096SchedulePostgres(t *testing.T) {
	dsn := os.Getenv("REQ10096_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ10096_TEST_DSN local socket required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	var local bool
	if err := db.Raw("SELECT inet_server_addr() IS NULL OR inet_server_addr() = '127.0.0.1'::inet").Scan(&local).Error; err != nil || !local {
		t.Fatal("local test PostgreSQL required")
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.Exec(`CREATE TEMP TABLE requirement_nodes(id uuid, node_code text, started_at timestamptz, deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE users(id uuid, username text, deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid, requirement_node_id varchar, title text, status text, assignee_user_id varchar, work_item_type text, planned_start_at timestamptz, planned_end_at timestamptz, created_at timestamptz, deleted_at timestamptz) ON COMMIT DROP;
 INSERT INTO requirement_nodes VALUES('00000000-0000-0000-0000-000000000001','dev',NULL,NULL);
 INSERT INTO users VALUES('00000000-0000-0000-0000-000000000002','Bill',NULL),('00000000-0000-0000-0000-000000000003','Rina',NULL);
 INSERT INTO work_items VALUES
 ('10000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001','开发任务','pending','00000000-0000-0000-0000-000000000002','operation','2026-11-10T00:00:00+08','2026-11-11T23:59:59+08','2026-11-01',NULL),
 ('10000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001','测试任务','in_progress','00000000-0000-0000-0000-000000000003','operation','2026-11-12T00:00:00+08','2026-11-13T23:59:59+08','2026-11-02',NULL),
 ('10000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000001','尚未分配','pending',NULL,'operation',NULL,NULL,'2026-11-03',NULL),
 ('10000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000001','审查','pending',NULL,'review','2025-01-01','2028-01-01','2026-11-04',NULL),
 ('10000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000001','已删除','pending',NULL,'operation','2024-01-01','2029-01-01','2026-11-05',now());`).Error)
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: tx}}
	phases := []types.AgentPhaseSummary{{Cards: []types.AgentCardSummary{{ID: "00000000-0000-0000-0000-000000000001", Code: "dev", Name: "开发联调"}}}}
	for _, zone := range []string{"UTC", "America/Los_Angeles", "Asia/Shanghai"} {
		must(tx.Exec("SET LOCAL TIME ZONE '" + zone + "'").Error)
		d := l.buildAgentCurrentNodeDetail("开发联调", "active", phases, nil)
		if d.PlannedStart != "2026-11-10" || d.PlannedEnd != "2026-11-13" || len(d.Tasks) != 3 || d.Execution.TasksTotal != 3 {
			t.Fatalf("%s: %+v", zone, d)
		}
		if d.Tasks[0].AssigneeName != "Bill" || d.Tasks[0].PlannedStart != "2026-11-10" || d.Tasks[0].PlannedEnd != "2026-11-11" || d.Tasks[1].AssigneeName != "Rina" || d.Tasks[1].PlannedStart != "2026-11-12" {
			t.Fatalf("任务排期/经办人不能混成节点总排期: %+v", d.Tasks)
		}
		if d.Tasks[2].AssigneeName != "" || d.Tasks[2].PlannedStart != "" || d.Tasks[2].PlannedEnd != "" {
			t.Fatal(d.Tasks[2])
		}
	}
	must(tx.Exec("DELETE FROM work_items").Error)
	d := l.buildAgentCurrentNodeDetail("开发联调", "pending", phases, nil)
	if d.Execution.TasksTotal != 0 || len(d.Tasks) != 0 || d.PlannedStart != "" || d.PlannedEnd != "" {
		t.Fatal(d)
	}
}
