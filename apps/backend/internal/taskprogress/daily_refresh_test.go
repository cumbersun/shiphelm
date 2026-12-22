package taskprogress

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDailyRefreshRequiresWorkspaceBeforePagination(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	mock.ExpectQuery(`(?s)FROM work_items wi.*JOIN requirements r ON r\.id::text = wi\.requirement_id AND r\.deleted_at IS NULL AND r\.status = 'ACTIVE'.*WHERE.*wi\.work_item_type = 'requirement' AND p\.space_id IS NOT NULL.*ORDER BY wi.id ASC LIMIT`).
		WithArgs("", "2026-09-10", 2).
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id", "assignee_user_id"}).
			AddRow("space-1", "work-1", "req-1", "user-1").
			AddRow("space-1", "work-2", "req-1", "user-1"))
	page, err := NewService(db, nil).DailyRefresh(context.Background(), "2026-09-10", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].WorkspaceID != "space-1" || !page.HasMore || page.NextCursor != "work-1" {
		t.Fatalf("page = %#v", page)
	}
}

// Uses connection-local tables only; no application data is modified.
func TestDailyRefreshPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, statement := range []string{
		"SET search_path TO pg_temp",
		`CREATE TEMP TABLE projects (id UUID PRIMARY KEY, space_id UUID, deleted_at TIMESTAMPTZ, name TEXT DEFAULT '')`,
		`CREATE TEMP TABLE requirements (id UUID PRIMARY KEY, project_id UUID, deleted_at TIMESTAMPTZ, title TEXT DEFAULT '', description TEXT DEFAULT '', status TEXT DEFAULT 'ACTIVE', priority TEXT DEFAULT 'P1', expected_release_at TIMESTAMPTZ)`,
		`CREATE TEMP TABLE work_items (id UUID PRIMARY KEY, requirement_id TEXT, assignee_user_id UUID, status TEXT, deleted_at TIMESTAMPTZ, work_item_type TEXT DEFAULT 'requirement', task_kind TEXT, title TEXT DEFAULT '', description TEXT DEFAULT '', created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW(), extra JSONB DEFAULT '{}', planned_start_at TIMESTAMPTZ, planned_end_at TIMESTAMPTZ, requirement_node_id TEXT DEFAULT 'node-1')`,
		`CREATE TEMP TABLE task_progress_result_history (work_item_id UUID, trigger_type TEXT, trigger_local_date DATE, workspace_id UUID, requirement_id UUID)`,
		`CREATE TEMP TABLE requirement_nodes (id UUID PRIMARY KEY, requirement_id UUID, title TEXT, deleted_at TIMESTAMPTZ)`,
		`CREATE TEMP TABLE task_artifacts (work_item_id TEXT, deleted_at TIMESTAMPTZ, status TEXT, artifact_type TEXT)`,
		`INSERT INTO projects (id, space_id, deleted_at) VALUES
		 ('00000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000001',NULL),
			 ('00000000-0000-4000-8000-000000000002',NULL,NULL),
			 ('00000000-0000-4000-8000-000000000003','10000000-0000-4000-8000-000000000001',NOW())`,
		`INSERT INTO requirements (id, project_id, deleted_at, status) VALUES
		 ('20000000-0000-4000-8000-000000000001','00000000-0000-4000-8000-000000000001',NULL,'ACTIVE'),
		 ('20000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000002',NULL,'ACTIVE'),
		 ('20000000-0000-4000-8000-000000000003','00000000-0000-4000-8000-000000000003',NULL,'ACTIVE'),
		 ('20000000-0000-4000-8000-000000000004','00000000-0000-4000-8000-000000000001',NOW(),'ACTIVE'),
		 ('20000000-0000-4000-8000-000000000005','00000000-0000-4000-8000-000000000001',NULL,'PENDING'),
		 ('20000000-0000-4000-8000-000000000006','00000000-0000-4000-8000-000000000001',NULL,'DONE'),
		 ('20000000-0000-4000-8000-000000000007','00000000-0000-4000-8000-000000000001',NULL,'TERMINATED')`,
		// Unresolvable rows sort before the two valid rows to test filtering before LIMIT.
		`INSERT INTO work_items (id, requirement_id, assignee_user_id, status, deleted_at) SELECT ('30000000-0000-4000-8000-' || lpad(n::text,12,'0'))::uuid,
		 CASE n WHEN 1 THEN NULL WHEN 2 THEN '' WHEN 3 THEN 'missing'
		 WHEN 4 THEN '20000000-0000-4000-8000-000000000002'
		 WHEN 5 THEN '20000000-0000-4000-8000-000000000003'
		 WHEN 6 THEN '20000000-0000-4000-8000-000000000004'
		 ELSE '20000000-0000-4000-8000-000000000001' END,
		 '40000000-0000-4000-8000-000000000001'::uuid,'in_progress',NULL FROM generate_series(1,8) n`,
		// Review items remain available to manual replay and context reads, but
		// neither review type should enter the daily scan.
		`INSERT INTO work_items (id, requirement_id, assignee_user_id, status, work_item_type, extra) VALUES
			 ('30000000-0000-4000-8000-000000000009','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress','review','{"review":{"reviewType":"REQUIREMENT_INFO_REVIEW"}}'),
			 ('30000000-0000-4000-8000-000000000010','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress','review','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW"}}'),
			 ('30000000-0000-4000-8000-000000000011','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress','review','{"review":{"reviewType":"OTHER_REVIEW"}}'),
			 ('30000000-0000-4000-8000-000000000012','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress','bug','{}'),
			 ('30000000-0000-4000-8000-000000000013','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress','future_type','{}'),
			 ('30000000-0000-4000-8000-000000000014','20000000-0000-4000-8000-000000000001','40000000-0000-4000-8000-000000000001','in_progress',NULL,'{}'),
			 ('30000000-0000-4000-8000-000000000015','20000000-0000-4000-8000-000000000005','40000000-0000-4000-8000-000000000001','in_progress','requirement','{}'),
			 ('30000000-0000-4000-8000-000000000016','20000000-0000-4000-8000-000000000006','40000000-0000-4000-8000-000000000001','in_progress','requirement','{}'),
			 ('30000000-0000-4000-8000-000000000017','20000000-0000-4000-8000-000000000007','40000000-0000-4000-8000-000000000001','in_progress','requirement','{}')`,
		`INSERT INTO task_progress_result_history (work_item_id, trigger_type, workspace_id, requirement_id)
		 SELECT id, 'WORK_ITEM_COMMENT_CHANGED', '10000000-0000-4000-8000-000000000001'::uuid,
		 '20000000-0000-4000-8000-000000000001'::uuid FROM work_items WHERE id >= '30000000-0000-4000-8000-000000000011'::uuid`,
	} {
		if err := db.WithContext(ctx).Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(db, nil)
	page, err := service.DailyRefresh(ctx, "2026-09-10", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].WorkItemID != "30000000-0000-4000-8000-000000000007" || page.Items[1].WorkItemID != "30000000-0000-4000-8000-000000000008" || page.Items[0].WorkspaceID != "10000000-0000-4000-8000-000000000001" || page.HasMore {
		t.Fatalf("first page = %#v", page)
	}
	page, err = service.DailyRefresh(ctx, "2026-09-10", "30000000-0000-4000-8000-000000000008", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 || page.HasMore {
		t.Fatalf("review items entered daily scan: %#v", page)
	}
	requirementID := "20000000-0000-4000-8000-000000000001"
	bundle, err := service.GetRequirementContext(ctx, requirementID)
	if err != nil || len(bundle.CandidateWorkItems) != 4 {
		t.Fatalf("bundle=%#v error=%v", bundle, err)
	}
	for _, operation := range []string{"CREATED", "DELETED"} {
		targets, err := service.resolveTriggerTargets(ctx, TriggerInput{RequirementID: requirementID, TriggerType: TriggerRequirementCommentChanged, Operation: operation})
		if err != nil || len(targets) != 2 {
			t.Fatalf("%s targets=%#v error=%v", operation, targets, err)
		}
		for _, target := range targets {
			if target.WorkItemID != "30000000-0000-4000-8000-000000000007" && target.WorkItemID != "30000000-0000-4000-8000-000000000008" {
				t.Fatalf("%s included review target=%s", operation, target.WorkItemID)
			}
		}
	}
	for _, suffix := range []string{"000000000011", "000000000012", "000000000013", "000000000014"} {
		id := "30000000-0000-4000-8000-" + suffix
		targets, err := service.resolveTriggerTargets(ctx, TriggerInput{WorkItemID: id})
		if err != nil || len(targets) != 0 {
			t.Fatalf("excluded targets=%#v error=%v", targets, err)
		}
		if _, err := service.GetWorkItemContext(ctx, id, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("excluded context error=%v", err)
		}
	}
	for index, status := range []string{"PENDING", "DONE", "TERMINATED"} {
		suffix := 15 + index
		workItemID := fmt.Sprintf("30000000-0000-4000-8000-%012d", suffix)
		requirementID := fmt.Sprintf("20000000-0000-4000-8000-%012d", 5+index)
		if targets, err := service.resolveTriggerTargets(ctx, TriggerInput{WorkItemID: workItemID}); err != nil || len(targets) != 0 {
			t.Fatalf("%s requirement targets=%#v error=%v", status, targets, err)
		}
		if _, err := service.GetWorkItemContext(ctx, workItemID, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s requirement context error=%v", status, err)
		}
		if _, err := service.GetRequirementContext(ctx, requirementID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s requirement bundle error=%v", status, err)
		}
		if targets, err := service.resolveTriggerTargets(ctx, TriggerInput{RequirementID: requirementID, TriggerType: TriggerRequirementCommentChanged, Operation: "DELETED"}); err != nil || len(targets) != 0 {
			t.Fatalf("%s requirement deleted-comment targets=%#v error=%v", status, targets, err)
		}
	}
	for _, suffix := range []string{"000000000007", "000000000009", "000000000010"} {
		if _, err := service.GetWorkItemContext(ctx, "30000000-0000-4000-8000-"+suffix, ""); err != nil {
			t.Fatal(err)
		}
	}

	// Reuse the four eligible tasks to exercise both context queries against real SQL.
	// Same-node tasks must not be duplicated; invalid nodes must not remove tasks.
	nodeID := "50000000-0000-4000-8000-000000000001"
	if err := db.WithContext(ctx).Exec("INSERT INTO requirement_nodes (id, requirement_id, title) VALUES (?::uuid, ?::uuid, ?)", nodeID, requirementID, "需求测试").Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, node, owner string
		deleted           bool
		want              string
	}{
		{"valid", nodeID, requirementID, false, "需求测试"},
		{"missing", "50000000-0000-4000-8000-000000000002", requirementID, false, ""},
		{"empty", "", requirementID, false, ""},
		{"deleted", nodeID, requirementID, true, ""},
		{"other requirement", nodeID, "20000000-0000-4000-8000-000000000002", false, ""},
	} {
		t.Run("node/"+tc.name, func(t *testing.T) {
			if err := db.WithContext(ctx).Exec("UPDATE work_items SET requirement_node_id = ? WHERE requirement_id = ?", tc.node, requirementID).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.WithContext(ctx).Exec("UPDATE requirement_nodes SET requirement_id = ?::uuid, deleted_at = CASE WHEN ? THEN NOW() ELSE NULL END", tc.owner, tc.deleted).Error; err != nil {
				t.Fatal(err)
			}
			bundle, err := service.GetRequirementContext(ctx, requirementID)
			if err != nil {
				t.Fatal(err)
			}
			if len(bundle.CandidateWorkItems) != 4 {
				t.Fatalf("candidate count = %d", len(bundle.CandidateWorkItems))
			}
			seen := map[string]bool{}
			for _, candidate := range bundle.CandidateWorkItems {
				if seen[candidate.WorkItemID] {
					t.Fatal("duplicate candidate")
				}
				seen[candidate.WorkItemID] = true
				if candidate.RequirementNodeID != tc.node || candidate.RequirementNodeName != tc.want {
					t.Fatalf("candidate = %#v", candidate)
				}
				item, err := service.GetWorkItemContext(ctx, candidate.WorkItemID, "")
				if err != nil {
					t.Fatal(err)
				}
				if item.RequirementNodeID != tc.node || item.RequirementNodeName != tc.want {
					t.Fatalf("item = %#v", item)
				}
			}
		})
	}
}
