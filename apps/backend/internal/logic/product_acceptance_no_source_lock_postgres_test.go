package logic

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceOrdinaryWritesIgnoreLegacySourceLockPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RETIRE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires empty disposable PostgreSQL database")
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
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_retire_") {
		t.Fatal("disposable source-lock database required", err)
	}
	if err := db.Exec(`CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id uuid,requirement_node_id uuid,source_work_item_id uuid,work_item_type text,title text,description text,assignee_user_id uuid,status text,release_tag text,planned_start_at timestamptz,planned_end_at timestamptz,estimate_days numeric,started_at timestamptz,completed_at timestamptz,extra jsonb,created_by uuid,updated_by uuid,deleted_at timestamptz,task_kind text,task_sub_type text,review_result text,source_task_rule_key text);
CREATE TABLE acceptance_member_probe(requirement_id uuid PRIMARY KEY,modified boolean)`).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE acceptance_member_probe; DROP TABLE work_items`)
	id := uuid.NewString()
	if err := db.Exec(`INSERT INTO acceptance_member_probe VALUES (?,false)`, id).Error; err != nil {
		t.Fatal(err)
	}
	holder := db.Begin()
	if holder.Error != nil {
		t.Fatal(holder.Error)
	}
	defer holder.Rollback()
	if err := holder.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "product_acceptance/"+id).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	service := &svc.ServiceContext{DefaultDB: db}
	item := &model.WorkItems{Id: uuid.NewString(), RequirementId: id, RequirementNodeId: uuid.NewString(), WorkItemType: "requirement", Title: "普通任务", Status: "pending", Extra: "{}"}
	if err := insertWorkItemWithCreatedWebhookEvent(ctx, service, item, workItemWebhookContext{EventType: "work_item.created"}); err != nil {
		t.Fatal("task creation waited for retired lock", err)
	}
	l := NewLifecycleAPILogic(ctx, service)
	if err := l.withRequirementMemberMutation(id, func(tx *LifecycleAPILogic) error {
		return tx.svcCtx.DefaultDB.Exec(`UPDATE acceptance_member_probe SET modified=true WHERE requirement_id=?`, id).Error
	}); err != nil {
		t.Fatal("member write waited for retired lock", err)
	}
	var saved bool
	if err := db.Raw(`SELECT EXISTS(SELECT 1 FROM work_items WHERE id=? AND status='pending') AND (SELECT modified FROM acceptance_member_probe WHERE requirement_id=?)`, item.Id, id).Scan(&saved).Error; err != nil || !saved {
		t.Fatal("ordinary mutations did not commit", saved, err)
	}
}
