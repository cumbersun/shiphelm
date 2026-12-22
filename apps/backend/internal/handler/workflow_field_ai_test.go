package handler

import (
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type workflowFieldAIGraphArgument struct {
	stored []byte
}

func (argument *workflowFieldAIGraphArgument) Match(value driver.Value) bool {
	switch raw := value.(type) {
	case string:
		argument.stored = []byte(raw)
	case []byte:
		argument.stored = append([]byte(nil), raw...)
	default:
		return false
	}
	return json.Valid(argument.stored)
}

func workflowFieldAIGraph(t *testing.T, mode string) map[string]any {
	t.Helper()
	var graph workflowGraphDTO
	switch mode {
	case "SCENARIO_FIELDS":
		graph = abeeTestGraph(t)
	case "ENTITY_FIELDS":
		graph = workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "form", Type: "agent", Name: "字段表单", OutputType: "FORM", OutputSchema: &workflowOutputSchemaDTO{
			Title: "字段表单", Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", AISuggestions: true,
			Fields: []workflowFormFieldDTO{{Key: "priority"}, {Key: "title"}, {Key: "description"}},
		}}}, Edges: []workflowEdgeDTO{}}
	case "LEGACY_FORM":
		graph = workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "form", Type: "agent", Name: "历史表单", OutputType: "FORM", OutputSchema: &workflowOutputSchemaDTO{
			Title: "历史表单", Fields: []workflowFormFieldDTO{{Key: "summary", Label: "摘要", Type: "TEXT"}, {Key: "detail", Label: "详情", Type: "TEXTAREA"}},
		}}}, Edges: []workflowEdgeDTO{}}
	default:
		t.Fatal("unknown test mode")
	}
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	fields := workflowFieldAIFields(result)
	fields[0].(map[string]any)["aiSuggestions"] = true
	fields[1].(map[string]any)["aiSuggestions"] = false
	if mode == "SCENARIO_FIELDS" {
		nodes := result["nodes"].([]any)
		nodes[0].(map[string]any)["outputSchema"].(map[string]any)["aiSuggestions"] = false
		fields[1].(map[string]any)["aiReview"] = true
		fields[4].(map[string]any)["aiSuggestions"] = false
	}
	if mode != "LEGACY_FORM" {
		fields[0].(map[string]any)["aiReview"] = false
		fields[0].(map[string]any)["label"] = "伪造字段名称"
		fields[0].(map[string]any)["targetField"] = "status"
		fields[0].(map[string]any)["options"] = []any{"INVALID"}
	}
	return result
}

func workflowFieldAIFields(graph map[string]any) []any {
	nodes := graph["nodes"].([]any)
	return nodes[0].(map[string]any)["outputSchema"].(map[string]any)["fields"].([]any)
}

func TestWorkflowFieldAISuggestionsSaveAndGetContract(t *testing.T) {
	for _, mode := range []string{"SCENARIO_FIELDS", "ENTITY_FIELDS", "LEGACY_FORM"} {
		t.Run(mode, func(t *testing.T) {
			db, mock := newWorkflowSQLMock(t)
			argument := &workflowFieldAIGraphArgument{}
			graph := workflowFieldAIGraph(t, mode)
			body, err := json.Marshal(map[string]any{"name": "字段开关", "scopeType": "PERSONAL", "scene": "需求设计", "graph": graph})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 10, 13, 8, 0, 0, 0, time.UTC)
			mock.ExpectQuery(`(?s)UPDATE public\.workflows SET .* RETURNING \*`).
				WithArgs("字段开关", "", "PERSONAL", "需求设计", argument, sqlmock.AnyArg(), argument, "workflow-ai", "user-1").
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
					AddRow("workflow-ai", "字段开关", "PERSONAL", "需求设计", "DRAFT", "user-1", []byte(`{"nodes":[],"edges":[]}`), now, now))
			request := pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-ai", string(body), "user-1"), map[string]string{"id": "workflow-ai"})
			recorder := httptest.NewRecorder()
			PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Fatalf("save status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			var stored map[string]any
			if err := json.Unmarshal(argument.stored, &stored); err != nil {
				t.Fatal(err)
			}
			fields := workflowFieldAIFields(stored)
			if fields[0].(map[string]any)["aiSuggestions"] != true || fields[1].(map[string]any)["aiSuggestions"] != false {
				t.Fatalf("explicit booleans were lost in persisted JSON: %s", argument.stored)
			}
			if mode != "LEGACY_FORM" {
				for index, value := range fields {
					field := value.(map[string]any)
					wantLength := 1
					if index < 2 || (mode == "SCENARIO_FIELDS" && index == 4) {
						wantLength = 2
					}
					if len(field) != wantLength || field["key"] == "" {
						t.Fatalf("bound storage retained metadata or added flags to legacy references: %+v", field)
					}
				}
			}
			mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1`).
				WithArgs("workflow-ai", "user-1", workflowScopeOrganization).
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
					AddRow("workflow-ai", "字段开关", "PERSONAL", "需求设计", "DRAFT", "user-1", argument.stored, now, now))
			mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
				WithArgs("workflow-ai").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
			mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
				WithArgs("workflow-ai").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
			get := pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-ai", "", "user-1"), map[string]string{"id": "workflow-ai"})
			response := httptest.NewRecorder()
			GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, get)
			if response.Code != http.StatusOK {
				t.Fatalf("GET status=%d body=%s", response.Code, response.Body.String())
			}
			var envelope struct {
				Data struct {
					Graph map[string]any `json:"graph"`
				} `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			actual := workflowFieldAIFields(envelope.Data.Graph)
			if actual[0].(map[string]any)["aiSuggestions"] != true || actual[1].(map[string]any)["aiSuggestions"] != false {
				t.Fatalf("GET lost explicit booleans: %s", response.Body.String())
			}
			if mode != "LEGACY_FORM" && (actual[0].(map[string]any)["label"] == "伪造字段名称" || actual[0].(map[string]any)["targetField"] == "status") {
				t.Fatal("read-only catalog metadata became client-controlled")
			}
			if mode == "SCENARIO_FIELDS" {
				if actual[0].(map[string]any)["aiReview"] != true || actual[1].(map[string]any)["aiReview"] != false {
					t.Fatal("scenario catalog AI capability changed")
				}
				if _, ok := actual[2].(map[string]any)["aiSuggestions"]; ok {
					t.Fatal("omitted field configuration was synthesized during read")
				}
				if actual[4].(map[string]any)["aiSuggestions"] != false {
					t.Fatal("AI-capable field lost its explicit disabled configuration")
				}
			} else if mode == "ENTITY_FIELDS" {
				if _, ok := actual[0].(map[string]any)["aiReview"]; ok {
					t.Fatal("entity catalog retained forged AI capability")
				}
				if _, ok := actual[2].(map[string]any)["aiSuggestions"]; ok {
					t.Fatal("legacy global configuration was converted into a field setting")
				}
				nodes := envelope.Data.Graph["nodes"].([]any)
				if nodes[0].(map[string]any)["outputSchema"].(map[string]any)["aiSuggestions"] != true {
					t.Fatal("legacy global configuration was lost")
				}
			}
		})
	}
}

func TestWorkflowFieldAISuggestionsRejectUnsupportedScenarioCapability(t *testing.T) {
	graph := workflowFieldAIGraph(t, "SCENARIO_FIELDS")
	field := workflowFieldAIFields(graph)[1].(map[string]any)
	field["aiReview"] = true
	field["aiSuggestions"] = true
	body, _ := json.Marshal(map[string]any{"name": "非法开关", "scopeType": "PERSONAL", "scene": "需求设计", "graph": graph})
	db, _ := newWorkflowSQLMock(t)
	response := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-ai", string(body), "user-1"), map[string]string{"id": "workflow-ai"}))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "does not support AI suggestions") {
		t.Fatalf("unsupported field accepted or rejected for wrong reason: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestWorkflowFieldAISuggestionsRejectNonBoolean(t *testing.T) {
	for _, value := range []any{"true", float64(1), []any{}, map[string]any{"enabled": true}} {
		t.Run(reflect.TypeOf(value).String(), func(t *testing.T) {
			graph := workflowFieldAIGraph(t, "ENTITY_FIELDS")
			workflowFieldAIFields(graph)[0].(map[string]any)["aiSuggestions"] = value
			body, _ := json.Marshal(map[string]any{"name": "非法类型", "scopeType": "PERSONAL", "scene": "需求设计", "graph": graph})
			db, _ := newWorkflowSQLMock(t)
			response := httptest.NewRecorder()
			PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-ai", string(body), "user-1"), map[string]string{"id": "workflow-ai"}))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("non-boolean flag accepted: %d %s", response.Code, response.Body.String())
			}
		})
	}
}
