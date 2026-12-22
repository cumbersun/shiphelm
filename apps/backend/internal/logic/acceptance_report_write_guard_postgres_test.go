package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceReportReadBoundary struct {
	model.RequirementsModel
	onRead func() error
}

func (s *acceptanceReportReadBoundary) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if err := s.onRead(); err != nil {
		return nil, err
	}
	return &model.Requirements{Id: id, Extra: "{}"}, nil
}

func TestTestAcceptanceReportSaveRejectsStaleWorkItemPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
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
	var marked bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marked); err != nil || !marked || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("isolated fixture required", err)
	}
	// The sampling fixture keeps only source-read columns; the real Save path
	// also needs the ordinary report editor columns from the existing schema.
	if err := db.Exec(`ALTER TABLE work_item_acceptance_reports
ADD COLUMN IF NOT EXISTS checklist_template_version integer NOT NULL DEFAULT 1,
ADD COLUMN IF NOT EXISTS source_work_item_id uuid,
ADD COLUMN IF NOT EXISTS source_report_version integer,
ADD COLUMN IF NOT EXISTS initialized_at timestamptz DEFAULT now(),
ADD COLUMN IF NOT EXISTS created_by uuid,
ADD COLUMN IF NOT EXISTS updated_by uuid`).Error; err != nil {
		t.Fatal(err)
	}
	var retiredColumns int64
	if err := db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='work_item_acceptance_reports' AND column_name IN ('last_submitted_version','last_submitted_bug_ids')`).Scan(&retiredColumns).Error; err != nil || retiredColumns != 0 {
		t.Fatal("original report schema required", retiredColumns, err)
	}
	for _, tc := range []struct {
		name, update string
		status       int
		submit       bool
		versionDelta int
	}{
		{name: "completed", update: `status='completed'`, status: 403},
		{name: "transferred", update: `assignee_user_id='` + uuid.NewString() + `'`, status: 403},
		{name: "deleted", update: `deleted_at=clock_timestamp()`, status: 404},
		{name: "moved requirement", update: `requirement_id='` + uuid.NewString() + `'`, status: 409},
		{name: "completed submit", update: `status='completed'`, status: 403, submit: true},
		{name: "transferred submit", update: `assignee_user_id='` + uuid.NewString() + `'`, status: 403, submit: true},
		{name: "deleted submit", update: `deleted_at=clock_timestamp()`, status: 404, submit: true},
		{name: "moved requirement submit", update: `requirement_id='` + uuid.NewString() + `'`, status: 409, submit: true},
		{name: "unchanged draft"},
		{name: "draft version conflict", status: 409, versionDelta: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rollback := errors.New("rollback report guard fixture")
			err := db.Transaction(func(tx *gorm.DB) error {
				// Own all fixture facts inside the rollback transaction; no other
				// integration test has to leave a committed source task behind.
				actor, requirement, work, node, report := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
				var pdRole string
				if err := tx.Raw(`SELECT id::text FROM roles WHERE role_key='PD' AND status='ACTIVE' LIMIT 1`).Scan(&pdRole).Error; err != nil || pdRole == "" {
					t.Fatal("PD role fixture missing", err)
				}
				for _, q := range []struct {
					sql  string
					args []any
				}{
					{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{actor}},
					{`INSERT INTO requirements(id,title) VALUES (?,'report guard fixture')`, []any{requirement}},
					{`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, []any{node}},
					{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, []any{uuid.NewString(), requirement, actor, pdRole}},
					{`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status) VALUES (?,?,?,?,'PD验收','task','in_progress')`, []any{work, requirement, node, actor}},
					{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{}',1,1,now(),'{}',?,now())`, []any{report, work, requirement, actor}},
				} {
					if err := tx.Exec(q.sql, q.args...).Error; err != nil {
						return err
					}
				}
				var item struct {
					ID, Assignee, RequirementID string
					Version                     int
					Content                     json.RawMessage
				}
				if err := tx.Raw(`SELECT wi.id,wi.assignee_user_id::text AS assignee,wi.requirement_id,r.version,r.content FROM work_items wi JOIN work_item_acceptance_reports r ON r.work_item_id=wi.id WHERE wi.id=? AND wi.deleted_at IS NULL AND wi.assignee_user_id IS NOT NULL ORDER BY wi.id LIMIT 1`, work).Scan(&item).Error; err != nil || item.ID == "" {
					t.Fatal("PD report fixture missing", err)
				}
				if err := tx.Exec(`UPDATE work_items SET status='pending' WHERE id=?`, item.ID).Error; err != nil {
					return err
				}
				ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, item.Assignee)
				// Requirement visibility is a dependency boundary. Admin visibility
				// does not bypass the report's assignee/completion edit rule.
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
				service := &svc.ServiceContext{DefaultDB: tx}
				changed := false
				service.RequirementsModel = &acceptanceReportReadBoundary{onRead: func() error {
					if changed {
						return nil
					}
					changed = true
					if tc.update == "" {
						return nil
					}
					// Closed test constants; model a mutation after the task read,
					// before the save transaction starts. All SQL rolls back.
					return tx.Exec(`UPDATE work_items SET `+tc.update+` WHERE id=?`, item.ID).Error
				}}
				_, saveErr := NewAcceptanceReportLogic(ctx, service).Save(item.ID, acceptance.SaveReportRequest{Content: json.RawMessage(`{"versionLabel":"new draft"}`), ExpectedVersion: item.Version + tc.versionDelta, Submit: tc.submit})
				var denied *AcceptanceReportError
				if tc.status == 0 {
					if saveErr != nil {
						t.Errorf("valid draft save rejected: %v", saveErr)
					}
				} else if !changed || !errors.As(saveErr, &denied) || denied.Status != tc.status {
					t.Errorf("stale work item save: changed=%v err=%v; want status %d", changed, saveErr, tc.status)
				}
				var after struct {
					Version int
					Content json.RawMessage
				}
				if err := tx.Raw(`SELECT version,content FROM work_item_acceptance_reports WHERE work_item_id=?`, item.ID).Scan(&after).Error; err != nil {
					return err
				}
				if tc.status == 0 {
					var content map[string]string
					if after.Version != item.Version+1 || json.Unmarshal(after.Content, &content) != nil || content["versionLabel"] != "new draft" {
						t.Error("valid draft content/version not saved")
					}
				} else if after.Version != item.Version || string(after.Content) != string(item.Content) {
					t.Error("rejected save changed report content or version")
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
}
