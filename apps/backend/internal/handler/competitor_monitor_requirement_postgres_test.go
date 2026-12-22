package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	cm "gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCompetitorRequirementCreatePostgresOriginalWorkflowAndAtomicity(t *testing.T) {
	dsn := os.Getenv("COMPETITOR_REQUIREMENT_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable cm_entry_test_* database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || !strings.HasPrefix(database, "cm_entry_test_") {
		t.Fatal("refusing non-test database")
	}
	if _, err := db.Exec(`CREATE TABLE spaces(id UUID PRIMARY KEY,status TEXT DEFAULT 'ACTIVE',deleted_at TIMESTAMPTZ); CREATE TABLE business(id UUID PRIMARY KEY,name TEXT DEFAULT '',status TEXT DEFAULT 'ACTIVE',deleted_at TIMESTAMPTZ,parent_id UUID,description TEXT DEFAULT '',iteration_mode TEXT DEFAULT 'NONE',created_by UUID,updated_by UUID,created_at TIMESTAMPTZ DEFAULT now(),updated_at TIMESTAMPTZ DEFAULT now()); CREATE TABLE space_business(space_id UUID,business_id UUID,deleted_at TIMESTAMPTZ);`); err != nil {
		t.Fatal(err)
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
      CREATE TABLE IF NOT EXISTS requirement_business(requirement_id UUID,business_id UUID,created_at TIMESTAMPTZ DEFAULT now(),PRIMARY KEY(requirement_id,business_id));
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
 ALTER TABLE requirement_phases ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
 ALTER TABLE requirement_nodes ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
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
	businessLineDDL, err := os.ReadFile("../../sql/migrations/20260924_requirement_business_line.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(businessLineDDL)); err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	if _, err := db.Exec(`ALTER TABLE spaces ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT 'test space', ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(id,username,status) VALUES($1,'feedback creator','active') ON CONFLICT DO NOTHING`, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO spaces(id) VALUES($1) ON CONFLICT DO NOTHING`, space); err != nil {
		t.Fatal(err)
	}
	project, role, template, phase, node := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	roleKey := "FEEDBACK_REQ_DEV_" + role[:8]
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
	service := &svc.ServiceContext{DefaultDB: gdb, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(db), gdb), ProjectRepo: repo.NewProjectRepository(gdb), FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	call := func(body, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/requirements", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}, "is_system_admin": true})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		CreateLifecycleRequirementHandler(service)(w, r.WithContext(ctx))
		return w
	}
	for _, file := range []string{"add_activity_outbox.sql", "20261117_competitor_monitor_notifications.sql", "20261119_competitor_monitor_requirements.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + file)
		if e != nil {
			t.Fatal(e)
		}
		if e = gdb.Exec(string(raw)).Error; e != nil {
			t.Fatal(e)
		}
	}
	monitorID := uuid.NewString()
	reportID := uuid.NewString()
	deliveryID := uuid.NewString()
	itemID := "source-feature"
	leadBusiness, collabBusiness := uuid.NewString(), uuid.NewString()
	cfg := cm.Config{Enabled: true, ServiceToken: "test", AppID: "app", FrontendURL: "https://codrive.example.com", Monitors: []cm.Monitor{{ID: monitorID, SpaceID: space, CompetitorID: "gate", MappingVersion: "1.2.0", Enabled: true, AllowedHosts: []string{"example.com"}}}}
	monitor := cm.New(gdb, func() cm.Config { return cfg }, nil)
	service.CompetitorMonitor = monitor
	sample, err := os.ReadFile("../../../../docs/architecture/contracts/competitor-monitor/examples/release-report.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot cm.Report
	if err := json.Unmarshal(sample, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.MonitorID, snapshot.CompetitorID, snapshot.RunID = monitorID, "gate", "entry-workflow"
	snapshot.OriginalTitle = "竞品原文"
	derivatives, market := "trading.derivatives", "trading.market"
	snapshot.RouteSnapshot = &cm.RouteSnapshot{SpaceID: space, BusinessRoutes: []cm.SnapshotRoute{
		{BusinessID: leadBusiness, ChatID: "oc_derivatives", TaxonomyKeys: []string{derivatives}},
		{BusinessID: collabBusiness, ChatID: "oc_market", TaxonomyKeys: []string{market}},
	}}
	selected := snapshot.Items[0]
	selected.ID, selected.Confidence, selected.Taxonomy = itemID, "medium", &derivatives
	selected.Original = &cm.OriginalExcerpt{Title: "合约滑点设置", Summary: "新版合约确认页新增滑点设置。", Confidence: "高"}
	selected.Unknowns = []string{"合约滑点的实际灰度范围待确认"}
	other := selected
	other.ID, other.Taxonomy = "other-feature", &market
	other.Source = cm.Source{Type: "finding", ID: "other-finding", URL: "https://example.com/docx/report#market"}
	other.Original = &cm.OriginalExcerpt{Title: "行情榜单", Summary: "行情页面增加盘后榜单。", Confidence: "中"}
	other.Unknowns = []string{"行情榜单的数据覆盖待确认"}
	snapshot.Items = []cm.Item{selected, other}
	snapshot.Unknowns = []string{selected.Unknowns[0], other.Unknowns[0]}
	bodyBytes, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cm.Decode(bodyBytes, cfg.Monitors[0]); err != nil {
		t.Fatalf("fixture must be an accepted notification report: %v", err)
	}
	if e := gdb.Create(&cm.StoredReport{ID: reportID, MonitorID: monitorID, RunID: snapshot.RunID, Body: string(bodyBytes), Digest: "test", Prepared: true, CreatedAt: time.Now()}).Error; e != nil {
		t.Fatal(e)
	}
	if e := gdb.Create(&cm.Delivery{ID: deliveryID, ReportID: reportID, Kind: "summary", ChatID: "oc_derivatives", ItemIDs: `["source-feature"]`, State: "sent", MessageID: "om_summary", CreatedAt: time.Now(), NextAttemptAt: time.Now()}).Error; e != nil {
		t.Fatal(e)
	}
	if _, err := db.Exec(`CREATE TABLE resource_pool_profiles(user_id UUID PRIMARY KEY,lark_user_id TEXT,in_sync_scope BOOLEAN,employment_status TEXT);
 CREATE TABLE resource_pool_businesses(user_id UUID,space_id UUID,business_id UUID);
 CREATE TABLE resource_pool_business_owners(user_id UUID,business_id UUID);`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{leadBusiness, collabBusiness} {
		if e := gdb.Exec("INSERT INTO business(id,name,status) VALUES (?,'通知测试业务','ACTIVE')", id).Error; e != nil {
			t.Fatal(e)
		}
		if e := gdb.Exec("INSERT INTO space_business(space_id,business_id) VALUES (?,?)", space, id).Error; e != nil {
			t.Fatal(e)
		}
	}
	prefill := func(auth bool) *httptest.ResponseRecorder {
		r := pathvar.WithVars(httptest.NewRequest("GET", "/api/competitor-monitor/prefill/"+deliveryID+"/"+itemID, nil), map[string]string{"delivery_id": deliveryID, "item_id": itemID})
		if auth {
			c := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
			c = context.WithValue(c, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
			r = r.WithContext(c)
		}
		w := httptest.NewRecorder()
		GetCompetitorMonitorRequirementPrefillHandler(service)(w, r)
		return w
	}
	if got := prefill(false); got.Code != 401 {
		t.Fatal(got.Code, got.Body.String())
	}
	got := prefill(true)
	var responsePrefill struct{ Data cm.RequirementPrefill }
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &responsePrefill) != nil {
		t.Fatal(got.Code, got.Body.String())
	}
	p := responsePrefill.Data
	if p.Title != "【竞品监控】"+selected.Original.Title || p.LeadBusinessID != leadBusiness ||
		!strings.Contains(p.Description, selected.Original.Summary) || !strings.Contains(p.Description, "置信度：</strong>高</p>") ||
		strings.Count(p.Description, selected.Unknowns[0]) != 1 || strings.Contains(p.Description, other.Unknowns[0]) {
		t.Fatalf("prefill must contain only the selected record and its original display fields: %+v", p)
	}
	body := fmt.Sprintf(`{"competitorMonitorSource":{"deliveryId":%q,"itemId":%q},"spaceId":%q,"projectId":%q,"templateId":%q,"title":%q,"description":%q,"leadBusinessId":%q,"businessIds":[%q],"priority":"P1","members":[{"roleKey":%q,"users":[%q]}]}`, deliveryID, itemID, space, project, template, p.Title, p.Description, p.LeadBusinessID, collabBusiness, roleKey, actor)
	// Failure after original creation must roll the requirement and source link back.
	if e := gdb.Exec(`ALTER TABLE competitor_monitor_requirements ADD CONSTRAINT block_source_link CHECK (false) NOT VALID`).Error; e != nil {
		t.Fatal(e)
	}
	if got := call(body, uuid.NewString()); got.Code < 400 {
		t.Fatal("unexpected success", got.Body.String())
	}
	var count int64
	if err := gdb.Table("requirements").Where("title=?", p.Title).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("original creation escaped rollback")
	}
	if err := gdb.Model(&cm.RequirementLink{}).Where("delivery_id=? AND item_id=?", deliveryID, itemID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("source link escaped rollback: %d, %v", count, err)
	}
	if err := gdb.Exec(`ALTER TABLE competitor_monitor_requirements DROP CONSTRAINT block_source_link`).Error; err != nil {
		t.Fatal(err)
	}
	w := call(body, uuid.NewString())
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var response struct{ Data struct{ ID string } }
	json.Unmarshal(w.Body.Bytes(), &response)
	if response.Data.ID == "" {
		t.Fatal(w.Body.String())
	}
	var savedDescription string
	if err := db.QueryRow("SELECT description FROM requirements WHERE id=$1", response.Data.ID).Scan(&savedDescription); err != nil || savedDescription != p.Description {
		t.Fatalf("saved requirement lost the selected prefill: %v, %s", err, savedDescription)
	}
	var wg sync.WaitGroup
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := call(body, uuid.NewString())
			if got.Code != 201 || !strings.Contains(got.Body.String(), response.Data.ID) {
				t.Errorf("replay %d %s", got.Code, got.Body.String())
			}
		}()
	}
	wg.Wait()
	for table, column := range map[string]string{"requirements": "id", "requirement_nodes": "requirement_id", "requirement_participants": "requirement_id", "work_items": "requirement_id", "competitor_monitor_requirements": "requirement_id"} {
		gdb.Table(table).Where(column+"=?", response.Data.ID).Count(&count)
		if count != 1 {
			t.Fatal(table, count)
		}
	}
	gdb.Table("requirement_business").Where("requirement_id=? AND business_id=?", response.Data.ID, collabBusiness).Count(&count)
	if count != 1 {
		t.Fatal("legacy collaboration missing", count)
	}
	gdb.Table("requirement_business_line").Where("requirement_id=? AND deleted_at IS NULL", response.Data.ID).Count(&count)
	if count != 2 {
		t.Fatal("typed business dual-write missing", count)
	}
	if err := gdb.Model(&cm.Delivery{}).Where("kind='requirement' AND parent_id=?", deliveryID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unexpected requirement reply count: %d, %v", count, err)
	}
	if got := prefill(true); !strings.Contains(got.Body.String(), response.Data.ID) {
		t.Fatal("existing requirement missing", got.Body.String())
	}
}
