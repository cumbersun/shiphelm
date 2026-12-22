package logic

import (
	"context"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Isolated schema: exercise the unchanged production Workflow triggers, never
// update a real requirement or relax the global database completion guard.
func TestQuickTestDirectCompletionPostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	raw.SetMaxOpenConns(1)
	defer raw.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schema := "quick_test_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY);
        CREATE TABLE requirements(id uuid PRIMARY KEY,template_name_snapshot text,deleted_at timestamptz);
        CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,title text,deleted_at timestamptz);
        CREATE TABLE work_items(id uuid PRIMARY KEY,title text,requirement_id uuid,requirement_node_id uuid,assignee_user_id uuid,status text DEFAULT 'pending',work_item_type text DEFAULT 'requirement',updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
        CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version int,graph jsonb);`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261023_workflow_restart_latest.sql", "20261023_workflow_manual_completion.sql", "20261028_workflow_manual_reopen.sql", "20261030_workflow_cancel_manual_completion.sql", "20261109_allow_restore_deleted_workflow_task.sql"} {
		sql, err := os.ReadFile("../../sql/migrations/" + name)
		must(err)
		must(db.Exec(string(sql)).Error)
	}
	actor, pub := uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO users VALUES (?)", actor).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,'{}')", pub, uuid.NewString()).Error)
	for _, scenario := range []struct {
		name, template, node, title string
		rollback, otherActor        bool
		direct                      bool
	}{
		{name: "quick", template: "快速优化需求", node: "测试验证", direct: true},
		{name: "regular", template: "常规需求", node: "测试验证"},
		{name: "online", template: "快速优化需求", node: "生产发布", title: "线上验收", direct: true},
		{name: "pd-online", template: "快速优化需求", node: "生产发布", title: "PD线上验收", direct: true},
		{name: "regular-online", template: "常规需求", node: "生产发布", title: "线上验收"},
		{name: "quick-release", template: "快速优化需求", node: "生产发布", title: "发布"},
		{name: "pre-release", template: "快速优化需求", node: "预发验证"},
		{name: "pd-pre-release", template: "快速优化需求", node: "预发验证", title: "PD预发验收", direct: true},
		{name: "regular-pd-pre-release", template: "常规需求", node: "预发验证", title: "PD预发验收"},
		{name: "rollback", template: "快速优化需求", node: "测试验证", direct: true, rollback: true},
		{name: "non-assignee", template: "快速优化需求", node: "测试验证", otherActor: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			req, node, task, instance, step := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			must(db.Exec("INSERT INTO requirements(id,template_name_snapshot) VALUES (?,?)", req, scenario.template).Error)
			must(db.Exec("INSERT INTO requirement_nodes(id,title) VALUES (?,?)", node, scenario.node).Error)
			must(db.Exec("INSERT INTO work_items(id,title,requirement_id,requirement_node_id,assignee_user_id,workflow_publication_id) VALUES (?,?,?,?,?,?)", task, scenario.title, req, node, actor, pub).Error)
			must(db.Exec("INSERT INTO workflow_execution_instances(id,work_item_id,publication_id,creation_request_id,creation_request_hash,status) VALUES (?,?,?,?,?,'ACTIVE')", instance, task, pub, uuid.NewString(), "test").Error)
			must(db.Exec("INSERT INTO workflow_execution_steps(id,instance_id,node_key,step_order,status) VALUES (?,?,'form',1,'READY')", step, instance).Error)
			user := actor
			if scenario.otherActor {
				user = uuid.NewString()
			}
			sentinel := errors.New("later mutation failed")
			err := db.Transaction(func(tx *gorm.DB) error {
				service := NewWorkItemService(context.WithValue(context.Background(), ctxkey.UserIDKey, user), &svc.ServiceContext{DefaultDB: tx})
				completed := "completed"
				prepared, err := service.prepareQuickAcceptanceWorkflowCompletion(task, &types.PatchWorkItemRequest{Status: &completed})
				if err != nil {
					return err
				}
				if prepared != scenario.direct {
					t.Fatalf("prepared=%v, want %v", prepared, scenario.direct)
				}
				if err := tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error; err != nil {
					return err
				}
				if prepared {
					if err := service.closeQuickAcceptanceWorkflowInstances(task); err != nil {
						return err
					}
				}
				if scenario.rollback {
					return sentinel
				}
				return nil
			})
			succeeded := scenario.direct && !scenario.rollback
			if succeeded {
				must(err)
			} else if err == nil {
				t.Fatal("completion must be rejected or rolled back")
			}
			if scenario.otherActor && !errors.Is(err, ErrWorkItemMutationForbidden) {
				t.Fatalf("permission error=%v", err)
			}
			var status, instanceStatus, stepStatus string
			var receipts int64
			must(db.Table("work_items").Select("status").Where("id=?", task).Scan(&status).Error)
			must(db.Table("workflow_execution_instances").Select("status").Where("id=?", instance).Scan(&instanceStatus).Error)
			must(db.Table("workflow_execution_steps").Select("status").Where("id=?", step).Scan(&stepStatus).Error)
			must(db.Table("workflow_manual_completions").Where("work_item_id=?", task).Count(&receipts).Error)
			if succeeded {
				if status != "completed" || instanceStatus != "CANCELLED" || receipts != 1 {
					t.Fatalf("result=%s/%s/%d", status, instanceStatus, receipts)
				}
				var mode string
				must(db.Raw("SELECT snapshot->>'completionMode' FROM workflow_manual_completions WHERE work_item_id=?", task).Scan(&mode).Error)
				expectedMode := "quick_test_direct"
				if scenario.node == "生产发布" {
					expectedMode = "quick_online_acceptance_direct"
				}
				if mode != expectedMode {
					t.Fatalf("completion mode=%s", mode)
				}
			} else if status != "pending" || instanceStatus != "ACTIVE" || receipts != 0 {
				t.Fatalf("rollback=%s/%s/%d", status, instanceStatus, receipts)
			}
			if stepStatus != "READY" {
				t.Fatalf("unfinished step was incorrectly confirmed: %s", stepStatus)
			}
		})
	}
}
