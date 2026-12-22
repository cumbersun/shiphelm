package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/platformws"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func exerciseWorkflowDocuments(t *testing.T, ctx context.Context, sc *svc.ServiceContext, db *gorm.DB, originalTask, user string, materialsMode ...bool) {
	t.Helper()
	local := len(materialsMode) > 0 && materialsMode[0]
	human := len(materialsMode) > 1 && materialsMode[1]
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
	pub, workflow := uuid.NewString(), uuid.NewString()
	graph := `{"nodes":[{"id":"a","type":"agent","instruction":"为 {{requirement.title}} 生成资料","outputs":[{"id":"prd","type":"MARKDOWN","name":"方案","required":true,"instructions":"编写可执行方案"},{"id":"unused","type":"TEXT","name":"补充"}]},{"id":"b","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title","aiSuggestions":true}]}}],"edges":[{"source":"a","target":"b"}]}`

	if human {
		var configured map[string]any
		must(json.Unmarshal([]byte(graph), &configured))
		configured["nodes"].([]any)[1] = map[string]any{"id": "b", "type": "human-check", "name": "人工检查", "checkInstruction": "核对 {{requirement.title}} 并审阅文件", "reviewer": "CURRENT_OWNER", "outputType": "TEXT"}
		raw, e := json.Marshal(configured)
		must(e)
		graph = string(raw)
	}
	if local {
		graph = strings.ReplaceAll(graph, `"type":"MARKDOWN"`, `"type":"MARKDOWN","delivery":"MATERIALS"`)
	}
	must(db.Exec("INSERT INTO workflows(id) VALUES (?)", workflow).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, workflow, graph).Error)
	must(db.Exec("UPDATE work_items SET workflow_publication_id=? WHERE id=?", pub, task.Id).Error)
	call := func(fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
		return logic.NewLifecycleAPILogic(ctx, sc).WorkflowExecution(task.Id, "", true, fn)
	}
	created, e := call(func(rt *we.Runtime) (we.Values, error) { return rt.Create(uuid.NewString()) })
	must(e)
	instance := created["instanceId"].(string)
	var steps []we.Step
	must(db.Where("instance_id=?", instance).Order("step_order").Find(&steps).Error)
	h := NewExecutionHandler(lc.NewRepository(db))
	h.workflowSC = sc
	send := func(step string, version int64) lc.Run {
		t.Helper()
		body := fmt.Sprintf(`{"workflow_step_id":%q,"work_item_id":%q,"provider":"codex","workspace_ref":"workspace-docs","initial_content":"执行当前步骤","client_request_id":%q,"expected_workflow_input_revision":1,"expected_workflow_step_version":%d}`, step, task.Id, uuid.NewString(), version)
		rec := httptest.NewRecorder()
		h.CreateConversation(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)).WithContext(ctx))
		if rec.Code != 201 {
			t.Fatalf("send %d %s", rec.Code, rec.Body.String())
		}
		var response struct {
			Data lc.Conversation `json:"data"`
		}
		must(json.Unmarshal(rec.Body.Bytes(), &response))
		var run lc.Run
		must(db.Where("conversation_id=?", response.Data.ID).First(&run).Error)
		return run
	}
	run := send(steps[0].ID, 1)
	if !strings.Contains(run.PromptSnapshot, "编写可执行方案") || !strings.Contains(run.PromptSnapshot, `"type":"MARKDOWN"`) {
		t.Fatal("document instructions absent")
	}
	body := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"MARKDOWN","content":"选择的正文ONLY_SELECTED"},{"outputId":"unused","type":"TEXT","content":"未选择ONLY_UNSELECTED"}]}`, instance, steps[0].ID) + "\n```"
	if local {
		body = "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":%q,"stepId":%q,"inputRevision":1,"outputs":[{"outputId":"prd","type":"MARKDOWN","materials":[{"title":"方案","localFileRef":{"relativePath":"docs/ONLY_SELECTED.md","evidence":{"kind":"reply_link"}}}]}]}`, instance, steps[0].ID) + "\n```"
	}
	must(db.Model(&lc.Run{}).Where("id=?", run.ID).Updates(map[string]any{"status": "completed", "final_text": body, "workflow_projection_status": "PENDING"}).Error)
	must(we.ProjectCompletedRuns(ctx, db))
	var outputs []we.Output
	must(db.Where("step_id=?", steps[0].ID).Find(&outputs).Error)
	var output we.Output
	versions := map[string]int64{}
	for _, o := range outputs {
		versions[o.ID] = o.MaterialVersion
		if o.OutputID == "prd" {
			output = o
		}
	}
	if len(output.Materials) != 1 {
		t.Fatal("missing documents", outputs)
	}
	request := func(action string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(data))).WithContext(ctx)
		req = pathvar.WithVars(req, map[string]string{"id": instance, "stepId": steps[0].ID})
		rec := httptest.NewRecorder()
		WorkflowExecutionHandler(sc, action)(rec, req)
		return rec
	}
	if local {
		register := we.RegisterDocumentRequest{MaterialRef: output.Materials[0].MaterialRef, ExpectedInputRevision: 1, Root: "/tmp/workflow-doc-test"}
		pending := request("document-select", we.SelectDocumentRequest{ExpectedInputRevision: 1, ExpectedMaterialVersion: output.MaterialVersion, OutputRecordID: output.ID, MaterialID: output.Materials[0].MaterialID, Selected: true})
		if pending.Code != 422 {
			t.Fatal("pending file adopted", pending.Body.String())
		}
		// The platform registers the projected file without rewriting the
		// immutable Run or asking the user for a Markdown-link prompt.
		registered := request("document-register", register)
		if registered.Code != 200 {
			t.Fatalf("register %d %s", registered.Code, registered.Body.String())
		}
		replay := request("document-register", register)
		if replay.Code != 200 {
			t.Fatal(replay.Body.String())
		}
		must(db.Where("id=?", output.ID).First(&output).Error)
		if output.MaterialVersion != 3 || output.Materials[0].ArtifactID == "" || output.Materials[0].FilePath != "/tmp/workflow-doc-test/docs/ONLY_SELECTED.md" {
			t.Fatal("invalid file identity", output)
		}
		versions[output.ID] = output.MaterialVersion
		var count int64
		must(db.Table("local_conversation_artifacts").Where("work_item_id=?", task.Id).Count(&count).Error)
		if count != 1 {
			t.Fatal("duplicate artifact", count)
		}
	}
	rec := request("document-select", we.SelectDocumentRequest{ExpectedInputRevision: 1, ExpectedMaterialVersion: output.MaterialVersion, OutputRecordID: output.ID, MaterialID: output.Materials[0].MaterialID, Selected: true})
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	versions[output.ID]++
	confirm := we.ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInstanceVersion: 1, ExpectedStepVersion: 2, ExpectedInputRevision: 1, MaterialVersions: versions}
	rec = request("document-confirm", confirm)
	if rec.Code != 200 {
		t.Fatalf("confirm %d %s", rec.Code, rec.Body.String())
	}
	replay := request("document-confirm", confirm)
	if replay.Code != 200 {
		t.Fatal(replay.Body.String())
	}
	next := send(steps[1].ID, 2)
	h.materialsLoader = func(*http.Request, string, string, string) ([]lc.Material, error) { return nil, nil }
	if err := h.validateDispatchMaterials(ctx, user, next.ConversationID, []string{output.Materials[0].MaterialID}); err != nil {
		t.Fatalf("adopted workflow document rejected at dispatch: %v", err)
	}
	_, err := call(func(rt *we.Runtime) (we.Values, error) {
		_, e := rt.DocumentContent(instance, steps[1].ID, output.Materials[0].MaterialRef)
		return nil, e
	})
	if err != nil {
		t.Fatalf("upstream preview failed: %v", err)
	}

	if !strings.Contains(next.PromptSnapshot, "ONLY_SELECTED") || strings.Contains(next.PromptSnapshot, "ONLY_UNSELECTED") || (!human && !strings.Contains(next.PromptSnapshot, `"type":"FORM"`)) {
		t.Fatal("wrong downstream context", next.PromptSnapshot)
	}

	if err := h.validateDispatchMaterials(ctx, user, next.ConversationID, []string{uuid.NewString()}); err == nil {
		t.Fatal("unselected document accepted at dispatch")
	}
	if err := h.validateDispatchMaterials(ctx, uuid.NewString(), next.ConversationID, []string{output.Materials[0].MaterialID}); err == nil {
		t.Fatal("other user's document accepted")
	}
	_, err = call(func(rt *we.Runtime) (we.Values, error) {
		ref := output.Materials[0].MaterialRef
		ref.ContentVersion = "wrong-version"
		_, e := rt.DocumentContent(instance, steps[1].ID, ref)
		return nil, e
	})
	if err == nil {
		t.Fatal("unfrozen document version preview allowed")
	}
	if local && (!strings.Contains(next.PromptSnapshot, "/tmp/workflow-doc-test/docs/ONLY_SELECTED.md") || !strings.Contains(next.PromptSnapshot, "文件读取能力")) {
		t.Fatal("file reference missing", next.PromptSnapshot)
	}
	if local {
		_, e = call(func(rt *we.Runtime) (we.Values, error) {
			m := output.Materials[0]
			m.GatewayID = uuid.NewString()
			return nil, rt.CheckDocumentGateway(steps[1].ID, m)
		})
		if e == nil {
			t.Fatal("cross-device document allowed")
		}
		rejected := request("document-register", we.RegisterDocumentRequest{MaterialRef: output.Materials[0].MaterialRef, ExpectedInputRevision: 1, Root: "/tmp/workflow-doc-test"})
		if rejected.Code != 409 {
			t.Fatal("confirmed step mutated", rejected.Body.String())
		}
	}
	var nextStep we.Step
	must(db.Where("id=?", steps[1].ID).First(&nextStep).Error)
	if len(nextStep.InputSnapshot.UpstreamMaterials) != 1 {
		t.Fatal("selection not frozen")
	}
	if human {
		if !strings.Contains(next.PromptSnapshot, "人工检查说明") || strings.Contains(next.PromptSnapshot, "```workflow-result") || strings.Contains(next.PromptSnapshot, "{{requirement.title}}") {
			t.Fatal("human prompt contract wrong", next.PromptSnapshot)
		}
		// Changing selection after enqueue must not invalidate that Run's frozen prompt.
		_, e = call(func(rt *we.Runtime) (we.Values, error) {
			return rt.SelectReviewDocuments(instance, steps[1].ID, we.ReviewSelectionRequest{ExpectedInputRevision: 1, ExpectedStepVersion: nextStep.StateVersion, Materials: []we.MaterialRef{}})
		})
		must(e)
	}

	// Exercise the real queue boundary with the same validator registered by routes.
	dispatcher := platformws.NewSQLBackend(db, &gatewaydevice.Service{}, lc.NewRepository(db))
	dispatcher.SetMaterialValidator(h.validateDispatchMaterials)
	dispatches, err := dispatcher.ClaimDispatches(ctx, *next.GatewayID, 20)
	must(err)
	found := false
	for _, dispatch := range dispatches {
		if dispatch.RunID == next.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("adopted upstream document did not reach gateway dispatch")
	}

	if human {
		var current we.Step
		must(db.Where("id=?", steps[1].ID).First(&current).Error)
		data, _ := json.Marshal(we.ConfirmDocumentsRequest{IdempotencyKey: uuid.NewString(), ExpectedInputRevision: 1, ExpectedStepVersion: current.StateVersion, ExpectedInstanceVersion: 2})
		req := pathvar.WithVars(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(data))).WithContext(ctx), map[string]string{"id": instance, "stepId": steps[1].ID})
		rec := httptest.NewRecorder()
		WorkflowExecutionHandler(sc, "document-confirm")(rec, req)
		if rec.Code != 200 {
			t.Fatal("human completion failed", rec.Code, rec.Body.String())
		}
		completed, e := sc.WorkItemsModel.FindOne(ctx, task.Id)
		must(e)
		if completed.Status != "completed" {
			t.Fatal("task not completed", completed.Status)
		}
		var persisted lc.Run
		must(db.Where("id=?", next.ID).First(&persisted).Error)
		if persisted.Status != "dispatched" {
			t.Fatal("already dispatched run was cancelled")
		}
		must(db.Model(&lc.Run{}).Where("id=?", next.ID).Updates(map[string]any{"status": "completed", "final_text": "已审阅", "workflow_projection_status": "PENDING"}).Error)
		must(we.ProjectCompletedRuns(ctx, db))
		must(db.Where("id=?", next.ID).First(&persisted).Error)
		if persisted.WorkflowProjectionStatus == nil || *persisted.WorkflowProjectionStatus != "NO_OUTPUT" {
			t.Fatal("human chat requires output protocol", persisted.WorkflowProjectionStatus)
		}
	}

}
