package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func workflowNodeCategoryJSON(t *testing.T, category any, change func(map[string]any)) string {
	t.Helper()
	return workflowConfigurationJSONWith(t, func(_, node map[string]any) {
		node["nodeCategory"] = category
		node["capabilities"] = map[string]any{"skills": []any{}, "agents": []any{}}
		if category == "REVIEW" {
			node["outputType"] = "FORM"
			node["outputTypes"] = []any{"FORM"}
			node["outputSchema"] = map[string]any{"title": "审查表单", "fields": []any{map[string]any{"key": "summary", "label": "审查说明", "type": "TEXT", "required": false}}}
		}
		if change != nil {
			change(node)
		}
	})
}

func TestWorkflowNodeCategoryAcceptsConfiguredOutputs(t *testing.T) {
	for _, test := range []struct {
		name, category string
		change         func(map[string]any)
	}{
		{"review form", "REVIEW", nil},
		{"review legacy output selector", "REVIEW", func(node map[string]any) { delete(node, "outputTypes") }},
		{"review multiple selector only", "REVIEW", func(node map[string]any) { delete(node, "outputType") }},
		{"review declaration", "REVIEW", func(node map[string]any) {
			node["outputs"] = []any{map[string]any{"id": "review", "type": "FORM", "name": "审查结果", "required": true}}
		}},
		{"execution multiple outputs", "EXECUTION", func(node map[string]any) {
			node["outputTypes"] = []any{"TEXT", "MARKDOWN", "HTML"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graphJSON := workflowNodeCategoryJSON(t, test.category, test.change)
			req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graphJSON), "user-1"), false, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateWorkflowPublishGraph(req.Graph); err != nil {
				t.Fatal(err)
			}
			stored, err := marshalWorkflowGraphForStorage(req.Graph)
			if err != nil {
				t.Fatal(err)
			}
			assertWorkflowConfigurationJSON(t, []byte(graphJSON), stored)
		})
	}
}

func TestWorkflowNodeCategoryRejectsInvalidDraftAndPublication(t *testing.T) {
	for _, test := range []struct {
		name, field string
		category    any
		change      func(map[string]any)
	}{
		{"unknown category", "nodeCategory", "UNKNOWN", nil},
		{"empty category", "nodeCategory", "", nil},
		{"null category", "nodeCategory", nil, nil},
		{"category on condition", "nodeCategory", "REVIEW", func(node map[string]any) { node["type"] = "condition"; delete(node, "capabilities") }},
		{"category on human check", "nodeCategory", "EXECUTION", func(node map[string]any) { node["type"] = "human-check"; delete(node, "capabilities") }},
		{"review no output type", "outputType", "REVIEW", func(node map[string]any) { delete(node, "outputType"); delete(node, "outputTypes") }},
		{"review wrong single type", "outputType", "REVIEW", func(node map[string]any) { node["outputType"] = "TEXT" }},
		{"review wrong legacy type", "outputType", "REVIEW", func(node map[string]any) { delete(node, "outputTypes"); node["outputType"] = "TEXT" }},
		{"review empty selected types", "outputTypes", "REVIEW", func(node map[string]any) { node["outputTypes"] = []any{} }},
		{"review multiple types", "outputTypes", "REVIEW", func(node map[string]any) { node["outputTypes"] = []any{"FORM", "TEXT"} }},
		{"review duplicated form type", "outputTypes", "REVIEW", func(node map[string]any) { node["outputTypes"] = []any{"FORM", "FORM"} }},
		{"review wrong selected type", "outputTypes", "REVIEW", func(node map[string]any) { node["outputTypes"] = []any{"TEXT"} }},
		{"review wrong declaration", "outputs", "REVIEW", func(node map[string]any) {
			node["outputs"] = []any{map[string]any{"id": "text", "type": "TEXT", "name": "报告", "required": true}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graphJSON := workflowNodeCategoryJSON(t, test.category, test.change)
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				t.Run(method+" draft", func(t *testing.T) {
					db, _ := newWorkflowSQLMock(t)
					request := workflowRequest(method, "/api/workflows/workflow-1", workflowConfigurationRequestBody(graphJSON), "user-1")
					response := httptest.NewRecorder()
					if method == http.MethodPost {
						CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
					} else {
						PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(request, map[string]string{"id": "workflow-1"}))
					}
					if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.field) {
						t.Fatalf("expected 400 at %s before any storage access: status=%d body=%s", test.field, response.Code, response.Body.String())
					}
				})
			}
			t.Run("publication", func(t *testing.T) {
				db, mock := newWorkflowSQLMock(t)
				mock.ExpectBegin()
				mock.ExpectQuery(`SELECT .* FROM "workflows" WHERE .*id = \$1.*owner_user_id = \$2.*FOR UPDATE`).
					WithArgs("workflow-1", "user-1", 1).
					WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "graph"}).AddRow("workflow-1", "PERSONAL", "user-1", []byte(graphJSON)))
				mock.ExpectRollback()
				request := pathvar.WithVars(workflowRequest(http.MethodPost, "/api/workflows/workflow-1/publish", `{"bindings":[{"templateId":"template-1","nodeIds":["node-1"]}]}`, "user-1"), map[string]string{"id": "workflow-1"})
				response := httptest.NewRecorder()
				PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.field) {
					t.Fatalf("expected 400 at %s: status=%d body=%s", test.field, response.Code, response.Body.String())
				}
			})
		})
	}
}

func TestWorkflowExecutionNodeCategoryRejectsFormInEveryOutputField(t *testing.T) {
	for _, test := range []struct {
		name, field string
		change      func(map[string]any)
	}{
		{"legacy type", "outputType", func(node map[string]any) {
			node["outputType"] = "FORM"
		}},
		{"legacy type conflicts with summary", "outputType", func(node map[string]any) {
			node["outputType"] = "FORM"
			node["outputTypes"] = []any{"TEXT"}
		}},
		{"type summary", "outputTypes", func(node map[string]any) {
			node["outputTypes"] = []any{"TEXT", "FORM"}
		}},
		{"output declaration", "outputs", func(node map[string]any) {
			node["outputs"] = []any{map[string]any{"id": "review", "type": "FORM", "name": "审查表单", "required": true}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graphJSON := workflowNodeCategoryJSON(t, "EXECUTION", test.change)
			var graph workflowGraphDTO
			if err := json.Unmarshal([]byte(graphJSON), &graph); err != nil {
				t.Fatal(err)
			}
			if err := validateWorkflowNodeCategory(graph.Nodes[0]); err == nil || !strings.Contains(err.Error(), test.field) || !strings.Contains(err.Error(), "execution nodes") {
				t.Fatalf("expected execution category rejection at %s, got %v", test.field, err)
			}
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				t.Run(method+" draft", func(t *testing.T) {
					db, _ := newWorkflowSQLMock(t)
					request := workflowRequest(method, "/api/workflows/workflow-1", workflowConfigurationRequestBody(graphJSON), "user-1")
					response := httptest.NewRecorder()
					if method == http.MethodPost {
						CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
					} else {
						PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(request, map[string]string{"id": "workflow-1"}))
					}
					if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.field) || !strings.Contains(response.Body.String(), "execution nodes") {
						t.Fatalf("expected 400 at %s before storage access: status=%d body=%s", test.field, response.Code, response.Body.String())
					}
				})
			}
			t.Run("publication", func(t *testing.T) {
				response, _ := publishWorkflowConfiguration(t, graph, false)
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.field) || !strings.Contains(response.Body.String(), "execution nodes") {
					t.Fatalf("expected 400 at %s: status=%d body=%s", test.field, response.Code, response.Body.String())
				}
			})
		})
	}
}

func TestWorkflowNodeCategoryCreateGetPutAndPublicationPreserveCategory(t *testing.T) {
	for _, category := range []string{"REVIEW", "EXECUTION"} {
		t.Run(category, func(t *testing.T) {
			graphJSON := workflowNodeCategoryJSON(t, category, nil)
			db, mock := newWorkflowSQLMock(t)
			captured := &workflowConfigurationGraphArgument{expected: []byte(graphJSON)}
			mock.ExpectExec(`INSERT INTO public\.workflows`).WithArgs(sqlmock.AnyArg(), "分层流程", "配置说明", "PERSONAL", "需求设计", "DRAFT", "user-1", captured, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			create := httptest.NewRecorder()
			CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(create, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graphJSON), "user-1"))
			if create.Code != http.StatusCreated {
				t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
			}
			assertWorkflowConfigurationResponse(t, create, []byte(graphJSON))
			rows := func() *sqlmock.Rows {
				return sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "DRAFT", "user-1", captured.stored)
			}
			mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).WithArgs("workflow-1", "user-1", workflowScopeOrganization).WillReturnRows(rows())
			mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
			mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
			get := httptest.NewRecorder()
			GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(get, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
			if get.Code != http.StatusOK {
				t.Fatalf("get status=%d body=%s", get.Code, get.Body.String())
			}
			assertWorkflowConfigurationResponse(t, get, []byte(graphJSON))
			mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", captured, sqlmock.AnyArg(), captured, "workflow-1", "user-1").WillReturnRows(rows())
			put := httptest.NewRecorder()
			PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(put, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(graphJSON), "user-1"), map[string]string{"id": "workflow-1"}))
			if put.Code != http.StatusOK {
				t.Fatalf("put status=%d body=%s", put.Code, put.Body.String())
			}
			assertWorkflowConfigurationResponse(t, put, []byte(graphJSON))
			var graph workflowGraphDTO
			if err := json.Unmarshal([]byte(graphJSON), &graph); err != nil {
				t.Fatal(err)
			}
			response, publication := publishWorkflowConfiguration(t, graph, true)
			if response.Code != http.StatusOK {
				t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
			}
			assertWorkflowConfigurationJSON(t, []byte(graphJSON), publication)
			assertWorkflowConfigurationResponse(t, response, publication)
		})
	}
}

func TestWorkflowNodeCategoryLegacyDataIsNotInferredOrRewritten(t *testing.T) {
	for _, version := range []int{1, 2} {
		graphJSON := workflowNodeCategoryJSON(t, "REVIEW", func(node map[string]any) { delete(node, "nodeCategory") })
		var document map[string]any
		if err := json.Unmarshal([]byte(graphJSON), &document); err != nil {
			t.Fatal(err)
		}
		if version == 1 {
			document["schemaVersion"] = 1
			node := document["nodes"].([]any)[0].(map[string]any)
			delete(node, "capabilities")
			node["instruction"] = "原有指令"
		}
		raw, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(string(raw)), "user-1"), false, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateWorkflowPublishGraph(req.Graph); err != nil {
			t.Fatal(err)
		}
		stored, err := marshalWorkflowGraphForStorage(req.Graph)
		if err != nil {
			t.Fatal(err)
		}
		assertWorkflowConfigurationJSON(t, raw, stored)
		if strings.Contains(string(stored), "nodeCategory") {
			t.Fatalf("legacy form output must not infer or persist a category: %s", stored)
		}
		response, publication := publishWorkflowConfiguration(t, req.Graph, true)
		if response.Code != http.StatusOK {
			t.Fatalf("legacy form publication status=%d body=%s", response.Code, response.Body.String())
		}
		assertWorkflowConfigurationJSON(t, raw, publication)
		assertWorkflowConfigurationResponse(t, response, publication)
	}
}
