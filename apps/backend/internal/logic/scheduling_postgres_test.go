package logic

import (
	"context"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Fail after one event is persisted, to exercise rollback of a partial outbox write.
type failingSchedulingWebhook struct {
	repo.WebhookRepository
	calls int
}

func (f *failingSchedulingWebhook) CreateEvent(ctx context.Context, event repo.WebhookEventRecord) (repo.WebhookEventRecord, error) {
	f.calls++
	if f.calls == 2 {
		return repo.WebhookEventRecord{}, errors.New("injected webhook failure")
	}
	return f.WebhookRepository.CreateEvent(ctx, event)
}

// Run against a disposable database with the Backend schema and the job migration.
// The fixture and every business write share a transaction rolled back at the end.
func TestSchedulingPostgres(t *testing.T) {
	dsn := os.Getenv("SCHEDULING_TEST_DSN")
	if dsn == "" {
		t.Skip("requires SCHEDULING_TEST_DSN")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	sc := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db), WebhookRepo: repo.NewWebhookRepository(db)}
	sc.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(raw)), db)
	id, template, project, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	sc.Config.RequirementTypeSwitch.RegularTemplateID = template
	logic := NewLifecycleAPILogic(context.Background(), sc)
	rollback := errors.New("rollback fixture")
	err = logic.withAtomicModelTransaction(func(l *LifecycleAPILogic) error {
		tx := l.svcCtx.DefaultDB
		defer tx.Rollback() // Assertions may call testing.Goexit. Always discard the fixture.
		exec := func(q string, args ...any) {
			t.Helper()
			if e := tx.Exec(q, args...).Error; e != nil {
				t.Fatal(e)
			}
		}
		exec("INSERT INTO roles(id,role_key,name,status) VALUES (?,?,?,'ACTIVE')", role, id, "验收角色")
		exec("INSERT INTO projects(id,project_key,name,status) VALUES (?,?,?,'ACTIVE')", project, id, "验收项目")
		exec("INSERT INTO requirement_templates(id,template_key,name,status) VALUES (?,?,?,'PUBLISHED')", template, id, "验收常规")
		exec("INSERT INTO requirements(id,requirement_no,project_id,title,description,status,current_phase_code,template_id,terminated_at) VALUES (?,?,?,'验收','验收','TERMINATED','TEST',?,'2025-01-01Z')", id, id[:30], project, template)
		var schedule string
		for i, n := range []struct{ phase, title, status string }{{"IMPLEMENT", "开发联调", "done"}, {"TEST", "测试验证", "done"}, {"SCHEDULING", "评估排期", "active"}} {
			phase, node := uuid.NewString(), uuid.NewString()
			exec("INSERT INTO requirement_phases(id,requirement_id,phase_code,phase_name,phase_order,status) VALUES (?,?,?,?,?,'active')", phase, id, n.phase, n.title, i+1)
			exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,node_type,status,sort_order) VALUES (?,?,?,?,?,?,'WORKFLOW_CARD',?,1)", node, id, phase, role, n.phase, n.title, n.status)
			if n.phase == "SCHEDULING" {
				schedule = node
			}
		}
		exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,title,status) VALUES (?,?,?,'手动追加','in_progress')", uuid.NewString(), id, schedule)
		exec("UPDATE requirements SET requirement_type='QUICK_OPT' WHERE id=?", id)
		o, e := l.reconcileScheduling(id, "apply")
		if e != nil || o.Matched {
			t.Fatalf("quick: %+v %v", o, e)
		}
		exec("UPDATE requirements SET requirement_type='PRODUCT' WHERE id=?", id)
		o, e = l.reconcileScheduling(id, "preview")
		if e != nil || !o.Matched || o.Tasks != 1 || o.Closes {
			t.Fatalf("preview: %+v %v", o, e)
		}
		exec("SAVEPOINT outbox_failure")
		original := l.svcCtx.ActivityOutboxRepo
		l.svcCtx.ActivityOutboxRepo = nil
		_, e = l.reconcileScheduling(id, "apply")
		if e == nil {
			t.Fatal("missing outbox must abort the mutation")
		}
		l.svcCtx.ActivityOutboxRepo = original
		exec("ROLLBACK TO SAVEPOINT outbox_failure")
		exec("SAVEPOINT webhook_failure")
		webhookRepo := l.svcCtx.WebhookRepo
		failing := &failingSchedulingWebhook{WebhookRepository: webhookRepo}
		l.svcCtx.WebhookRepo = failing
		_, e = l.reconcileScheduling(id, "apply")
		if e == nil || failing.calls != 2 {
			t.Fatalf("partial webhook failure must abort completion: calls=%d err=%v", failing.calls, e)
		}
		l.svcCtx.WebhookRepo = webhookRepo
		exec("ROLLBACK TO SAVEPOINT webhook_failure")
		var eventCountAfterRollback int64
		if err := tx.Table("webhook_events").Where("object_id=?", schedule).Count(&eventCountAfterRollback).Error; err != nil || eventCountAfterRollback != 0 {
			t.Fatalf("outbox survived rollback: count=%d err=%v", eventCountAfterRollback, err)
		}
		o, e = l.reconcileScheduling(id, "apply")
		if e != nil || !o.Matched || o.Tasks != 1 || o.Closes {
			t.Fatalf("apply: %+v %v", o, e)
		}
		o, e = l.reconcileScheduling(id, "apply")
		if e != nil || o.Matched {
			t.Fatalf("retry: %+v %v", o, e)
		}
		var ok bool
		e = tx.Raw("SELECT status='TERMINATED' AND terminated_at='2025-01-01Z' AND (SELECT status='completed' FROM work_items WHERE requirement_node_id=?) AND (SELECT count(*)=1 FROM activity_outbox WHERE event_payload->>'objectId'=? AND event_payload->>'reason' LIKE '上线补全%') FROM requirements WHERE id=?", schedule, id, id).Scan(&ok).Error
		if e != nil || !ok {
			t.Fatalf("terminal state / activity mismatch: %v", e)
		}
		var eventCount int64
		if e := tx.Table("webhook_events").Where("object_id=? AND event_type='node.status_changed'", schedule).Count(&eventCount).Error; e != nil || eventCount != 1 {
			t.Fatalf("scheduling node event count=%d err=%v", eventCount, e)
		}
		if e := tx.Table("webhook_events").Where("object_id IN (SELECT id::text FROM work_items WHERE requirement_node_id=?) AND event_type='work_item.status_changed'", schedule).Count(&eventCount).Error; e != nil || eventCount != 1 {
			t.Fatalf("scheduling task event count=%d err=%v", eventCount, e)
		}
		if e := tx.Table("webhook_events").Where("object_id=? AND event_type='requirement.updated'", id).Count(&eventCount).Error; e != nil || eventCount != 1 {
			t.Fatalf("requirement event count=%d err=%v", eventCount, e)
		}
		var nodeStatus string
		if e := tx.Raw("SELECT payload->'payload'->>'status' FROM webhook_events WHERE object_id=? AND event_type='node.status_changed'", schedule).Scan(&nodeStatus).Error; e != nil || nodeStatus != "done" {
			t.Fatalf("wrong node snapshot %q: %v", nodeStatus, e)
		}
		if l.afterCommit != nil && len(*l.afterCommit) != 0 {
			t.Fatal("silent backfill scheduled a notification callback")
		}
		key := uuid.NewString()
		job, e := l.CreateSchedulingJob("preview", key, role)
		if e != nil {
			t.Fatal(e)
		}
		replay, e := l.CreateSchedulingJob("preview", key, role)
		if e != nil || replay.ID != job.ID {
			t.Fatalf("job replay: %+v %v", replay, e)
		}
		if _, e = l.CreateSchedulingJob("apply", key, role); !errors.Is(e, ErrSchedulingJobConflict) {
			t.Fatalf("conflicting key: %v", e)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
