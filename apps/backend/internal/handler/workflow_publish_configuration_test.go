package handler

import (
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

func TestPublishWorkflowUsesGenericRulesForScenarioMarkers(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*workflowGraphDTO)
	}{
		{"four_steps", func(graph *workflowGraphDTO) {
			graph.Nodes = graph.Nodes[:4]
			graph.Edges = graph.Edges[:3]
		}},
		{"reordered_steps", func(graph *workflowGraphDTO) {
			graph.Nodes[0], graph.Nodes[1] = graph.Nodes[1], graph.Nodes[0]
			graph.Edges = nil
			for index := 1; index < len(graph.Nodes); index++ {
				graph.Edges = append(graph.Edges, workflowEdgeDTO{ID: "edge_" + graph.Nodes[index].ID, Source: graph.Nodes[index-1].ID, Target: graph.Nodes[index].ID})
			}
		}},
		{"different_valid_action", func(graph *workflowGraphDTO) {
			graph.Nodes[0].StepGate.Action = "CONFIRM_OUTPUTS"
			graph.Nodes[0].StepGate.ActionLabel = "确认当前内容"
		}},
		{"without_template_specific_outputs", func(graph *workflowGraphDTO) {
			graph.Nodes[2].Outputs = graph.Nodes[2].Outputs[:1]
			graph.Nodes[2].Outputs[0].ID = "requirement_note"
			graph.Nodes[2].OutputTypes = []string{"MARKDOWN"}
			graph.Nodes[3].Outputs = graph.Nodes[3].Outputs[:1]
			graph.Nodes[3].OutputTypes = []string{"FORM"}
		}},
		{"different_context_policy", func(graph *workflowGraphDTO) {
			graph.Nodes[1].Outputs[0].ContextConfig.Categories = []string{"PRODUCT_DOCUMENT"}
			graph.Nodes[1].Outputs[0].ContextConfig.RequireVerifiedForCitation = false
		}},
		{"different_review_policy", func(graph *workflowGraphDTO) {
			graph.Nodes[4].Outputs[0].ReviewConfig.Sources = []string{"GENERATED"}
			graph.Nodes[4].Outputs[0].ReviewConfig.AllowEmptyFinalSelection = false
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graph := abeeTestGraph(t)
			enabled, disabled := true, false
			graph.Nodes[0].OutputSchema.Fields[0].AISuggestions = &enabled
			graph.Nodes[0].OutputSchema.Fields[4].AISuggestions = &disabled
			test.change(&graph)
			if err := validateWorkflowGraph(graph); err != nil {
				t.Fatalf("fixture must be a valid saved draft: %v", err)
			}
			response, publication := publishWorkflowConfiguration(t, graph, true)
			if response.Code != http.StatusOK {
				t.Fatalf("generic configuration was rejected: status=%d body=%s", response.Code, response.Body.String())
			}
			expected, err := marshalWorkflowGraphForStorage(graph)
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal(expected, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(publication, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("publication changed configured markers, actions, outputs or field AI settings: got %s want %s", publication, expected)
			}
			if !strings.Contains(response.Body.String(), `"status":"PUBLISHED"`) || !strings.Contains(response.Body.String(), `"currentVersion":"v1.0.0"`) {
				t.Fatalf("publication was not returned: %s", response.Body.String())
			}
		})
	}
}

func TestPublishWorkflowStillRejectsInvalidGenericConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, message string
		change        func(*workflowGraphDTO)
	}{
		{"disconnected", "one connected flow", func(graph *workflowGraphDTO) {
			graph.Edges = graph.Edges[1:]
		}},
		{"invalid_bound_field", "not in the target catalog", func(graph *workflowGraphDTO) {
			graph.Nodes[0].OutputSchema = &workflowOutputSchemaDTO{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Title: "字段", Fields: []workflowFormFieldDTO{{Key: "status"}}}
		}},
		{"invalid_output", "invalid or duplicate output", func(graph *workflowGraphDTO) {
			graph.Nodes[2].Outputs[0].Type = "UNSUPPORTED"
		}},
		{"incomplete_field_profile", "complete field profile", func(graph *workflowGraphDTO) {
			graph.Nodes[0].OutputSchema.Fields = graph.Nodes[0].OutputSchema.Fields[:11]
		}},
		{"unknown_field_profile", "unknown scenario field profile", func(graph *workflowGraphDTO) {
			graph.Nodes[0].OutputSchema.Profile = "UNKNOWN"
		}},
		{"unsupported_field_ai", "does not support AI suggestions", func(graph *workflowGraphDTO) {
			enabled := true
			graph.Nodes[0].OutputSchema.Fields[1].AISuggestions = &enabled
		}},
		{"invalid_confirmation_action", "unsupported business confirmation action", func(graph *workflowGraphDTO) {
			graph.Nodes[0].StepGate.Action = "UNKNOWN"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			graph := abeeTestGraph(t)
			test.change(&graph)
			response, _ := publishWorkflowConfiguration(t, graph, false)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.message) {
				t.Fatalf("expected a descriptive configuration error: status=%d body=%s", response.Code, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "internal server error") {
				t.Fatalf("configuration error was hidden: %s", response.Body.String())
			}
		})
	}
}

// Only database operations are mocked; graph validation, publication and HTTP
// serialization use the real handler. No task or entity writer is involved.
func publishWorkflowConfiguration(t *testing.T, graph workflowGraphDTO, expectPublished bool) (*httptest.ResponseRecorder, []byte) {
	return publishWorkflowConfigurationWithDependencies(t, graph, expectPublished, nil)
}

func publishWorkflowConfigurationWithDependencies(t *testing.T, graph workflowGraphDTO, expectPublished bool, prepareDependencies func(sqlmock.Sqlmock)) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	db, mock := newWorkflowSQLMock(t)
	raw, err := marshalWorkflowGraphForStorage(graph)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "workflows" WHERE .*id = \$1.*owner_user_id = \$2.*FOR UPDATE`).
		WithArgs("workflow-configuration", "user-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at"}).
			AddRow("workflow-configuration", "可配置流程", "PERSONAL", "需求设计", "DRAFT", "user-1", raw, now, now))
	publication := &workflowFieldAIGraphArgument{}
	if expectPublished {
		if prepareDependencies != nil {
			prepareDependencies(mock)
		}
		mock.ExpectQuery(`SELECT COALESCE\(MAX\(version\), 0\) FROM "workflow_publications" WHERE workflow_id = \$1`).
			WithArgs("workflow-configuration").WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))
		mock.ExpectExec(`INSERT INTO public\.workflow_publications`).
			WithArgs(sqlmock.AnyArg(), "workflow-configuration", 1, publication, "user-1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(`UPDATE public\.workflows SET status = \$1, updated_at = \$2`).
			WithArgs("PUBLISHED", sqlmock.AnyArg(), "workflow-configuration", "user-1").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
	} else {
		mock.ExpectRollback()
	}
	request := pathvar.WithVars(workflowRequest(http.MethodPost, "/api/workflows/workflow-configuration/publish", `{"bindings":[{"templateId":"template-1","nodeIds":["node-1"]}],"setDefault":false}`, "user-1"), map[string]string{"id": "workflow-configuration"})
	response := httptest.NewRecorder()
	PublishWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(response, request)
	return response, publication.stored
}
