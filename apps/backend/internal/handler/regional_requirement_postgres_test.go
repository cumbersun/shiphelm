package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRegionalRequirementPostgres(t *testing.T) {
	dsn := os.Getenv("REQ9433_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable req9433_tests database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "req9433_tests" {
		t.Fatalf("refusing non-test database: %v", err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	load := func(path string) {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(body))
	}
	load("../logic/testdata/requirement_rules_contract.sql")
	for table, value := range map[string]any{
		"requirements": model.Requirements{}, "requirement_phases": model.RequirementPhases{},
		"requirement_nodes": model.RequirementNodes{}, "requirement_participants": model.RequirementParticipants{},
		"users": model.Users{}, "roles": model.Roles{}, "projects": model.Projects{},
		"work_items": model.WorkItems{}, "requirement_relations": model.RequirementRelations{},
	} {
		feedbackCreationModelFixture(t, db, table, value)
	}
	exec(`
		ALTER TABLE requirement_relations ALTER COLUMN requirement_id DROP DEFAULT,
			ALTER COLUMN requirement_id TYPE uuid USING requirement_id::uuid,
			ALTER COLUMN target_id DROP DEFAULT, ALTER COLUMN target_id TYPE uuid USING target_id::uuid;
		ALTER TABLE work_items ALTER COLUMN task_kind DROP DEFAULT;
		ALTER TABLE work_items ADD COLUMN workflow_publication_id uuid;
		ALTER TABLE work_items ALTER COLUMN requirement_id TYPE text USING requirement_id::text;
		ALTER TABLE work_items ALTER COLUMN requirement_node_id TYPE text USING requirement_node_id::text;
		ALTER TABLE requirement_nodes ALTER COLUMN node_code TYPE varchar(16);
		ALTER TABLE requirement_nodes ADD COLUMN idtext text GENERATED ALWAYS AS (id::text) STORED;
		ALTER TABLE requirements ADD COLUMN idtext text GENERATED ALWAYS AS (id::text) STORED;
		ALTER TABLE requirements ALTER COLUMN project_id TYPE uuid USING NULLIF(project_id::text,'')::uuid;
		ALTER TABLE requirement_nodes ALTER COLUMN default_task_rules TYPE jsonb USING NULLIF(default_task_rules::text, '')::jsonb;
		ALTER TABLE requirements ALTER COLUMN extra DROP DEFAULT;
		ALTER TABLE requirements ALTER COLUMN extra TYPE jsonb USING NULLIF(extra::text, '')::jsonb;
		ALTER TABLE requirements ALTER COLUMN info_review_sites TYPE text[] USING NULL;
		ALTER TABLE requirements ALTER COLUMN info_review_client_types TYPE text[] USING NULL;
		ALTER TABLE projects ADD COLUMN space_id uuid, ADD COLUMN business_id uuid, ADD COLUMN lead_business_id uuid,
			ADD COLUMN project_no text;
		ALTER TABLE projects ALTER COLUMN meta DROP DEFAULT, ALTER COLUMN meta TYPE jsonb USING COALESCE(NULLIF(meta::text, ''),'{}')::jsonb;
		ALTER TABLE projects ALTER COLUMN meta SET DEFAULT '{}'::jsonb;
		ALTER TABLE projects ADD UNIQUE(project_key);
		ALTER TABLE projects ALTER COLUMN extra DROP DEFAULT;
		ALTER TABLE projects ALTER COLUMN extra TYPE jsonb USING NULLIF(extra::text, '')::jsonb;
		ALTER TABLE roles ADD COLUMN IF NOT EXISTS category text;
		ALTER TABLE requirement_template_phases ALTER COLUMN id SET DEFAULT gen_random_uuid();
		ALTER TABLE requirement_template_nodes ALTER COLUMN id SET DEFAULT gen_random_uuid();
		ALTER TABLE requirement_templates ALTER COLUMN id SET DEFAULT gen_random_uuid(),
			ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now(),
			ADD UNIQUE(template_key, version);
		CREATE UNIQUE INDEX uk_requirement_templates_key_published ON requirement_templates(template_key)
			WHERE status='PUBLISHED' AND deleted_at IS NULL;
		ALTER TABLE requirement_phases ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
		ALTER TABLE requirement_nodes ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
		ALTER TABLE requirement_nodes ADD COLUMN IF NOT EXISTS closed_at timestamptz,
			ADD COLUMN IF NOT EXISTS closed_by_user_id uuid;
		CREATE TABLE spaces(id uuid PRIMARY KEY,name text,deleted_at timestamptz);
		CREATE TABLE business(id uuid PRIMARY KEY,name text,deleted_at timestamptz);
		CREATE TABLE requirement_business(requirement_id uuid,business_id uuid,PRIMARY KEY(requirement_id,business_id));
		CREATE TABLE project_business(project_id uuid,business_id uuid,PRIMARY KEY(project_id,business_id));
		CREATE TABLE requirement_assets(requirement_id uuid,requirement_node_id uuid,deleted_at timestamptz);
		CREATE TABLE requirement_tasks(requirement_id uuid,requirement_node_id uuid,deleted_at timestamptz);
		CREATE TABLE tags(id uuid PRIMARY KEY,code text,deleted_at timestamptz);
		CREATE TABLE user_roles(user_id uuid,role_id uuid,deleted_at timestamptz);
		CREATE TABLE requirement_tags(requirement_id uuid,tag_id uuid,created_at timestamptz,deleted_at timestamptz);
		CREATE TABLE storage_objects(id uuid PRIMARY KEY,object_key text,bucket text);
		CREATE TABLE task_artifacts(
			id text PRIMARY KEY,requirement_id uuid,task_id text,requirement_node_id uuid,storage_object_id uuid,
			format text,mime_type text,file_name text,title text,size_bytes bigint,checksum_sha256 text,status text,
			created_at timestamptz,updated_at timestamptz,created_by text,updated_by text,deleted_at timestamptz,
			extra jsonb,work_item_id uuid,artifact_type text,artifact_kind text,source_url text
		);
		CREATE TABLE requirement_node_members(
			id uuid PRIMARY KEY,requirement_id uuid,requirement_node_id uuid,user_id uuid,role_id uuid,role_key text,
			part_status text,is_primary boolean,sort_order int,extra jsonb,
			created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by uuid,updated_by uuid,deleted_at timestamptz
		);
	`)
	for _, column := range []string{"role_id", "user_id", "requirement_id"} {
		exec("ALTER TABLE requirement_participants ALTER COLUMN " + column + " DROP DEFAULT, ALTER COLUMN " + column + " TYPE uuid USING NULLIF(" + column + "::text,'')::uuid")
	}
	for _, column := range []string{"project_code", "project_source", "fiscal_quarter", "background", "include_scope", "exclude_scope", "business_goal", "positioning", "benefit_achievement", "health_status", "project_level", "progress_description", "project_type", "priority", "owner_user_id"} {
		exec("ALTER TABLE projects ADD COLUMN IF NOT EXISTS " + column + " text NOT NULL DEFAULT ''")
	}
	for _, column := range []string{"closed_date", "planned_delivery_date", "planned_closed_date", "approval_date"} {
		exec("ALTER TABLE projects ADD COLUMN IF NOT EXISTS " + column + " timestamptz")
	}
	load("../../sql/migrations/20260915_requirement_template_task_rules.sql")
	load("../../sql/migrations/add_work_items_description.sql")
	load("../../sql/migrations/20260924_requirement_business_line.sql")
	load("../../sql/migrations/add_collaboration_assessment.sql")
	load("../../sql/migrations/20261116_regional_requirement_status.sql")
	for range 2 {
		load("../../sql/migrations/20261119_regional_allowed_phase_codes.sql")
	}
	load("../../sql/migrations/add_workflows.sql")
	for _, role := range []string{"PMO", "PD", "DEV", "QC", "UI", "SEC"} {
		exec("INSERT INTO roles(id,role_key,name,category,status) VALUES($1,$2,$2,$2,'ACTIVE')", uuid.NewString(), role)
	}
	exec("INSERT INTO requirement_templates(template_key,name,version,status,is_default,selectable,created_at,updated_at) VALUES('new_prd','新产品需求',1,'PUBLISHED',true,true,now(),now())")
	actor, space, project, business := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO users(id,username,status) VALUES($1,'regional PMO','ACTIVE')", actor)
	pd := uuid.NewString()
	exec("INSERT INTO users(id,username,status) VALUES($1,'regional PD','ACTIVE')", pd)
	exec("INSERT INTO spaces VALUES($1,'test space',NULL)", space)
	exec("INSERT INTO projects(id,project_key,name,space_id,status,extra) VALUES($1,'REGION-TEST','test project',$2,'active','{}')", project, space)
	exec("INSERT INTO business VALUES($1,'test business',NULL)", business)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn := sqladapter.ModelConnFromDB(db)
	sc := &svc.ServiceContext{
		DefaultDB: gdb, ModelStores: svc.NewModelStores(conn, gdb),
		ProjectRepo: repo.NewProjectRepository(gdb),
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	api := logic.NewLifecycleAPILogic(ctx, sc)
	t.Run("production regional template accepts regional fields and configured flow at v1", func(t *testing.T) {
		draft, err := api.CreateRequirementTemplate(&types.LifecycleCreateRequirementTemplateRequest{
			TemplateKey: "ldt_request", Name: "分站需求",
		})
		if err != nil {
			t.Fatal(err)
		}
		if draft.Version != 1 || draft.Status != "DRAFT" {
			t.Fatalf("unexpected first template: version=%d status=%s", draft.Version, draft.Status)
		}
		t.Cleanup(func() {
			exec("UPDATE requirement_templates SET status='ARCHIVED', selectable=false WHERE id=$1", draft.ID)
		})
		var roleID string
		if err := db.QueryRow("SELECT id FROM roles WHERE role_key='PD'").Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		phases := []types.LifecycleTemplatePhaseWriteRequest{}
		for _, phase := range []struct{ code, name, card string }{
			{"ASSESSMENT", "需求评估", "assessment_1"}, {"LOCAL_REVIEW", "本地审核", "local_review_1"}, {"RESEARCH", "需求设计", "research_1"},
		} {
			phases = append(phases, types.LifecycleTemplatePhaseWriteRequest{
				PhaseCode: phase.code, PhaseName: phase.name, PhaseOrder: len(phases) + 1,
				Nodes: []types.LifecycleTemplateNodeWriteRequest{{RoleID: roleID, NodeCode: phase.card, Title: phase.name, Series: "P", SortOrder: 1}},
			})
		}
		published := "PUBLISHED"
		_, err = api.PatchRequirementTemplate(draft.ID, &types.LifecyclePatchRequirementTemplateRequest{
			Status: &published, Phases: &phases,
			DevelopmentFlow: &types.LifecycleDevelopmentFlowConfig{Enabled: true, PhaseCodes: []string{"RESEARCH"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		publicity := "是"
		req, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
			TemplateID: draft.ID, ProjectID: project, SpaceID: space, Title: "首次上线", Description: "使用发布的 V1 模板",
			InfoReviewSites: []string{"AU"}, RegionalInfo: &types.RegionalRequirementFields{Publicity: &publicity},
			Members: []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{pd}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if req.RegionalInfo == nil || req.RegionalInfo.Publicity == nil || *req.RegionalInfo.Publicity != publicity || !slices.Equal(req.InfoReviewSites, []string{"AU"}) {
			t.Fatalf("V1 failed to retain regional fields: %+v", req)
		}
		if req.TemplateID != draft.ID || req.RegionalFlow != nil || req.DevelopmentFlow == nil || req.DevelopmentFlow.Skipped || req.Cards["research_1"].Status != "pending" {
			t.Fatalf("V1 failed to initialize its configured development flow: %+v", req)
		}
		for _, skip := range []bool{true, false} {
			changed, err := api.PatchRequirement(req.ID, &types.LifecyclePatchRequirementRequest{SkipDevelopmentFlow: &skip})
			if err != nil {
				t.Fatal(err)
			}
			if changed.DevelopmentFlow == nil || changed.DevelopmentFlow.Skipped != skip || (changed.Cards["research_1"].Status == "skipped") != skip ||
				changed.Cards["local_review_1"].Status != req.Cards["local_review_1"].Status {
				t.Fatalf("configured scope did not follow skip=%t: %+v", skip, changed)
			}
		}
	})
	load("../../sql/seeds/20261116_regional_requirement_template.sql")
	// Previously installed legacy templates predate the explicit compatibility marker.
	exec("UPDATE requirement_templates SET extra=extra - 'legacyRegionalFlow' WHERE template_key='regional_requirement'")
	load("../../sql/seeds/20261116_regional_requirement_template.sql")
	options, err := api.ListRequirementTemplateOptions("PUBLISHED", nil)
	if err != nil {
		t.Fatal(err)
	}
	var templateID string
	for _, tpl := range options.List {
		if tpl.TemplateKey == "regional_requirement" && !tpl.IsDefault && tpl.Name == "分站需求" {
			templateID = tpl.ID
		}
	}
	if len(options.List) != 2 || templateID == "" {
		t.Fatalf("template options: %+v", options)
	}
	minimal, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
		TemplateID: templateID, SpaceID: space, Title: "仅标题描述的分站需求", Description: "<p>原型允许先建后补</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if minimal.ProjectID == "" || minimal.ProjectName != "" || minimal.CurrentVisibleNodeCode != "rg_assess" || len(minimal.InfoReviewSites) != 0 {
		t.Fatalf("minimal create did not preserve optional fields: %+v", minimal)
	}
	legacyTemplateID := templateID
	var productID string
	if err := db.QueryRow("SELECT id FROM requirement_templates WHERE template_key='new_prd'").Scan(&productID); err != nil {
		t.Fatal(err)
	}
	workflowID, publicationID := uuid.NewString(), uuid.NewString()
	graph := `{"nodes":[{"id":"start","type":"start"},{"id":"check","type":"human-check"},{"id":"end","type":"end"}],
		"edges":[{"source":"start","target":"check"},{"source":"check","target":"end"}]}`
	exec(`INSERT INTO workflows(id,name,scope_type,scene,status,owner_user_id) VALUES($1,'产品流程','ORGANIZATION','REQUIREMENT','PUBLISHED',$2)`, workflowID, actor)
	exec(`INSERT INTO workflow_publications(id,workflow_id,version,graph,created_by) VALUES($1,$2,1,$3::jsonb,$4)`, publicationID, workflowID, graph, actor)
	exec(`INSERT INTO requirement_template_phases(template_id,phase_code,phase_name,phase_order)
		SELECT $1,v.code,v.code,v.position FROM (VALUES ('START',1),('RESEARCH',2),('REVIEW',3),('SCHEDULING',4),('IMPLEMENT',5),('TEST',6),('PRE_RELEASE',7),('RELEASE',8)) v(code,position)`, productID)
	exec(`INSERT INTO requirement_template_nodes(template_phase_id,role_id,category,node_code,title,series,node_type,sort_order,can_skip,skip_task_generation,status_text,input_context,output_summary)
		SELECT p.id,r.id,r.role_key,v.code,v.title,'P','WORKFLOW_CARD',1,v.code='pre_release_1',v.code='start_1',v.title,'{}','{}'
		FROM (VALUES ('START','start_1','新建','PD'),('RESEARCH','research_1','需求设计','PD'),('REVIEW','review_1','需求外审','PD'),
			('SCHEDULING','scheduling_1','评估排期','PMO'),('IMPLEMENT','implement_1','开发联调','DEV'),('TEST','test_1','测试验证','QC'),
			('PRE_RELEASE','pre_release_1','预发验证','PD'),('RELEASE','release_1','生产发布','DEV')) v(phase,code,title,role)
		JOIN requirement_template_phases p ON p.template_id=$1 AND p.phase_code=v.phase JOIN roles r ON r.role_key=v.role`, productID)
	exec(`UPDATE requirement_template_nodes n SET default_task_rules=rules.data
		FROM requirement_template_phases p, (
			SELECT v.code,jsonb_agg(jsonb_strip_nulls(jsonb_build_object('ruleKey',v.key,'title',v.title,'roleId',r.id,
				'taskKind',v.kind,'taskSubType',v.subtype,'workflowId',CASE WHEN v.key='research_1' THEN $2::text END))) AS data
			FROM (VALUES
				('research_1','research_1','产品方案设计','PD','delivery',NULL),('research_1','research_2','UI设计','UI','delivery',NULL),
				('review_1','review_1','需求外审','PD','operation','review'),('scheduling_1','scheduling_1','评估排期','PMO','operation','default'),
				('implement_1','implement_1','开发联调','DEV','delivery',NULL),('test_1','test_1','测试验证','QC','delivery',NULL),
				('test_1','test_2','PD验收','PD','operation','default'),('test_1','test_3','UI验收','UI','operation','default'),
				('test_1','test_4','SEC验证','SEC','delivery',NULL),('pre_release_1','pre_release_pd','PD预发验收','PD','operation','default'),
				('release_1','release_1','发布','DEV','operation','release'),('release_1','release_2','线上验收','QC','operation','release'),
				('release_1','release_3','PD生产验收','PD','operation','default')
			) v(code,key,title,role,kind,subtype) JOIN roles r ON r.role_key=v.role GROUP BY v.code
		) rules WHERE n.template_phase_id=p.id AND p.template_id=$1 AND rules.code=n.node_code`, productID, workflowID)
	exec(`INSERT INTO workflow_node_bindings(workflow_id,template_id,template_name,node_id,node_name,is_default)
		SELECT $1,p.template_id,'新产品需求',n.id,n.title,true FROM requirement_template_nodes n JOIN requirement_template_phases p ON p.id=n.template_phase_id
		WHERE p.template_id=$2 AND n.node_code='research_1'`, workflowID, productID)
	legacyTask := uuid.NewString()
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,status,assignee_user_id,source_task_rule_key,created_at,updated_at,extra)
		SELECT $1,$2,n.id::text,'requirement','分站需求评估','completed',$3,'rg_assess',now(),now(),'{}'
		FROM requirement_nodes n WHERE n.requirement_id::text=$2 AND n.node_code='rg_assess'`, legacyTask, minimal.ID, actor)
	for range 2 {
		load("../../sql/migrations/20261119_regional_product_template_v2.sql")
	}
	if err := db.QueryRow(`SELECT id FROM requirement_templates WHERE template_key='regional_requirement' AND version=2 AND selectable`).Scan(&templateID); err != nil {
		t.Fatal(err)
	}
	options, err = api.ListRequirementTemplateOptions("PUBLISHED", nil)
	if err != nil {
		t.Fatal(err)
	}
	var offeredRegionalIDs []string
	for _, tpl := range options.List {
		if tpl.TemplateKey == "regional_requirement" {
			offeredRegionalIDs = append(offeredRegionalIDs, tpl.ID)
		}
	}
	if len(offeredRegionalIDs) != 1 || offeredRegionalIDs[0] != templateID {
		t.Fatalf("expected only the new regional version in create options, got %v", offeredRegionalIDs)
	}
	var legacyPreserved, copiedBindings, copiedNodes int
	if err := db.QueryRow(`SELECT count(*) FROM requirements r JOIN requirement_templates t ON t.id=r.template_id
		JOIN work_items w ON w.requirement_id=r.id::text
		WHERE r.id=$1 AND t.id=$2 AND t.status='ARCHIVED' AND NOT t.selectable AND w.id=$3 AND w.status='completed'
		AND w.assignee_user_id=$4 AND w.deleted_at IS NULL`, minimal.ID, legacyTemplateID, legacyTask, actor).Scan(&legacyPreserved); err != nil || legacyPreserved != 1 {
		t.Fatalf("migration changed the legacy task or snapshot: %d / %v", legacyPreserved, err)
	}
	enabledLegacyFlow := true
	legacy, err := api.PatchRequirement(minimal.ID, &types.LifecyclePatchRequirementRequest{
		RegionalFlowChange: &types.RegionalFlowChange{Control: "development", Enabled: &enabledLegacyFlow},
	})
	if err != nil {
		t.Fatal(err)
	}
	var legacyPhaseCode string
	if err := db.QueryRow("SELECT current_phase_code FROM requirements WHERE id=$1", minimal.ID).Scan(&legacyPhaseCode); err != nil {
		t.Fatal(err)
	}
	if legacy.TemplateID != legacyTemplateID || legacyPhaseCode != "RESEARCH" || legacy.Cards["rg_design"].Status != "pending" {
		t.Fatalf("legacy flow did not use its archived template: template=%s phase=%s cards=%+v", legacy.TemplateID, legacyPhaseCode, legacy.Cards)
	}
	if err := db.QueryRow(`SELECT count(*) FROM workflow_node_bindings WHERE template_id=$1 AND workflow_id=$2 AND is_default`, templateID, workflowID).Scan(&copiedBindings); err != nil || copiedBindings != 1 {
		t.Fatalf("expected one cloned workflow binding, got %d / %v", copiedBindings, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM requirement_template_nodes src JOIN requirement_template_phases p ON p.id=src.template_phase_id
		JOIN requirement_template_phases pp ON pp.template_id=$2 AND pp.phase_code=p.phase_code
		JOIN requirement_template_nodes dst ON dst.template_phase_id=pp.id AND dst.node_code=src.node_code
		WHERE p.template_id=$1 AND src.role_id=dst.role_id AND src.can_skip=dst.can_skip
		AND src.default_task_rules IS NOT DISTINCT FROM dst.default_task_rules`, productID, templateID).Scan(&copiedNodes); err != nil || copiedNodes != 8 {
		t.Fatalf("expected eight identical product nodes, got %d / %v", copiedNodes, err)
	}
	if _, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
		TemplateID: legacyTemplateID, SpaceID: space, Title: "新建时拒绝旧版本", Description: "<p>模板已替换</p>",
	}); err == nil {
		t.Fatal("v1 was still offered for creation by ID")
	}
	noPD, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
		TemplateID: templateID, SpaceID: space, Title: "没有 PD 的分站需求", Description: "<p>只验证角色分配</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	distinctPD, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
		TemplateID: templateID, SpaceID: space, Title: "创建人和 PD 不同", Description: "<p>验证按模板给 PD</p>",
		Members: []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{pd}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var assignedToPD int
	if err := db.QueryRow(`SELECT count(*) FROM work_items WHERE requirement_id=$1 AND assignee_user_id=$2
		AND source_task_rule_key IN ('rg_assess','rg_local_review','rg_followup','rg_accept')`, distinctPD.ID, pd).Scan(&assignedToPD); err != nil || assignedToPD != 4 {
		t.Fatalf("expected all four tasks assigned to the configured PD, got %d / %v", assignedToPD, err)
	}
	publicity, date := "暂定", "2026-11-24"
	created, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
		TemplateID: templateID, ProjectID: project, SpaceID: space, Title: "分站联动测试", Description: "<p>需求说明</p>",
		RegionalInfo: &types.RegionalRequirementFields{Publicity: &publicity, PlannedCompletionDate: &date},
		Members:      []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PMO", Users: []string{actor}}, {RoleKey: "PD", Users: []string{pd}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var assignedToCreator int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.node_code IN ('rg_assess', 'rg_local_review', 'rg_followup', 'rg_accept')`, noPD.ID).Scan(&assignedToCreator); err != nil || assignedToCreator != 0 {
		t.Fatalf("a creator not configured as PD must not receive default work items, got %d: %v", assignedToCreator, err)
	}
	pdMembers := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{pd}}}
	for range 2 {
		if _, err := api.PatchRequirement(noPD.ID, &types.LifecyclePatchRequirementRequest{Members: &pdMembers}); err != nil {
			t.Fatal(err)
		}
	}
	var assignedAfterAddingPD int
	if err := db.QueryRow(`SELECT count(*) FROM work_items WHERE requirement_id=$1 AND assignee_user_id=$2 AND deleted_at IS NULL
		AND source_task_rule_key IN ('rg_assess','rg_local_review','rg_followup','rg_accept')`, noPD.ID, pd).Scan(&assignedAfterAddingPD); err != nil || assignedAfterAddingPD != 4 {
		t.Fatalf("adding PD should create only one default task for each open regional node, got %d: %v", assignedAfterAddingPD, err)
	}
	if created.Cards["start_1"].Status != "done" || created.Cards["rg_followup"].Status != "pending" ||
		created.Cards["research_1"].Status != "skipped" || created.Cards["pre_release_1"].Status != "skipped" ||
		created.Cards["release_1"].Status != "skipped" || created.Cards["rg_accept"].Status != "pending" ||
		created.CurrentVisibleNodeCode != "rg_assess" {
		t.Fatalf("unexpected initial flow: %s %+v", created.CurrentVisibleNodeCode, created.Cards)
	}
	var skippedTasks int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.status='skipped'`, created.ID).Scan(&skippedTasks); err != nil || skippedTasks != 0 {
		t.Fatalf("initially skipped nodes generated tasks: %d %v", skippedTasks, err)
	}
	var startTasks int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.node_code='start_1'`).Scan(&startTasks); err != nil || startTasks != 0 {
		t.Fatalf("start node generated tasks: %d %v", startTasks, err)
	}
	site := []string{"AU"}
	if _, err := api.PatchRequirement(created.ID, &types.LifecyclePatchRequirementRequest{InfoReviewSites: &site}); err != nil {
		t.Fatal(err)
	}
	emptySites := []string{}
	if _, err := api.PatchRequirement(created.ID, &types.LifecyclePatchRequirementRequest{InfoReviewSites: &emptySites}); err == nil {
		t.Fatal("removing the last site should fail")
	}
	switchFlow := func(control string, value bool) *types.LifecycleRequirement {
		t.Helper()
		got, err := api.PatchRequirement(created.ID, &types.LifecyclePatchRequirementRequest{
			RegionalFlowChange: &types.RegionalFlowChange{Control: control, Enabled: &value},
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	var assessmentTask string
	if err := db.QueryRow(`SELECT w.id FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.node_code='rg_assess'`, created.ID).Scan(&assessmentTask); err != nil {
		t.Fatal(err)
	}
	startAt, endAt := "2026-11-24T00:00:00+08:00", "2026-11-24T23:59:59+08:00"
	if _, err := logic.NewWorkItemService(ctx, sc).Patch(assessmentTask, &types.PatchWorkItemRequest{
		PlannedStartAt: types.NullableString{Set: true, Value: startAt}, PlannedEndAt: types.NullableString{Set: true, Value: endAt},
	}); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE requirements SET lead_business_id=$1 WHERE id=$2", business, created.ID)
	var localReviewTask string
	if err := db.QueryRow(`SELECT w.id FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.node_code='rg_local_review'`, created.ID).Scan(&localReviewTask); err != nil {
		t.Fatal(err)
	}
	mutator := logic.NewWorkItemService(ctx, sc)
	complete, pending := "completed", "pending"
	setTaskStatus := func(id string, status *string) {
		t.Helper()
		if _, err := mutator.Patch(id, &types.PatchWorkItemRequest{Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	setTaskStatus(assessmentTask, &complete)
	setTaskStatus(localReviewTask, &complete)
	if _, err := mutator.Patch(assessmentTask, &types.PatchWorkItemRequest{Status: &pending}); !errors.Is(err, logic.ErrRegionalTaskRule) {
		t.Fatalf("cancel completion should require rollback when downstream already completed: %v", err)
	}
	preview, err := logic.NewRollbackCardPreviewLogic(ctx, sc).RollbackCardPreview(created.ID, "rg_local_review")
	if err != nil || len(preview.AffectedCards) != 0 {
		t.Fatalf("preview must exclude the earlier assessment in the same phase: %+v / %v", preview, err)
	}
	rolledBack, err := logic.NewRollbackCardLogic(ctx, sc).RollbackCard(created.ID, "rg_local_review", "MISTAKE", "")
	if err != nil || len(rolledBack.AffectedCardIds) != 0 {
		t.Fatalf("rollback must exclude the earlier assessment in the same phase: %+v / %v", rolledBack, err)
	}
	setTaskStatus(localReviewTask, &pending)
	setTaskStatus(assessmentTask, &pending)
	switchFlow("assessment", false)
	switchFlow("localReview", false)
	enabled := switchFlow("development", true)
	if enabled.Cards["pre_release_1"].Status != "pending" || enabled.CurrentVisibleNodeCode != "research_1" {
		t.Fatal("first enable should restore the development flow, including pre-release")
	}
	var scheduledTasks int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id
		WHERE n.requirement_id=$1 AND n.node_code='scheduling_1' AND w.title='评估排期' AND w.assignee_user_id=$2 AND w.deleted_at IS NULL`, created.ID, actor).Scan(&scheduledTasks); err != nil || scheduledTasks != 1 {
		t.Fatalf("expected the standard PMO scheduling task, got %d / %v", scheduledTasks, err)
	}
	var pinnedDesign int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id
		WHERE n.requirement_id=$1 AND n.node_code='research_1' AND w.title='产品方案设计' AND w.workflow_publication_id=$2 AND w.assignee_user_id=$3`, created.ID, publicationID, pd).Scan(&pinnedDesign); err != nil || pinnedDesign != 1 {
		t.Fatalf("expected design task to bind the product Workflow publication, got %d / %v", pinnedDesign, err)
	}
	if got := switchFlow("localReview", true); got.CurrentVisibleNodeCode != "rg_local_review" {
		t.Fatalf("reopening local review should restore the current node, got %s", got.CurrentVisibleNodeCode)
	}
	if got := switchFlow("assessment", true); got.CurrentVisibleNodeCode != "rg_assess" {
		t.Fatalf("reopening assessment should restore the current node, got %s", got.CurrentVisibleNodeCode)
	}
	switchFlow("assessment", false)
	switchFlow("localReview", false)
	countQCTasks := func() int {
		t.Helper()
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.node_code='test_1' AND w.title='测试验证' AND w.deleted_at IS NULL`, created.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if got := countQCTasks(); got != 0 {
		t.Fatalf("empty QC role generated %d tasks", got)
	}
	var acceptanceTasks int
	if err := db.QueryRow(`SELECT count(*) FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id
		WHERE n.requirement_id=$1 AND n.node_code='test_1' AND w.title='PD验收' AND w.assignee_user_id=$2
		  AND w.task_kind='operation' AND w.task_sub_type='default' AND w.source_task_rule_key='test_2' AND w.deleted_at IS NULL
		  AND EXISTS (SELECT 1 FROM jsonb_array_elements(n.default_task_rules) rule JOIN roles r ON r.id::text=rule->>'roleId' WHERE rule->>'ruleKey'='test_2' AND r.role_key='PD')`, created.ID, pd).Scan(&acceptanceTasks); err != nil || acceptanceTasks != 1 {
		t.Fatalf("expected a normal PD acceptance task when QC is absent, got %d: %v", acceptanceTasks, err)
	}
	withQC := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PMO", Users: []string{actor}}, {RoleKey: "PD", Users: []string{pd}}, {RoleKey: "QC", Users: []string{actor}}}
	for range 2 {
		got, err := api.PatchRequirement(created.ID, &types.LifecyclePatchRequirementRequest{Members: &withQC})
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == "completed" || got.CurrentVisibleNodeCode != "research_1" {
			t.Fatalf("adding QC changed the active flow: %s / %s", got.Status, got.CurrentVisibleNodeCode)
		}
		if got := countQCTasks(); got != 1 {
			t.Fatalf("adding a QC member should create exactly one testing task, got %d", got)
		}
	}
	switchFlow("preRelease", false)
	off := switchFlow("development", false)
	if off.StatusText != "进行中" || off.CurrentVisibleNodeCode != "rg_followup" || off.Cards["rg_accept"].Status != "pending" ||
		off.Cards["scheduling_1"].Status != "skipped" || off.Cards["release_1"].Status != "skipped" {
		t.Fatalf("unexpected alternate flow: %+v", off)
	}
	restored := switchFlow("development", true)
	if restored.Cards["pre_release_1"].Status != "skipped" || restored.CurrentVisibleNodeCode != "research_1" {
		t.Fatal("restoration lost the explicit pre-release setting")
	}
	switchFlow("development", false)
	var taskID string
	if err := db.QueryRow(`SELECT w.id FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id WHERE n.requirement_id=$1 AND n.node_code='rg_followup' AND w.title='执行跟进' AND w.assignee_user_id=$2`, created.ID, pd).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	suspend := func(value bool) *types.LifecycleRequirement {
		t.Helper()
		got, err := api.PatchRequirement(created.ID, &types.LifecyclePatchRequirementRequest{RegionalSuspended: &value})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := suspend(true); got.Status != "suspended" || got.CurrentVisibleNodeCode != "rg_followup" {
		t.Fatal("suspend advanced the node")
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &complete}); !errors.Is(err, logic.ErrRequirementSuspended) {
		t.Fatalf("suspended work item allowed mutation: %v", err)
	}
	if got := suspend(false); got.Status != "in_progress" || got.CurrentVisibleNodeCode != "rg_followup" {
		t.Fatal("resume did not restore node")
	}
	if err := mutator.Delete(taskID); !errors.Is(err, logic.ErrRegionalTaskRule) {
		t.Fatalf("removed the only task: %v", err)
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
		t.Fatal(err)
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &pending}); err != nil {
		t.Fatalf("cancel completion after the current node advances: %v", err)
	}
	if got, err := api.GetRequirement(created.ID); err != nil || got.CurrentVisibleNodeCode != "rg_followup" || got.Cards["rg_followup"].Status != "pending" {
		t.Fatalf("cancel completion must reopen the flow node: %+v / %v", got, err)
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
		t.Fatal(err)
	}
	if _, err := logic.NewRollbackCardLogic(ctx, sc).RollbackCard(created.ID, "rg_followup", "MISTAKE", ""); err != nil {
		t.Fatalf("roll back the completed regional node: %v", err)
	}
	if got, err := api.GetRequirement(created.ID); err != nil || got.CurrentVisibleNodeCode != "rg_followup" || got.Cards["rg_followup"].Status != "active" {
		t.Fatalf("rollback must restore the regional node: %+v / %v", got, err)
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &pending}); err != nil {
		t.Fatal(err)
	}
	if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
		t.Fatal(err)
	}
	if got := switchFlow("localAcceptance", false); got.Status != "completed" {
		t.Fatalf("no-R&D flow did not reach completion: %s", got.Status)
	}
	// Saved views submit these same query predicates; a global site does not match AU.
	query := logic.NewSearchQueryLogic(ctx, sc)
	filter := logic.QueryFilterNode{Logic: "AND", Children: []logic.QueryFilterNode{
		{Field: "workflow_template", Operator: "in", Value: []string{"regional_requirement"}},
		{Field: "info_review_sites", Operator: "in", Value: []string{"AU"}},
		{Field: "regional_planned_completion_date", Operator: "lt", Value: "2026-11-25"},
	}}
	result, err := query.Search(&logic.QuerySearchRequest{Entity: "requirement", SpaceID: space, Filter: filter})
	if err != nil || len(result.Items) != 1 || result.Items[0]["templateName"] != "分站需求" {
		t.Fatalf("regional saved filter result: %+v %v", result, err)
	}
	filter.Children[1].Value = []string{"REGIONAL_GLOBAL"}
	result, err = query.Search(&logic.QuerySearchRequest{Entity: "requirement", SpaceID: space, Filter: filter})
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("global site unexpectedly matched AU: %+v %v", result, err)
	}
	// Replacement is an editable create form. The immediate standard clone must not run.
	if _, _, _, err := logic.NewTerminateAndCreateLogic(ctx, sc).TerminateAndCreate(minimal.ID, "改用关联需求"); !errors.Is(err, logic.ErrRegionalReplacementDraftRequired) {
		t.Fatalf("legacy replacement did not require a regional draft: %v", err)
	}
	if got, err := api.TerminateRequirement(minimal.ID); err != nil || got.Status != "terminated" {
		t.Fatalf("regional requirement could not be terminated: %+v %v", got, err)
	}
	if _, err := api.StartRequirement(minimal.ID); err == nil {
		t.Fatal("terminated regional requirement was reopened")
	}

	t.Run("v3 keeps regional fields and standard template behavior", func(t *testing.T) {
		for range 2 {
			load("../../sql/migrations/20261119_regional_product_template_v3.sql")
		}
		var standardTemplateID string
		if err := db.QueryRow(`SELECT id FROM requirement_templates
			WHERE template_key='regional_requirement' AND version=3 AND status='PUBLISHED' AND selectable`).Scan(&standardTemplateID); err != nil {
			t.Fatal(err)
		}
		options, err := api.ListRequirementTemplateOptions("PUBLISHED", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(options.List, func(option types.LifecycleTemplateOption) bool {
			return option.ID == standardTemplateID && option.Version == 3
		}) {
			t.Fatalf("create options did not identify the template version: %+v", options)
		}
		legacy, err := api.GetRequirement(created.ID)
		if err != nil || legacy.TemplateID != templateID || legacy.Status != "completed" || legacy.RegionalFlow == nil {
			t.Fatalf("existing v2 requirement no longer uses its original flow: %+v / %v", legacy, err)
		}
		if _, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
			TemplateID: templateID, SpaceID: space, Title: "不从已归档的 v2 新建", Description: "旧版仅供存量使用",
		}); err == nil {
			t.Fatal("archived v2 was still accepted for new requirements")
		}
		publicity := "暂定"
		plannedDate := "2026-11-25"
		newRequirement := &types.LifecycleCreateRequirementRequest{
			TemplateID: standardTemplateID, SpaceID: space, ProjectID: project, Title: "模板驱动的分站需求",
			Description:     "<p>使用分站表单和通用流程</p>",
			RegionalInfo:    &types.RegionalRequirementFields{Publicity: &publicity, PlannedCompletionDate: &plannedDate},
			InfoReviewSites: []string{"AU"},
			Members: []types.CreateLifecycleProjectMemberRoleGroup{
				{RoleKey: "PD", Users: []string{pd}},
				{RoleKey: "PMO", Users: []string{actor}},
				{RoleKey: "DEV", Users: []string{actor}},
				{RoleKey: "QC"},
			},
		}
		standard, err := api.CreateRequirement(newRequirement)
		if err != nil {
			t.Fatal(err)
		}
		if standard.RegionalInfo == nil || standard.RegionalInfo.Publicity == nil || *standard.RegionalInfo.Publicity != publicity ||
			!slices.Equal(standard.InfoReviewSites, []string{"AU"}) || standard.RegionalFlow != nil ||
			!slices.Contains(standard.EnabledRoleKeys, "PD") {
			t.Fatalf("expected regional fields and standard role-based flow: %+v", standard)
		}
		if len(standard.Cards) != 12 || standard.Cards["start_1"].Status != "done" ||
			standard.Cards["research_1"].Status != "pending" || standard.Cards["release_1"].Status != "pending" ||
			standard.Cards["rg_followup"].Status != "pending" {
			t.Fatalf("expected all template nodes with normal initial states: %+v", standard.Cards)
		}
		operations := "是"
		patched, err := api.PatchRequirement(standard.ID, &types.LifecyclePatchRequirementRequest{
			RegionalInfo: &types.RegionalRequirementFields{Operations: &operations},
		})
		if err != nil || patched.RegionalInfo == nil || patched.RegionalInfo.Operations == nil || *patched.RegionalInfo.Operations != operations ||
			patched.RegionalInfo.PlannedCompletionDate == nil || *patched.RegionalInfo.PlannedCompletionDate != plannedDate ||
			patched.RegionalFlow != nil || !slices.Contains(patched.EnabledRoleKeys, "PD") {
			t.Fatalf("editing regional fields should preserve other fields and standard roles: %+v / %v", patched, err)
		}
		for _, invalidSites := range [][]string{{"NONE"}, {}} {
			if _, err := api.PatchRequirement(standard.ID, &types.LifecyclePatchRequirementRequest{InfoReviewSites: &invalidSites}); err == nil {
				t.Fatalf("unexpectedly accepted invalid regional sites %v", invalidSites)
			}
		}
		minimalV3, err := api.CreateRequirement(&types.LifecycleCreateRequirementRequest{
			TemplateID: standardTemplateID, SpaceID: space, Title: "先建后补的分站需求", Description: "<p>仅填写必要表单字段</p>",
		})
		if err != nil || minimalV3.ProjectID == "" || minimalV3.ProjectName != "" || minimalV3.LeadBusinessID != "" ||
			len(minimalV3.InfoReviewSites) != 0 || minimalV3.RegionalInfo == nil || minimalV3.RegionalFlow != nil {
			t.Fatalf("expected creation without ownership, members, or sites, with the standard flow: %+v / %v", minimalV3, err)
		}
		var pdTasks, configuredSwitches, boundDesignTask int
		if err := db.QueryRow(`SELECT count(*) FROM work_items WHERE requirement_id=$1 AND assignee_user_id=$2 AND deleted_at IS NULL
			AND source_task_rule_key IN ('rg_assess','rg_local_review','rg_followup','rg_accept')`, standard.ID, pd).Scan(&pdTasks); err != nil || pdTasks != 4 {
			t.Fatalf("expected four default tasks for the configured PD, got %d / %v", pdTasks, err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM requirement_nodes WHERE requirement_id=$1 AND can_skip AND deleted_at IS NULL`,
			standard.ID).Scan(&configuredSwitches); err != nil || configuredSwitches != 5 {
			t.Fatalf("expected four configured skip controls plus the standard pre-release control, got %d / %v", configuredSwitches, err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM work_items WHERE requirement_id=$1 AND source_task_rule_key='research_1'
			AND workflow_publication_id=$2 AND assignee_user_id=$3`, standard.ID, publicationID, pd).Scan(&boundDesignTask); err != nil || boundDesignTask != 1 {
			t.Fatalf("expected product Workflow to bind at creation, got %d / %v", boundDesignTask, err)
		}
		for _, status := range []types.LifecycleCardStatus{types.LifecycleCardStatusSkipped, types.LifecycleCardStatusPending} {
			switched, err := api.PatchRequirementCard(standard.ID, "rg_local_review", &types.LifecyclePatchRequirementCardRequest{Status: &status})
			if err != nil || switched.Cards["rg_local_review"].Status != status || switched.Cards["research_1"].Status != "pending" ||
				switched.Cards["rg_followup"].Status != "pending" {
				t.Fatalf("common skip should change only the requested node: %+v / %v", switched, err)
			}
		}
		if _, err := api.PatchRequirement(standard.ID, &types.LifecyclePatchRequirementRequest{
			RegionalFlowChange: &types.RegionalFlowChange{Control: "development", Enabled: &enabledLegacyFlow},
		}); err == nil {
			t.Fatal("v3 still accepts the legacy group flow switch")
		}
		var taskID, releaseID string
		for key, id := range map[string]*string{"implement_1": &taskID, "release_1": &releaseID} {
			if err := db.QueryRow(`SELECT id FROM work_items WHERE requirement_id=$1 AND source_task_rule_key=$2 AND assignee_user_id=$3
				AND deleted_at IS NULL`, standard.ID, key, actor).Scan(id); err != nil {
				t.Fatal(err)
			}
		}
		actorReplacement := uuid.NewString()
		exec("INSERT INTO users(id,username,status) VALUES($1,'follow-on developer','ACTIVE')", actorReplacement)
		if _, err := mutator.Patch(taskID, &types.PatchWorkItemRequest{AssigneeUserId: &actorReplacement}); err != nil {
			t.Fatal(err)
		}
		var releaseAssignee string
		if err := db.QueryRow("SELECT assignee_user_id FROM work_items WHERE id=$1", releaseID).Scan(&releaseAssignee); err != nil || releaseAssignee != actorReplacement {
			t.Fatalf("standard developer reassignment did not also update the release task: %s / %v", releaseAssignee, err)
		}

		t.Run("v4 snapshots the configured group and preserves previous templates", func(t *testing.T) {
			readText := func(query string, args ...any) string {
				t.Helper()
				var result string
				if err := db.QueryRow(query, args...).Scan(&result); err != nil {
					t.Fatal(err)
				}
				return result
			}
			legacySnapshot := readText("SELECT to_jsonb(r)::text FROM requirements r WHERE id=$1", standard.ID)
			productSnapshot := readText("SELECT to_jsonb(t)::text FROM requirement_templates t WHERE id=$1", productID)
			for range 2 {
				load("../../sql/migrations/20261119_regional_development_flow.sql")
			}
			v4 := readText("SELECT id FROM requirement_templates WHERE template_key='regional_requirement' AND version=4 AND selectable")
			tpl, err := api.GetRequirementTemplate(v4, "")
			if err != nil {
				t.Fatal(err)
			}
			wantScope := []string{"ASSESSMENT", "LOCAL_REVIEW", "RESEARCH", "REVIEW", "SCHEDULING", "IMPLEMENT", "TEST", "PRE_RELEASE", "RELEASE"}
			if len(tpl.Phases) != 11 || tpl.Phases[1].PhaseCode != "ASSESSMENT" || tpl.Phases[1].Nodes[0].NodeCode != "rg_assess" ||
				tpl.Phases[2].PhaseCode != "LOCAL_REVIEW" || tpl.Phases[2].Nodes[0].NodeCode != "rg_local_review" ||
				tpl.DevelopmentFlow == nil || !tpl.DevelopmentFlow.Enabled || !slices.Equal(tpl.DevelopmentFlow.PhaseCodes, wantScope) {
				t.Fatalf("unexpected v4 template: %+v", tpl)
			}
			if legacySnapshot != readText("SELECT to_jsonb(r)::text FROM requirements r WHERE id=$1", standard.ID) ||
				productSnapshot != readText("SELECT to_jsonb(t)::text FROM requirement_templates t WHERE id=$1", productID) {
				t.Fatal("migration changed an existing requirement or the product template")
			}
			if got, err := api.GetRequirement(standard.ID); err != nil || got.DevelopmentFlow != nil || got.Cards["rg_followup"].Status != "pending" {
				t.Fatalf("previous regional requirement changed: %+v / %v", got, err)
			}
			create := func(templateID string) *types.LifecycleRequirement {
				t.Helper()
				input := *newRequirement
				input.TemplateID = templateID
				if templateID == productID {
					input.RegionalInfo = nil
					input.InfoReviewSites = nil
				}
				got, err := api.CreateRequirement(&input)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			current := create(v4)
			if current.DevelopmentFlow == nil || current.DevelopmentFlow.Skipped || current.CurrentPhaseCode != "ASSESSMENT" {
				t.Fatalf("expected new requirement to start with the full flow: %+v", current)
			}
			if _, exists := current.Cards["rg_followup"]; exists {
				t.Fatal("v4 created the removed follow-up node")
			}
			setGroup := func(id string, skip bool) *types.LifecycleRequirement {
				t.Helper()
				got, err := api.PatchRequirement(id, &types.LifecyclePatchRequirementRequest{SkipDevelopmentFlow: &skip})
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			setCard := func(id, card string, status types.LifecycleCardStatus) *types.LifecycleRequirement {
				t.Helper()
				got, err := api.PatchRequirementCard(id, card, &types.LifecyclePatchRequirementCardRequest{Status: &status})
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			workItems := func() string {
				return readText("SELECT array_agg(id ORDER BY id)::text FROM work_items WHERE requirement_id=$1 AND deleted_at IS NULL", current.ID)
			}
			// Simulate an existing requirement created before the oversized code could be used.
			exec(`UPDATE requirements SET extra=jsonb_set(extra,'{lifecycle,developmentFlow,manualCard}','"dev_flow_followup"') WHERE id=$1`, current.ID)
			tasksBefore := workItems()
			releaseNode := readText("SELECT id FROM requirement_nodes WHERE requirement_id=$1 AND node_code='release_1'", current.ID)
			exec("ALTER TABLE requirement_nodes ADD CONSTRAINT test_group_skip_failure CHECK (id <> '" + releaseNode + "' OR status <> 'skipped')")
			skip := true
			if _, err := api.PatchRequirement(current.ID, &types.LifecyclePatchRequirementRequest{SkipDevelopmentFlow: &skip}); err == nil {
				t.Fatal("expected the injected storage failure")
			}
			exec("ALTER TABLE requirement_nodes DROP CONSTRAINT test_group_skip_failure")
			if got, err := api.GetRequirement(current.ID); err != nil || got.DevelopmentFlow.Skipped ||
				got.Cards["rg_assess"].Status != "pending" || got.Cards["research_1"].Status != "pending" {
				t.Fatalf("failed group skip did not roll back: %+v / %v", got, err)
			}
			partial := create(v4)
			exec("UPDATE requirement_nodes SET status='done' WHERE requirement_id=$1 AND node_code='rg_assess'", partial.ID)
			hidden := setGroup(partial.ID, true)
			if hidden.Cards["rg_assess"].Status != "done" || !slices.Contains(hidden.DevelopmentFlow.HiddenCardIDs, "rg_assess") ||
				!slices.Contains(hidden.DevelopmentFlow.HiddenCardIDs, "research_1") || slices.Contains(hidden.DevelopmentFlow.HiddenCardIDs, "dev_followup") ||
				slices.Contains(hidden.DevelopmentFlow.SkippedCardIDs, "rg_assess") {
				t.Fatalf("partially completed group lost its visibility or execution state: %+v", hidden.DevelopmentFlow)
			}
			shown := setGroup(partial.ID, false)
			if len(shown.DevelopmentFlow.HiddenCardIDs) != 0 || shown.Cards["rg_assess"].Status != "done" {
				t.Fatal("restoring the group should reveal completed cards with their original progress")
			}
			setCard(current.ID, "rg_assess", types.LifecycleCardStatusSkipped)
			grouped := setGroup(current.ID, true)
			if !grouped.DevelopmentFlow.Skipped || grouped.CurrentVisibleNodeCode != "dev_followup" ||
				grouped.Cards["start_1"].Status != "done" || grouped.Cards["rg_local_review"].Status != "skipped" ||
				grouped.Cards["research_1"].Status != "skipped" || !slices.Contains(grouped.DevelopmentFlow.SkippedCardIDs, "rg_assess") {
				t.Fatalf("unexpected group skip: %+v", grouped)
			}
			repeated := setGroup(current.ID, true)
			if repeated.Version != grouped.Version {
				t.Fatal("retrying the same skip changed the requirement")
			}
			pending := types.LifecycleCardStatusPending
			if _, err := api.PatchRequirementCard(current.ID, "rg_assess", &types.LifecyclePatchRequirementCardRequest{Status: &pending}); err == nil {
				t.Fatal("a grouped card was independently restored")
			}
			if got := setCard(current.ID, "rg_accept", types.LifecycleCardStatusSkipped); got.Status == "completed" {
				t.Fatal("skipping the remaining out-of-group node made the reversible skips permanent")
			}
			setCard(current.ID, "rg_accept", pending)
			t.Run("skipping the last out-of-group node completes the requirement", func(t *testing.T) {
				sample := setGroup(create(v4).ID, true)
				taskID := readText("SELECT id FROM work_items WHERE requirement_node_id=$1 AND deleted_at IS NULL", sample.Cards["dev_followup"].NodeID)
				pdService := logic.NewWorkItemService(context.WithValue(ctx, ctxkey.UserIDKey, pd), sc)
				if _, err := pdService.Patch(taskID, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
					t.Fatal(err)
				}
				before, err := api.GetRequirement(sample.ID)
				if err != nil || before.Status == "completed" || before.CurrentVisibleNodeCode != "rg_accept" {
					t.Fatalf("expected local acceptance as the remaining node: %v", err)
				}
				after := setCard(sample.ID, "rg_accept", types.LifecycleCardStatusSkipped)
				if after.Status != "completed" || !after.DevelopmentFlow.Skipped {
					t.Fatalf("skipping local acceptance returned status %q", after.Status)
				}
				if status := readText("SELECT status FROM requirements WHERE id=$1", sample.ID); status != "DONE" {
					t.Fatalf("persisted requirement status = %q", status)
				}
			})
			differentScope := &types.LifecycleDevelopmentFlowConfig{Enabled: true, PhaseCodes: []string{"LOCAL_REVIEW"}}
			if _, err := api.PatchRequirementTemplate(v4, &types.LifecyclePatchRequirementTemplateRequest{DevelopmentFlow: differentScope}); err != nil {
				t.Fatal(err)
			}
			if _, err := api.PatchRequirementTemplate(v4, &types.LifecyclePatchRequirementTemplateRequest{
				DevelopmentFlow: &types.LifecycleDevelopmentFlowConfig{Enabled: true, PhaseCodes: []string{"UNKNOWN"}},
			}); err == nil {
				t.Fatal("accepted a phase outside the template")
			}
			restored := setGroup(current.ID, false)
			if restored.DevelopmentFlow.Skipped || restored.CurrentVisibleNodeCode != "rg_local_review" ||
				restored.Cards["rg_assess"].Status != "skipped" || restored.Cards["research_1"].Status != "pending" ||
				tasksBefore != workItems() {
				t.Fatalf("restore lost the manual skip, task identity, or original scope: %+v", restored)
			}
			if got := setCard(current.ID, "rg_assess", pending); got.CurrentVisibleNodeCode != "rg_assess" {
				t.Fatalf("individual restore failed: %+v", got)
			}
			newScope := create(v4)
			if got := setGroup(newScope.ID, true); !slices.Equal(got.DevelopmentFlow.SkippedCardIDs, []string{"rg_local_review"}) ||
				got.Cards["rg_assess"].Status != "pending" {
				t.Fatalf("group did not follow the saved phase scope: %+v", got)
			}
			differentScope.DefaultSkipped = true
			if _, err := api.PatchRequirementTemplate(v4, &types.LifecyclePatchRequirementTemplateRequest{DevelopmentFlow: differentScope}); err != nil {
				t.Fatal(err)
			}
			initial := create(v4)
			if initial.DevelopmentFlow == nil || !initial.DevelopmentFlow.Skipped || initial.Cards["rg_assess"].Status != "pending" || initial.Cards["rg_local_review"].Status != "skipped" {
				t.Fatal("new requirement did not apply the configured initial scope")
			}
			if initial.CurrentVisibleNodeCode != "rg_assess" || initial.Cards["dev_followup"].Title != "进行中" {
				t.Fatal("missing manual follow-up after the first configured development node")
			}
			if owner := readText(`SELECT w.assignee_user_id FROM work_items w
				JOIN requirement_nodes n ON n.id::text=w.requirement_node_id
				WHERE n.node_code='dev_followup' AND n.requirement_id=$1 AND w.deleted_at IS NULL`, initial.ID); owner != pd {
				t.Fatalf("manual follow-up task assignee %q, expected PD", owner)
			}
			if restored := setGroup(initial.ID, false); restored.Cards["rg_local_review"].Status != "pending" {
				t.Fatal("initial group skip could not be restored")
			}
			again := setGroup(initial.ID, true)
			manualTask := readText("SELECT id FROM work_items WHERE requirement_node_id=$1 AND deleted_at IS NULL", again.Cards["dev_followup"].NodeID)
			taskList, err := mutator.List(&types.ListWorkItemsRequest{RequirementId: initial.ID, RequirementNodeId: again.Cards["dev_followup"].NodeID})
			if err != nil || len(taskList.Items) != 1 || !taskList.Items[0].DevelopmentFollowup {
				t.Fatalf("work item list did not identify the development follow-up: %+v / %v", taskList, err)
			}
			spaceAdminCtx := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_space_admin": true})
			spaceAdmin := logic.NewWorkItemService(spaceAdminCtx, sc)
			if _, err := spaceAdmin.Patch(manualTask, &types.PatchWorkItemRequest{Status: &complete}); err == nil {
				t.Fatal("a space admin completed the PD follow-up")
			}
			members := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "DEV", Users: []string{actor}}}
			input := *newRequirement
			input.TemplateID, input.Members = v4, members
			unassigned, err := api.CreateRequirement(&input)
			if err != nil {
				t.Fatal(err)
			}
			unassignedTask := readText("SELECT id FROM work_items WHERE requirement_node_id=$1 AND assignee_user_id IS NULL AND deleted_at IS NULL", unassigned.Cards["dev_followup"].NodeID)
			members = append(members, types.CreateLifecycleProjectMemberRoleGroup{RoleKey: "PD", Users: []string{pd, actor}})
			if _, err := api.PatchRequirement(unassigned.ID, &types.LifecyclePatchRequirementRequest{Members: &members}); err != nil {
				t.Fatal(err)
			}
			if got := readText("SELECT assignee_user_id FROM work_items WHERE id=$1", unassignedTask); got != pd {
				t.Fatal("first PD was not assigned to the pending task")
			}
			pdService := logic.NewWorkItemService(context.WithValue(ctx, ctxkey.UserIDKey, pd), sc)
			if _, err := pdService.Patch(manualTask, &types.PatchWorkItemRequest{Status: &complete}); err == nil {
				t.Fatal("advanced ahead of the current node")
			}
			setCard(initial.ID, "rg_assess", types.LifecycleCardStatusSkipped)
			if _, err := pdService.Patch(manualTask, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
				t.Fatal(err)
			}
			if got, err := api.GetRequirement(initial.ID); err != nil || got.Cards["dev_followup"].Status != "done" {
				t.Fatalf("PD completion did not close node: %v", err)
			}
			adminSample := create(v4)
			exec("UPDATE requirements SET lead_business_id=$1 WHERE id=$2", business, adminSample.ID)
			adminTask := readText("SELECT id FROM work_items WHERE requirement_node_id=$1 AND deleted_at IS NULL", adminSample.Cards["dev_followup"].NodeID)
			assertBlockedCompletion := func(requestContext context.Context, taskID string, wantStatus int, wantMessage string) {
				t.Helper()
				request := httptest.NewRequest(http.MethodPatch, "/api/work-items/"+taskID, strings.NewReader(`{"status":"completed"}`)).WithContext(requestContext)
				request.Header.Set("Content-Type", "application/json")
				request = pathvar.WithVars(request, map[string]string{"id": taskID})
				response := httptest.NewRecorder()
				PatchWorkItemHandler(sc)(response, request)
				if response.Code != wantStatus || !strings.Contains(response.Body.String(), wantMessage) {
					t.Fatalf("expected %d and %q, got %d: %s", wantStatus, wantMessage, response.Code, response.Body.String())
				}
				if got := readText("SELECT status FROM work_items WHERE id=$1", taskID); got != "pending" {
					t.Fatalf("blocked completion changed the task to %q", got)
				}
			}
			assertBlockedCompletion(ctx, adminTask, http.StatusConflict, "请先完成进行中节点之前的流程")
			assertBlockedCompletion(spaceAdminCtx, adminTask, http.StatusForbidden, "仅任务经办人或系统管理员可完成")
			exec("UPDATE work_items SET assignee_user_id=NULL WHERE id=$1", adminTask)
			assertBlockedCompletion(ctx, adminTask, http.StatusConflict, "未分配负责人")
			exec("UPDATE work_items SET assignee_user_id=$1 WHERE id=$2", pd, adminTask)
			setCard(adminSample.ID, "rg_assess", types.LifecycleCardStatusSkipped)
			if _, err := mutator.Patch(adminTask, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
				t.Fatalf("system admin could not complete the assigned PD follow-up: %v", err)
			}
			if got, err := api.GetRequirement(adminSample.ID); err != nil || got.Cards["dev_followup"].Status != "done" || got.CurrentVisibleNodeCode == "dev_followup" {
				t.Fatalf("system admin completion did not advance the lifecycle: %v", err)
			}
			pendingTask := "pending"
			t.Run("follow-up uses standard rollback and task reopening", func(t *testing.T) {
				active := types.LifecycleCardStatusActive
				reopened, err := api.PatchRequirementCard(adminSample.ID, "dev_followup", &types.LifecyclePatchRequirementCardRequest{Status: &active})
				if err != nil || reopened.Cards["dev_followup"].Status != active {
					t.Fatalf("could not reopen the follow-up node: %v", err)
				}
				done := types.LifecycleCardStatusDone
				if _, err := api.PatchRequirementCard(adminSample.ID, "dev_followup", &types.LifecyclePatchRequirementCardRequest{Status: &done}); err == nil || err.Error() != "此节点不支持手动完成" {
					t.Fatalf("direct node completion should require the follow-up task: %v", err)
				}
				if _, err := logic.NewLifecycleAPILogic(spaceAdminCtx, sc).CompleteRequirementCard(adminSample.ID, "dev_followup", &types.LifecycleCompleteCardRequest{}); err == nil {
					t.Fatal("space admin without the task assignment re-completed the follow-up")
				}
				if detail, err := api.GetRequirementCard(adminSample.ID, "dev_followup"); err != nil || detail.TaskManagedCompletion {
					t.Fatalf("node detail did not expose standard completion after reopening: %v", err)
				}
				if _, err := api.CompleteRequirementCard(adminSample.ID, "dev_followup", &types.LifecycleCompleteCardRequest{}); err != nil {
					t.Fatalf("standard complete endpoint could not re-complete the node with its task already done: %v", err)
				}
				if got := readText("SELECT status FROM work_items WHERE id=$1", adminTask); got != complete {
					t.Fatalf("re-completing the node changed the task to %q", got)
				}
				if _, err := logic.NewRollbackCardLogic(ctx, sc).RollbackCard(adminSample.ID, "dev_followup", "MISTAKE", ""); err != nil {
					t.Fatalf("standard node rollback failed: %v", err)
				}
				if _, err := mutator.Patch(adminTask, &types.PatchWorkItemRequest{Status: &pendingTask}); err != nil {
					t.Fatalf("could not reopen the follow-up task: %v", err)
				}
				if _, err := api.CompleteRequirementCard(adminSample.ID, "dev_followup", &types.LifecycleCompleteCardRequest{}); err == nil {
					t.Fatal("complete endpoint accepted an unfinished follow-up task")
				}
				if detail, err := api.GetRequirementCard(adminSample.ID, "dev_followup"); err != nil || !detail.TaskManagedCompletion {
					t.Fatalf("node detail exposed completion with an unfinished follow-up task: %v", err)
				}
				if got := readText("SELECT status FROM work_items WHERE id=$1", adminTask); got != pendingTask {
					t.Fatalf("reopened task status = %q", got)
				}
				if _, err := mutator.Patch(adminTask, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
					t.Fatalf("could not complete the reopened task: %v", err)
				}
				if _, err := logic.NewRollbackCardLogic(ctx, sc).RollbackCard(adminSample.ID, "dev_followup", "MISTAKE", ""); err != nil {
					t.Fatalf("standard node rollback failed: %v", err)
				}
				if got, err := api.GetRequirement(adminSample.ID); err != nil || got.Cards["dev_followup"].Status != active {
					t.Fatalf("standard rollback did not restore the node: %v", err)
				}
				if _, err := api.CompleteRequirementCard(adminSample.ID, "dev_followup", &types.LifecycleCompleteCardRequest{}); err != nil {
					t.Fatalf("could not complete the rolled-back node without changing its task: %v", err)
				}
				if got, err := api.GetRequirement(adminSample.ID); err != nil || got.Cards["dev_followup"].Status != done || got.CurrentVisibleNodeCode == "dev_followup" {
					t.Fatalf("the standard complete endpoint did not advance the node: %v", err)
				}
			})
			load("../../sql/migrations/20261022_req7193_environment_acceptance.sql")
			exec(`CREATE TABLE IF NOT EXISTS work_item_acceptance_reports (work_item_id uuid,requirement_id uuid,environment text,submission_count int,last_submitted_at timestamptz,last_submitted_content jsonb)`)
			reportAPI := logic.NewAcceptanceReportLogic(ctx, sc)
			assertExemption := func(task string, want bool) {
				t.Helper()
				view, err := reportAPI.Get(task)
				if err != nil || view.CanCompleteWithoutReport != want {
					t.Fatalf("expected report exemption %v: %+v, %v", want, view, err)
				}
			}
			testScope := &types.LifecycleDevelopmentFlowConfig{Enabled: true, PhaseCodes: []string{"TEST"}}
			if _, err := api.PatchRequirementTemplate(v4, &types.LifecyclePatchRequirementTemplateRequest{DevelopmentFlow: testScope}); err != nil {
				t.Fatal(err)
			}
			sample := create(v4)
			task := readText("SELECT id FROM work_items WHERE requirement_id=$1 AND title='PD生产验收'", sample.ID)
			setGroup(sample.ID, true)
			assertExemption(task, true)
			setGroup(sample.ID, false)
			assertExemption(task, false)
			if _, err := pdService.Patch(task, &types.PatchWorkItemRequest{Status: &complete}); !errors.Is(err, logic.ErrAcceptanceReportRequiredForCompletion) {
				t.Fatalf("restored report gate: %v", err)
			}
			setGroup(sample.ID, true)
			if _, err := pdService.Patch(task, &types.PatchWorkItemRequest{Status: &complete}); err != nil {
				t.Fatalf("skipped test acceptance should allow production completion: %v", err)
			}
			if count := readText("SELECT count(*) FROM work_item_environment_acceptances WHERE work_item_id=$1", task); count != "0" {
				t.Fatal("direct completion created an acceptance report")
			}
			otherTask := readText("SELECT id FROM work_items WHERE requirement_id=$1 AND title='PD生产验收'", initial.ID)
			assertExemption(otherTask, false)
			differentScope.Enabled = false
			if _, err := api.PatchRequirementTemplate(v4, &types.LifecyclePatchRequirementTemplateRequest{DevelopmentFlow: differentScope}); err != nil {
				t.Fatal(err)
			}
			disabled := create(v4)
			ordinary := create(productID)
			if disabled.DevelopmentFlow != nil || ordinary.DevelopmentFlow != nil {
				t.Fatal("template without an enabled group returned the group control")
			}
			setCard(disabled.ID, "rg_assess", types.LifecycleCardStatusSkipped)
			setCard(disabled.ID, "rg_assess", pending)
			for _, id := range []string{standard.ID, disabled.ID, ordinary.ID} {
				skip := true
				if _, err := api.PatchRequirement(id, &types.LifecyclePatchRequirementRequest{SkipDevelopmentFlow: &skip}); err == nil {
					t.Fatal("an existing or ordinary requirement accepted the unconfigured group action")
				}
			}
		})
	})
}
