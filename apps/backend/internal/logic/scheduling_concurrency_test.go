package logic

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the public Patch entry point while another transaction owns the
// parent requirement, as scheduling reconciliation does. Patch must wait without
// holding the task row needed by reconciliation.
func TestSchedulingConcurrentTaskPatchLocksParentFirst(t *testing.T) {
	for _, entry := range []string{"patch", "workflow"} {
		t.Run(entry, func(t *testing.T) { testSchedulingTaskParentLock(t, entry) })
	}
}

func testSchedulingTaskParentLock(t *testing.T, entry string) {
	dsn := os.Getenv("SCHEDULING_TEST_DSN")
	if dsn == "" {
		t.Skip("requires SCHEDULING_TEST_DSN")
	}
	name := "scheduling_lock_" + uuid.NewString()
	db, err := gorm.Open(postgres.Open(dsn+" application_name="+name), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	sc := &svc.ServiceContext{DefaultDB: db}
	sc.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(raw)), db)
	requirement, task, project := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := db.Exec("INSERT INTO projects(id,project_key,name,status) VALUES (?,?,?,'ACTIVE')", project, project, "锁序验收").Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM projects WHERE id=?", project)
	if err := db.Exec("INSERT INTO requirements(id,requirement_no,project_id,title,description,status,current_phase_code) VALUES (?,?,?,'锁顺序验收','验收','ACTIVE','SCHEDULING')", requirement, requirement[:30], project).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM requirements WHERE id=?", requirement)
	role, phase, node := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := db.Exec("INSERT INTO roles(id,role_key,name,status) VALUES (?,?,?,'ACTIVE')", role, role, "锁序验收").Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM roles WHERE id=?", role)
	if err := db.Exec("INSERT INTO requirement_phases(id,requirement_id,phase_code,phase_name,phase_order,status) VALUES (?,?,'SCHEDULING','评估排期',1,'active')", phase, requirement).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM requirement_phases WHERE id=?", phase)
	if err := db.Exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,node_type,status,sort_order) VALUES (?,?,?,?,'scheduling_1','评估排期','WORKFLOW_CARD','active',1)", node, requirement, phase, role).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM requirement_nodes WHERE id=?", node)
	if err := db.Exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,title,status) VALUES (?,?,?,'排期任务','pending')", task, requirement, node).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM work_items WHERE id=?", task)
	holder := db.Begin()
	defer holder.Rollback()
	if err := holder.Exec("SELECT id FROM requirements WHERE id=? FOR UPDATE", requirement).Error; err != nil {
		t.Fatal(err)
	}
	var holderPID int
	holder.Raw("SELECT pg_backend_pid()").Scan(&holderPID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		if entry == "workflow" {
			_, err := NewLifecycleAPILogic(ctx, sc).WorkflowExecution(task, "", true, func(*we.Runtime) (we.Values, error) { return nil, nil })
			finished <- err
			return
		}
		status := "completed"
		_, err := NewWorkItemService(ctx, sc).Patch(task, &types.PatchWorkItemRequest{Status: &status})
		finished <- err
	}()
	defer func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("Patch did not stop after cancellation")
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	blocked := false
	for time.Now().Before(deadline) {
		if err := db.Raw("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE application_name=? AND ?=ANY(pg_blocking_pids(pid)))", name, holderPID).Scan(&blocked).Error; err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-finished:
			finished <- err
			t.Fatalf("Patch returned before waiting on parent: %v", err)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("Patch never waited on parent requirement")
	}
	probe := db.Begin()
	defer probe.Rollback()
	if err := probe.Exec("SELECT id FROM work_items WHERE id=? FOR UPDATE NOWAIT", task).Error; err != nil {
		t.Fatal(fmt.Errorf("Patch holds task while waiting for requirement: %w", err))
	}
}
