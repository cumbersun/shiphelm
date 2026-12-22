package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/workflowoutput"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// This is an ordinary V2 review node, not the five-step Abee template. Only
// persistence is mocked; no execution, collaboration confirmation or Mongo
// service is needed to configure and publish the six-field scenario form.
func TestWorkflowCollaborationScenarioReviewFormConfigurationLifecycle(t *testing.T) {
	assertWorkflowCollaborationScenarioReviewFormConfigurationLifecycle(t)
}

func assertWorkflowCollaborationScenarioReviewFormConfigurationLifecycle(t *testing.T) {
	t.Helper()
	schema, err := scenarioProfile("ABEE_COLLABORATION")
	if err != nil {
		t.Fatal(err)
	}
	schema.Title = "角色协同确认"
	schema.Description = "配置六项协同信息，保留原业务确认流程。"
	originalFields := append([]workflowFormFieldDTO(nil), schema.Fields...)
	schema.Fields = nil
	for index, source := range []int{5, 0, 1, 4, 3, 2} {
		field := originalFields[source]
		enabled := index%2 == 1
		field.AISuggestions = &enabled
		schema.Fields = append(schema.Fields, field)
	}
	graph := workflowGraphDTO{
		SchemaVersion: 2,
		Nodes: []workflowNodeDTO{{
			ID: "collaboration", Type: "agent", NodeCategory: workflowNodeCategoryReview, Name: "角色协同审查",
			Capabilities: &workflowNodeCapabilitiesDTO{Skills: []workflowSkillBindingDTO{}, Agents: []workflowAgentConfigurationDTO{}},
			InputMapping: "需求上下文 → input",
			OutputType:   "FORM", OutputTypes: []string{"FORM"}, OutputName: "协同确认表单", OutputSchema: schema,
			Outputs: []workflowoutput.Declaration{{ID: "form", Type: "FORM", Name: "协同确认表单", Required: true}},
		}},
		Edges: []workflowEdgeDTO{},
	}
	graphJSON, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	db, mock := newWorkflowSQLMock(t)
	captured := &workflowFieldAIGraphArgument{}
	mock.ExpectExec(`INSERT INTO public\.workflows`).
		WithArgs(sqlmock.AnyArg(), "分层流程", "配置说明", "PERSONAL", "需求设计", "DRAFT", "user-1", captured, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	create := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(create, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(string(graphJSON)), "user-1"))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	assertWorkflowConfigurationResponse(t, create, graphJSON)
	assertWorkflowCollaborationStoredReferences(t, captured.stored, graph)

	rows := func(raw []byte) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).
			AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "DRAFT", "user-1", raw)
	}
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).WithArgs("workflow-1", "user-1", workflowScopeOrganization).WillReturnRows(rows(captured.stored))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	get := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(get, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
	if get.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", get.Code, get.Body.String())
	}
	assertWorkflowConfigurationResponse(t, get, graphJSON)

	// Reordering and disabling AI must update configuration without reducing the
	// required profile, and must survive the subsequent publication snapshot.
	schema.Fields[0], schema.Fields[1] = schema.Fields[1], schema.Fields[0]
	disabled := false
	schema.Fields[0].AISuggestions = &disabled
	updatedJSON, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	var storedDocument map[string]any
	if err := json.Unmarshal(captured.stored, &storedDocument); err != nil {
		t.Fatal(err)
	}
	storedFields := workflowFieldAIFields(storedDocument)
	storedFields[0], storedFields[1] = storedFields[1], storedFields[0]
	storedFields[0].(map[string]any)["aiSuggestions"] = false
	updatedReferences, err := json.Marshal(storedDocument)
	if err != nil {
		t.Fatal(err)
	}
	updated := &workflowFieldAIGraphArgument{}
	mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).
		WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", updated, sqlmock.AnyArg(), updated, "workflow-1", "user-1").WillReturnRows(rows(updatedReferences))
	put := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(put, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(string(updatedJSON)), "user-1"), map[string]string{"id": "workflow-1"}))
	if put.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", put.Code, put.Body.String())
	}
	assertWorkflowConfigurationJSON(t, updatedReferences, updated.stored)
	assertWorkflowCollaborationStoredReferences(t, updated.stored, graph)
	assertWorkflowConfigurationResponse(t, put, updatedJSON)

	var saved workflowGraphDTO
	if err := json.Unmarshal(updated.stored, &saved); err != nil {
		t.Fatal(err)
	}
	publish, publication := publishWorkflowConfiguration(t, saved, true)
	if publish.Code != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", publish.Code, publish.Body.String())
	}
	assertWorkflowConfigurationJSON(t, updatedReferences, publication)
	assertWorkflowCollaborationStoredReferences(t, publication, graph)
	assertWorkflowConfigurationResponse(t, publish, updatedJSON)
}

func assertWorkflowCollaborationStoredReferences(t *testing.T, raw []byte, want workflowGraphDTO) {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	fields := workflowFieldAIFields(document)
	if len(fields) != 6 {
		t.Fatalf("collaboration profile lost fields: %s", raw)
	}
	for index, value := range fields {
		field := value.(map[string]any)
		expected := want.Nodes[0].OutputSchema.Fields[index]
		if len(field) != 2 || field["key"] != expected.Key || field["aiSuggestions"] != *expected.AISuggestions {
			t.Fatalf("field %d lost its order/AI setting or persisted authoritative metadata: %s", index, raw)
		}
	}
}
