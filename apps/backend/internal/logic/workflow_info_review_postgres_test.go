package logic

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestWorkflowInfoReviewIsolationPostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "review_isolation_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
	db, err := sql.Open("postgres", dsn+" dbname="+name)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); must(err) }
	exec(`CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,requirement_id text,node_code text,default_task_rules jsonb,created_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,work_item_type text,title text,assignee_user_id text,status text,extra jsonb,created_at timestamptz,updated_at timestamptz,created_by text,updated_by text,deleted_at timestamptz,started_at timestamptz,completed_at timestamptz);
 CREATE TABLE requirements(id text,current_phase_code text,updated_at timestamptz);
 CREATE TABLE requirement_phases(id text,phase_code text,deleted_at timestamptz);`)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(err)
	s := &svc.ServiceContext{DefaultDB: gdb}
	s.Config.RequirementReviewAI.Enabled = true
	l := NewLifecycleAPILogic(context.Background(), s)
	callbacks := []func(*LifecycleAPILogic){}
	l.afterCommit = &callbacks
	template := &repo.RequirementTemplate{RequirementTemplateSummary: repo.RequirementTemplateSummary{IsDefault: true}, Phases: []repo.RequirementTemplatePhase{{Nodes: []repo.RequirementTemplateNode{{DefaultTaskRules: `[{"workflowId":"current-template-workflow"}]`}}}}}
	for _, isWorkflow := range []bool{true, false} {
		label := "legacy"
		if isWorkflow {
			label = "workflow"
		}
		t.Run(label, func(t *testing.T) {
			requirementID, nodeID, designID := uuid.NewString(), uuid.NewString(), uuid.NewString()
			rules := `[{"ruleKey":"pd","workflowId":"unpublished-reference"}]`
			if isWorkflow {
				rules = `[{"ruleKey":"pd","workflowId":"workflow","workflowPublicationId":"fixed-publication","publicationVersion":1}]`
			}
			exec("INSERT INTO requirement_nodes(id,requirement_id,node_code,default_task_rules) VALUES ($1,$2,$3,'[]'),($4,$2,'design',$5::jsonb)", nodeID, requirementID, review.InfoNodeCode, designID, rules)
			// No PD task/member exists yet: classification must use the frozen rule, not work_items.
			must(l.ensureRequirementReviewWorkItemsInTx(requirementID, "actor", template))
			var count int
			must(db.QueryRow("SELECT count(*) FROM work_items WHERE requirement_id=$1", requirementID).Scan(&count))
			if isWorkflow && count != 0 {
				t.Fatalf("Workflow requirement still creates %d legacy reviews", count)
			}
			if !isWorkflow && count != 1 {
				t.Fatalf("legacy requirement lost review: %d", count)
			}
			if isWorkflow {
				exec("INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,status,extra) VALUES ($1,$2,$3,'review','pending',$4::jsonb)", uuid.NewString(), requirementID, nodeID, `{"review":{"reviewType":"REQUIREMENT_INFO_REVIEW","blocksNextNode":true}}`)
			}
			blocked, err := hasIncompleteRequirementCompletionReview(l.ctx, s, requirementID)
			must(err)
			if blocked == isWorkflow {
				t.Fatalf("unexpected review completion gate: %v", blocked)
			}
			item, err := loadReviewWorkItemByNode(l.ctx, s, nodeID)
			must(err)
			if (item != nil) == isWorkflow {
				t.Fatal("node review gate not isolated")
			}
			var projected int64
			must(gdb.Raw("SELECT COUNT(*) FROM work_items wi WHERE wi.requirement_id=? AND "+legacyInfoReviewApplicableSQL("wi"), requirementID).Scan(&projected).Error)
			if isWorkflow && projected != 0 {
				t.Fatal("legacy info review still anchors visible flow")
			}
			before := len(callbacks)
			node := &model.RequirementNodes{Id: nodeID, RequirementId: requirementID, NodeCode: review.InfoNodeCode, Status: "completed", UpdatedAt: time.Now()}
			s.RequirementNodesModel = ruleNodesFake{nodes: []*model.RequirementNodes{node}}
			must(l.triggerInitialRequirementReviewInTx(requirementID, "actor"))
			if isWorkflow && len(callbacks) != before {
				t.Fatal("Workflow queued Limen callback")
			}
			if !isWorkflow && len(callbacks) != before+1 {
				t.Fatal("legacy Limen callback lost")
			}
			must(l.resetNodeReviewForRollbackInTx(nodeID, "actor", time.Now()))
			if isWorkflow && len(callbacks) != before {
				t.Fatal("Workflow rollback queued legacy review work")
			}
			if isWorkflow {
				var status string
				must(db.QueryRow("SELECT status FROM work_items WHERE requirement_id=$1", requirementID).Scan(&status))
				if status != "pending" {
					t.Fatal("existing review record was modified")
				}
			}
			// Other review gates must not be disabled by the information-review exclusion.
			if isWorkflow {
				exec("INSERT INTO work_items(id,requirement_id,work_item_type,status,extra) VALUES ($1,$2,'review','pending',$3::jsonb)", uuid.NewString(), requirementID, `{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW"}}`)
				blocked, err = hasIncompleteRequirementCompletionReview(l.ctx, s, requirementID)
				must(err)
				if !blocked {
					t.Fatal("unrelated quality gate bypassed")
				}
			}
		})
	}
}
