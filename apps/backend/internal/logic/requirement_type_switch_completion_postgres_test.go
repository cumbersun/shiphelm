package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Each test owns an empty database, including public (generated models qualify
// their tables). No business database/schema or external service is touched.
func newTypeSwitchCompletionPostgres(t *testing.T) (*typeSwitchFixture, *LifecycleAPILogic) {
	t.Helper()
	dsn := os.Getenv("TYPE_SWITCH_COMPLETION_TEST_DSN")
	if dsn == "" {
		t.Skip("set TYPE_SWITCH_COMPLETION_TEST_DSN to a local PostgreSQL URL with CREATE DATABASE permission")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TYPE_SWITCH_COMPLETION_TEST_DSN must be a PostgreSQL URL")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, _ := admin.DB()
	name := "req11811_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		adminSQL.Close()
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	t.Cleanup(func() {
		raw.Close()
		admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		adminSQL.Close()
	})
	// Model columns make the fixture self-contained; relevant constraints below
	// exercise sort-slot reuse and node identity. SQL is executed by PostgreSQL.
	for table, row := range map[string]any{
		"requirements": model.Requirements{}, "requirement_nodes": model.RequirementNodes{},
		"requirement_phases": model.RequirementPhases{}, "requirement_participants": model.RequirementParticipants{},
		"roles": model.Roles{}, "users": model.Users{}, "work_items": model.WorkItems{},
		"requirement_tasks": model.RequirementTasks{}, "projects": model.Projects{},
		"user_roles":            model.UserRoles{},
		"skills":                model.Skills{},
		"requirement_relations": model.RequirementRelations{},
	} {
		typ := reflect.TypeOf(row)
		cols := []string{}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			col := field.Tag.Get("db")
			kind := "text"
			switch field.Type {
			case reflect.TypeOf(time.Time{}), reflect.TypeOf(sql.NullTime{}):
				kind = "timestamptz"
			case reflect.TypeOf(sql.NullInt64{}):
				kind = "bigint"
			case reflect.TypeOf(sql.NullFloat64{}):
				kind = "double precision"
			case reflect.TypeOf(pq.StringArray{}):
				kind = "text[]"
			default:
				switch field.Type.Kind() {
				case reflect.Bool:
					kind = "boolean DEFAULT false"
				case reflect.Int, reflect.Int64:
					kind = "bigint DEFAULT 0"
				case reflect.Float32, reflect.Float64:
					kind = "double precision DEFAULT 0"
				case reflect.String:
					kind = "text DEFAULT ''"
				}
			}
			if col == "id" || strings.HasSuffix(col, "_id") {
				kind = "uuid"
				// Work-item association columns are strings in the deployed adapter.
				if table == "work_items" && col != "id" && col != "source_work_item_id" {
					kind = "text"
				}
			}
			if col == "id" {
				kind += " PRIMARY KEY DEFAULT gen_random_uuid()"
			}
			if col == "current_visible_node_id" {
				kind = "text"
			}
			if col == "extra" || col == "input_context" || col == "output_summary" || col == "default_task_rules" {
				kind = "jsonb DEFAULT '{}'"
			}
			if col == "created_at" || col == "updated_at" {
				kind = "timestamptz DEFAULT now()"
			}
			cols = append(cols, pq.QuoteIdentifier(col)+" "+kind)
		}
		if err := db.Exec("CREATE TABLE " + table + " (" + strings.Join(cols, ",") + ")").Error; err != nil {
			t.Fatal(err)
		}
	}
	ddl := `CREATE TABLE requirement_templates(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),template_key text,name text,description text,version int DEFAULT 1,status text,is_default bool,selectable bool DEFAULT true,extra jsonb DEFAULT '{}',created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
CREATE TABLE requirement_template_phases(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),template_id uuid,phase_code text,phase_name text,phase_order int,owner_role_id uuid,extra jsonb DEFAULT '{}',deleted_at timestamptz);
CREATE TABLE requirement_template_nodes(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),template_phase_id uuid,role_id uuid,node_code text,title text,description text,series text,node_type text,sort_order int,can_skip bool DEFAULT true,skip_task_generation bool DEFAULT false,prompt_template text,input_context jsonb DEFAULT '{}',output_summary jsonb DEFAULT '{}',default_task_rules jsonb,extra jsonb DEFAULT '{}',deleted_at timestamptz);
ALTER TABLE roles ADD COLUMN category text;
ALTER TABLE requirement_template_nodes ADD COLUMN category text NOT NULL DEFAULT 'PD';
ALTER TABLE requirement_template_nodes ADD COLUMN status_text text;
ALTER TABLE projects ADD COLUMN space_id uuid;
ALTER TABLE work_items ADD COLUMN workflow_publication_id uuid;
ALTER TABLE requirement_nodes ADD COLUMN closed_at timestamptz, ADD COLUMN closed_by_user_id uuid;
ALTER TABLE requirement_nodes ADD UNIQUE(requirement_phase_id,node_code), ADD UNIQUE(requirement_phase_id,sort_order);
ALTER TABLE requirement_phases ADD UNIQUE(requirement_id,phase_code), ADD UNIQUE(requirement_id,phase_order);
CREATE TABLE tags(id uuid PRIMARY KEY,code text,deleted_at timestamptz);
CREATE TABLE requirement_tags(requirement_id uuid,tag_id uuid,created_at timestamptz,deleted_at timestamptz);
CREATE TABLE requirement_business(requirement_id uuid,business_id uuid);
CREATE TABLE spaces(id uuid PRIMARY KEY,name text,deleted_at timestamptz);
CREATE TABLE requirement_node_members(id uuid PRIMARY KEY,requirement_node_id uuid,user_id uuid,part_status text,deleted_at timestamptz);
CREATE TABLE requirement_template_node_skills(id uuid PRIMARY KEY,template_node_id uuid,skill_id uuid,sort_order int,is_default bool,deleted_at timestamptz);`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../../../scripts/sql/V023__activity_outbox.sql", "../../../../scripts/sql/V030__collaboration_assessment.sql"} {
		migration, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
	}
	f := &typeSwitchFixture{t: t, db: db, schema: "public", roles: map[string]string{}, nodeIDs: map[string]string{}, taskIDs: map[string]string{}, userIDs: map[string]string{}, partIDs: map[string]string{}, phaseIDs: map[string]string{}}
	f.seed()
	if err := db.Exec(`UPDATE requirements SET project_id=NULL WHERE id=?`, f.reqID).Error; err != nil {
		t.Fatal(err)
	}
	for key, id := range f.userIDs {
		if err := db.Exec(`INSERT INTO users(id,user_key,username,status) VALUES(?,?,?,'ACTIVE')`, id, key, key).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, f.userIDs["pm"])
	service := &svc.ServiceContext{DefaultDB: db}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConnFromDB(raw), db)
	service.ActivityOutboxRepo = repo.NewActivityOutboxRepository(db)
	service.Config.RequirementTypeSwitch.QuickTemplateID = f.quick
	logic := NewLifecycleAPILogic(ctx, service)
	return f, logic
}

func executeTypeSwitchPostgres(t *testing.T, l *LifecycleAPILogic, id, target string) (*types.LifecycleRequirement, error) {
	t.Helper()
	preview, err := l.PreviewRequirementTypeSwitch(id, target)
	if err != nil {
		return nil, err
	}
	var out *types.LifecycleRequirement
	err = l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.switchRequirementTypeInTx(id, &types.LifecycleRequirementTypeSwitchRequest{TargetType: target, SourceVersion: preview.SourceVersion, PlanVersion: preview.PlanVersion, IdempotencyKey: uuid.NewString()})
		return err
	})
	return out, err
}

func TestTypeSwitchCompletionPostgres(t *testing.T) {
	f, l := newTypeSwitchCompletionPostgres(t)
	// Reproduce the screenshot: only PD acceptance is unfinished. Also leave a
	// legacy cardId to verify a changed target code cannot revive an old card.
	if err := f.db.Exec(`UPDATE work_items SET status=CASE WHEN id IN (?,?) THEN 'pending' ELSE 'completed' END WHERE requirement_id=? AND work_item_type <> 'review'`, f.taskIDs["pd-accept"], f.taskIDs["release-pd"], f.reqID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec(`UPDATE requirement_nodes SET extra=extra || '{"lifecycle":{"cardId":"old-test"}}'::jsonb WHERE id=?`, f.nodeIDs["test_1"]).Error; err != nil {
		t.Fatal(err)
	}
	out, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeQuick)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cards["test_1"].Status != types.LifecycleCardStatusDone || out.Cards["test_1"].RequirementNodeID != f.nodeIDs["test_1"] {
		t.Fatalf("test node did not complete in response: %+v", out.Cards["test_1"])
	}
	// Quick release uses different subtypes, so real generation can create a
	// pending replacement task; it must never be hidden by a premature close.
	var ordinary, incomplete int64
	f.db.Raw(`SELECT count(*),count(*) FILTER (WHERE status <> 'completed') FROM work_items WHERE requirement_node_id=? AND deleted_at IS NULL AND work_item_type <> 'review'`, f.nodeIDs["release_1"]).Row().Scan(&ordinary, &incomplete)
	if incomplete > 0 && out.Cards["release_1"].Status == types.LifecycleCardStatusDone {
		t.Fatal("release completed despite generated pending task")
	}
	_, _, _, _, extra, _ := f.requirementSnapshot()
	if extra.Cards["test_1"].Status != types.LifecycleCardStatusDone || !extra.Cards["test_1"].RunCompleted {
		t.Fatal("persisted card did not complete")
	}
	if len(extra.Cards) != 4 {
		t.Fatalf("unexpected cards outside target template: %v", extra.Cards)
	}
	if len(f.activeParticipants()) != 7 || len(extra.Members) != 7 || !equalStrings(extra.EnabledRoleKeys, []string{"PMO", "PD", "UI", "BE", "QC", "SEC"}) {
		t.Fatal("completion changed participants or enabled roles")
	}
	if _, exists := extra.Cards["old-test"]; exists {
		t.Fatal("legacy card key reappeared")
	}
	var completed bool
	if err := f.db.Raw(`SELECT completed_at IS NOT NULL AND status='done' FROM requirement_nodes WHERE id=?`, f.nodeIDs["test_1"]).Scan(&completed).Error; err != nil || !completed {
		t.Fatalf("node runtime incomplete: %v / %v", completed, err)
	}
	var events int64
	if err := f.db.Raw(`SELECT count(*) FROM activity_outbox WHERE event_payload::text LIKE '%requirement_type_changed%'`).Scan(&events).Error; err != nil || events != 1 {
		t.Fatalf("type change events=%d err=%v", events, err)
	}
}

func prepareTypeSwitchCompletedTasks(t *testing.T, f *typeSwitchFixture) {
	t.Helper()
	rules := f.rulesJSON([]fixtureRule{{"release_1", "发布", "DEV", "operation", "release"}, {"release_2", "线上验收", "QC", "operation", "release"}})
	queries := []struct {
		sql  string
		args []any
	}{
		{`UPDATE requirement_template_nodes n SET default_task_rules=?::jsonb FROM requirement_template_phases p WHERE n.template_phase_id=p.id AND p.template_id=? AND n.node_code='release_1'`, []any{rules, f.quick}},
		{`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,status,source_task_rule_key,task_kind,task_sub_type,assignee_user_id) VALUES(?,?,?,'requirement','线上验收','completed','release_2','operation','release',?)`, []any{uuid.NewString(), f.reqID, f.nodeIDs["release_1"], f.userIDs["qc"]}},
		{`UPDATE work_items SET status=CASE WHEN id IN (?,?) THEN 'pending' ELSE 'completed' END WHERE requirement_id=? AND work_item_type <> 'review'`, []any{f.taskIDs["pd-accept"], f.taskIDs["release-pd"], f.reqID}},
	}
	for _, query := range queries {
		if err := f.db.Exec(query.sql, query.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestTypeSwitchCompletionFinalStatePostgres(t *testing.T) {
	for _, scenario := range []string{"all completed", "pending manual task", "zero tasks", "review gate", "archive last open node", "same type noop"} {
		t.Run(scenario, func(t *testing.T) {
			f, l := newTypeSwitchCompletionPostgres(t)
			prepareTypeSwitchCompletedTasks(t, f)
			target := requirementTypeQuick
			wantTest, wantRequirement := types.LifecycleCardStatusDone, types.LifecycleRequirementStatusCompleted
			var setup string
			switch scenario {
			case "pending manual task":
				setup = fmt.Sprintf(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,status) VALUES(gen_random_uuid(),'%s','%s','requirement','手动补测','pending')`, f.reqID, f.nodeIDs["test_1"])
				wantTest, wantRequirement = types.LifecycleCardStatusActive, types.LifecycleRequirementStatusInProgress
			case "zero tasks":
				setup = `UPDATE work_items SET deleted_at=now() WHERE title='测试验证'; UPDATE requirement_participants SET deleted_at=now(); UPDATE requirements SET extra=jsonb_set(extra,'{lifecycle,members}','[]')`
				wantTest, wantRequirement = types.LifecycleCardStatusActive, types.LifecycleRequirementStatusInProgress
			case "review gate":
				setup = fmt.Sprintf(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,status,extra) VALUES(gen_random_uuid(),'%s','%s','review','独立审查','pending','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW","blocksNextNode":true}}')`, f.reqID, f.nodeIDs["test_1"])
				wantRequirement = types.LifecycleRequirementStatusInProgress
			case "archive last open node":
				setup = `UPDATE requirement_nodes SET status=CASE WHEN node_code='research_1' THEN 'active' ELSE 'done' END`
			case "same type noop":
				target = requirementTypeProduct
				wantTest, wantRequirement = types.LifecycleCardStatusActive, types.LifecycleRequirementStatusInProgress
			}
			if setup != "" {
				if err := f.db.Exec(setup).Error; err != nil {
					t.Fatal(err)
				}
			}
			out, err := executeTypeSwitchPostgres(t, l, f.reqID, target)
			if err != nil {
				t.Fatal(err)
			}
			if out.Cards["test_1"].Status != wantTest || out.Status != wantRequirement {
				t.Fatalf("test=%s requirement=%s, want %s / %s", out.Cards["test_1"].Status, out.Status, wantTest, wantRequirement)
			}
			if wantRequirement == types.LifecycleRequirementStatusCompleted {
				if out.CompletedAt == nil || out.CurrentVisibleNodeId != "" || out.Cards["release_1"].Status != types.LifecycleCardStatusDone {
					t.Fatalf("final completion projection incorrect: %+v", out)
				}
				var completions int64
				if err := f.db.Raw(`SELECT count(*) FROM collaboration_completion_events WHERE requirement_id=?`, f.reqID).Scan(&completions).Error; err != nil || completions != 1 {
					t.Fatalf("completion events=%d err=%v", completions, err)
				}
			}
			_, _, _, _, extra, _ := f.requirementSnapshot()
			if extra.Cards["test_1"].Status != wantTest && scenario != "same type noop" {
				// The original fixture intentionally has pending cards with active
				// nodes; a strict no-op must preserve that historical input.
				t.Fatalf("persisted card status=%s want %s", extra.Cards["test_1"].Status, wantTest)
			}
		})
	}
}

func TestTypeSwitchCompletionRollbackPostgres(t *testing.T) {
	for _, scenario := range []string{"node", "card", "outbox", "visible node", "requirement completion"} {
		t.Run(scenario, func(t *testing.T) {
			f, l := newTypeSwitchCompletionPostgres(t)
			prepareTypeSwitchCompletedTasks(t, f)
			constraint := map[string]string{
				"node":                   `ALTER TABLE requirement_nodes ADD CHECK (node_code <> 'test_1' OR status <> 'done') NOT VALID`,
				"card":                   `ALTER TABLE requirements ADD CHECK (extra #>> '{lifecycle,cards,test_1,status}' IS DISTINCT FROM 'done') NOT VALID`,
				"outbox":                 `ALTER TABLE activity_outbox ADD CHECK (false) NOT VALID`,
				"visible node":           fmt.Sprintf(`ALTER TABLE requirements ADD CHECK (current_visible_node_id IS NOT DISTINCT FROM '%s') NOT VALID`, f.nodeIDs["test_1"]),
				"requirement completion": `ALTER TABLE collaboration_completion_events ADD CHECK (false) NOT VALID`,
			}[scenario]
			if err := f.db.Exec(constraint).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeQuick); err == nil || !strings.Contains(err.Error(), "23514") {
				t.Fatalf("expected injected CHECK failure to roll back the switch: %v", err)
			}
			template, _, _, _, extra, _ := f.requirementSnapshot()
			if template != f.regular || extra.Cards["test_1"].Status != types.LifecycleCardStatusPending {
				t.Fatal("template/card mutation survived rollback")
			}
			if f.activeNodes()["test_1"] != f.nodeIDs["test_1"]+"|active" {
				t.Fatal("node completion survived rollback")
			}
			var archived int64
			if err := f.db.Raw(`SELECT count(*) FROM work_items WHERE requirement_id=? AND deleted_at IS NOT NULL`, f.reqID).Scan(&archived).Error; err != nil || archived != 0 {
				t.Fatalf("task archival survived rollback: %d / %v", archived, err)
			}
		})
	}
}

func TestTypeSwitchCompletionExpiresPreviewPostgres(t *testing.T) {
	f, l := newTypeSwitchCompletionPostgres(t)
	preview, err := l.PreviewRequirementTypeSwitch(f.reqID, requirementTypeQuick)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec(`UPDATE work_items SET status='completed' WHERE id=?`, f.taskIDs["qc"]).Error; err != nil {
		t.Fatal(err)
	}
	err = l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		_, err := tx.switchRequirementTypeInTx(f.reqID, &types.LifecycleRequirementTypeSwitchRequest{TargetType: requirementTypeQuick, SourceVersion: preview.SourceVersion, PlanVersion: preview.PlanVersion})
		return err
	})
	if !errors.Is(err, ErrRequirementTypeSwitchExpired) {
		t.Fatalf("changed task completion should expire plan: %v", err)
	}
}

func TestTypeSwitchLegacyStorePostgres(t *testing.T) {
	f, _ := newTypeSwitchCompletionPostgres(t)
	t.Setenv("TYPE_SWITCH_TEST_DSN", f.db.Dialector.(*postgres.Dialector).DSN)
	t.Run("round trip", TestTypeSwitchStoreRoundTripIntegration)
	t.Run("native quick info review", TestTypeSwitchStoreCreatesInfoReviewForNativeQuickIntegration)
	t.Run("rollback", TestTypeSwitchStoreRollsBackOnFailureIntegration)
	t.Run("permissions", TestTypeSwitchPermissionIntegration)
}

func TestTypeSwitchCompletionRestoresNodePostgres(t *testing.T) {
	for _, status := range []string{"completed", "pending"} {
		t.Run(status, func(t *testing.T) {
			f, l := newTypeSwitchCompletionPostgres(t)
			if err := f.db.Exec(`UPDATE requirement_nodes SET status='active' WHERE id=?`, f.nodeIDs["research_1"]).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Exec(`UPDATE work_items SET status=? WHERE id=?`, status, f.taskIDs["ui-design"]).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeQuick); err != nil {
				t.Fatal(err)
			}
			out, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeProduct)
			if err != nil {
				t.Fatal(err)
			}
			want := types.LifecycleCardStatusPending
			if status == "completed" {
				want = types.LifecycleCardStatusDone
			}
			if node := out.Cards["research_1"]; node.Status != want || node.RequirementNodeID != f.nodeIDs["research_1"] {
				t.Fatalf("restored node status/identity: %+v", node)
			}
		})
	}
}

func TestTypeSwitchCompletionSerializesTaskMutationPostgres(t *testing.T) {
	for _, action := range []string{"reopen", "create", "complete"} {
		t.Run(action, func(t *testing.T) {
			f, l := newTypeSwitchCompletionPostgres(t)
			prepareTypeSwitchCompletedTasks(t, f)
			preview, err := l.PreviewRequirementTypeSwitch(f.reqID, requirementTypeQuick)
			if err != nil {
				t.Fatal(err)
			}
			held, release, switched, mutated := make(chan struct{}), make(chan struct{}), make(chan error, 1), make(chan error, 1)
			go func() {
				switched <- l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
					if _, err := loadTypeSwitchRequirement(tx.svcCtx.DefaultDB, f.reqID, true); err != nil {
						return err
					}
					close(held)
					<-release
					_, err := tx.switchRequirementTypeInTx(f.reqID, &types.LifecycleRequirementTypeSwitchRequest{TargetType: requirementTypeQuick, SourceVersion: preview.SourceVersion, PlanVersion: preview.PlanVersion, IdempotencyKey: uuid.NewString()})
					return err
				})
			}()
			<-held
			go func() {
				if action == "complete" {
					status := "completed"
					_, err := NewWorkItemService(l.ctx, l.svcCtx).Patch(f.taskIDs["qc"], &types.PatchWorkItemRequest{Status: &status})
					mutated <- err
					return
				}
				mutated <- l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
					service := NewWorkItemService(tx.ctx, tx.svcCtx)
					service.afterCommit = tx.afterCommit
					service.webhookInTransaction = true
					if action == "create" {
						_, _, err := service.createRow(&types.CreateWorkItemRequest{RequirementId: f.reqID, RequirementNodeId: f.nodeIDs["test_1"], WorkItemType: "requirement", Title: "并发任务"}, false)
						return err
					}
					status := "pending"
					_, err := service.patchRow(f.taskIDs["qc"], &types.PatchWorkItemRequest{Status: &status})
					return err
				})
			}()
			blocked := false
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				var count int64
				if err := f.db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%FROM requirements%FOR UPDATE%' AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&count).Error; err != nil {
					close(release)
					t.Fatal(err)
				}
				if count > 0 {
					blocked = true
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			close(release)
			if err := <-switched; err != nil {
				t.Fatal(err)
			}
			err = <-mutated
			if !blocked || !errors.Is(err, ErrRequirementCompleted) {
				t.Fatalf("mutation did not revalidate the committed requirement: blocked=%v err=%v", blocked, err)
			}
			var status string
			if err := f.db.Raw(`SELECT status FROM work_items WHERE id=?`, f.taskIDs["qc"]).Scan(&status).Error; err != nil || status != "completed" {
				t.Fatalf("task reopened through switch: status=%s err=%v", status, err)
			}
		})
	}
}

func TestTypeSwitchRestoredSchedulingUsesTargetCardPostgres(t *testing.T) {
	f, l := newTypeSwitchCompletionPostgres(t)
	if _, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeQuick); err != nil {
		t.Fatal(err)
	}
	// Switching back restores an open scheduling node. The two delivery nodes
	// are already closed, and the archived node carries its former card ID.
	if err := f.db.Exec(`UPDATE requirement_nodes SET status='done' WHERE id IN (?,?)`, f.nodeIDs["implement_1"], f.nodeIDs["test_1"]).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec(`UPDATE requirement_nodes SET status='active', extra=extra || '{"lifecycle":{"cardId":"former-scheduling"}}'::jsonb WHERE id=?`, f.nodeIDs["scheduling_1"]).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := executeTypeSwitchPostgres(t, l, f.reqID, requirementTypeProduct); err != nil {
		t.Fatal(err)
	}
	_, _, _, _, extra, _ := f.requirementSnapshot()
	if card := extra.Cards["scheduling_1"]; card.Status != types.LifecycleCardStatusDone || card.RequirementNodeID != f.nodeIDs["scheduling_1"] {
		t.Fatalf("target scheduling card diverged from completion: %+v", card)
	}
	if len(extra.Cards) != len(fixtureRegularNodes) {
		t.Fatalf("expected exactly the %d target cards, got %d", len(fixtureRegularNodes), len(extra.Cards))
	}
}
