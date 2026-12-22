package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
)

func exerciseWorkflowCollaboration(t *testing.T, ctx context.Context, sc *svc.ServiceContext, db *gorm.DB, originalTask, actor string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec(`ALTER TABLE tags ADD COLUMN IF NOT EXISTS space_id uuid, ADD COLUMN IF NOT EXISTS name text DEFAULT '', ADD COLUMN IF NOT EXISTS kind text DEFAULT 'SYSTEM', ADD COLUMN IF NOT EXISTS created_by uuid, ADD COLUMN IF NOT EXISTS updated_by uuid, ADD COLUMN IF NOT EXISTS created_at timestamptz DEFAULT now(), ADD COLUMN IF NOT EXISTS updated_at timestamptz DEFAULT now();
 ALTER TABLE requirement_tags ADD COLUMN IF NOT EXISTS id uuid DEFAULT gen_random_uuid(), ADD COLUMN IF NOT EXISTS created_by uuid;
 ALTER TABLE requirement_business ADD COLUMN IF NOT EXISTS created_at timestamptz;
 CREATE TABLE IF NOT EXISTS tag_business_mapping(id bigserial,tag_id uuid,business_id uuid);
 CREATE TABLE IF NOT EXISTS projects(id text primary key,space_id uuid,deleted_at timestamptz);`).Error)
	sc.TagRepo = repo.NewTagRepository(db)
	sc.RequirementTagRepo = repo.NewRequirementTagRepository(db)
	sc.BusinessLinkRepo = repo.NewBusinessLinkRepository(db)
	// Production dependency, not a fake domain writer.
	connDB, _ := db.DB()
	feedbackCreationModelFixture(t, connDB, "projects", model.Projects{})
	sc.TagBusinessMappingModel = model.NewTagBusinessMappingModel(sqladapter.ModelConnFromDB(connDB))
	original, err := sc.WorkItemsModel.FindOne(ctx, originalTask)
	must(err)
	project, space, business := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO projects(id,space_id) VALUES (?,?)", project, space).Error)
	must(db.Exec("UPDATE requirements SET project_id=?,status='ACTIVE' WHERE id=?", project, original.RequirementId).Error)
	tagIDs := map[string]string{}
	for _, code := range []string{"promo", "ts_announcement", "risk_acceptance", "seo_acceptance", "custom"} {
		id := uuid.NewString()
		tagIDs[code] = id
		must(db.Exec("INSERT INTO tags(id,name,code) VALUES (?,?,?)", id, code, code).Error)
	}
	must(db.Exec("INSERT INTO requirement_tags(requirement_id,tag_id) VALUES (?,?),(?,?)", original.RequirementId, tagIDs["custom"], original.RequirementId, tagIDs["risk_acceptance"]).Error)
	must(db.Exec("INSERT INTO tag_business_mapping(tag_id,business_id) VALUES (?,?)", tagIDs["promo"], business).Error)
	task, pub, wf := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := `{"nodes":[{"id":"collaboration","type":"agent","outputs":[{"id":"form","type":"FORM"}],"stepGate":{"mode":"USER_CONFIRM","action":"SUBMIT_REVIEW_MATERIALS"},"outputSchema":{"mode":"SCENARIO_FIELDS","profile":"ABEE_COLLABORATION","profileVersion":1,"targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","aiSuggestions":true,"fields":[{"key":"promotion"},{"key":"tsNotificationForms"},{"key":"seoAcceptance"},{"key":"riskAcceptance"},{"key":"securityAcceptance"},{"key":"gatepayContractChange"}]}},{"id":"last","type":"human-check"}],"edges":[{"source":"collaboration","target":"last"}]}`
	must(db.Exec("INSERT INTO workflows VALUES (?)", wf).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, wf, graph).Error)
	copy := *original
	copy.Id = task
	copy.Status = "pending"
	_, err = sc.WorkItemsModel.Insert(ctx, &copy)
	must(err)
	must(db.Exec("UPDATE work_items SET workflow_publication_id=? WHERE id=?", pub, task).Error)
	l := logic.NewLifecycleAPILogic(ctx, sc)
	call := func(fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
		return l.WorkflowExecution(task, "", true, fn)
	}
	created, err := call(func(r *we.Runtime) (we.Values, error) { return r.Create(uuid.NewString()) })
	must(err)
	instance := created["instanceId"].(string)
	var step string
	must(db.Table("workflow_execution_steps").Select("id").Where("instance_id=? AND node_key='collaboration'", instance).Scan(&step).Error)
	_, err = call(func(r *we.Runtime) (we.Values, error) { return r.Init(instance, step, 1) })
	must(err)
	_, err = call(func(r *we.Runtime) (we.Values, error) {
		_, snapshot, values, e := r.AIInput(instance, step, 1, 2)
		if e == nil && (values["riskAcceptance"] != "yes" || len(snapshot.ResolvedFormSchema) != 6 || values["title"] == nil) {
			t.Errorf("missing scenario/current requirement AI context: %#v", values)
		}
		return nil, e
	})
	must(err)
	// Fake only the external AI result; use the production projection and runtime.
	conversation := uuid.NewString()
	must(db.Exec("INSERT INTO local_conversations(id,user_id,title,workflow_step_id) VALUES (?,?,'协同',?)", conversation, actor, step).Error)
	projectResult := func(sequence int, suggestions string) {
		t.Helper()
		message, run := uuid.NewString(), uuid.NewString()
		text := fmt.Sprintf("```workflow-result\n"+`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":%s}]}`+"\n```", instance, step, suggestions)
		must(db.Exec("INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES (?,?,'user','建议')", message, conversation).Error)
		must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,provider,prompt_snapshot,status,final_text,workflow_input_revision,workflow_request_sequence,workflow_projection_status) VALUES (?,?,?,?,'codex','','completed',?,1,?,'PENDING')", run, conversation, actor, message, text, sequence).Error)
		must(we.ProjectCompletedRuns(ctx, db))
		var status string
		must(db.Table("local_conversation_runs").Select("workflow_projection_status").Where("id=?", run).Scan(&status).Error)
		if status != "SUCCEEDED" {
			t.Fatalf("projection %s", status)
		}
	}
	projectResult(1, `{"promotion":{"value":"yes","reason":"推广"},"tsNotificationForms":{"value":["announcement"],"reason":"公告"}}`)
	patched, err := call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instance, step, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 1, Changes: []we.Change{{Op: "ADOPT", Key: "promotion", ExpectedSuggestionVersion: 2}, {Op: "ADOPT", Key: "tsNotificationForms", ExpectedSuggestionVersion: 2}, {Op: "SET", Key: "riskAcceptance", Value: "no"}}})
	})
	must(err)
	var count int64
	must(db.Table("requirement_tags").Where("requirement_id=? AND tag_id=? AND deleted_at IS NULL", original.RequirementId, tagIDs["promo"]).Count(&count).Error)
	if count != 0 {
		t.Fatal("adoption wrote requirement tags")
	}
	request := we.ConfirmRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, DraftVersion: patched["draftVersion"].(int64)}
	// Concurrent business changes fail before writing; refresh remains the recovery path.
	must(db.Exec("INSERT INTO requirement_tags(requirement_id,tag_id) VALUES (?,?)", original.RequirementId, tagIDs["seo_acceptance"]).Error)
	_, err = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	if conflict, ok := err.(*we.Error); !ok || conflict.Code != "FORM_BASE_CONFLICT" {
		t.Fatalf("expected business conflict: %v", err)
	}
	must(db.Exec("DELETE FROM requirement_tags WHERE requirement_id=? AND tag_id=?", original.RequirementId, tagIDs["seo_acceptance"]).Error)
	// Existing business-line restrictions also apply to Workflow confirmations.
	originalConfig := *sc.Conf()
	restricted := originalConfig
	restricted.RequirementInteractionPolicy.ControlledBusinessLineID = uuid.NewString()
	restricted.RequirementInteractionPolicy.RestrictedTagCodes = []string{"promo"}
	sc.SetLiveConfig(&restricted)
	_, err = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	sc.SetLiveConfig(&originalConfig)
	if blocked, ok := err.(*we.Error); !ok || blocked.Code != "COLLABORATION_TAG_DISABLED" {
		t.Fatalf("expected tag restriction: %v", err)
	}
	// Missing dictionary entries must not silently lose a confirmed decision.
	must(db.Exec("UPDATE tags SET deleted_at=now() WHERE id=?", tagIDs["promo"]).Error)
	_, err = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	if missing, ok := err.(*we.Error); !ok || missing.Status != 422 || missing.Code != "COLLABORATION_TAG_MISSING" {
		t.Fatalf("expected missing tag configuration error: %v", err)
	}
	must(db.Exec("UPDATE tags SET deleted_at=NULL WHERE id=?", tagIDs["promo"]).Error)
	// Failure after tag writes must roll back tags, confirmation and progression.
	must(db.Exec("ALTER TABLE requirement_business ADD CONSTRAINT reject_collab CHECK(business_id<>'" + business + "')").Error)
	_, err = call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	if err == nil {
		t.Fatal("expected business sync failure")
	}
	must(db.Table("requirement_tags").Where("requirement_id=? AND tag_id=? AND deleted_at IS NULL", original.RequirementId, tagIDs["promo"]).Count(&count).Error)
	if count != 0 {
		t.Fatal("failed confirmation leaked tag write")
	}
	must(db.Table("workflow_execution_confirmations").Where("step_id=?", step).Count(&count).Error)
	if count != 0 {
		t.Fatal("failed confirmation persisted receipt")
	}
	var failedStep we.Step
	must(db.Where("id=?", step).Take(&failedStep).Error)
	if failedStep.Status == "CONFIRMED" {
		t.Fatal("failed business write advanced step")
	}
	var failedInstance we.Instance
	must(db.Where("id=?", instance).Take(&failedInstance).Error)
	if failedInstance.StateVersion != request.ExpectedInstanceVersion {
		t.Fatal("failed write changed instance version")
	}
	must(db.Exec("ALTER TABLE requirement_business DROP CONSTRAINT reject_collab").Error)
	receipt, err := call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	must(err)
	replay, err := call(func(r *we.Runtime) (we.Values, error) { return r.Confirm(instance, step, request) })
	must(err)
	if we.Hash(receipt) != we.Hash(replay) {
		t.Fatal("replay changed receipt")
	}
	tags, err := sc.RequirementTagRepo.ListByRequirementID(ctx, original.RequirementId)
	must(err)
	seen := map[string]bool{}
	for _, tag := range tags {
		seen[tag.Code] = true
	}
	if !seen["promo"] || !seen["ts_announcement"] || !seen["custom"] || seen["risk_acceptance"] {
		t.Fatalf("tags: %v", seen)
	}
	var biz []string
	must(db.Table("requirement_business").Where("requirement_id=?", original.RequirementId).Pluck("business_id", &biz).Error)
	if len(biz) != 1 || biz[0] != business {
		t.Fatalf("businesses: %v", biz)
	}
	var record we.Confirmation
	must(db.Where("step_id=?", step).Take(&record).Error)
	raw, _ := json.Marshal(record.ValuesSnapshot)
	if string(raw) == "null" {
		t.Fatal("missing confirmed values")
	}
	var state we.Step
	must(db.Where("id=?", step).Take(&state).Error)
	if state.Status != "CONFIRMED" {
		t.Fatalf("step: %+v", state)
	}
	// Late results update advice only, never the confirmed business facts.
	projectResult(2, `{"promotion":{"value":"no"}}`)
	var late we.Output
	must(db.Where("step_id=?", step).Take(&late).Error)
	if late.DraftValues["promotion"] != "yes" || late.AISuggestions["promotion"].Value != "no" {
		t.Fatalf("late result: %+v", late)
	}
	var unchanged we.Confirmation
	must(db.Where("step_id=?", step).Take(&unchanged).Error)
	if we.Hash(unchanged.ValuesSnapshot) != we.Hash(record.ValuesSnapshot) {
		t.Fatal("late result changed confirmation")
	}
	// Subsequent business edits do not rewrite the Workflow confirmation history.
	must(db.Exec("UPDATE requirement_tags SET deleted_at=now() WHERE requirement_id=? AND tag_id=?", original.RequirementId, tagIDs["promo"]).Error)
	must(db.Where("step_id=?", step).Take(&unchanged).Error)
	if we.Hash(unchanged.ValuesSnapshot) != we.Hash(record.ValuesSnapshot) {
		t.Fatal("current tags changed confirmation history")
	}
	_, err = call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instance, step, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 3, Changes: []we.Change{{Op: "ADOPT", Key: "promotion", ExpectedSuggestionVersion: 3}}})
	})
	if err == nil {
		t.Fatal("late adoption accepted")
	}
	must(db.Table("workflow_execution_confirmations").Where("step_id=?", step).Count(&count).Error)
	if count != 1 {
		t.Fatalf("receipts: %d", count)
	}
}
