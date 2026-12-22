package handler

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

const workflowConfigurationJSON = `{"schemaVersion":2,"nodes":[{"id":"node","type":"agent","name":"方案节点","description":"节点说明","position":{"x":120,"y":80},"inputMapping":"{}","outputName":"result","outputType":"TEXT","capabilities":{"skills":[{"id":"node-skill","skillId":"shared-skill"}],"agents":[{"id":"member-one","name":"产品","description":"产品角色","instruction":"产品指令","sourceAgentId":"library-agent","sourceAgentVersion":"0.1.0","capabilities":{"skills":[{"id":"member-skill","skillId":"shared-skill"}]}},{"id":"member-two","name":"设计","description":"设计角色","instruction":"设计指令","capabilities":{"skills":[]}}]}}],"edges":[]}`

func workflowConfigurationJSONWith(t *testing.T, change func(map[string]any, map[string]any)) string {
	t.Helper()
	var graph map[string]any
	if err := json.Unmarshal([]byte(workflowConfigurationJSON), &graph); err != nil {
		t.Fatal(err)
	}
	change(graph, graph["nodes"].([]any)[0].(map[string]any))
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func workflowConfigurationRequestBody(graph string) string {
	return `{"name":"分层流程","description":"配置说明","scopeType":"PERSONAL","scene":"需求设计","graph":` + graph + `}`
}

func TestWorkflowConfigurationV2JSONRoundTrip(t *testing.T) {
	req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(workflowConfigurationJSON), "user-1"), false, true)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := marshalWorkflowGraphForStorage(req.Graph)
	if err != nil {
		t.Fatal(err)
	}
	assertWorkflowConfigurationJSON(t, []byte(workflowConfigurationJSON), stored)
	response, err := workflowRowResponse(workflowRow{Graph: stored})
	if err != nil {
		t.Fatal(err)
	}
	returned, err := json.Marshal(response.Graph)
	if err != nil {
		t.Fatal(err)
	}
	assertWorkflowConfigurationJSON(t, stored, returned)
	if err := validateWorkflowPublishGraph(req.Graph); err != nil {
		t.Fatalf("V2 does not require a node instruction or a primary Agent: %v", err)
	}
}

func TestWorkflowConfigurationRejectsInvalidV2(t *testing.T) {
	for _, test := range []struct {
		name, field string
		change      func(map[string]any, map[string]any)
	}{
		{"unsupported version", "schemaVersion", func(g, _ map[string]any) { g["schemaVersion"] = 3 }},
		{"zero version", "schemaVersion", func(g, _ map[string]any) { g["schemaVersion"] = 0 }},
		{"null version", "schemaVersion", func(g, _ map[string]any) { g["schemaVersion"] = nil }},
		{"missing capabilities", "capabilities", func(_, n map[string]any) { delete(n, "capabilities") }},
		{"null capabilities", "capabilities", func(_, n map[string]any) { n["capabilities"] = nil }},
		{"missing skills", "capabilities.skills", func(_, n map[string]any) { delete(n["capabilities"].(map[string]any), "skills") }},
		{"null agents", "capabilities.agents", func(_, n map[string]any) { n["capabilities"].(map[string]any)["agents"] = nil }},
		{"missing agents", "capabilities.agents", func(_, n map[string]any) { delete(n["capabilities"].(map[string]any), "agents") }},
		{"missing member capabilities", "capabilities.agents[0].capabilities", func(_, n map[string]any) { delete(configurationFirstAgent(n), "capabilities") }},
		{"null member skills", "capabilities.agents[0].capabilities.skills", func(_, n map[string]any) { configurationFirstAgent(n)["capabilities"].(map[string]any)["skills"] = nil }},
		{"empty skill reference", "capabilities.skills[0].skillId", func(_, n map[string]any) {
			n["capabilities"].(map[string]any)["skills"].([]any)[0].(map[string]any)["skillId"] = " "
		}},
		{"empty binding id", "capabilities.skills[0].id", func(_, n map[string]any) {
			n["capabilities"].(map[string]any)["skills"].([]any)[0].(map[string]any)["id"] = " "
		}},
		{"duplicate node member id", "capabilities.agents[0].id", func(_, n map[string]any) { configurationFirstAgent(n)["id"] = n["id"] }},
		{"duplicate binding id", "capabilities.agents[0].capabilities.skills[0].id", func(_, n map[string]any) {
			configurationFirstAgent(n)["capabilities"].(map[string]any)["skills"].([]any)[0].(map[string]any)["id"] = "node-skill"
		}},
		{"version without source", "capabilities.agents[0].sourceAgentVersion", func(_, n map[string]any) { delete(configurationFirstAgent(n), "sourceAgentId") }},
		{"legacy agent", "agentId", func(_, n map[string]any) { n["agentId"] = "old-agent" }},
		{"legacy version", "agentVersion", func(_, n map[string]any) { n["agentVersion"] = "1.0.0" }},
		{"legacy scope", "agentScopeType", func(_, n map[string]any) { n["agentScopeType"] = "PERSONAL" }},
		{"legacy readonly", "agentReadOnly", func(_, n map[string]any) { n["agentReadOnly"] = true }},
		{"legacy skills", "skillIds", func(_, n map[string]any) { n["skillIds"] = []any{"old-skill"} }},
		{"capabilities need V2", "schemaVersion", func(g, _ map[string]any) { delete(g, "schemaVersion") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			graph := workflowConfigurationJSONWith(t, test.change)
			_, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graph), "user-1"), false, true)
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("expected configuration error at %s, got %v", test.field, err)
			}
		})
	}
}

func configurationFirstAgent(node map[string]any) map[string]any {
	return node["capabilities"].(map[string]any)["agents"].([]any)[0].(map[string]any)
}

func TestWorkflowConfigurationV2AllowsEmptyDraftAndChecksMemberNamesAtPublish(t *testing.T) {
	for _, empty := range []bool{false, true} {
		graph := workflowConfigurationJSONWith(t, func(_, n map[string]any) {
			if empty {
				n["capabilities"] = map[string]any{"skills": []any{}, "agents": []any{}}
			} else {
				configurationFirstAgent(n)["name"] = ""
				configurationFirstAgent(n)["instruction"] = ""
			}
		})
		req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(graph), "user-1"), false, true)
		if err != nil {
			t.Fatal(err)
		}
		err = validateWorkflowPublishGraph(req.Graph)
		if empty && err != nil {
			t.Fatalf("empty V2 capabilities must not impose an execution mode: %v", err)
		}
		if !empty && (err == nil || !strings.Contains(err.Error(), "capabilities.agents[0].name")) {
			t.Fatalf("expected member name configuration error, got %v", err)
		}
	}
}

func TestWorkflowConfigurationLegacyFormatRemainsUnchanged(t *testing.T) {
	for _, raw := range []string{
		`{"nodes":[{"id":"old","type":"agent","name":"旧节点","description":"原说明","position":{"x":1,"y":2},"agentId":"source","agentVersion":"1.0.0","instruction":"原指令","skillIds":["skill"]}],"edges":[]}`,
		`{"schemaVersion":1,"nodes":[],"edges":[]}`,
	} {
		req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := marshalWorkflowGraphForStorage(req.Graph)
		if err != nil {
			t.Fatal(err)
		}
		assertWorkflowConfigurationJSON(t, []byte(raw), stored)
	}
}

func TestWorkflowConfigurationV2CreateGetAndPut(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	captured := &workflowConfigurationGraphArgument{expected: []byte(workflowConfigurationJSON)}
	mock.ExpectExec(`INSERT INTO public\.workflows`).WithArgs(sqlmock.AnyArg(), "分层流程", "配置说明", "PERSONAL", "需求设计", "DRAFT", "user-1", captured, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	create := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(create, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(workflowConfigurationJSON), "user-1"))
	if create.Code != http.StatusCreated || len(captured.stored) == 0 {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	assertWorkflowConfigurationResponse(t, create, captured.stored)
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "PUBLISHED", "user-1", captured.stored)
	}
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).WithArgs("workflow-1", "user-1", workflowScopeOrganization).WillReturnRows(rows())
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	get := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(get, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
	if get.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", get.Code, get.Body.String())
	}
	assertWorkflowConfigurationResponse(t, get, captured.stored)
	mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", captured, sqlmock.AnyArg(), captured, "workflow-1", "user-1").WillReturnRows(rows())
	put := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(put, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(workflowConfigurationJSON), "user-1"), map[string]string{"id": "workflow-1"}))
	if put.Code != http.StatusOK || !strings.Contains(put.Body.String(), `"status":"PUBLISHED"`) {
		t.Fatalf("put status=%d body=%s", put.Code, put.Body.String())
	}
	assertWorkflowConfigurationResponse(t, put, captured.stored)
}

func TestWorkflowConfigurationRejectsV2DowngradeAtomically(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`UPDATE public\.workflows SET .*AND COALESCE\(graph->>'schemaVersion', '1'\) <> '2' RETURNING \*`).WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "workflow-1", "user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT graph->>'schemaVersion' AS schema_version FROM public\.workflows WHERE id = \$1 AND owner_user_id = \$2.*scope_type = 'PERSONAL'`).WithArgs("workflow-1", "user-1").WillReturnRows(sqlmock.NewRows([]string{"schema_version"}).AddRow("2"))
	response := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(`{"nodes":[],"edges":[]}`), "user-1"), map[string]string{"id": "workflow-1"}))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "schemaVersion") {
		t.Fatalf("downgrade status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestWorkflowConfigurationV2NestedDependencyValidation(t *testing.T) {
	for _, test := range []struct{ name, agentScope, agentOwner, skillStatus, skillVisibility, skillOwner, want string }{
		{"accessible older source version", "PUBLIC", "", "ACTIVE", "PUBLIC", "", ""},
		{"private source", "PRIVATE", "other", "ACTIVE", "PUBLIC", "", "capabilities.agents[0].sourceAgentId"},
		{"inactive shared skill", "PUBLIC", "", "DISABLED", "PUBLIC", "", "capabilities.skills[0].skillId"},
		{"inaccessible member skill", "PUBLIC", "", "ACTIVE", "PRIVATE", "other", "capabilities.agents[0].capabilities.skills[0].skillId"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var graph workflowGraphDTO
			if err := json.Unmarshal([]byte(workflowConfigurationJSON), &graph); err != nil {
				t.Fatal(err)
			}
			if test.name == "inaccessible member skill" {
				graph.Nodes[0].Capabilities.Skills = []workflowSkillBindingDTO{}
			}
			db, mock := newWorkflowSQLMock(t)
			mock.ExpectQuery(`SELECT .* FROM "agents"`).WithArgs("library-agent").WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version"}).AddRow("library-agent", test.agentScope, test.agentOwner, "9.0.0"))
			if test.name != "private source" {
				mock.ExpectQuery(`SELECT .* FROM "skills"`).WithArgs("shared-skill").WillReturnRows(sqlmock.NewRows([]string{"id", "visibility", "created_by", "status"}).AddRow("shared-skill", test.skillVisibility, test.skillOwner, test.skillStatus))
			}
			err := validateWorkflowDependencies(context.Background(), db, false, "user-1", graph)
			if test.want == "" && err != nil {
				t.Fatal(err)
			}
			if test.want != "" {
				var validation *workflowValidationError
				if !errors.As(err, &validation) || validation.NodeID != "node" || validation.Field != test.want {
					t.Fatalf("expected node and nested path %s, got %v", test.want, err)
				}
			}
		})
	}
}

func TestWorkflowConfigurationV2PublicationPreservesNestedConfiguration(t *testing.T) {
	graphJSON := workflowConfigurationJSONWith(t, func(_, n map[string]any) {
		caps := n["capabilities"].(map[string]any)
		caps["skills"] = []any{}
		member := configurationFirstAgent(n)
		delete(member, "sourceAgentId")
		delete(member, "sourceAgentVersion")
		member["capabilities"].(map[string]any)["skills"] = []any{}
	})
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
}

func TestWorkflowConfigurationV2PublishesLocalCopyWithOlderSourceVersion(t *testing.T) {
	var graph workflowGraphDTO
	if err := json.Unmarshal([]byte(workflowConfigurationJSON), &graph); err != nil {
		t.Fatal(err)
	}
	response, publication := publishWorkflowConfigurationWithDependencies(t, graph, true, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(`SELECT .* FROM "agents"`).WithArgs("library-agent").WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version"}).AddRow("library-agent", "PUBLIC", "", "9.0.0"))
		mock.ExpectQuery(`SELECT .* FROM "skills"`).WithArgs("shared-skill").WillReturnRows(sqlmock.NewRows([]string{"id", "visibility", "created_by", "status"}).AddRow("shared-skill", "PUBLIC", "", "ACTIVE"))
	})
	if response.Code != http.StatusOK {
		t.Fatalf("source version is provenance, not a latest-version constraint: status=%d body=%s", response.Code, response.Body.String())
	}
	assertWorkflowConfigurationJSON(t, []byte(workflowConfigurationJSON), publication)
	assertWorkflowConfigurationResponse(t, response, publication)
}

func TestWorkflowConfigurationV2OutputPreviewRemainsReadOnly(t *testing.T) {
	var graph map[string]any
	if err := json.Unmarshal([]byte(workflowConfigurationJSON), &graph); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"node": graph["nodes"].([]any)[0], "results": []any{map[string]any{"outputId": "text", "type": "TEXT", "content": "预览结果"}}})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	ValidateWorkflowOutputResultsHandler()(response, workflowRequest(http.MethodPost, "/api/workflows/output-contract:validate", string(payload), "user-1"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"businessWritesApplied":false`) || !strings.Contains(response.Body.String(), `"stepGateEvaluated":false`) {
		t.Fatalf("preview status=%d body=%s", response.Code, response.Body.String())
	}
}

type workflowConfigurationGraphArgument struct{ expected, stored []byte }

func (a *workflowConfigurationGraphArgument) Match(value driver.Value) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	var want, got any
	if json.Unmarshal(a.expected, &want) != nil || json.Unmarshal([]byte(text), &got) != nil || !reflect.DeepEqual(want, got) {
		return false
	}
	a.stored = []byte(text)
	return true
}

func assertWorkflowConfigurationJSON(t *testing.T, want, got []byte) {
	t.Helper()
	var expected, actual any
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("configuration changed: want=%s got=%s", want, got)
	}
}

func assertWorkflowConfigurationResponse(t *testing.T, response *httptest.ResponseRecorder, want []byte) {
	t.Helper()
	var envelope struct {
		Data struct {
			Graph json.RawMessage `json:"graph"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	assertWorkflowConfigurationJSON(t, want, envelope.Data.Graph)
}
