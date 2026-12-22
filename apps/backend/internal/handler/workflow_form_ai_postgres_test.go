package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func exerciseWorkflowAI(t *testing.T, ctx context.Context, sc *svc.ServiceContext, db *gorm.DB, originalTask, pub, user string, taskStartOnly ...bool) {
	t.Helper()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	original, e := sc.WorkItemsModel.FindOne(ctx, originalTask)
	must(e)
	task := *original
	task.Id = uuid.NewString()
	task.Status = "pending"
	task.CompletedAt = sql.NullTime{}
	_, e = sc.WorkItemsModel.Insert(ctx, &task)
	must(e)
	must(db.Exec("UPDATE work_items SET workflow_publication_id=? WHERE id=?", pub, task.Id).Error)
	l := logic.NewLifecycleAPILogic(ctx, sc)
	call := func(fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
		return l.WorkflowExecution(task.Id, "", true, fn)
	}
	created, e := call(func(r *we.Runtime) (we.Values, error) { return r.Create(uuid.NewString()) })
	must(e)
	instance := created["instanceId"].(string)
	_, e = call(func(rt *we.Runtime) (we.Values, error) {
		values, err := rt.ReadAIContext()
		if err != nil {
			return nil, err
		}
		for _, key := range []string{"task.id", "task.title", "task.description", "task.status", "task.priority", "task.assigneeName", "task.plannedStartAt", "task.plannedEndAt", "node.id", "node.code", "node.title", "node.status", "node.statusText", "requirementNo", "status", "statusText", "expectedGoLive"} {
			if _, ok := values[key]; !ok {
				t.Errorf("missing editor variable %s", key)
			}
		}
		if values["task.id"] != task.Id {
			t.Error("wrong task context")
		}
		return nil, nil
	})
	must(e)

	var steps []we.Step
	must(db.Where("instance_id=?", instance).Order("step_order").Find(&steps).Error)
	step := steps[0]
	// Subsequent sends keep the first authorized package reference and matching UI metadata.
	oldRef := protocol.SkillRef{SkillID: "frozen-skill", Version: "v1", Digest: strings.Repeat("a", 64), PackageObjectID: "old", Source: "platform"}
	prepared := lc.PreparedRequestContext{Skills: []protocol.SkillRef{oldRef}, Meta: json.RawMessage(`{"skills":[{"id":"frozen-skill","version":"v1"}]}`)}
	_, e = call(func(rt *we.Runtime) (we.Values, error) { return nil, freezeWorkflowSkills(rt, instance, &prepared) })
	must(e)
	prepared.Skills[0].Version = "v2"
	prepared.Skills[0].PackageObjectID = "new"
	prepared.Meta = json.RawMessage(`{"skills":[{"id":"frozen-skill","version":"v2"}]}`)
	_, e = call(func(rt *we.Runtime) (we.Values, error) { return nil, freezeWorkflowSkills(rt, instance, &prepared) })
	must(e)
	if prepared.Skills[0].Version != "v1" || !strings.Contains(string(prepared.Meta), `"version":"v1"`) {
		t.Fatal("frozen package and message metadata diverged")
	}
	gateway := uuid.NewString()
	must(db.Exec(`INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash,capabilities,last_seen_at) VALUES(?,?,'darwin','arm64',?,'["conversation_ws_v1","permissions_v1"]',now())`, gateway, user, []byte(gateway)).Error)
	// Use the existing permission capability name rather than assuming an extra provider feature.
	caps, _ := json.Marshal([]string{"conversation_ws_v1", protocol.PermissionCapability})
	must(db.Exec("UPDATE local_gateway_devices SET capabilities=?::jsonb WHERE id=?", string(caps), gateway).Error)
	repo := lc.NewRepository(db)
	h := NewExecutionHandler(repo)
	h.workflowSC = sc
	unavailable := false
	resolveCalls := 0
	h.contextResolver = func(*http.Request, string) lc.InstructionResolver {
		return func(context.Context, string, string) (lc.InstructionSnapshot, error) {
			resolveCalls++
			if unavailable {
				return lc.InstructionSnapshot{}, lc.ErrContextInactive
			}
			return lc.InstructionSnapshot{ID: "fixture-skill", Name: "fixture", Package: &protocol.SkillRef{SkillID: "fixture-skill", Version: "v1", Digest: strings.Repeat("b", 64), PackageObjectID: "fixture-package", Source: "platform"}}, nil
		}
	}
	request := func(handler http.HandlerFunc, body string, vars map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/execution/conversations", strings.NewReader(body)).WithContext(ctx)
		req = pathvar.WithVars(req, vars)
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}
	assertTaskStatus := func(want string) {
		t.Helper()
		row, err := sc.WorkItemsModel.FindOne(ctx, task.Id)
		must(err)
		if row.Status != want {
			t.Fatalf("task status = %s, want %s", row.Status, want)
		}
	}
	assertTaskStatus("pending") // Creating the instance and reading context must not start the task.
	key := uuid.NewString()
	body := fmt.Sprintf(`{"workflow_step_id":%q,"work_item_id":%q,"provider":"codex","initial_content":"请分析需求名称","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":1}`, step.ID, task.Id, key)
	// A failed domain status update must roll back the message, run and conversation.
	must(db.Exec(`CREATE FUNCTION reject_workflow_start() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.status='in_progress' AND OLD.status='pending' THEN RAISE EXCEPTION 'start rejected'; END IF; RETURN NEW; END $$`).Error)
	must(db.Exec(`CREATE TRIGGER reject_workflow_start BEFORE UPDATE ON work_items FOR EACH ROW EXECUTE FUNCTION reject_workflow_start()`).Error)
	failedStart := request(h.CreateConversation, body, nil)
	if failedStart.Code < 400 {
		t.Fatalf("expected start failure, got %d", failedStart.Code)
	}
	assertTaskStatus("pending")
	var rolledBack int64
	must(db.Table("local_conversations").Where("workflow_step_id=?", step.ID).Count(&rolledBack).Error)
	if rolledBack != 0 {
		t.Fatal("failed start persisted conversation")
	}
	must(db.Exec(`DROP TRIGGER reject_workflow_start ON work_items; DROP FUNCTION reject_workflow_start()`).Error)
	rec := request(h.CreateConversation, body, nil)
	if rec.Code != 201 {
		t.Fatalf("workflow AI create: %d %s", rec.Code, rec.Body.String())
	}
	assertTaskStatus("in_progress")
	var response struct {
		Data lc.Conversation `json:"data"`
	}
	must(json.Unmarshal(rec.Body.Bytes(), &response))
	conv := response.Data
	if conv.WorkflowStepID == nil || *conv.WorkflowStepID != step.ID {
		t.Fatal("conversation lost step binding")
	}
	startedTask, e := sc.WorkItemsModel.FindOne(ctx, task.Id)
	must(e)
	unavailable = true
	callsBeforeReplay := resolveCalls
	rec = request(h.CreateConversation, body, nil)
	if rec.Code != 201 {
		t.Fatal("first send replay", rec.Body.String())
	}
	if resolveCalls != callsBeforeReplay {
		t.Fatal("create replay resolved unavailable resources")
	}
	assertTaskStatus("in_progress")
	replayedTask, e := sc.WorkItemsModel.FindOne(ctx, task.Id)
	must(e)
	if !startedTask.UpdatedAt.Equal(replayedTask.UpdatedAt) {
		t.Fatal("replay mutated task")
	}
	must(db.Exec("UPDATE work_items SET status='pending' WHERE id=?", task.Id).Error)
	empty := request(h.CreateConversation, fmt.Sprintf(`{"workflow_step_id":%q,"work_item_id":%q,"provider":"codex","client_request_id":%q}`, step.ID, task.Id, uuid.NewString()), nil)
	if empty.Code != 201 {
		t.Fatal("empty conversation", empty.Body.String())
	}
	assertTaskStatus("pending")
	unavailable = false
	badImage := fmt.Sprintf(`{"content":"test","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":2,"images":[{"id":%q,"gateway_id":%q,"name":"image.png","mime_type":"image/png","size_bytes":10}]}`, uuid.NewString(), strings.Repeat("c", 64), uuid.NewString())
	invalid := request(h.PostMessage, badImage, map[string]string{"conversation_id": conv.ID})
	if invalid.Code != 409 || !strings.Contains(invalid.Body.String(), "image_binding_mismatch") {
		t.Fatalf("workflow image error: %d %s", invalid.Code, invalid.Body.String())
	}
	assertTaskStatus("pending")
	var runs []lc.Run
	must(db.Where("conversation_id=?", conv.ID).Find(&runs).Error)
	if len(runs) != 1 || runs[0].WorkflowInputRevision == nil || !strings.Contains(runs[0].PromptSnapshot, "workflow-result") {
		t.Fatal("run context", runs)
	}
	must(db.Exec("UPDATE work_items SET status='pending' WHERE id=?", task.Id).Error)
	send := fmt.Sprintf(`{"content":"继续分析","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":2}`, uuid.NewString())
	rec = request(h.PostMessage, send, map[string]string{"conversation_id": conv.ID})
	if rec.Code != 201 {
		t.Fatal("follow-up", rec.Body.String())
	}
	assertTaskStatus("in_progress")
	must(db.Where("conversation_id=?", conv.ID).Order("workflow_request_sequence").Find(&runs).Error)
	if len(runs) != 2 || *runs[1].WorkflowRequestSequence != 2 {
		t.Fatal("sequence")
	}
	if !strings.Contains(string(runs[0].SkillRefs), "fixture-skill") || string(runs[1].SkillRefs) != "[]" {
		t.Fatalf("configured Skills repeated or missing: first=%s next=%s", runs[0].SkillRefs, runs[1].SkillRefs)
	}
	// Follow-up without a manually selected Skill: message chips must match
	// the Run package list, not the node configuration.
	var followup lc.Message
	must(db.Where("id=?", runs[1].UserMessageID).Take(&followup).Error)
	var followupMeta struct {
		Skills []lc.InstructionSnapshot `json:"skills"`
	}
	must(json.Unmarshal(followup.ContentMeta, &followupMeta))
	if len(followupMeta.Skills) != 0 || strings.Contains(runs[1].PromptSnapshot, "fixture-package") {
		t.Fatal("follow-up still carries configured Skill metadata or package prompt")
	}
	// Check queued editing, conversation isolation and retry eligibility against
	// real PostgreSQL rather than mocking the ordering/filter predicates.
	resourceNode := we.Node{SkillIDs: []string{"fixture-skill"}}
	firstResources, err := workflowConversationResources(db, resourceNode, conv.ID, runs[0].ID)
	must(err)
	nextResources, err := workflowConversationResources(db, resourceNode, conv.ID, runs[1].ID)
	must(err)
	newResources, err := workflowConversationResources(db, resourceNode, uuid.NewString(), "")
	must(err)
	if len(firstResources.SkillIDs) != 1 || len(nextResources.SkillIDs) != 0 || len(newResources.SkillIDs) != 1 {
		t.Fatal("first/edit/new conversation resource scope mismatch")
	}
	eligibilityRollback := fmt.Errorf("rollback resource eligibility fixture")
	eligibilityErr := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE local_conversation_runs SET status='failed', provider_session_id_after=NULL WHERE conversation_id=?", conv.ID).Error; err != nil {
			return err
		}
		retry, err := workflowConversationResources(tx, resourceNode, conv.ID, "")
		if err != nil {
			return err
		}
		if len(retry.SkillIDs) != 1 {
			t.Fatal("failed bootstrap consumed configured resources")
		}
		if err := tx.Exec("UPDATE local_conversation_runs SET provider_session_id_after='session' WHERE id=?", runs[0].ID).Error; err != nil {
			return err
		}
		resumed, err := workflowConversationResources(tx, resourceNode, conv.ID, "")
		if err != nil {
			return err
		}
		if len(resumed.SkillIDs) != 0 {
			t.Fatal("existing provider session reloaded abilities")
		}
		if err := tx.Exec("UPDATE local_conversation_runs SET status='completed' WHERE conversation_id=?", conv.ID).Error; err != nil {
			return err
		}
		// Same shape as the observed 15:45 request: established provider
		// session, no skill_ids, and only a permission mode in selection.
		followup, err := h.prepareWorkflowTurn(httptest.NewRequest("POST", "/", nil), user, tx, resourceNode, lc.RequestSelection{PermissionMode: "full"}, conv.ID, "")
		if err != nil {
			return err
		}
		var metadata struct {
			Skills []lc.InstructionSnapshot `json:"skills"`
		}
		if err := json.Unmarshal(followup.Meta, &metadata); err != nil {
			return err
		}
		if len(followup.Skills) != 0 || len(metadata.Skills) != 0 {
			t.Fatal("completed session follow-up repeats configured Skill")
		}
		return eligibilityRollback
	})
	if eligibilityErr != eligibilityRollback {
		must(eligibilityErr)
	}
	if len(taskStartOnly) > 0 && taskStartOnly[0] {
		before, err := sc.WorkItemsModel.FindOne(ctx, task.Id)
		must(err)
		again := fmt.Sprintf(`{"content":"再次执行","skill_ids":["fixture-skill"],"client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":2}`, uuid.NewString())
		rec = request(h.PostMessage, again, map[string]string{"conversation_id": conv.ID})
		if rec.Code != 201 {
			t.Fatal("repeat execution", rec.Body.String())
		}
		var manualRun lc.Run
		must(db.Where("conversation_id=?", conv.ID).Order("workflow_request_sequence DESC").First(&manualRun).Error)
		if !strings.Contains(string(manualRun.SkillRefs), "fixture-skill") {
			t.Fatal("manual Skill lost on subsequent turn")
		}
		after, err := sc.WorkItemsModel.FindOne(ctx, task.Id)
		must(err)
		if after.Status != "in_progress" || !before.UpdatedAt.Equal(after.UpdatedAt) {
			t.Fatal("running task was redundantly updated")
		}
		return
	}
	unavailable = true
	callsBeforeReplay = resolveCalls
	replay := request(h.PostMessage, send, map[string]string{"conversation_id": conv.ID})
	if replay.Code != 201 || resolveCalls != callsBeforeReplay {
		t.Fatalf("message replay: %d %s", replay.Code, replay.Body.String())
	}
	unavailable = false
	if strings.Contains(runs[0].PromptSnapshot, "{{") || !strings.Contains(runs[0].PromptSnapshot, task.Id+"|") {
		t.Fatal("editor variables not rendered in Run prompt")
	}
	// Editing queued messages keeps workflow instructions and rejects stale step versions.
	editBody := fmt.Sprintf(`{"content":"修改后的提问","state_version":%d,"expected_workflow_input_revision":1,"expected_workflow_step_version":2}`, runs[1].StateVersion)
	rec = request(h.EditQueuedRun, editBody, map[string]string{"run_id": runs[1].ID})
	if rec.Code != 200 {
		t.Fatalf("workflow queued edit: %d %s", rec.Code, rec.Body.String())
	}
	var edited lc.Run
	must(db.Where("id=?", runs[1].ID).First(&edited).Error)
	if !strings.Contains(edited.PromptSnapshot, "workflow-result") || !strings.Contains(edited.PromptSnapshot, "修改后的提问") {
		t.Fatal("queued edit lost workflow context")
	}
	// Authentic event batch persists final_text and assistant history before projection.
	first := runs[0]
	must(db.Model(&lc.Run{}).Where("id=?", first.ID).Updates(map[string]any{"status": "running", "accepted_boot_id": gateway}).Error)
	result := fmt.Sprintf("```workflow-result\n"+`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":{"title":{"value":"AI建议标题","reason":"概括目标"}}}]}`+"\n```", instance, step.ID)
	events := []protocol.RunEvent{{Seq: 1, EventType: protocol.EventLifecycle, Name: protocol.EventRunCompleted, ExecutionBootID: gateway, EmittedAt: protocol.RFC3339Time{Time: time.Now()}, Data: json.RawMessage(`{"final_text":` + fmt.Sprintf("%q", result) + `}`)}}
	_, e = repo.PersistEventBatch(ctx, gateway, first.ID, events)
	must(e)
	must(we.ProjectCompletedRuns(ctx, db))
	var output we.Output
	must(db.Where("step_id=?", step.ID).First(&output).Error)
	if output.AISuggestions["title"].Value != "AI建议标题" || output.DraftValues["title"] == "AI建议标题" {
		t.Fatalf("projection changed draft or missing advice: %+v", output)
	}
	row, e := sc.RequirementsModel.FindOne(ctx, task.RequirementId)
	must(e)
	if row.Title == "AI建议标题" {
		t.Fatal("AI wrote business")
	}
	_, e = call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instance, step.ID, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: output.DraftVersion, Changes: []we.Change{{Op: "ADOPT", Key: "title", ExpectedSuggestionVersion: output.SuggestionVersion - 1}}})
	})
	if e == nil {
		t.Fatal("adopt accepted stale suggestion")
	}
	_, e = call(func(r *we.Runtime) (we.Values, error) {
		return r.Patch(instance, step.ID, we.PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: output.DraftVersion, Changes: []we.Change{{Op: "ADOPT", Key: "title", ExpectedSuggestionVersion: output.SuggestionVersion}}})
	})
	must(e)
	must(db.Where("step_id=?", step.ID).First(&output).Error)
	// Once the first run finished, the second has already started; a third remains queued.
	must(db.Model(&lc.Run{}).Where("id=?", runs[1].ID).Updates(map[string]any{"status": "running", "accepted_boot_id": gateway}).Error)
	rec = request(h.PostMessage, fmt.Sprintf(`{"content":"待执行消息","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":2}`, uuid.NewString()), map[string]string{"conversation_id": conv.ID})
	if rec.Code != 201 {
		t.Fatal("third message", rec.Body.String())
	}
	must(db.Where("conversation_id=?", conv.ID).Order("workflow_request_sequence").Find(&runs).Error)
	_, e = call(func(r *we.Runtime) (we.Values, error) {
		return r.Confirm(instance, step.ID, we.ConfirmRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, DraftVersion: output.DraftVersion})
	})
	must(e)
	row, e = sc.RequirementsModel.FindOne(ctx, task.RequirementId)
	must(e)
	if row.Title != "AI建议标题" {
		t.Fatal("confirmed suggestion did not write business")
	}
	var queued lc.Run
	must(db.Where("id=?", runs[2].ID).First(&queued).Error)
	if queued.Status != lc.RunCancelled {
		t.Fatal("queued run not cancelled")
	}
	// A previously dispatched result can arrive after confirmation, but must never change its facts.
	late := strings.ReplaceAll(result, "AI建议标题", "晚到建议")
	events[0].Data = json.RawMessage(`{"final_text":` + fmt.Sprintf("%q", late) + `}`)
	_, e = repo.PersistEventBatch(ctx, gateway, runs[1].ID, events)
	must(e)
	must(we.ProjectCompletedRuns(ctx, db))
	must(db.Where("step_id=?", step.ID).First(&output).Error)
	if output.AISuggestions["title"].Value != "晚到建议" || output.DraftValues["title"] != "AI建议标题" {
		t.Fatal("late advice overwrote draft")
	}
	var confirmation we.Confirmation
	must(db.Where("step_id=?", step.ID).First(&confirmation).Error)
	if confirmation.ValuesSnapshot["title"] != "AI建议标题" {
		t.Fatal("late advice changed confirmation")
	}
	// An older completed Run recovered later cannot replace a newer result.
	must(db.Model(&lc.Run{}).Where("id=?", first.ID).Update("workflow_projection_status", "PENDING").Error)
	version := output.SuggestionVersion
	must(we.ProjectCompletedRuns(ctx, db))
	must(db.Where("step_id=?", step.ID).First(&output).Error)
	if output.SuggestionVersion != version {
		t.Fatal("projection not idempotent")
	}
	rec = request(h.PostMessage, fmt.Sprintf(`{"content":"已确认后发送","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":2}`, uuid.NewString()), map[string]string{"conversation_id": conv.ID})
	if rec.Code != 409 {
		t.Fatalf("confirmed step send %d", rec.Code)
	}
	exerciseWorkflowCancelRace(t, db, task.Id, instance, step.ID, runs[1].ID)
}

// Exercise the cancellation trigger against a completed result paused after
// reading instance state. A cancellation committed first must prevent projection.
func exerciseWorkflowCancelRace(t *testing.T, db *gorm.DB, task, instance, step, run string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Model(&lc.Run{}).Where("id=?", run).Update("workflow_projection_status", "PENDING").Error)
	must(db.Model(&we.Output{}).Where("step_id=?", step).Updates(map[string]any{"source_request_sequence": 0, "ai_suggestions": "{}"}).Error)
	read := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	callback := "test_pause_workflow_instance_read"
	must(db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "workflow_execution_instances" {
			once.Do(func() {
				close(read)
				select {
				case <-release:
				case <-ctx.Done():
				}
			})
		}
	}))
	defer db.Callback().Query().Remove(callback)
	projected := make(chan error, 1)
	go func() { projected <- we.ProjectCompletedRuns(ctx, db) }()
	select {
	case <-read:
	case <-ctx.Done():
		t.Fatal("projection did not read instance")
	}
	raw, e := db.DB()
	must(e)
	conn, e := raw.Conn(ctx)
	must(e)
	defer conn.Close()
	var pid int
	must(conn.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid))
	cancelled := make(chan error, 1)
	go func() {
		_, e := conn.ExecContext(ctx, "UPDATE work_items SET status='cancelled' WHERE id=$1", task)
		cancelled <- e
	}()
	cancellationFirst := false
	var cancelError error
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
waiting:
	for {
		select {
		case cancelError = <-cancelled:
			cancellationFirst = true
			break waiting
		case <-ticker.C:
			var waits bool
			must(raw.QueryRowContext(ctx, "SELECT COALESCE(wait_event_type='Lock',false) FROM pg_stat_activity WHERE pid=$1", pid).Scan(&waits))
			if waits {
				break waiting
			}
		case <-ctx.Done():
			close(release)
			t.Fatal("no cancellation outcome or lock wait")
		}
	}
	close(release)
	must(<-projected)
	if !cancellationFirst {
		cancelError = <-cancelled
	}
	must(cancelError)
	var result lc.Run
	must(db.Where("id=?", run).First(&result).Error)
	if cancellationFirst && result.WorkflowProjectionStatus != nil && *result.WorkflowProjectionStatus == "SUCCEEDED" {
		t.Fatal("AI projection committed after task cancellation")
	}
	var row we.Instance
	must(db.Where("id=?", instance).First(&row).Error)
	if row.Status != "CANCELLED" || row.CurrentStepID != nil {
		t.Fatalf("cancellation advanced workflow: %+v", row)
	}
	// Reverse order: cancellation already committed before result processing.
	var before, weAfter we.Output
	must(db.Where("step_id=?", step).First(&before).Error)
	must(db.Model(&lc.Run{}).Where("id=?", run).Update("workflow_projection_status", "PENDING").Error)
	must(we.ProjectCompletedRuns(ctx, db))
	must(db.Where("id=?", run).First(&result).Error)
	must(db.Where("step_id=?", step).First(&weAfter).Error)
	if result.WorkflowProjectionStatus == nil || *result.WorkflowProjectionStatus != "STALE" || before.SuggestionVersion != weAfter.SuggestionVersion {
		t.Fatal("cancelled instance accepted a late result")
	}

}
