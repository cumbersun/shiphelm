package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

func TestQualityActivityTransitionIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL not configured")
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
	exec(`CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,updated_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,status text,role_id uuid,sort_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,started_at timestamptz,completed_at timestamptz,updated_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;`)
	req, tmpl, role, node, next, phase, nextPhase, tp, nextTP := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO requirements(id,status,extra,template_id,current_visible_node_id) VALUES(?,'ACTIVE','{}',?,?)", req, tmpl, node)
	exec("INSERT INTO roles VALUES(?,'PD',NULL)", role)
	for i, p := range []string{phase, nextPhase} {
		code := []string{"RESEARCH", "REVIEW"}[i]
		templatePhase := []string{tp, nextTP}[i]
		exec("INSERT INTO requirement_phases VALUES(?,?,?,NULL)", p, code, i+1)
		exec("INSERT INTO requirement_template_phases VALUES(?,?,?,NULL)", templatePhase, tmpl, code)
		exec("INSERT INTO requirement_template_nodes VALUES(?,?,?,NULL)", templatePhase, code, []string{"设计中", "待评审"}[i])
		exec("INSERT INTO requirement_nodes VALUES(?,?,?,?,?,?,1,NULL)", []string{node, next}[i], req, p, code, []string{"done", "pending"}[i], role)
	}
	first, last := uuid.NewString(), uuid.NewString()
	for _, id := range []string{first, last} {
		exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,status,extra) VALUES(?,?,?,'review','in_progress','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW"}}')`, id, req, node)
	}
	outbox := &statusActivityOutbox{}
	logic := &RequirementQualityReviewLogic{svcCtx: &svc.ServiceContext{DefaultDB: tx, ActivityOutboxRepo: outbox}}
	if err := logic.syncReviewWorkItemStatus(context.Background(), first, review.QualityPassed); err != nil {
		t.Fatal(err)
	}
	if outbox.command.Detail != nil {
		t.Fatal("another review is still pending")
	}
	if err := logic.syncReviewWorkItemStatus(context.Background(), last, review.QualityPassed); err != nil {
		t.Fatal(err)
	}
	if outbox.command.Detail == nil {
		t.Fatal("missing final review status event")
	}
	change := outbox.command.Detail.Changes[0]
	if change.OldValue != "设计中" || change.NewValue != "待评审" {
		t.Fatalf("change=%+v", change)
	}
	outbox.command = CreateActivityEventCommand{}
	if err := logic.syncReviewWorkItemStatus(context.Background(), last, review.QualityPassed); err != nil {
		t.Fatal(err)
	}
	if outbox.command.Detail != nil {
		t.Fatal("duplicate reconciliation event")
	}
	// Source status is resolved by node identity and phase, even for duplicate
	// titles/codes, independently of the requirement's current effective node.
	exec("ALTER TABLE requirement_nodes ADD COLUMN title text")
	exec("UPDATE requirement_nodes SET title='自定义同名节点', node_code='same'")
	exec("UPDATE requirement_template_nodes SET node_code='same'")
	for id, want := range map[string]string{node: "设计中", next: "待评审"} {
		got, err := loadActivityNodeStatus(context.Background(), logic.svcCtx, id, "错误回退值")
		if err != nil || got != want {
			t.Fatalf("node=%s got=%s err=%v", id, got, err)
		}
	}
	exec("UPDATE requirement_template_nodes SET status_text='' WHERE template_phase_id=?", tp)
	exec("UPDATE requirement_nodes SET title='需求方案设计' WHERE id=?", node)
	got, err := loadActivityNodeStatus(context.Background(), logic.svcCtx, node, "")
	if err != nil || got != "设计中" {
		t.Fatalf("title fallback=%s err=%v", got, err)
	}

}
