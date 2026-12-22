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

func workflowOutputRowsJSON(t *testing.T, change func(map[string]any)) string {
	t.Helper()
	return workflowNodeCategoryJSON(t, "EXECUTION", func(node map[string]any) {
		node["outputName"] = "需求摘要"
		node["outputType"] = "TEXT"
		// The legacy selector is a unique type summary, not one entry per output.
		node["outputTypes"] = []any{"TEXT", "MARKDOWN", "JSON", "HTML"}
		node["outputs"] = []any{
			map[string]any{"id": "summary", "type": "TEXT", "name": "需求摘要", "instructions": "概括需求目标。", "required": true},
			map[string]any{"id": "risk", "type": "TEXT", "name": "风险说明", "instructions": "列出影响交付的风险。", "required": false},
			map[string]any{"id": "proposal", "type": "MARKDOWN", "name": "方案文档", "instructions": "按章节描述方案。", "required": true},
			map[string]any{"id": "checklist", "type": "MARKDOWN", "name": "验收清单", "instructions": "使用任务列表输出验收项。", "required": true},
			map[string]any{"id": "plan", "type": "JSON", "name": "计划数据", "instructions": "输出计划字段。", "required": true, "jsonSchema": map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}}}},
			map[string]any{"id": "metrics", "type": "JSON", "name": "指标数据", "instructions": "输出指标字段。", "required": false, "jsonSchema": map[string]any{"type": "object", "properties": map[string]any{"count": map[string]any{"type": "integer"}}}},
			map[string]any{"id": "preview", "type": "HTML", "name": "方案预览", "instructions": "生成方案预览页面。", "required": true},
			map[string]any{"id": "report", "type": "HTML", "name": "审阅报告", "instructions": "生成审阅报告页面。", "required": false},
		}
		if change != nil {
			change(node)
		}
	})
}

// Only the database is mocked. Each request uses the real JSON decoder,
// configuration validation, persistence serialization and HTTP response writer.
func TestWorkflowOutputRowsCreateReadUpdateAndPublishPreserveEachDeclaration(t *testing.T) {
	graphJSON := workflowOutputRowsJSON(t, nil)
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
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).
		WithArgs("workflow-1", "user-1", workflowScopeOrganization).WillReturnRows(rows())
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	get := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(get, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
	if get.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", get.Code, get.Body.String())
	}
	assertWorkflowConfigurationResponse(t, get, []byte(graphJSON))

	updatedJSON := workflowOutputRowsJSON(t, func(node map[string]any) {
		output := node["outputs"].([]any)[1].(map[string]any)
		output["name"] = "交付风险"
		output["instructions"] = "逐条列出风险、影响及应对措施。"
	})
	updated := &workflowConfigurationGraphArgument{expected: []byte(updatedJSON)}
	mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).
		WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", updated, sqlmock.AnyArg(), updated, "workflow-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).
			AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "DRAFT", "user-1", []byte(updatedJSON)))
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

func TestWorkflowOutputRowsRejectDuplicateIDsAndStaleTypeSummary(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"duplicate output id", func(node map[string]any) {
			node["outputs"].([]any)[1].(map[string]any)["id"] = "summary"
		}},
		{"missing derived type", func(node map[string]any) {
			node["outputTypes"] = []any{"TEXT", "MARKDOWN", "HTML"}
		}},
		{"type repeated for each row", func(node map[string]any) {
			node["outputTypes"] = []any{"TEXT", "TEXT", "MARKDOWN", "MARKDOWN", "JSON", "JSON", "HTML", "HTML"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, _ := newWorkflowSQLMock(t)
			response := httptest.NewRecorder()
			CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(workflowOutputRowsJSON(t, test.change)), "user-1"))
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "outputs") {
				t.Fatalf("expected invalid outputs before storage: status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
