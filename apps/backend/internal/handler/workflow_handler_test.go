package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWorkflowMultipleOutputTypesContract(t *testing.T) {
	for _, tc := range []struct {
		types string
		valid bool
	}{
		{`["TEXT","JSON"]`, true}, {`["HTML","MARKDOWN"]`, true},
		{`[]`, false}, {`["TEXT","INVALID"]`, false}, {`["TEXT","TEXT"]`, false},
	} {
		var node workflowNodeDTO
		payload := `{"id":"agent-1","type":"agent","outputType":"TEXT","outputTypes":` + tc.types + `}`
		if err := json.Unmarshal([]byte(payload), &node); err != nil {
			t.Fatal(err)
		}
		for _, complete := range []bool{false, true} {
			if err := validateWorkflowOutputContract(node, complete); (err == nil) != tc.valid {
				t.Fatalf("types=%s complete=%v error=%v", tc.types, complete, err)
			}
		}
		if tc.valid {
			encoded, err := json.Marshal(node)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(encoded), `"outputTypes":`+tc.types) {
				t.Fatalf("output types lost in graph round trip: %s", encoded)
			}
		}
	}
}

func TestSetWorkflowFavoritePersistsAndReturnsCount(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM public\.workflows w WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO public\.workflow_favorites`).
		WithArgs("workflow-1", "user-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "workflow_favorites" WHERE workflow_id = \$1`).
		WithArgs("workflow-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectCommit()

	req := workflowRequest(http.MethodPut, "/api/user/workflow-favorites/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"workflowId": "workflow-1"})
	recorder := httptest.NewRecorder()
	SetWorkflowFavoriteHandler(&svc.ServiceContext{DefaultDB: db}, true)(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"favoriteCount":3`) || !strings.Contains(recorder.Body.String(), `"isFavorited":true`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestOrganizationWorkflowCanBeFavoritedByAnotherUser(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM public\.workflows w WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "viewer-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO public\.workflow_favorites`).WithArgs("workflow-1", "viewer-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "workflow_favorites" WHERE workflow_id = \$1`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectCommit()
	req := workflowRequest(http.MethodPut, "/api/user/workflow-favorites/workflow-1", "", "viewer-1")
	req = pathvar.WithVars(req, map[string]string{"workflowId": "workflow-1"})
	recorder := httptest.NewRecorder()
	SetWorkflowFavoriteHandler(&svc.ServiceContext{DefaultDB: db}, true)(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func newWorkflowSQLMock(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	})
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return db, mock
}

func workflowRequest(method, target, body, userID string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, userID))
}

func TestCreateWorkflowPersistsCompleteGraph(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectExec(`INSERT INTO public\.workflows`).
		WithArgs(sqlmock.AnyArg(), "测试流程", "覆盖完整拓扑", "PERSONAL", "质量测试", "DRAFT", "user-1", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	body := `{
		"name":"测试流程",
		"description":"覆盖完整拓扑",
		"scopeType":"PERSONAL",
		"scene":"质量测试",
		"graph":{
			"nodes":[
				{"id":"agent-1","type":"agent","name":"Agent 执行","description":"执行任务","position":{"x":120,"y":80}},
				{"id":"condition-2","type":"condition","name":"条件判断","description":"判断结果","position":{"x":420,"y":80}}
			],
			"edges":[{"id":"edge-1","source":"agent-1","target":"condition-2"}]
		}
	}`
	recorder := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, workflowRequest(http.MethodPost, "/api/workflows", body, "user-1"))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	for _, want := range []string{`"scopeType":"PERSONAL"`, `"x":120`, `"source":"agent-1"`} {
		if !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("response missing %s: %s", want, recorder.Body.String())
		}
	}
}

func TestCreateWorkflowRejectsSharedScopeForAdministrators(t *testing.T) {
	db, _ := newWorkflowSQLMock(t)

	req := workflowRequest(http.MethodPost, "/api/workflows", `{"name":"组织流程","scopeType":"ORGANIZATION","scene":"质量测试","graph":{"nodes":[],"edges":[]}}`, "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "新建时只能创建个人工作流") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestCreateWorkflowRejectsSharedScopeForNonAdministrators(t *testing.T) {
	db, _ := newWorkflowSQLMock(t)
	req := workflowRequest(http.MethodPost, "/api/workflows", `{"name":"组织流程","scopeType":"ORGANIZATION","scene":"质量测试","graph":{"nodes":[],"edges":[]}}`, "user-1")
	recorder := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "只有管理员可以设置为共享工作流") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestValidateWorkflowGraphRejectsFormArtifactWithDuplicateKeys(t *testing.T) {
	err := validateWorkflowOutputContract(workflowNodeDTO{
		ID: "agent-1", Type: "agent", Name: "信息审查", OutputType: "FORM",
		OutputSchema: &workflowOutputSchemaDTO{Title: "补充信息", Fields: []workflowFormFieldDTO{
			{Key: "targetUsers", Label: "适用用户", Type: "TEXT", Required: true},
			{Key: "targetUsers", Label: "重复字段", Type: "TEXT", Required: true},
		}},
	}, true)
	if err == nil || !strings.Contains(err.Error(), "form field key must be unique") {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateWorkflowGraphAllowsEmptyFormDraft(t *testing.T) {
	err := validateWorkflowGraph(workflowGraphDTO{Nodes: []workflowNodeDTO{{
		ID: "agent-1", Type: "agent", Name: "信息审查", OutputType: "FORM",
		OutputSchema: &workflowOutputSchemaDTO{Title: "补充信息", Fields: []workflowFormFieldDTO{}},
	}}})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
}

func TestWorkflowResponseIncludesEngagement(t *testing.T) {
	response, err := workflowRowResponse(workflowRow{
		ID: "workflow-1", Name: "测试流程", ScopeType: "PERSONAL", Scene: "质量测试", Status: "DRAFT",
		Graph: []byte(`{"nodes":[],"edges":[]}`), CallCount: 12, FavoriteCount: 4, IsFavorited: true,
	})
	if err != nil {
		t.Fatalf("workflowRowResponse: %v", err)
	}
	if response.CallCount != 12 || response.FavoriteCount != 4 || !response.IsFavorited {
		t.Fatalf("engagement = (%d, %d, %v)", response.CallCount, response.FavoriteCount, response.IsFavorited)
	}
}

func TestListWorkflowsReturnsOwnerAvatar(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 21, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT w\.\*, u\.username AS owner_name, u\.avatar_url AS owner_avatar_url.*FROM public\.workflows w.*LEFT JOIN public\.users u.*w\.owner_user_id = \$2`).
		WithArgs("user-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "call_count", "created_at", "updated_at", "deleted_at", "owner_name", "owner_avatar_url"}).
			AddRow("workflow-1", "测试流程", "", "PERSONAL", "需求设计", "DRAFT", "user-1", []byte(`{"nodes":[],"edges":[]}`), 0, now, now, nil, "Hankin", "https://example.com/avatar.png"))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))

	recorder := httptest.NewRecorder()
	ListWorkflowsHandler(&svc.ServiceContext{DefaultDB: db})(recorder, workflowRequest(http.MethodGet, "/api/workflows", "", "user-1"))

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"owner":"Hankin"`) || !strings.Contains(recorder.Body.String(), `"ownerAvatarUrl":"https://example.com/avatar.png"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGetWorkflowReturnsOnlyOwnersSavedGraph(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	graph := `{"nodes":[{"id":"agent-1","type":"agent","name":"Agent 执行","description":"执行任务","position":{"x":260,"y":140}}],"edges":[]}`
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at", "deleted_at"}).
			AddRow("workflow-1", "已保存流程", "", "PERSONAL", "需求设计", "DRAFT", "user-1", []byte(graph), now, now, nil))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))

	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"x":260`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGlobalAdminCanOpenVisiblePersonalWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT w\.\*, u\.username AS owner_name.*FROM public\.workflows w.*AND TRUE`).WithArgs("workflow-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
			AddRow("workflow-1", "个人流程", "", "PERSONAL", "需求设计", "DRAFT", "owner-1", []byte(`{"nodes":[],"edges":[]}`), now, now))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "admin-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"isOwned":false`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestOrganizationWorkflowIsReadableByAnotherUser(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "viewer-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
			AddRow("workflow-1", "组织流程", "", "ORGANIZATION", "需求设计", "DRAFT", "owner-1", []byte(`{"nodes":[],"edges":[]}`), now, now))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "viewer-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"scopeType":"ORGANIZATION"`) || !strings.Contains(recorder.Body.String(), `"isOwned":false`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGetWorkflowReturnsTemplateUsage(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at", "deleted_at"}).
			AddRow("workflow-1", "已发布流程", "", "PERSONAL", "需求设计", "PUBLISHED", "user-1", []byte(`{"nodes":[],"edges":[]}`), now, now, nil))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}).AddRow("workflow-1", 2))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}).
		AddRow("workflow-1", "template-1", "产品需求流程", "node-1", "测试设计", false).
		AddRow("workflow-1", "template-1", "产品需求流程", "node-2", "质量审查", false))

	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Data struct {
			Bindings []struct {
				TemplateID   string `json:"templateId"`
				TemplateName string `json:"templateName"`
				NodeID       string `json:"nodeId"`
				NodeName     string `json:"nodeName"`
				IsDefault    bool   `json:"isDefault"`
			} `json:"bindings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data.Bindings) != 2 || envelope.Data.Bindings[0].TemplateID != "template-1" || envelope.Data.Bindings[0].TemplateName != "产品需求流程" || envelope.Data.Bindings[0].NodeID != "node-1" || envelope.Data.Bindings[0].NodeName != "测试设计" || envelope.Data.Bindings[0].IsDefault || envelope.Data.Bindings[1].NodeID != "node-2" {
		t.Fatalf("bindings=%+v", envelope.Data.Bindings)
	}
}

func TestDeleteWorkflowRemovesBindingsAndSoftDeletesOwnersWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectExec(`^UPDATE public\.workflows SET deleted_at = \$1, updated_at = \$2 WHERE id = \$3 AND owner_user_id = \$4 AND scope_type = 'PERSONAL'$`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "user-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM public\.workflow_node_bindings WHERE workflow_id = \$1`).
		WithArgs("workflow-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM public\.workflow_favorites WHERE workflow_id = \$1`).
		WithArgs("workflow-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	recorder := httptest.NewRecorder()
	req := workflowRequest(http.MethodDelete, "/api/workflows/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	DeleteWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"workflow-1"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestDeleteWorkflowIsIdempotentForAlreadyDeletedWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectExec(`^UPDATE public\.workflows SET deleted_at = \$1, updated_at = \$2 WHERE id = \$3 AND owner_user_id = \$4 AND scope_type = 'PERSONAL'$`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "user-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM public\.workflow_node_bindings WHERE workflow_id = \$1`).
		WithArgs("workflow-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM public\.workflow_favorites WHERE workflow_id = \$1`).
		WithArgs("workflow-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	recorder := httptest.NewRecorder()
	req := workflowRequest(http.MethodDelete, "/api/workflows/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	DeleteWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"workflow-1"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGetWorkflowDoesNotReturnDeletedWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	recorder := httptest.NewRecorder()
	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), `"message":"workflow not found"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPutWorkflowUpdatesOwnersCompleteGraph(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`UPDATE public\.workflows SET .*status = CASE WHEN graph IS DISTINCT FROM \$7::jsonb THEN 'DRAFT' ELSE status END.*RETURNING \*`).
		WithArgs("更新后的流程", "", "PERSONAL", "需求设计", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "graph", "owner_user_id"}).AddRow("workflow-1", "DRAFT", []byte(`{"nodes":[{"id":"agent-1","position":{"x":320,"y":240}}],"edges":[]}`), "user-1"))

	body := `{
		"name":"更新后的流程",
		"description":"",
		"scopeType":"PERSONAL",
		"scene":"需求设计",
		"graph":{
			"nodes":[{"id":"agent-1","type":"agent","name":"Agent 执行","description":"执行任务","position":{"x":320,"y":240}}],
			"edges":[]
		}
	}`
	req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", body, "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"x":320`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPutWorkflowMetadataSavePreservesDatabaseStatus(t *testing.T) {
	for _, status := range []string{"PUBLISHED", "DRAFT"} {
		t.Run(status, func(t *testing.T) {
			db, mock := newWorkflowSQLMock(t)
			mock.ExpectQuery(`UPDATE public\.workflows SET .*status = CASE WHEN graph IS DISTINCT FROM \$7::jsonb THEN 'DRAFT' ELSE status END.*RETURNING \*`).
				WithArgs("新名称", "新说明", "PERSONAL", "质量测试", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "user-1").
				WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "status", "graph", "owner_user_id"}).AddRow("workflow-1", "新名称", "新说明", status, []byte(`{"nodes":[],"edges":[]}`), "user-1"))
			req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", `{"name":"新名称","description":"新说明","scopeType":"PERSONAL","scene":"质量测试","graph":{"nodes":[],"edges":[]}}`, "user-1")
			req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
			recorder := httptest.NewRecorder()
			PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"`+status+`"`) || !strings.Contains(recorder.Body.String(), `"description":"新说明"`) {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestOrganizationWorkflowOwnerCannotDowngradeWithoutSystemAdmin(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`UPDATE public\.workflows SET .*WHERE id = \$8 AND owner_user_id = \$9 AND deleted_at IS NULL AND scope_type = 'PERSONAL' AND COALESCE\(graph->>'schemaVersion', '1'\) <> '2' RETURNING \*`).
		WithArgs("个人流程", "", "PERSONAL", "需求设计", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "owner-1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT graph->>'schemaVersion' AS schema_version FROM public\.workflows WHERE id = \$1 AND owner_user_id = \$2 AND deleted_at IS NULL AND scope_type = 'PERSONAL'`).
		WithArgs("workflow-1", "owner-1").WillReturnRows(sqlmock.NewRows([]string{"schema_version"}))
	req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", `{"name":"个人流程","scopeType":"PERSONAL","scene":"需求设计","graph":{"nodes":[],"edges":[]}}`, "owner-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPublishRejectsSpecifiedReviewerWithoutMember(t *testing.T) {
	graph := workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "human-1", Type: "human-check", Name: "人工检查", Reviewer: "SPECIFIED_USER", CheckInstruction: "检查结果", Timeout: "48H", TimeoutAction: "REMIND_AND_PAUSE"}}}
	err := validateWorkflowPublishGraph(graph)
	if err == nil || !strings.Contains(err.Error(), "reviewer") {
		t.Fatalf("expected missing reviewer user, got %v", err)
	}
}

func TestPublishRejectsMalformedSpecifiedReviewer(t *testing.T) {
	graph := workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "human-1", Type: "human-check", Name: "人工检查", Reviewer: "SPECIFIED_USER", ReviewerUserID: "not-a-user-id", CheckInstruction: "检查结果", Timeout: "48H", TimeoutAction: "REMIND_AND_PAUSE"}}}
	err := validateWorkflowPublishGraph(graph)
	if err == nil || !strings.Contains(err.Error(), "reviewer") {
		t.Fatalf("expected invalid reviewer user, got %v", err)
	}
}

func TestPublishRejectsUnavailableSpecifiedReviewer(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	reviewerID := "22222222-2222-4222-8222-222222222222"
	mock.ExpectQuery(`SELECT count\(\*\) FROM "users" WHERE .*id = \$1.*status = \$2`).
		WithArgs(reviewerID, "ACTIVE").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	graph := workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "human-1", Type: "human-check", Reviewer: "SPECIFIED_USER", ReviewerUserID: reviewerID}}}
	err := validateWorkflowReviewers(context.Background(), db, graph)
	if err == nil || !strings.Contains(err.Error(), "reviewer") {
		t.Fatalf("expected unavailable reviewer user, got %v", err)
	}
}

func TestPublishRejectsActiveSpecifiedReviewer(t *testing.T) {
	graph := workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "human-1", Type: "human-check", Name: "人工检查", Reviewer: "SPECIFIED_USER", ReviewerUserID: "22222222-2222-4222-8222-222222222222", CheckInstruction: "检查结果", Timeout: "48H", TimeoutAction: "REMIND_AND_PAUSE"}}}
	if err := validateWorkflowPublishGraph(graph); err == nil || !strings.Contains(err.Error(), "当前任务负责人") {
		t.Fatalf("unsupported reviewer accepted: %v", err)
	}
}

func TestGlobalAdminCanUpgradeAnotherOwnersWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT w\.owner_user_id, u\.username AS owner_name FROM public\.workflows w.*AND TRUE`).
		WithArgs("workflow-1").
		WillReturnRows(sqlmock.NewRows([]string{"owner_user_id", "owner_name"}).AddRow("owner-1", "Owner"))
	mock.ExpectQuery(`UPDATE public\.workflows SET .*scope_type = \$3.*status = CASE.*RETURNING \*`).
		WithArgs("共享流程", "", "ORGANIZATION", "需求设计", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "owner-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "graph", "owner_user_id"}).AddRow("workflow-1", "PUBLISHED", []byte(`{"nodes":[],"edges":[]}`), "owner-1"))
	req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", `{"name":"共享流程","scopeType":"ORGANIZATION","scene":"需求设计","graph":{"nodes":[],"edges":[]}}`, "admin-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"isOwned":false`) || !strings.Contains(recorder.Body.String(), `"owner":"Owner"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestSpaceAdminCannotUpgradeUnrelatedPersonalWorkflow(t *testing.T) {
	db, _ := newWorkflowSQLMock(t)
	req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", `{"name":"共享流程","scopeType":"ORGANIZATION","scene":"需求设计","graph":{"nodes":[],"edges":[]}}`, "admin-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_space_admin": true}))
	recorder := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestWorkflowVisibilityRestrictsSpaceAdminWithoutBusinessAuthorization(t *testing.T) {
	req := workflowRequest(http.MethodGet, "/api/workflows", "", "admin-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_space_admin": true}))
	visibility, args := workflowVisibilitySQL(req, "admin-1")
	if !strings.Contains(visibility, "w.scope_type = ?") || len(args) != 2 || args[0] != "admin-1" || args[1] != workflowScopeOrganization {
		t.Fatalf("unexpected visibility: %s args=%v", visibility, args)
	}
}

func TestWorkflowRejectsBusinessLineScopeForUpdates(t *testing.T) {
	req := workflowRequest(http.MethodPut, "/api/workflows/workflow-1", `{"name":"流程","scopeType":"BUSINESS_LINE","businessLineId":"business-1","scene":"需求设计","graph":{"nodes":[],"edges":[]}}`, "admin-1")
	_, err := parseWorkflowWriteRequest(req, true, false)
	if err == nil || !strings.Contains(err.Error(), "工作流可见范围不正确") {
		t.Fatalf("business line scope must be rejected: error=%v", err)
	}
}

func TestGlobalAdminPublishReadsAnotherOwnersWorkflow(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM public\.workflows AS w WHERE .*w\.id = \$1.*AND TRUE.*FOR UPDATE`).WithArgs("workflow-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
			AddRow("workflow-1", "待完善流程", "", "PERSONAL", "需求设计", "DRAFT", "owner-1", []byte(`{"nodes":[],"edges":[]}`), now, now))
	mock.ExpectRollback()
	req := workflowRequest(http.MethodPost, "/api/workflows/workflow-1/publish", `{"bindings":[{"templateId":"template-1","nodeIds":["node-1"]}],"setDefault":false}`, "admin-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "workflow must contain at least one node") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestOrganizationWorkflowOwnerCannotPublishWithoutSystemAdmin(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "workflows" WHERE .*id = \$1.*owner_user_id = \$2.*FOR UPDATE`).WithArgs("workflow-1", "owner-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "graph", "created_at", "updated_at"}).
			AddRow("workflow-1", "ORGANIZATION", "owner-1", []byte(`{"nodes":[],"edges":[]}`), now, now))
	mock.ExpectRollback()
	req := workflowRequest(http.MethodPost, "/api/workflows/workflow-1/publish", `{"bindings":[{"templateId":"template-1","nodeIds":["node-1"]}]}`, "owner-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestListWorkflowBindingTargetsReturnsPublishedTemplateNodes(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`(?s)SELECT .*template_id.*template_name.*node_id.*node_name.*FROM public\.requirement_templates`).
		WillReturnRows(sqlmock.NewRows([]string{"template_id", "template_name", "node_id", "node_name"}).
			AddRow("template-1", "产品需求流程", "node-1", "测试设计").
			AddRow("template-1", "产品需求流程", "node-2", "质量审查"))

	recorder := httptest.NewRecorder()
	ListWorkflowBindingTargetsHandler(&svc.ServiceContext{DefaultDB: db})(recorder, workflowRequest(http.MethodGet, "/api/workflows/binding-targets", "", "user-1"))

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"name":"产品需求流程"`) || !strings.Contains(recorder.Body.String(), `"name":"测试设计"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPublishWorkflowPersistsVersionWithoutBindings(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	now := time.Date(2026, 9, 21, 8, 0, 0, 0, time.UTC)
	graph := `{"nodes":[{"id":"agent-1","type":"agent","name":"唐诗Agent","description":"执行任务","position":{"x":120,"y":80},"instruction":"创作一首唐诗","inputMapping":"topic -> topic","outputName":"poem"}],"edges":[]}`

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "workflows" WHERE .*id = \$1.*owner_user_id = \$2.*FOR UPDATE`).
		WithArgs("workflow-1", "user-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at", "deleted_at"}).
			AddRow("workflow-1", "测试流程", "", "PERSONAL", "质量测试", "DRAFT", "user-1", []byte(graph), now, now, nil))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(version\), 0\) FROM "workflow_publications" WHERE workflow_id = \$1`).
		WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO public\.workflow_publications`).
		WithArgs(sqlmock.AnyArg(), "workflow-1", 1, sqlmock.AnyArg(), "user-1", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE public\.workflows SET status = \$1, updated_at = \$2`).
		WithArgs("PUBLISHED", sqlmock.AnyArg(), "workflow-1", "user-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	body := `{}`
	req := workflowRequest(http.MethodPost, "/api/workflows/workflow-1/publish", body, "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-1"})
	recorder := httptest.NewRecorder()
	PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"PUBLISHED"`) || !strings.Contains(recorder.Body.String(), `"currentVersion":"v1.0.0"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestValidateWorkflowGraphRejectsCyclesAndDuplicateEdges(t *testing.T) {
	nodes := []workflowNodeDTO{
		{ID: "agent-1", Type: "agent", Name: "Agent 1"},
		{ID: "agent-2", Type: "agent", Name: "Agent 2"},
	}
	tests := []struct {
		name  string
		edges []workflowEdgeDTO
		want  string
	}{
		{name: "cycle", edges: []workflowEdgeDTO{{ID: "edge-1", Source: "agent-1", Target: "agent-2"}, {ID: "edge-2", Source: "agent-2", Target: "agent-1"}}, want: "cycle"},
		{name: "duplicate edge id", edges: []workflowEdgeDTO{{ID: "edge-1", Source: "agent-1", Target: "agent-2"}, {ID: "edge-1", Source: "agent-2", Target: "agent-1"}}, want: "edge id"},
		{name: "duplicate connection", edges: []workflowEdgeDTO{{ID: "edge-1", Source: "agent-1", Target: "agent-2"}, {ID: "edge-2", Source: "agent-1", Target: "agent-2"}}, want: "connection"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateWorkflowGraph(workflowGraphDTO{Nodes: nodes, Edges: test.edges})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateWorkflowGraph() error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateWorkflowGraphRejectsAmbiguousConditionBranches(t *testing.T) {
	graph := workflowGraphDTO{
		Nodes: []workflowNodeDTO{
			{ID: "condition-1", Type: "condition", Name: "判断"},
			{ID: "agent-1", Type: "agent", Name: "Agent 1"},
			{ID: "agent-2", Type: "agent", Name: "Agent 2"},
		},
		Edges: []workflowEdgeDTO{
			{ID: "edge-1", Source: "condition-1", SourceHandle: "matched", Target: "agent-1"},
			{ID: "edge-2", Source: "condition-1", SourceHandle: "matched", Target: "agent-2"},
		},
	}
	if err := validateWorkflowGraph(graph); err == nil || !strings.Contains(err.Error(), "condition branch") {
		t.Fatalf("validateWorkflowGraph() error = %v", err)
	}
}

func TestValidateWorkflowPublishGraphRequiresCompleteNodeConfiguration(t *testing.T) {
	completeAgent := workflowNodeDTO{ID: "agent-1", Type: "agent", Name: "Agent", Instruction: "执行", InputMapping: "request -> request", OutputName: "result"}
	if err := validateWorkflowPublishGraph(workflowGraphDTO{Nodes: []workflowNodeDTO{completeAgent}}); err != nil {
		t.Fatalf("standalone agent should publish without agentId: %v", err)
	}

	for _, test := range []struct {
		name  string
		graph workflowGraphDTO
		want  string
	}{
		{name: "agent input", graph: workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "agent-1", Type: "agent", Name: "Agent", Instruction: "执行", OutputName: "result"}}}, want: "inputMapping"},
		{name: "condition branches", graph: workflowGraphDTO{Nodes: []workflowNodeDTO{
			{ID: "condition-1", Type: "condition", Name: "判断", ConditionSource: "UPSTREAM_OUTPUT", ConditionInstruction: "通过", MissingBehavior: "PAUSE"},
			completeAgent,
		}, Edges: []workflowEdgeDTO{{ID: "edge-1", Source: "condition-1", SourceHandle: "matched", Target: "agent-1"}}}, want: "串行"},
		{name: "human check instruction", graph: workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "human-1", Type: "human-check", Name: "人工检查", Reviewer: "CURRENT_OWNER", Timeout: "48H", TimeoutAction: "REMIND_AND_PAUSE"}}}, want: "checkInstruction"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateWorkflowPublishGraph(test.graph)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateWorkflowPublishGraph() error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateWorkflowPublishGraphRejectsDisconnectedNodes(t *testing.T) {
	completeAgent := func(id string) workflowNodeDTO {
		return workflowNodeDTO{ID: id, Type: "agent", Name: id, Instruction: "执行", InputMapping: "request -> request", OutputName: "result"}
	}
	err := validateWorkflowPublishGraph(workflowGraphDTO{Nodes: []workflowNodeDTO{completeAgent("agent-1"), completeAgent("agent-2")}})
	if err == nil || !strings.Contains(err.Error(), "connected flow") {
		t.Fatalf("validateWorkflowPublishGraph() error = %v", err)
	}
}

func TestValidateWorkflowPublishGraphRejectsParallelBranchesAndJoin(t *testing.T) {
	agent := func(id string) workflowNodeDTO {
		return workflowNodeDTO{ID: id, Type: "agent", Name: id, Instruction: "执行", InputMapping: "request -> request", OutputName: "result"}
	}
	human := workflowNodeDTO{ID: "human-1", Type: "human-check", Name: "人工检查", Reviewer: "CURRENT_OWNER", CheckInstruction: "检查结果", Timeout: "48H", TimeoutAction: "REMIND_AND_PAUSE"}
	graph := workflowGraphDTO{
		Nodes: []workflowNodeDTO{agent("agent-1"), human, agent("agent-2"), agent("agent-3"), agent("agent-4")},
		Edges: []workflowEdgeDTO{
			{ID: "e1", Source: "agent-1", Target: "human-1"},
			{ID: "e2", Source: "agent-1", Target: "agent-2"},
			{ID: "e3", Source: "human-1", Target: "agent-3"},
			{ID: "e4", Source: "human-1", Target: "agent-4"},
			{ID: "e5", Source: "agent-2", Target: "agent-4"},
		},
	}
	if err := validateWorkflowPublishGraph(graph); err == nil || !strings.Contains(err.Error(), "串行") {
		t.Fatalf("parallel branches must be rejected: %v", err)
	}
}

func TestValidateWorkflowDependenciesRejectsUnavailableAgentAndSkill(t *testing.T) {
	t.Run("accessible dependencies", func(t *testing.T) {
		db, mock := newWorkflowSQLMock(t)
		mock.ExpectQuery(`SELECT .*id.*scope_type.*owner_user_id.*version.* FROM "agents"`).
			WithArgs("agent-public").
			WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version"}).AddRow("agent-public", "PUBLIC", nil, "1.0.0"))
		mock.ExpectQuery(`SELECT .*id.*visibility.*created_by.*status.* FROM "skills"`).
			WithArgs("skill-private").
			WillReturnRows(sqlmock.NewRows([]string{"id", "visibility", "created_by", "status"}).AddRow("skill-private", "PRIVATE", "user-1", "ACTIVE"))
		err := validateWorkflowDependencies(context.Background(), db, false, "user-1", workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "node-1", Type: "agent", Name: "Agent", AgentID: "agent-public", AgentVersion: "v1.0.0", SkillIDs: []string{"skill-private"}}}})
		if err != nil {
			t.Fatalf("validateWorkflowDependencies() error = %v", err)
		}
	})

	t.Run("private agent owned by another user", func(t *testing.T) {
		db, mock := newWorkflowSQLMock(t)
		mock.ExpectQuery(`SELECT .*id.*scope_type.*owner_user_id.*version.* FROM "agents"`).
			WithArgs("agent-private").
			WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version"}).AddRow("agent-private", "PRIVATE", "other-user", "1.0.0"))
		err := validateWorkflowDependencies(context.Background(), db, false, "user-1", workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "node-1", Type: "agent", Name: "Agent", AgentID: "agent-private", AgentVersion: "1.0.0"}}})
		if err == nil || !strings.Contains(err.Error(), "Agent is unavailable") {
			t.Fatalf("validateWorkflowDependencies() error = %v", err)
		}
	})

	t.Run("agent version mismatch", func(t *testing.T) {
		db, mock := newWorkflowSQLMock(t)
		mock.ExpectQuery(`SELECT .*id.*scope_type.*owner_user_id.*version.* FROM "agents"`).
			WithArgs("agent-public").
			WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version"}).AddRow("agent-public", "PUBLIC", nil, "2.0.0"))
		err := validateWorkflowDependencies(context.Background(), db, false, "user-1", workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "node-1", Type: "agent", Name: "Agent", AgentID: "agent-public", AgentVersion: "1.0.0"}}})
		if err == nil || !strings.Contains(err.Error(), "version") {
			t.Fatalf("validateWorkflowDependencies() error = %v", err)
		}
	})

	t.Run("inactive skill", func(t *testing.T) {
		db, mock := newWorkflowSQLMock(t)
		mock.ExpectQuery(`SELECT .*id.*visibility.*created_by.*status.* FROM "skills"`).
			WithArgs("skill-1").
			WillReturnRows(sqlmock.NewRows([]string{"id", "visibility", "created_by", "status"}).AddRow("skill-1", "PUBLIC", "owner", "DISABLED"))
		err := validateWorkflowDependencies(context.Background(), db, false, "user-1", workflowGraphDTO{Nodes: []workflowNodeDTO{{ID: "node-1", Type: "agent", Name: "Agent", SkillIDs: []string{"skill-1"}}}})
		if err == nil || !strings.Contains(err.Error(), "Skill is unavailable") {
			t.Fatalf("validateWorkflowDependencies() error = %v", err)
		}
	})
}

func TestParseWorkflowPublishRequestAcceptsLegacyBindingsWithoutValidation(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"bindings":[{"templateId":"old","nodeIds":["gone"]}],"setDefault":true}`))
	if _, err := parseWorkflowPublishRequest(req); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowConversationPolicyRoundTrip(t *testing.T) {
	for _, kind := range []string{"agent", "human-check"} {
		for _, enabled := range []bool{false, true} {
			payload, _ := json.Marshal(map[string]any{"id": "node", "type": kind, "conversationPolicy": map[string]bool{"allowMultiple": enabled}})
			var node workflowNodeDTO
			if err := json.Unmarshal(payload, &node); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(node)
			if err != nil {
				t.Fatal(err)
			}
			var parsed struct {
				ConversationPolicy *workflowConversationPolicyDTO `json:"conversationPolicy"`
			}
			if err = json.Unmarshal(raw, &parsed); err != nil {
				t.Fatal(err)
			}
			if parsed.ConversationPolicy == nil || parsed.ConversationPolicy.AllowMultiple != enabled {
				t.Fatalf("lost policy: %s", raw)
			}
		}
	}
}
