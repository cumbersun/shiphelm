package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/workflowoutput"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// Register a future optional catalog field only inside the test. Production v1
// retains its six business fields and no collaboration/Mongo write is involved.
func installWorkflowScenarioV2Fixture(t *testing.T) {
	t.Helper()
	original := append([]byte(nil), workflowoutput.ScenarioProfiles...)
	t.Cleanup(func() { workflowoutput.ScenarioProfiles = original })
	var profiles map[string]map[string]any
	if err := json.Unmarshal(original, &profiles); err != nil {
		t.Fatal(err)
	}
	for key, entry := range profiles {
		if _, versioned := entry["versions"]; versioned {
			continue
		}
		required := []any{}
		for _, value := range entry["fields"].([]any) {
			required = append(required, value.(map[string]any)["key"])
		}
		profiles[key] = map[string]any{"label": key, "legacyVersion": 1, "latestVersion": 1, "versions": map[string]any{"1": map[string]any{"schema": entry, "requiredFieldKeys": required}}}
	}
	entry := profiles["ABEE_COLLABORATION"]
	versions := entry["versions"].(map[string]any)
	raw, err := json.Marshal(versions["1"])
	if err != nil {
		t.Fatal(err)
	}
	var next map[string]any
	if err := json.Unmarshal(raw, &next); err != nil {
		t.Fatal(err)
	}
	schema := next["schema"].(map[string]any)
	fields := schema["fields"].([]any)
	fields[0].(map[string]any)["label"] = "测试目录 v2 推广"
	schema["fields"] = append(fields, map[string]any{"key": "fixtureNote", "label": "测试扩展字段", "type": "TEXT", "required": false, "aiReview": true})
	versions["2"] = next
	entry["latestVersion"] = 2
	workflowoutput.ScenarioProfiles, err = json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
}

func workflowScenarioVersionGraph(t *testing.T, version any, extra bool) string {
	t.Helper()
	// This legacy fixture intentionally keeps the six selected keys. The server
	// must resolve metadata using profileVersion, never the latest catalog.
	fields := []any{}
	for _, key := range []string{"promotion", "tsNotificationForms", "seoAcceptance", "riskAcceptance", "securityAcceptance", "gatepayContractChange"} {
		fields = append(fields, map[string]any{"key": key, "aiSuggestions": false})
	}
	if extra {
		fields = append(fields, map[string]any{"key": "fixtureNote", "aiSuggestions": true})
	}
	schema := map[string]any{"mode": "SCENARIO_FIELDS", "profile": "ABEE_COLLABORATION", "targetType": "REQUIREMENT", "submitMode": "USER_CONFIRM", "title": "协同配置", "fields": fields}
	if version != "omitted" {
		schema["profileVersion"] = version
	}
	graph := map[string]any{"schemaVersion": 2, "nodes": []any{map[string]any{"id": "review", "type": "agent", "nodeCategory": "REVIEW", "name": "协同审查", "position": map[string]any{"x": 0, "y": 0}, "description": "", "capabilities": map[string]any{"skills": []any{}, "agents": []any{}}, "inputMapping": "需求上下文", "outputType": "FORM", "outputName": "表单", "outputSchema": schema}}, "edges": []any{}}
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestWorkflowScenarioVersionRejectsInvalidJSONAndNonScenarioMode(t *testing.T) {
	for _, version := range []any{0, -1, nil, 1.5, "1", true} {
		raw := workflowScenarioVersionGraph(t, version, false)
		_, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
		if err == nil || !strings.Contains(err.Error(), "profileVersion") {
			t.Errorf("profileVersion=%v must fail explicitly, got %v", version, err)
		}
	}
	raw := workflowScenarioVersionGraph(t, 1, false)
	raw = strings.ReplaceAll(raw, `"SCENARIO_FIELDS"`, `"ENTITY_FIELDS"`)
	raw = strings.ReplaceAll(raw, `"profile":"ABEE_COLLABORATION",`, "")
	_, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
	if err == nil || !strings.Contains(err.Error(), "profileVersion") {
		t.Fatalf("entity profileVersion must fail, got %v", err)
	}
}

func TestWorkflowScenarioVersionsPinMetadataAndSelectedFields(t *testing.T) {
	installWorkflowScenarioV2Fixture(t)
	for _, test := range []struct {
		name, label string
		version     any
		extra       bool
	}{
		{"legacy", "是否需要推广", "omitted", false},
		{"explicit_v1", "是否需要推广", 1, false},
		{"v2_without_optional", "测试目录 v2 推广", 2, false},
		{"v2_with_optional", "测试目录 v2 推广", 2, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := workflowScenarioVersionGraph(t, test.version, test.extra)
			req, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateWorkflowPublishGraph(req.Graph); err != nil {
				t.Fatalf("selected catalog fields must publish: %v", err)
			}
			stored, err := marshalWorkflowGraphForStorage(req.Graph)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := json.Unmarshal(stored, &document); err != nil {
				t.Fatal(err)
			}
			schema := document["nodes"].([]any)[0].(map[string]any)["outputSchema"].(map[string]any)
			if test.version == "omitted" {
				if _, exists := schema["profileVersion"]; exists {
					t.Fatal("legacy configuration was silently upgraded")
				}
			} else if schema["profileVersion"] != float64(test.version.(int)) {
				t.Fatalf("version lost in storage: %s", stored)
			}
			for _, value := range schema["fields"].([]any) {
				if len(value.(map[string]any)) != 2 {
					t.Fatalf("catalog metadata stored as authority: %s", stored)
				}
			}
			response, err := workflowRowResponse(workflowRow{Graph: stored})
			if err != nil {
				t.Fatal(err)
			}
			fields := response.Graph.Nodes[0].OutputSchema.Fields
			want := 6
			if test.extra {
				want = 7
			}
			if len(fields) != want || fields[0].Label != test.label || *fields[0].AISuggestions {
				t.Fatalf("read added fields, changed version or AI: %+v", fields)
			}
			publish, publication := publishWorkflowConfiguration(t, response.Graph, true)
			if publish.Code != http.StatusOK {
				t.Fatalf("publish status=%d body=%s", publish.Code, publish.Body.String())
			}
			assertWorkflowConfigurationJSON(t, stored, publication)
		})
	}
}

func TestWorkflowScenarioVersionsRejectUnknownVersionAndInvalidSelection(t *testing.T) {
	installWorkflowScenarioV2Fixture(t)
	for _, test := range []struct {
		name, message string
		version       any
		extra         bool
		change        func(string) string
	}{
		{"unknown_version", "version", 99, false, nil},
		{"legacy_cross_version_field", "fixtureNote", "omitted", true, nil},
		{"v1_cross_version_field", "fixtureNote", 1, true, nil},
		{"missing_required", "complete field profile", 2, false, func(raw string) string {
			return strings.Replace(raw, `{"aiSuggestions":false,"key":"promotion"},`, "", 1)
		}},
		{"duplicate", "duplicate", 2, false, func(raw string) string { return strings.Replace(raw, `"key":"seoAcceptance"`, `"key":"promotion"`, 1) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := workflowScenarioVersionGraph(t, test.version, test.extra)
			if test.change != nil {
				raw = test.change(raw)
			}
			_, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("invalid selection must fail with %s: %v", test.message, err)
			}
		})
	}
}

func TestWorkflowScenarioUnknownVersionReadDoesNotFallback(t *testing.T) {
	installWorkflowScenarioV2Fixture(t)
	raw := []byte(workflowScenarioVersionGraph(t, 99, false))
	if _, err := workflowRowResponse(workflowRow{Graph: raw}); err == nil {
		t.Fatal("unknown catalog version must not fall back during reads")
	}
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).WithArgs("workflow-1", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).AddRow("workflow-1", "旧配置", "PERSONAL", "需求设计", "DRAFT", "user-1", raw))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	response := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
	if response.Code == http.StatusOK {
		t.Fatalf("GET silently accepted unknown profile version: %s", response.Body.String())
	}
}

func TestWorkflowScenarioLegacySixFieldLifecycleAfterCatalogExpansion(t *testing.T) {
	installWorkflowScenarioV2Fixture(t)
	assertWorkflowCollaborationScenarioReviewFormConfigurationLifecycle(t)
}

func TestWorkflowScenarioVersionV2OptionalFieldCreateGetAndMetadataSave(t *testing.T) {
	installWorkflowScenarioV2Fixture(t)
	raw := workflowScenarioVersionGraph(t, 2, true)
	parsed, err := parseWorkflowWriteRequest(workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"), false, true)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(parsed.Graph)
	if err != nil {
		t.Fatal(err)
	}
	db, mock := newWorkflowSQLMock(t)
	stored := &workflowFieldAIGraphArgument{}
	mock.ExpectExec(`INSERT INTO public\.workflows`).
		WithArgs(sqlmock.AnyArg(), "分层流程", "配置说明", "PERSONAL", "需求设计", "DRAFT", "user-1", stored, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	create := httptest.NewRecorder()
	CreateWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(create, workflowRequest(http.MethodPost, "/api/workflows", workflowConfigurationRequestBody(raw), "user-1"))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	assertWorkflowConfigurationResponse(t, create, expected)
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph"}).
			AddRow("workflow-1", "分层流程", "PERSONAL", "需求设计", "PUBLISHED", "user-1", stored.stored)
	}
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w`).WithArgs("workflow-1", "user-1", workflowScopeOrganization).WillReturnRows(rows())
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).WithArgs("workflow-1").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))
	get := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(get, pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/workflow-1", "", "user-1"), map[string]string{"id": "workflow-1"}))
	if get.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", get.Code, get.Body.String())
	}
	assertWorkflowConfigurationResponse(t, get, expected)
	updated := &workflowFieldAIGraphArgument{}
	mock.ExpectQuery(`UPDATE public\.workflows SET .*RETURNING \*`).
		WithArgs("分层流程", "配置说明", "PERSONAL", "需求设计", updated, sqlmock.AnyArg(), updated, "workflow-1", "user-1").WillReturnRows(rows())
	put := httptest.NewRecorder()
	PutWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(put, pathvar.WithVars(workflowRequest(http.MethodPut, "/api/workflows/workflow-1", workflowConfigurationRequestBody(string(expected)), "user-1"), map[string]string{"id": "workflow-1"}))
	if put.Code != http.StatusOK || !strings.Contains(put.Body.String(), `"status":"PUBLISHED"`) {
		t.Fatalf("metadata save status=%d body=%s", put.Code, put.Body.String())
	}
	assertWorkflowConfigurationJSON(t, stored.stored, updated.stored)
	assertWorkflowConfigurationResponse(t, put, expected)
}
