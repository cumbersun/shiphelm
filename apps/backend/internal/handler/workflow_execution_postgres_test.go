package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Owns a fresh database. Real generated models, domain writers and shared
// transactions are exercised; no application database or external service is used.
func TestWorkflowBusinessClosurePostgres(t *testing.T) {
	testWorkflowBusinessClosurePostgres(t, false, "")
}

func TestWorkflowManualCompletionHTTPPostgres(t *testing.T) {
	for _, status := range []string{"pending", "in_progress", "completed", "cancelled", "skipped"} {
		t.Run(status, func(t *testing.T) { testWorkflowBusinessClosurePostgres(t, false, status, false, true) })
	}
}

func TestWorkflowTaskStartPostgres(t *testing.T) {
	testWorkflowBusinessClosurePostgres(t, true, "")
}

func TestWorkflowRestartHTTPPostgres(t *testing.T) {
	testWorkflowBusinessClosurePostgres(t, false, "", true)
}

func testWorkflowBusinessClosurePostgres(t *testing.T, taskStartOnly bool, manualStatus string, restartOnly ...bool) {
	t.Helper()
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured (keyword DSN for disposable server)")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "workflow_business_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
	db, err := sql.Open("postgres", dsn+" dbname="+name)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	insert := func(_ sql.Result, e error) { t.Helper(); must(e) }
	schema, e := os.ReadFile("../logic/testdata/requirement_rules_contract.sql")
	must(e)
	_, e = db.Exec(string(schema))
	must(e)
	for table, value := range map[string]any{"requirements": model.Requirements{}, "requirement_phases": model.RequirementPhases{}, "requirement_nodes": model.RequirementNodes{}, "requirement_participants": model.RequirementParticipants{}, "users": model.Users{}, "roles": model.Roles{}, "work_items": model.WorkItems{}, "requirement_relations": model.RequirementRelations{}} {
		feedbackCreationModelFixture(t, db, table, value)
	}
	_, e = db.Exec(`ALTER TABLE requirement_nodes ALTER COLUMN default_task_rules TYPE jsonb USING NULLIF(default_task_rules,'')::jsonb;
 ALTER TABLE requirement_template_nodes ADD COLUMN default_task_rules jsonb;
 ALTER TABLE roles ADD COLUMN category text NOT NULL DEFAULT 'PD';
 ALTER TABLE requirement_phases ALTER COLUMN created_at SET DEFAULT now(), ALTER COLUMN updated_at SET DEFAULT now();
 ALTER TABLE work_items ALTER COLUMN requirement_node_id TYPE text USING requirement_node_id::text,
 ALTER COLUMN requirement_id TYPE text USING requirement_id::text,
 ALTER COLUMN assignee_user_id TYPE text USING assignee_user_id::text,
 ALTER COLUMN source_work_item_id TYPE text USING source_work_item_id::text;
 ALTER TABLE requirements ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN extra TYPE jsonb USING NULLIF(extra,'')::jsonb;
 ALTER TABLE requirement_participants ALTER COLUMN requirement_id DROP DEFAULT, ALTER COLUMN requirement_id TYPE uuid USING NULLIF(requirement_id,'')::uuid,
 ALTER COLUMN user_id DROP DEFAULT, ALTER COLUMN user_id TYPE uuid USING NULLIF(user_id,'')::uuid,
 ALTER COLUMN role_id DROP DEFAULT, ALTER COLUMN role_id TYPE uuid USING NULLIF(role_id,'')::uuid;
 CREATE TABLE requirement_business(requirement_id uuid,business_id uuid);
 CREATE TABLE tags(id uuid PRIMARY KEY,code text,deleted_at timestamptz);
 CREATE TABLE requirement_tags(requirement_id uuid,tag_id uuid,created_at timestamptz,deleted_at timestamptz);
 CREATE TABLE requirement_node_members(id uuid PRIMARY KEY,requirement_node_id uuid,user_id uuid,role_key text,part_status text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by uuid,updated_by uuid,deleted_at timestamptz);
 CREATE TABLE workflows(id uuid PRIMARY KEY,scope_type text DEFAULT 'ORGANIZATION',status text DEFAULT 'PUBLISHED',owner_user_id uuid,deleted_at timestamptz);
 CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid REFERENCES workflows(id) ON DELETE CASCADE,version integer,graph jsonb);`)
	must(e)
	for _, path := range []string{"20261016_workflow_manual_execution.sql", "20261016_workflow_task_cancellation.sql", "add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "add_local_execution_reliability.sql", "add_local_conversation_artifacts.sql", "add_local_artifact_deleted_at.sql", "20261016_workflow_form_ai.sql", "20261019_workflow_documents.sql", "add_activity_outbox.sql", "add_collaboration_assessment.sql", "20261023_workflow_restart_latest.sql", "20261027_workflow_document_repair.sql", "20261023_workflow_manual_completion.sql"} {
		b, e := os.ReadFile("../../sql/migrations/" + path)
		must(e)
		_, e = db.Exec(string(b))
		must(e)
	}
	cancellationMigration, e := os.ReadFile("../../sql/migrations/20261016_workflow_task_cancellation.sql")
	must(e)
	_, e = db.Exec(string(cancellationMigration))
	must(e)
	gdb, e := gorm.Open(postgres.New(postgres.Config{Conn: db, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(e)
	sc := &svc.ServiceContext{DefaultDB: gdb, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(db), gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	actor, reqID, nodeID, phaseID, roleID, templateID, pubID, workflowID, taskID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
	now := time.Now()
	ns := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
	_, e = db.Exec("INSERT INTO users(id,username) VALUES($1,'PD')", actor)
	must(e)
	_, e = db.Exec("INSERT INTO roles(id,role_key,name,status) VALUES($1,'PD','产品','ACTIVE')", roleID)
	must(e)
	_, e = db.Exec(`INSERT INTO requirement_templates VALUES($1,'test','测试','',1,'PUBLISHED',false,true,now(),now(),NULL,NULL,NULL,'{}')`, templateID)
	must(e)
	_, e = db.Exec(`INSERT INTO requirement_template_phases(id,template_id,phase_code,phase_name,phase_order,created_at,updated_at,extra) VALUES($2,$1,'DESIGN','设计',1,now(),now(),'{}')`, templateID, phaseID)
	must(e)
	// Keep the template node empty: the existing requirement already has its node.
	insert(sc.RequirementsModel.Insert(ctx, &model.Requirements{Id: reqID, Title: "原始标题", Description: "原始描述", Priority: "P1", Status: "ACTIVE", CurrentPhaseCode: "DESIGN", TemplateId: ns(templateID), CreatedBy: ns(actor), CreatedAt: now, UpdatedAt: now, Extra: `{"lifecycle":{"creatorId":"` + actor + `","cards":{}}}`}))
	insert(sc.RequirementPhasesModel.Insert(ctx, &model.RequirementPhases{Id: phaseID, RequirementId: reqID, PhaseCode: "DESIGN", PhaseName: "设计", PhaseOrder: 1, Status: "in_progress", CreatedAt: now, UpdatedAt: now, Extra: "{}"}))
	graph := `{"nodes":[{"id":"a","name":"基本信息","type":"agent","instruction":"{{task.id}}|{{task.title}}|{{task.description}}|{{task.status}}|{{task.priority}}|{{task.assigneeName}}|{{task.plannedStartAt}}|{{task.plannedEndAt}}|{{node.id}}|{{node.code}}|{{node.title}}|{{node.status}}|{{node.statusText}}|{{requirement.id}}|{{requirement.requirementNo}}|{{requirement.title}}|{{requirement.description}}|{{requirement.status}}|{{requirement.statusText}}|{{requirement.priority}}|{{requirement.expectedGoLive}}|{{requirement.projectName}}|{{requirement.businessName}}","capabilities":{"skills":[{"skillId":"fixture-skill"}]},"outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title","aiSuggestions":true},{"key":"expected_release_at"},{"key":"requires_translation"}]}},{"id":"b","name":"再次确认","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"},{"key":"priority"}]}}],"edges":[{"source":"a","target":"b"}]}`
	must(gdb.Exec("INSERT INTO workflows VALUES (?)", workflowID).Error)
	must(gdb.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pubID, workflowID, graph).Error)
	rules := fmt.Sprintf(`[{"ruleKey":"pd","title":"设计","roleId":%q,"taskKind":"delivery","workflowPublicationId":%q}]`, roleID, pubID)
	insert(sc.RequirementNodesModel.Insert(ctx, &model.RequirementNodes{Id: nodeID, RequirementId: reqID, RequirementPhaseId: phaseID, RoleId: roleID, NodeCode: "design_1", Title: "需求设计", NodeType: "NORMAL", Status: "in_progress", DefaultTaskRules: ns(rules), InputContext: "{}", OutputSummary: "{}", Extra: "{}", CreatedAt: now, UpdatedAt: now}))
	insert(sc.WorkItemsModel.Insert(ctx, &model.WorkItems{Id: taskID, RequirementId: reqID, RequirementNodeId: nodeID, WorkItemType: "requirement", Title: "设计", AssigneeUserId: ns(actor), Status: "pending", TaskKind: ns("delivery"), SourceTaskRuleKey: ns("pd"), Extra: "{}", CreatedAt: now, UpdatedAt: now}))
	must(gdb.Exec("UPDATE work_items SET workflow_publication_id=? WHERE id=?", pubID, taskID).Error)
	if len(restartOnly) > 1 && restartOnly[1] {
		// Seed historical state before installing current production guards.
		must(gdb.Exec("ALTER TABLE work_items DISABLE TRIGGER USER").Error)
		must(gdb.Exec("UPDATE work_items SET status=? WHERE id=?", manualStatus, taskID).Error)
		must(gdb.Create(&we.Instance{ID: uuid.NewString(), WorkItemID: taskID, PublicationID: pubID, RoundNo: 1, Status: "CANCELLED", StateVersion: 1, CreationRequestID: uuid.NewString(), CreationRequestHash: "history", CreationReceipt: we.Values{}}).Error)
		must(gdb.Exec("ALTER TABLE work_items ENABLE TRIGGER USER").Error)
		for _, migration := range []string{"20261028_workflow_manual_reopen.sql", "20261030_workflow_cancel_manual_completion.sql", "20261109_allow_restore_deleted_workflow_task.sql", "20261116_workflow_manual_completion_any_status.sql", "20261116_workflow_manual_completion_any_status.sql"} {
			raw, err := os.ReadFile("../../sql/migrations/" + migration)
			must(err)
			must(gdb.Exec(string(raw)).Error)
		}
		if manualStatus != "completed" {
			if err := gdb.Exec("UPDATE work_items SET status='completed' WHERE id=?", taskID).Error; err == nil {
				t.Fatal("ordinary completion bypassed workflow guards")
			}
			err := gdb.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec("SELECT set_config('app.workflow_manual_completion', ?, true)", taskID).Error; err != nil {
					return err
				}
				return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", taskID).Error
			})
			if err == nil {
				t.Fatal("manual completion without receipt bypassed workflow guards")
			}
		}
		exerciseWorkflowManualCompletionHTTP(t, ctx, sc, gdb, taskID, reqID)
		var cancelled int64
		must(gdb.Table("workflow_execution_instances").Where("work_item_id=? AND status='CANCELLED'", taskID).Count(&cancelled).Error)
		if cancelled != 1 {
			t.Fatalf("historical instance changed: %d", cancelled)
		}

		return
	}
	if len(restartOnly) > 0 && restartOnly[0] {
		exerciseWorkflowRestartHTTP(t, ctx, sc, gdb, taskID, pubID, workflowID, graph)
		return
	}
	if taskStartOnly {
		exerciseWorkflowAI(t, ctx, sc, gdb, taskID, pubID, actor, true)
		return
	}
	l := logic.NewLifecycleAPILogic(ctx, sc)
	call := func(fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
		return l.WorkflowExecution(taskID, "", true, fn)
	}
	patchStatus := func(status, message string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPatch, "/api/work-items/"+taskID, strings.NewReader(`{"status":"`+status+`"}`)).WithContext(ctx)
		request = pathvar.WithVars(request, map[string]string{"id": taskID})
		recorder := httptest.NewRecorder()
		PatchWorkItemHandler(sc)(recorder, request)
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), message) {
			t.Errorf("status patch %s: want 409 %s, got %d %s", status, message, recorder.Code, recorder.Body.String())
		}
	}
	t.Run("ordinary completion returns business conflict", func(t *testing.T) { patchStatus("completed", "请在 Workflow 中确认最后一步") })
	for _, status := range []string{"cancelled", "skipped"} {
		t.Run("task API closes workflow "+status, func(t *testing.T) {
			id := uuid.NewString()
			original, err := sc.WorkItemsModel.FindOne(ctx, taskID)
			if err != nil {
				t.Fatal(err)
			}
			clone := *original
			clone.Id = id
			if _, err = sc.WorkItemsModel.Insert(ctx, &clone); err != nil {
				t.Fatal(err)
			}
			must(gdb.Exec("UPDATE work_items SET workflow_publication_id=? WHERE id=?", pubID, id).Error)
			_, err = l.WorkflowExecution(id, "", true, func(r *we.Runtime) (we.Values, error) { return r.Create(uuid.NewString()) })
			if err != nil {
				t.Fatal(err)
			}
			patch := func(state string) *httptest.ResponseRecorder {
				request := httptest.NewRequest(http.MethodPatch, "/api/work-items/"+id, strings.NewReader(`{"status":"`+state+`"}`)).WithContext(ctx)
				request = pathvar.WithVars(request, map[string]string{"id": id})
				response := httptest.NewRecorder()
				PatchWorkItemHandler(sc)(response, request)
				return response
			}
			response := patch(status)
			if response.Code != 200 {
				t.Fatalf("cancel: %d %s", response.Code, response.Body.String())
			}
			var instance we.Instance
			if err := gdb.Where("work_item_id=?", id).First(&instance).Error; err != nil {
				t.Fatal(err)
			}
			if instance.Status != "CANCELLED" || instance.CurrentStepID != nil {
				t.Fatalf("instance not closed: %+v", instance)
			}
			response = patch("pending")
			if response.Code != 409 || !strings.Contains(response.Body.String(), "Workflow 任务暂不支持重新开启") {
				t.Fatalf("reopen: %d %s", response.Code, response.Body.String())
			}
			_, err = l.WorkflowExecution(id, "", true, func(r *we.Runtime) (we.Values, error) { return r.Create(uuid.NewString()) })
			if err == nil {
				t.Fatal("cancelled task allowed a new instance")
			}
			// Retain history but exclude these fixture tasks from the main completion.
			must(gdb.Exec("UPDATE work_items SET deleted_at=now() WHERE id=?", id).Error)
		})
	}
	receipt, e := call(func(r *we.Runtime) (we.Values, error) { return r.Create(uuid.NewString()) })
	must(e)
	instanceID := receipt["instanceId"].(string)
	var steps []we.Step
	must(gdb.Where("instance_id=?", instanceID).Order("step_order").Find(&steps).Error)
	_, e = call(func(r *we.Runtime) (we.Values, error) { return r.Init(instanceID, steps[0].ID, 1) })
	must(e)
	_, e = call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instanceID, steps[0].ID, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 1, Changes: []we.Change{{Op: "SET", Key: "title", Value: "  新标题  "}, {Op: "SET", Key: "expected_release_at", Value: "2026-12-01"}, {Op: "SET", Key: "requires_translation", Value: true}}})
	})
	must(e)
	row, e := sc.RequirementsModel.FindOne(ctx, reqID)
	must(e)
	if row.Title != "原始标题" {
		t.Fatal("draft changed requirement")
	}
	first := we.ConfirmRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, DraftVersion: 2}
	_, e = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instanceID, steps[0].ID, first) })
	must(e)
	for _, mutation := range []string{"status='cancelled'", "status='skipped'", "deleted_at=now()"} {
		t.Run("close instance on "+mutation, func(t *testing.T) {
			tx := gdb.Begin()
			defer tx.Rollback()
			if e := tx.Exec("UPDATE work_items SET "+mutation+" WHERE id=?", taskID).Error; e != nil {
				t.Fatal(e)
			}
			var closed we.Instance
			if e := tx.Where("id=?", instanceID).First(&closed).Error; e != nil {
				t.Fatal(e)
			}
			if closed.Status != "CANCELLED" || closed.CurrentStepID != nil || closed.StateVersion != 3 || closed.CompletedAt != nil {
				t.Fatalf("instance not closed: %+v", closed)
			}
			var confirmations int64
			tx.Model(&we.Confirmation{}).Where("instance_id=?", instanceID).Count(&confirmations)
			if confirmations != 1 {
				t.Fatalf("confirmation history changed: %d", confirmations)
			}
			// Repeating cancellation is harmless; unconfirmed steps remain historical.
			if e := tx.Exec("UPDATE work_items SET "+mutation+" WHERE id=?", taskID).Error; e != nil {
				t.Fatal(e)
			}
			tx.Where("id=?", instanceID).First(&closed)
			if closed.StateVersion != 3 {
				t.Fatal("repeated cancellation changed version")
			}
			if e := tx.Exec("UPDATE work_items SET status='pending',deleted_at=NULL WHERE id=?", taskID).Error; e == nil {
				t.Fatal("cancelled workflow was reopened")
			}
		})
	}
	// The surrounding task transaction rolled back: the original step is usable.
	var stillActive we.Instance
	must(gdb.Where("id=?", instanceID).First(&stillActive).Error)
	if stillActive.Status != "ACTIVE" || stillActive.StateVersion != 2 {
		t.Fatal("cancellation escaped rollback")
	}
	var confirmedOutput we.Output
	must(gdb.Where("step_id=?", steps[0].ID).First(&confirmedOutput).Error)
	if confirmedOutput.DraftValues["title"] != "新标题" {
		t.Fatal("confirmed output did not use canonical domain value", confirmedOutput.DraftValues)
	}
	row, e = sc.RequirementsModel.FindOne(ctx, reqID)
	must(e)
	if row.Title != "新标题" || !row.RequiresTranslation || row.ExpectedReleaseAt.Time.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("domain write mismatch: %+v", row)
	}
	_, e = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instanceID, steps[0].ID, first) })
	must(e)
	initialized, e := call(func(r *we.Runtime) (we.Values, error) { return r.Init(instanceID, steps[1].ID, 1) })
	must(e)
	if initialized["baseValues"].(we.Values)["title"] != "新标题" {
		t.Fatal("next step missed business write")
	}
	_, e = call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instanceID, steps[1].ID, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 1, Changes: []we.Change{{Op: "SET", Key: "priority", Value: "P2"}}})
	})
	must(e)
	last := we.ConfirmRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 2, ExpectedStepVersion: 3, ExpectedInputRevision: 1, DraftVersion: 2}
	nodeBeforeFailure, e := sc.RequirementNodesModel.FindOne(ctx, nodeID)
	must(e)
	var activitiesBefore int64
	must(gdb.Table("activity_outbox").Count(&activitiesBefore).Error)
	// Fail after the real writer and task/node updates, at confirmation persistence.
	must(gdb.Exec(`CREATE FUNCTION reject_confirmation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected confirmation failure'; END $$; CREATE TRIGGER reject_confirmation BEFORE INSERT ON workflow_execution_confirmations FOR EACH ROW EXECUTE FUNCTION reject_confirmation()`).Error)
	_, e = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instanceID, steps[1].ID, last) })
	if e == nil || !strings.Contains(e.Error(), "injected confirmation failure") {
		t.Fatalf("expected confirmation persistence failure, got %v", e)
	}
	row, e = sc.RequirementsModel.FindOne(ctx, reqID)
	must(e)
	if row.Priority != "P1" || row.Status != "ACTIVE" {
		t.Fatal("requirement write not rolled back")
	}
	wi, e := sc.WorkItemsModel.FindOne(ctx, taskID)
	must(e)
	if wi.Status != "pending" {
		t.Fatal("task completion not rolled back")
	}
	node, e := sc.RequirementNodesModel.FindOne(ctx, nodeID)
	must(e)
	if node.Status != nodeBeforeFailure.Status {
		t.Fatal("node completion not rolled back")
	}
	var count int64
	must(gdb.Model(&we.Confirmation{}).Count(&count).Error)
	if count != 1 {
		t.Fatal("confirmation rollback", count)
	}
	var completionEvents int64
	must(gdb.Table("collaboration_completion_events").Count(&completionEvents).Error)
	if completionEvents != 0 {
		t.Fatal("completion event was not rolled back")
	}
	var activitiesAfter int64
	must(gdb.Table("activity_outbox").Count(&activitiesAfter).Error)
	if activitiesBefore != activitiesAfter {
		t.Fatal("activity outbox was not rolled back")
	}
	var persistedInstance we.Instance
	must(gdb.Where("id=?", instanceID).First(&persistedInstance).Error)
	if persistedInstance.Status != "ACTIVE" || persistedInstance.StateVersion != 2 || persistedInstance.CurrentStepID == nil || *persistedInstance.CurrentStepID != steps[1].ID {
		t.Fatal("instance advancement was not rolled back")
	}
	var persistedStep we.Step
	must(gdb.Where("id=?", steps[1].ID).First(&persistedStep).Error)
	if persistedStep.Status != "READY" {
		t.Fatal("step advancement was not rolled back")
	}
	must(gdb.Exec("DROP TRIGGER reject_confirmation ON workflow_execution_confirmations").Error)
	completed, e := call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instanceID, steps[1].ID, last) })
	must(e)
	if completed["taskStatus"] != "completed" {
		t.Fatal(completed)
	}
	wi, e = sc.WorkItemsModel.FindOne(ctx, taskID)
	must(e)
	node, e = sc.RequirementNodesModel.FindOne(ctx, nodeID)
	must(e)
	if wi.Status != "completed" || node.Status != "done" {
		t.Fatalf("task/node %s/%s", wi.Status, node.Status)
	}
	// Keep the requirement mutable so this tests the Workflow guard itself.
	must(gdb.Exec("UPDATE requirements SET status='ACTIVE' WHERE id=?", reqID).Error)
	t.Run("ordinary reopen returns business conflict", func(t *testing.T) { patchStatus("pending", "Workflow 任务暂不支持重新开启") })
	exerciseWorkflowAI(t, ctx, sc, gdb, taskID, pubID, actor)
	exerciseWorkflowDocuments(t, ctx, sc, gdb, taskID, actor)
	exerciseWorkflowDocuments(t, ctx, sc, gdb, taskID, actor, true)
	exerciseWorkflowDocuments(t, ctx, sc, gdb, taskID, actor, false, true)
	exerciseWorkflowDocuments(t, ctx, sc, gdb, taskID, actor, true, true)
	t.Run("collaboration scenario", func(t *testing.T) { exerciseWorkflowCollaboration(t, ctx, sc, gdb, taskID, actor) })
	var activityCountBeforeReplay int64
	must(gdb.Table("activity_outbox").Count(&activityCountBeforeReplay).Error)
	replay, e := call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instanceID, steps[1].ID, last) })
	must(e)
	a, _ := json.Marshal(completed)
	b, _ := json.Marshal(replay)
	if string(a) != string(b) {
		t.Fatal("receipt replay changed")
	}
	must(gdb.Table("activity_outbox").Count(&count).Error)
	if count == 0 || count != activityCountBeforeReplay {
		t.Fatal("missing domain activity outbox")
	}
}

func exerciseWorkflowRestartHTTP(t *testing.T, ctx context.Context, sc *svc.ServiceContext, db *gorm.DB, taskID, publicationID, workflowID, graph string) {
	t.Helper()
	next := uuid.NewString()
	if e := db.Exec("INSERT INTO workflow_publications VALUES (?,?,2,?::jsonb)", next, workflowID, strings.ReplaceAll(graph, "基本信息", "新版基本信息")).Error; e != nil {
		t.Fatal(e)
	}
	invoke := func(action, id, body string, userCtx context.Context) *httptest.ResponseRecorder {
		method := http.MethodPost
		if action == "task" || action == "instance" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, "/", strings.NewReader(body)).WithContext(userCtx)
		req = pathvar.WithVars(req, map[string]string{"id": id})
		res := httptest.NewRecorder()
		WorkflowExecutionHandler(sc, action)(res, req)
		return res
	}
	// No execution instance yet: opening update information must not start the task.
	res := invoke("task", taskID, "", ctx)
	if res.Code != 200 || !strings.Contains(res.Body.String(), next) {
		t.Fatalf("update discovery: %d %s", res.Code, res.Body.String())
	}
	var count int64
	db.Model(&we.Instance{}).Where("work_item_id=?", taskID).Count(&count)
	if count != 0 {
		t.Fatal("read created instance")
	}
	body := fmt.Sprintf(`{"clientRequestId":%q,"expectedPublicationId":%q,"targetPublicationId":%q,"expectedInstanceId":"","confirmRestart":false}`, uuid.NewString(), publicationID, next)
	stranger := context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString())
	if res = invoke("restart", taskID, body, stranger); res.Code != 403 {
		t.Fatalf("permission: %d %s", res.Code, res.Body.String())
	}
	if res = invoke("restart", taskID, body, ctx); res.Code != 200 {
		t.Fatalf("restart: %d %s", res.Code, res.Body.String())
	}
	if res = invoke("restart", taskID, body, ctx); res.Code != 200 {
		t.Fatalf("replay: %d %s", res.Code, res.Body.String())
	}
	var first we.Instance
	if e := db.Where("work_item_id=?", taskID).First(&first).Error; e != nil {
		t.Fatal(e)
	}
	if first.RoundNo != 1 || first.PublicationID != next {
		t.Fatalf("bad first round %+v", first)
	}
	var status string
	db.Table("work_items").Select("status").Where("id=?", taskID).Scan(&status)
	if status != "pending" {
		t.Fatal("untouched task status changed")
	}
	third := uuid.NewString()
	if e := db.Exec("INSERT INTO workflow_publications VALUES (?,?,3,?::jsonb)", third, workflowID, strings.ReplaceAll(graph, "基本信息", "第三版基本信息")).Error; e != nil {
		t.Fatal(e)
	}
	body = fmt.Sprintf(`{"clientRequestId":%q,"expectedPublicationId":%q,"targetPublicationId":%q,"expectedInstanceId":%q,"confirmRestart":false}`, uuid.NewString(), next, third, first.ID)
	if res = invoke("restart", taskID, body, ctx); res.Code != 200 {
		t.Fatalf("second restart: %d %s", res.Code, res.Body.String())
	}
	if res = invoke("instance", first.ID, "", ctx); res.Code != 200 || !strings.Contains(res.Body.String(), "新版基本信息") || strings.Contains(res.Body.String(), "第三版基本信息") {
		t.Fatalf("historical config: %d %s", res.Code, res.Body.String())
	}
	_, err := logic.NewLifecycleAPILogic(ctx, sc).WorkflowExecution("", first.ID, true, func(r *we.Runtime) (we.Values, error) {
		t.Error("historical mutation callback reached")
		return nil, nil
	})
	if err == nil {
		t.Fatal("historical write permitted")
	}
}

func exerciseWorkflowManualCompletionHTTP(t *testing.T, ctx context.Context, sc *svc.ServiceContext, db *gorm.DB, taskID, reqID string) {
	t.Helper()
	call := func(action, method string, body any, userCtx context.Context) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/work-items/"+taskID+"/workflow/manual-completion", strings.NewReader(string(raw))).WithContext(userCtx)
		req = pathvar.WithVars(req, map[string]string{"id": taskID})
		response := httptest.NewRecorder()
		WorkflowExecutionHandler(sc, action)(response, req)
		return response
	}
	foreign := context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString())
	if response := call("manual-view", http.MethodGet, nil, foreign); response.Code != 403 {
		t.Fatalf("foreign user: %d %s", response.Code, response.Body.String())
	}
	response := call("manual-view", http.MethodGet, nil, ctx)
	if response.Code != 200 {
		t.Fatalf("view: %d %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Data struct {
			PublicationID string                     `json:"publicationId"`
			BaseHash      string                     `json:"baseHash"`
			Groups        []we.ManualCompletionGroup `json:"groups"`
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	req := we.ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: envelope.Data.PublicationID, BaseHash: envelope.Data.BaseHash, Values: map[string]we.Values{}}
	for _, g := range envelope.Data.Groups {
		req.Values[g.ID] = g.Values
		if _, ok := g.Values["title"]; ok {
			req.Values[g.ID]["title"] = "人工完成标题"
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		response = call("manual-complete", http.MethodPost, req, ctx)
		if response.Code != 200 {
			t.Fatalf("complete: %d %s", response.Code, response.Body.String())
		}
	}
	wi, err := sc.WorkItemsModel.FindOne(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if wi.Status != "completed" {
		t.Fatalf("task not completed: %s", wi.Status)
	}
	row, err := sc.RequirementsModel.FindOne(ctx, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Title != "人工完成标题" {
		t.Fatal("requirement not updated")
	}
	var count int64
	if err = db.Table("workflow_manual_completions").Where("work_item_id=?", taskID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("audit: %d %v", count, err)
	}
}
