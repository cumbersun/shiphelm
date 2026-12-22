package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func workflowFileLinkOutputsJSON(t *testing.T, change func(map[string]any)) string {
	t.Helper()
	return workflowNodeCategoryJSON(t, "EXECUTION", func(node map[string]any) {
		node["outputType"] = "FILE"
		node["outputTypes"] = []any{"FILE", "LINK"}
		node["outputs"] = []any{
			map[string]any{"id": "document", "type": "FILE", "delivery": "MATERIALS", "name": "需求说明", "required": true, "instructions": "整理需求文档", "fileConfig": map[string]any{"format": "DOCX", "fileNameRule": "需求说明_{需求编号}.docx"}},
			map[string]any{"id": "preview", "type": "LINK", "name": "原型地址", "required": false, "instructions": "提供可访问的预览地址", "linkConfig": map[string]any{"purpose": "在线原型", "addressRule": "指向本需求的原型"}},
		}
		if change != nil {
			change(node)
		}
	})
}

// SQLMock isolates persistence only. The production decoder, validation,
// graph serializer and HTTP responses must preserve every new config field.
func TestWorkflowFileLinkCreateReadUpdateAndPublishPreserveConfiguration(t *testing.T) {
	graphJSON := workflowFileLinkOutputsJSON(t, nil)
	db, mock := newWorkflowSQLMock(t)
	captured := &workflowConfigurationGraphArgument{expected: []byte(graphJSON)}
	mock.ExpectExec(`INSERT INTO public\.workflows`).
		WithArgs(sqlmock.AnyArg(), "分层流程", "配置说明", "PERSONAL", "需求设计", "DRAFT", "user-1", captured, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	create := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(create, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graphJSON), "user-1"))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	assertWorkflowConfigurationResponse(t, create, []byte(graphJSON))
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).
			AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "DRAFT", "user-1", captured.stored)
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
	updatedJSON := workflowFileLinkOutputsJSON(t, func(node map[string]any) {
		outputs := node["outputs"].([]any)
		outputs[0].(map[string]any)["fileConfig"] = map[string]any{"format": "PDF", "fileNameRule": "最终说明_{需求编号}.pdf"}
		outputs[1].(map[string]any)["linkConfig"] = map[string]any{"purpose": "交付预览", "addressRule": "[保留文本规则，不编译"}
	})
	updated := &workflowConfigurationGraphArgument{expected: []byte(updatedJSON)}
	mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).
		WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", updated, sqlmock.AnyArg(), updated, "workflow-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "DRAFT", "user-1", []byte(updatedJSON)))
	put := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(put, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(updatedJSON), "user-1"), map[string]string{"id": "workflow-1"}))
	if put.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", put.Code, put.Body.String())
	}
	assertWorkflowConfigurationJSON(t, []byte(updatedJSON), updated.stored)
	assertWorkflowConfigurationResponse(t, put, []byte(updatedJSON))
	var graph workflowGraphDTO
	if err := json.Unmarshal(updated.stored, &graph); err != nil {
		t.Fatal(err)
	}
	response, publication := publishWorkflowConfiguration(t, graph, true)
	if response.Code != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
	}
	assertWorkflowConfigurationJSON(t, []byte(updatedJSON), publication)
	assertWorkflowConfigurationResponse(t, response, publication)
}

func TestWorkflowFileLinkDefaultConfigurationCanSaveAndPublish(t *testing.T) {
	graphJSON := workflowFileLinkOutputsJSON(t, func(node map[string]any) {
		for _, output := range node["outputs"].([]any) {
			delete(output.(map[string]any), "fileConfig")
			delete(output.(map[string]any), "linkConfig")
		}
	})
	req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graphJSON), "user-1"), false, true)
	if err != nil {
		t.Fatal(err)
	}
	response, _ := publishWorkflowConfiguration(t, req.Graph, true)
	if response.Code != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestWorkflowFileLinkRejectsInvalidDraftAndPublish(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"empty format", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = map[string]any{"format": ""}
		}},
		{"unknown format", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = map[string]any{"format": "EXE"}
		}},
		{"wrong file config", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["fileConfig"] = map[string]any{}
		}},
		{"wrong link config", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["linkConfig"] = map[string]any{}
		}},
		{"review file", func(node map[string]any) { node["nodeCategory"] = "REVIEW" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			graphJSON := workflowFileLinkOutputsJSON(t, test.change)
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				db, _ := newWorkflowSQLMock(t)
				request := workflowRequest(method, "/api/workflows/workflow-1", workflowConfigurationRequestBody(graphJSON), "user-1")
				response := httptest.NewRecorder()
				if method == http.MethodPost {
					CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
				} else {
					PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(request, map[string]string{"id": "workflow-1"}))
				}
				if response.Code != http.StatusBadRequest {
					t.Fatalf("%s status=%d body=%s", method, response.Code, response.Body.String())
				}
			}
			var graph workflowGraphDTO
			if err := json.Unmarshal([]byte(graphJSON), &graph); err != nil {
				t.Fatal(err)
			}
			response, _ := publishWorkflowConfiguration(t, graph, false)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

func TestWorkflowFileLinkPreviewHTTPIsStructuralAndPreservesReferences(t *testing.T) {
	for _, test := range []struct{ kind, config, payload string }{
		{"FILE", `,"fileConfig":{"format":"PDF","fileNameRule":"[text only"}`, `"file":{"fileId":"file-1","name":"需求说明.pdf"}`},
		{"LINK", `,"linkConfig":{"purpose":"原型","addressRule":"[text only"}`, `"url":"https://example.invalid/prd"`},
	} {
		payload := `{"node":{"id":"a","type":"agent","outputType":"` + test.kind + `","outputs":[{"id":"result","type":"` + test.kind + `","name":"交付物","required":true` + test.config + `}]},"results":[{"outputId":"result","type":"` + test.kind + `",` + test.payload + `}]}`
		r := httptest.NewRequest(http.MethodPost, "/api/workflows/output-contract:validate", strings.NewReader(payload)).WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "u"))
		w := httptest.NewRecorder()
		ValidateWorkflowOutputResultsHandler()(w, r)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"validationScope":"OUTPUT_STRUCTURE"`) || !strings.Contains(w.Body.String(), `"businessWritesApplied":false`) || !strings.Contains(w.Body.String(), `"stepGateEvaluated":false`) {
			t.Fatalf("%s status=%d body=%s", test.kind, w.Code, w.Body.String())
		}
		for _, result := range []string{strings.Replace(payload, test.payload, `"content":"invalid"`, 1), strings.Replace(payload, test.payload, test.payload+`,"content":"mixed"`, 1)} {
			r := httptest.NewRequest(http.MethodPost, "/api/workflows/output-contract:validate", strings.NewReader(result)).WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "u"))
			w := httptest.NewRecorder()
			ValidateWorkflowOutputResultsHandler()(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("%s invalid status=%d body=%s", test.kind, w.Code, w.Body.String())
			}
		}
	}
}

func TestWorkflowFileLinkRejectsMalformedConfigurationHTTP(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"null file config", func(node map[string]any) { node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = nil }},
		{"file config array", func(node map[string]any) { node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = []any{} }},
		{"null format", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = map[string]any{"format": nil}
		}},
		{"numeric format", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = map[string]any{"format": 12}
		}},
		{"null name rule", func(node map[string]any) {
			node["outputs"].([]any)[0].(map[string]any)["fileConfig"] = map[string]any{"fileNameRule": nil}
		}},
		{"null link config", func(node map[string]any) { node["outputs"].([]any)[1].(map[string]any)["linkConfig"] = nil }},
		{"link config scalar", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["linkConfig"] = "https://example.com"
		}},
		{"null link purpose", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["linkConfig"] = map[string]any{"purpose": nil}
		}},
		{"null address rule", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["linkConfig"] = map[string]any{"addressRule": nil}
		}},
		{"numeric address rule", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["linkConfig"] = map[string]any{"addressRule": 12}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graphJSON := workflowFileLinkOutputsJSON(t, test.change)
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				db, _ := newWorkflowSQLMock(t)
				request := workflowRequest(method, "/api/workflows/workflow-1", workflowConfigurationRequestBody(graphJSON), "user-1")
				response := httptest.NewRecorder()
				if method == http.MethodPost {
					CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
				} else {
					PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(request, map[string]string{"id": "workflow-1"}))
				}
				if response.Code != http.StatusBadRequest {
					t.Fatalf("%s status=%d body=%s", method, response.Code, response.Body.String())
				}
			}
			db, mock := newWorkflowSQLMock(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .* FROM "workflows" WHERE .*id = \$1.*owner_user_id = \$2.*FOR UPDATE`).
				WithArgs("workflow-1", "user-1", 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "graph"}).AddRow("workflow-1", "PERSONAL", "user-1", []byte(graphJSON)))
			mock.ExpectRollback()
			request := pathvar.WithVars(workflowRequest(http.MethodPost, "/api/workflows/workflow-1/publish", `{"bindings":[{"templateId":"template-1","nodeIds":["node-1"]}]}`, "user-1"), map[string]string{"id": "workflow-1"})
			response := httptest.NewRecorder()
			PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("publish status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
