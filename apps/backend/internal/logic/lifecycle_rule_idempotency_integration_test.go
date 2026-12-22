package logic

import (
	"context"
	"os"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/templaterules"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Use real PostgreSQL without a rule uniqueness index, like the affected
// production data. Separate transactions exercise concurrent member updates.
func TestRuleGeneratedTaskIdempotencyIntegration(t *testing.T) {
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
	schema := "bug19113_" + uuid.New().String()[:8]
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	inTx := func(fn func(*gorm.DB) error) error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
				return err
			}
			return fn(tx)
		})
	}
	nodeID, requirementID, userID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	rule := templaterules.Rule{RuleKey: "pd-accept", Title: "PD验收", TaskKind: "operation", TaskSubType: "default"}
	if err := inTx(func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TABLE requirement_nodes(id uuid PRIMARY KEY);
CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,work_item_type text,title text,assignee_user_id text,status text,extra jsonb,created_at timestamptz,updated_at timestamptz,task_kind text,task_sub_type text,source_task_rule_key text,release_tag text,deleted_at timestamptz);`).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO requirement_nodes VALUES(?)", nodeID).Error
	}); err != nil {
		t.Fatal(err)
	}
	insert := func(rule templaterules.Rule, user string) error {
		return inTx(func(tx *gorm.DB) error {
			l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: tx}}
			return l.insertRuleGeneratedWorkItem(requirementID, nodeID, "test_1", "测试验证", rule, user)
		})
	}
	count := func(want int64) {
		t.Helper()
		var got int64
		err := inTx(func(tx *gorm.DB) error { return tx.Table("work_items").Where("deleted_at IS NULL").Count(&got).Error })
		if err != nil || got != want {
			t.Fatalf("active tasks=%d want=%d err=%v", got, want, err)
		}
	}
	// Seed the deterministic ID used by initial requirement creation.
	originalID := templaterules.TaskID(nodeID, rule.RuleKey, userID)
	if err := inTx(func(tx *gorm.DB) error {
		return tx.Exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,assignee_user_id,status,source_task_rule_key) VALUES(?,?,?,'requirement',?,?,'pending',?)", originalID, requirementID, nodeID, rule.Title, userID, rule.RuleKey).Error
	}); err != nil {
		t.Fatal(err)
	}
	if err := insert(rule, userID); err != nil {
		t.Fatal(err)
	}
	count(1)
	// Delete and recreate: a new ID is allowed while completed history survives.
	if err := inTx(func(tx *gorm.DB) error {
		return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", originalID).Error
	}); err != nil {
		t.Fatal(err)
	}
	if err := insert(rule, userID); err != nil {
		t.Fatal(err)
	}
	count(1)
	if err := inTx(func(tx *gorm.DB) error {
		return tx.Exec("UPDATE work_items SET deleted_at=NOW() WHERE id=?", originalID).Error
	}); err != nil {
		t.Fatal(err)
	}
	// All callers race to insert the now-missing generated task.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs <- insert(rule, userID) }()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count(1)
	// Extra participants and different rules still get independent tasks.
	if err := insert(rule, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	otherRule := rule
	otherRule.RuleKey = "pd-other"
	if err := insert(otherRule, userID); err != nil {
		t.Fatal(err)
	}
	count(3)
	reviewRule := rule
	reviewRule.RuleKey = "external-review"
	reviewRule.TaskSubType = "review"
	for i := 0; i < 2; i++ {
		if err := insert(reviewRule, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	count(4)
	var unchanged int64
	err = inTx(func(tx *gorm.DB) error {
		return tx.Table("work_items").Where("id=? AND status='completed'", originalID).Count(&unchanged).Error
	})
	if err != nil || unchanged != 1 {
		t.Fatalf("original completed history changed: count=%d err=%v", unchanged, err)
	}
}
