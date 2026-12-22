package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func newLifecycleRequirementCreatePostgresFixture(t *testing.T) (db *sql.DB, service *svc.ServiceContext, actor, space, project, template, roleKey string) {
	t.Helper()
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	schema, err := os.ReadFile("../logic/testdata/requirement_rules_contract.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(strings.ReplaceAll(string(schema), "CREATE TABLE ", "CREATE TABLE IF NOT EXISTS ")); err != nil {
		t.Fatal(err)
	}
	for table, value := range map[string]any{"requirements": model.Requirements{}, "requirement_phases": model.RequirementPhases{}, "requirement_nodes": model.RequirementNodes{}, "requirement_participants": model.RequirementParticipants{}, "users": model.Users{}, "roles": model.Roles{}, "projects": model.Projects{}, "work_items": model.WorkItems{}, "requirement_relations": model.RequirementRelations{}} {
		feedbackCreationModelFixture(t, db, table, value)
	}
	if _, err := db.Exec(`ALTER TABLE requirement_template_nodes ADD COLUMN IF NOT EXISTS default_task_rules JSONB;
 ALTER TABLE roles ADD COLUMN IF NOT EXISTS category TEXT;
 ALTER TABLE requirement_nodes ALTER COLUMN default_task_rules TYPE JSONB USING NULLIF(default_task_rules::text,'')::jsonb;
      ALTER TABLE projects ADD COLUMN IF NOT EXISTS space_id UUID,ADD COLUMN IF NOT EXISTS business_id UUID,ADD COLUMN IF NOT EXISTS lead_business_id UUID,ADD COLUMN IF NOT EXISTS project_no TEXT;
      CREATE TABLE IF NOT EXISTS requirement_business(requirement_id UUID,business_id UUID,PRIMARY KEY(requirement_id,business_id));
      CREATE TABLE IF NOT EXISTS requirement_node_members(id UUID PRIMARY KEY,requirement_node_id UUID,user_id UUID,role_key TEXT,part_status TEXT,created_at TIMESTAMPTZ DEFAULT now(),updated_at TIMESTAMPTZ DEFAULT now(),created_by UUID,updated_by UUID,deleted_at TIMESTAMPTZ);
      ALTER TABLE projects ALTER COLUMN extra DROP DEFAULT;
 ALTER TABLE projects ALTER COLUMN extra TYPE JSONB USING coalesce(NULLIF(extra::text,''),'{}')::jsonb;
 ALTER TABLE projects ALTER COLUMN extra SET DEFAULT '{}'::jsonb;
 ALTER TABLE requirement_nodes ALTER COLUMN default_task_rules DROP DEFAULT;
 ALTER TABLE requirement_nodes ALTER COLUMN default_task_rules TYPE JSONB USING coalesce(NULLIF(default_task_rules::text,''),'{}')::jsonb;
 ALTER TABLE work_items ALTER COLUMN extra DROP DEFAULT;
 ALTER TABLE work_items ALTER COLUMN extra TYPE JSONB USING coalesce(NULLIF(extra::text,''),'{}')::jsonb;
 ALTER TABLE work_items ALTER COLUMN extra SET DEFAULT '{}'::jsonb;
 ALTER TABLE requirements ALTER COLUMN extra DROP DEFAULT;
 ALTER TABLE requirements ALTER COLUMN extra TYPE JSONB USING coalesce(NULLIF(extra::text,''),'{}')::jsonb;
 ALTER TABLE requirements ALTER COLUMN extra SET DEFAULT '{}'::jsonb;
 ALTER TABLE requirements ALTER COLUMN current_visible_node_id DROP DEFAULT;
 ALTER TABLE requirements ALTER COLUMN current_visible_node_id TYPE UUID USING NULLIF(current_visible_node_id::text,'')::uuid;
 ALTER TABLE requirements ALTER COLUMN template_id DROP DEFAULT;
 ALTER TABLE requirements ALTER COLUMN template_id TYPE UUID USING NULLIF(template_id::text,'')::uuid;
 ALTER TABLE requirements ALTER COLUMN project_id DROP DEFAULT, ALTER COLUMN project_id TYPE UUID USING NULLIF(project_id::text,'')::uuid;
 ALTER TABLE requirement_phases ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
 ALTER TABLE requirement_nodes ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
      CREATE TABLE IF NOT EXISTS task_artifacts(id UUID PRIMARY KEY,requirement_node_id UUID,status TEXT,deleted_at TIMESTAMPTZ);
      CREATE TABLE IF NOT EXISTS requirement_assets(id UUID PRIMARY KEY,requirement_node_id UUID,deleted_at TIMESTAMPTZ);
      CREATE TABLE IF NOT EXISTS business(id UUID PRIMARY KEY);
      CREATE TABLE IF NOT EXISTS spaces(id UUID PRIMARY KEY);
      ALTER TABLE business ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '测试业务线', ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;`); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"role_id", "user_id", "requirement_id"} {
		if _, err := db.Exec("ALTER TABLE requirement_participants ALTER COLUMN " + column + " DROP DEFAULT, ALTER COLUMN " + column + " TYPE UUID USING NULLIF(" + column + "::text, '')::uuid"); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"project_code", "project_source", "fiscal_quarter", "background", "include_scope", "exclude_scope", "business_goal", "positioning", "benefit_achievement", "health_status", "project_level", "progress_description", "project_type", "priority", "owner_user_id"} {
		if _, err := db.Exec("ALTER TABLE projects ADD COLUMN IF NOT EXISTS " + column + " TEXT NOT NULL DEFAULT ''"); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"closed_date", "planned_delivery_date", "planned_closed_date", "approval_date"} {
		if _, err := db.Exec("ALTER TABLE projects ADD COLUMN IF NOT EXISTS " + column + " TIMESTAMPTZ"); err != nil {
			t.Fatal(err)
		}
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range []string{"20260924_requirement_business_line.sql", "add_activity_outbox.sql"} {
		ddl, err := os.ReadFile("../../sql/migrations/" + migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(ddl)); err != nil {
			t.Fatal(err)
		}
	}
	actor = "00000000-0000-0000-0000-000000000001"
	space = "00000000-0000-0000-0000-000000000002"
	if _, err := db.Exec(`ALTER TABLE spaces ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT 'test space', ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(id,username,status) VALUES($1,'feedback creator','active') ON CONFLICT DO NOTHING`, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO spaces(id) VALUES($1) ON CONFLICT DO NOTHING`, space); err != nil {
		t.Fatal(err)
	}
	project, template = uuid.NewString(), uuid.NewString()
	role, phase, node := uuid.NewString(), uuid.NewString(), uuid.NewString()
	roleKey = "FEEDBACK_REQ_DEV_" + role[:8]
	for _, seed := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO projects(id,name,space_id,project_key,status,extra) VALUES(?,'原需求项目',?,'FEEDBACK-TEST','ACTIVE','{}')`, []any{project, space}},
		{`INSERT INTO roles(id,role_key,name,category,status) VALUES(?,?,'原研发职责','DEV','ACTIVE')`, []any{role, roleKey}},
		{`INSERT INTO requirement_templates(id,template_key,name,description,version,status,is_default,selectable,created_at,updated_at,extra) VALUES(?,?,'已发布原模板','',1,'PUBLISHED',false,true,now(),now(),'{}')`, []any{template, template}},
		{`INSERT INTO requirement_template_phases(id,template_id,owner_role_id,phase_code,phase_name,phase_order) VALUES(?,?,?,'DESIGN','需求开发',1)`, []any{phase, template, role}},
		{`INSERT INTO requirement_template_nodes(id,template_phase_id,role_id,category,node_code,title,description,series,node_type,sort_order,can_skip,skip_task_generation,prompt_template,input_context,output_summary) VALUES(?,?,?,'DEV','design_2','需求开发','','design','NORMAL',1,false,false,'','{}','{}')`, []any{node, phase, role}},
	} {
		if err := gdb.Exec(seed.query, seed.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	service = &svc.ServiceContext{DefaultDB: gdb, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(db), gdb), ProjectRepo: repo.NewProjectRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	return db, service, actor, space, project, template, roleKey
}

func TestFeedbackRequirementCreatePostgresOriginalWorkflowAndAtomicity(t *testing.T) {
	db, service, actor, space, project, template, roleKey := newLifecycleRequirementCreatePostgresFixture(t)
	gdb := service.DefaultDB
	service.FeedbackRepo = repo.NewFeedbackRepository(gdb)
	feedbackID := uuid.NewString()
	// Cross-space readers have no membership grant; only the authorized feedback
	// association path may create in this fixture's space.
	service.UserGroupMembersModel = nil
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		return repo.NewFeedbackRepository(tx).Create(context.Background(), &repo.FeedbackTicketRecord{ID: feedbackID, SpaceID: space, FeedbackType: "suggestion", Title: "完整需求复用", CreatedBy: actor, UpdatedBy: actor})
	}); err != nil {
		t.Fatal(err)
	}
	call := func(body, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/requirements", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		CreateLifecycleRequirementHandler(service)(w, r.WithContext(ctx))
		return w
	}
	title := "原模块需求-" + uuid.NewString()
	body := fmt.Sprintf(`{"feedbackId":%q,"spaceId":%q,"projectId":%q,"templateId":%q,"title":%q,"description":"<p>原完整描述</p>","priority":"P1","actualProposer":"原提出人","requiresTranslation":true,"members":[{"roleKey":%q,"users":[%q]}]}`, feedbackID, space, project, template, title, roleKey, actor)
	ordinaryBody := strings.Replace(body, fmt.Sprintf(`"feedbackId":%q,`, feedbackID), "", 1)
	if ordinary := call(ordinaryBody, uuid.NewString()); ordinary.Code != 403 {
		t.Fatal("ordinary creation must retain member restriction", ordinary.Code, ordinary.Body.String())
	}
	key := uuid.NewString()
	w := call(body, key)
	if w.Code != 201 {
		t.Fatal("original requirement create", w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			ID, Title, Description, SpaceID, Priority string
			RequiresTranslation                       bool
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.ID == "" || response.Data.Title != title || response.Data.Description != "<p>原完整描述</p>" || response.Data.SpaceID != space || response.Data.Priority != "P1" || !response.Data.RequiresTranslation {
		t.Fatal(w.Body.String())
	}
	var createdTemplate string
	if err := db.QueryRow(`SELECT template_id FROM requirements WHERE id=$1`, response.Data.ID).Scan(&createdTemplate); err != nil || createdTemplate != template {
		t.Fatal("original template not applied", createdTemplate, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := call(body, key)
			if got.Code != 201 || !strings.Contains(got.Body.String(), response.Data.ID) {
				t.Errorf("replay: %d %s", got.Code, got.Body.String())
			}
		}()
	}
	wg.Wait()
	for table, column := range map[string]string{"requirements": "id", "requirement_nodes": "requirement_id", "requirement_participants": "requirement_id", "work_items": "requirement_id", "feedback_links": "requirement_id"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM "+table+" WHERE "+column+"=$1", response.Data.ID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: %d %v", table, count, err)
		}
	}
	var version int64
	if err := db.QueryRow("SELECT version FROM feedback_tickets WHERE id=$1", feedbackID).Scan(&version); err != nil || version != 2 {
		t.Fatal(version, err)
	}
	failedTitle := "rollback-" + uuid.NewString()
	badBody := strings.Replace(body, title, failedTitle, 1)
	if _, err := db.Exec(`CREATE OR REPLACE FUNCTION feedback_requirement_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action_type='create_requirement' THEN RAISE EXCEPTION 'forced audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER feedback_requirement_fail_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION feedback_requirement_fail_audit()`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS feedback_requirement_fail_audit ON audit_logs; DROP FUNCTION IF EXISTS feedback_requirement_fail_audit()`)
	if failed := call(badBody, uuid.NewString()); failed.Code < 500 {
		t.Fatal("failure falsely succeeded", failed.Code, failed.Body.String())
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM requirements WHERE title=$1", failedTitle).Scan(&count); err != nil || count != 0 {
		t.Fatal("requirement escaped rollback", count, err)
	}
	if err := db.QueryRow("SELECT version FROM feedback_tickets WHERE id=$1", feedbackID).Scan(&version); err != nil || version != 2 {
		t.Fatal("feedback changed on rollback", version, err)
	}
}
