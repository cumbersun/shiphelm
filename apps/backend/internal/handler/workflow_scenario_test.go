package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func abeeTestGraph(t *testing.T) workflowGraphDTO {
	t.Helper()
	steps := []string{"BASIC_INFO", "CONTEXT", "PLAN", "COLLABORATION", "REVIEW"}
	actions := []string{"SAVE_BASIC_INFO", "CONFIRM_CONTEXT", "CONFIRM_PLAN", "SUBMIT_REVIEW_MATERIALS", "COMPLETE_TASK"}
	outputs := [][]workflowoutput.Declaration{
		{{ID: "basic_info", Type: "FORM", Name: "基本信息", Required: true, Presentation: "FORM"}},
		{{ID: "context", Type: "JSON", Name: "上下文", Required: true, Presentation: "CONTEXT_LIST", Delivery: "MATERIALS", ContextConfig: &workflowoutput.ContextConfig{Categories: []string{"BUSINESS_RULE", "HISTORICAL_REQUIREMENT", "PRODUCT_DOCUMENT"}, RequireReason: true, AllowExclude: true, RequireVerifiedForCitation: true}}},
		{{ID: "prd", Type: "MARKDOWN", Name: "PRD", Required: true, Presentation: "DOCUMENT", Delivery: "MATERIALS"}, {ID: "prototype", Type: "HTML", Name: "原型", Presentation: "DOCUMENT", Delivery: "MATERIALS"}},
		{{ID: "collaboration", Type: "FORM", Name: "协作方", Required: true, Presentation: "FORM"}, {ID: "collaboration_notes", Type: "MARKDOWN", Name: "协作说明", Presentation: "DOCUMENT", Delivery: "MATERIALS"}, {ID: "review_pack", Type: "MARKDOWN", Name: "评审包", Required: true, Presentation: "DOCUMENT", Delivery: "MATERIALS"}},
		{{ID: "review_materials", Type: "JSON", Name: "评审材料", Presentation: "REVIEW_MATERIALS", Delivery: "MATERIALS", ReviewConfig: &workflowoutput.ReviewConfig{Sources: []string{"GENERATED", "CONTEXT"}, FinalSelection: "USER_SELECT", AllowEmptyFinalSelection: true}}},
	}
	graph := workflowGraphDTO{}
	for i, step := range steps {
		node := workflowNodeDTO{ID: step, Type: "agent", Name: step, ScenarioStep: step, Instruction: "确认后推进", InputMapping: "上一步结果", OutputName: step, OutputType: outputs[i][0].Type, Outputs: outputs[i], StepGate: &workflowoutput.StepGate{Mode: "USER_CONFIRM", Action: actions[i], ActionLabel: "确认"}}
		seen := map[string]bool{}
		for _, out := range outputs[i] {
			if !seen[out.Type] {
				node.OutputTypes = append(node.OutputTypes, out.Type)
				seen[out.Type] = true
			}
		}
		var err error
		if i == 0 {
			node.OutputSchema, err = scenarioProfile("ABEE_BASIC_INFO")
		}
		if i == 3 {
			node.OutputSchema, err = scenarioProfile("ABEE_COLLABORATION")
		}
		if err != nil {
			t.Fatal(err)
		}
		graph.Nodes = append(graph.Nodes, node)
		if i > 0 {
			graph.Edges = append(graph.Edges, workflowEdgeDTO{ID: "edge_" + step, Source: steps[i-1], Target: step})
		}
	}
	return graph
}
func TestAbeeConfigurationPublishAndStorageRoundTrip(t *testing.T) {
	graph := abeeTestGraph(t)
	if err := validateAbeeTemplateGraph(graph); err != nil {
		t.Fatal(err)
	}
	raw, err := marshalWorkflowGraphForStorage(graph)
	if err != nil {
		t.Fatal(err)
	}
	var stored workflowGraphDTO
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Nodes[0].OutputSchema.Fields[0].Label != "" {
		t.Fatal("profile metadata must not be stored as authority")
	}
	response, err := workflowRowResponse(workflowRow{Graph: raw})
	if err != nil {
		t.Fatal(err)
	}
	// Assert the actual read response before publish validation can hydrate it.
	assertAbeeResponseFormMetadata(t, response.Graph)
	stored = response.Graph
	if err = validateWorkflowPublishGraph(stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Nodes[0].OutputSchema.Fields) != 12 || len(stored.Nodes[3].OutputSchema.Fields) != 6 {
		t.Fatal("lost profile fields")
	}
	if stored.Nodes[3].Outputs[2].ID != "review_pack" || stored.Nodes[4].StepGate.Action != "COMPLETE_TASK" {
		t.Fatal("lost configuration")
	}
}

func assertAbeeResponseFormMetadata(t *testing.T, graph workflowGraphDTO) {
	t.Helper()
	var profiles map[string]struct {
		Versions map[string]struct {
			Schema struct {
				Fields []map[string]any `json:"fields"`
			} `json:"schema"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(workflowoutput.ScenarioProfiles, &profiles); err != nil {
		t.Fatal(err)
	}
	for index, profile := range map[int]string{0: "ABEE_BASIC_INFO", 3: "ABEE_COLLABORATION"} {
		raw, err := json.Marshal(graph.Nodes[index].OutputSchema.Fields)
		if err != nil {
			t.Fatal(err)
		}
		var actual []map[string]any
		if err := json.Unmarshal(raw, &actual); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actual, profiles[profile].Versions["1"].Schema.Fields) {
			t.Fatalf("%s response metadata differs from shared profile: got %s", profile, raw)
		}
	}
}

func TestGetWorkflowHydratesStoredScenarioFieldReferences(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	raw, err := marshalWorkflowGraphForStorage(abeeTestGraph(t))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT w\.\*.*FROM public\.workflows w.*WHERE w\.id = \$1.*w\.owner_user_id = \$2 OR w\.scope_type = \$3`).
		WithArgs("workflow-abee", "user-1", workflowScopeOrganization).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "scope_type", "scene", "status", "owner_user_id", "graph", "created_at", "updated_at", "deleted_at"}).
			AddRow("workflow-abee", "Abee 五步流程", "", "PERSONAL", "需求设计", "DRAFT", "user-1", raw, now, now, nil))
	mock.ExpectQuery(`SELECT workflow_id, MAX\(version\) AS version FROM "workflow_publications"`).
		WithArgs("workflow-abee").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "version"}))
	mock.ExpectQuery(`(?s)SELECT DISTINCT .*workflow_id.*FROM public\.requirement_templates`).
		WithArgs("workflow-abee").WillReturnRows(sqlmock.NewRows([]string{"workflow_id", "template_id", "template_name", "node_id", "node_name", "is_default"}))

	req := workflowRequest(http.MethodGet, "/api/workflows/workflow-abee", "", "user-1")
	req = pathvar.WithVars(req, map[string]string{"id": "workflow-abee"})
	recorder := httptest.NewRecorder()
	GetWorkflowHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Data workflowResponse `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	assertAbeeResponseFormMetadata(t, envelope.Data.Graph)
	if len(envelope.Data.Graph.Nodes[0].OutputSchema.Fields) != 12 || len(envelope.Data.Graph.Nodes[3].OutputSchema.Fields) != 6 {
		t.Fatal("scenario response lost required fields")
	}
}
func TestAbeeTemplateIntegrityRejectsIncompleteSemantics(t *testing.T) {
	for _, name := range []string{"field_removed", "wrong_action", "wrong_order", "missing_pack", "unverified_citation", "no_empty_final", "unknown_profile"} {
		t.Run(name, func(t *testing.T) {
			graph := abeeTestGraph(t)
			switch name {
			case "field_removed":
				graph.Nodes[0].OutputSchema.Fields = graph.Nodes[0].OutputSchema.Fields[:11]
			case "wrong_action":
				graph.Nodes[0].StepGate.Action = "COMPLETE_TASK"
			case "wrong_order":
				graph.Edges[0].Target = "PLAN"
			case "missing_pack":
				graph.Nodes[3].Outputs = graph.Nodes[3].Outputs[:2]
			case "unverified_citation":
				graph.Nodes[1].Outputs[0].ContextConfig.RequireVerifiedForCitation = false
			case "no_empty_final":
				graph.Nodes[4].Outputs[0].ReviewConfig.AllowEmptyFinalSelection = false
			case "unknown_profile":
				graph.Nodes[0].OutputSchema.Profile = "UNKNOWN"
			}
			if validateAbeeTemplateGraph(graph) == nil {
				t.Fatal("invalid scenario accepted")
			}
		})
	}
}
func TestScenarioFormCanonicalMetadataAndExclusiveOptions(t *testing.T) {
	schema, _ := scenarioProfile("ABEE_COLLABORATION")
	schema.Fields[1].Options = []string{"arbitrary"}
	schema.Fields[1].Required = false
	schema.Fields[1].ExclusiveOption = ""
	if err := validateScenarioForm(schema); err != nil {
		t.Fatal(err)
	}
	if schema.Fields[1].ExclusiveOption != "none" || !schema.Fields[1].Required {
		t.Fatal("client metadata became authority")
	}
	values := map[string]any{"promotion": "yes", "tsNotificationForms": []any{"group_message", "announcement"}, "seoAcceptance": "no", "riskAcceptance": "yes", "securityAcceptance": "no", "gatepayContractChange": "l0"}
	if err := validateWorkflowFormResult(schema, values); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []any{[]any{"none", "group_message"}, []any{}, []any{"group_message", "group_message"}, []any{"unknown"}, "none"} {
		values["tsNotificationForms"] = invalid
		if validateWorkflowFormResult(schema, values) == nil {
			t.Fatal("invalid multi-selection accepted", invalid)
		}
	}
}
func TestAbeePreviewPerformsNoGateOrBusinessWrites(t *testing.T) {
	node := abeeTestGraph(t).Nodes[4]
	raw, _ := json.Marshal(map[string]any{"node": node, "results": []workflowoutput.Result{{OutputID: "review_materials", Type: "JSON", Materials: []workflowoutput.Material{}}}})
	req := httptest.NewRequest("POST", "/api/workflows/output-contract:validate", strings.NewReader(string(raw)))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "test-user"))
	response := httptest.NewRecorder()
	ValidateWorkflowOutputResultsHandler()(response, req)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"stepGateEvaluated":false`) || !strings.Contains(response.Body.String(), `"businessWritesApplied":false`) {
		t.Fatal(response.Body.String())
	}
}

// Preset integrity belongs to the Abee template fixture, never the generic publish path.
func validateAbeeTemplateGraph(graph workflowGraphDTO) error {
	if err := validateWorkflowPublishGraph(graph); err != nil {
		return err
	}
	actions := map[string]string{"BASIC_INFO": "SAVE_BASIC_INFO", "CONTEXT": "CONFIRM_CONTEXT", "PLAN": "CONFIRM_PLAN", "COLLABORATION": "SUBMIT_REVIEW_MATERIALS", "REVIEW": "COMPLETE_TASK"}
	byStep := map[string]workflowNodeDTO{}
	for _, node := range graph.Nodes {
		if node.ScenarioStep == "" {
			continue
		}
		action, ok := actions[node.ScenarioStep]
		if !ok {
			return fmt.Errorf("unknown scenario step")
		}
		if _, exists := byStep[node.ScenarioStep]; exists {
			return fmt.Errorf("duplicate scenario step")
		}
		if node.Type != "agent" || node.StepGate == nil || node.StepGate.Action != action {
			return fmt.Errorf("scenario step requires its explicit business action")
		}
		byStep[node.ScenarioStep] = node
	}
	if len(byStep) != 5 || len(graph.Nodes) != 5 || len(graph.Edges) != 4 {
		return fmt.Errorf("Abee scenario must retain five connected steps")
	}
	order := []string{"BASIC_INFO", "CONTEXT", "PLAN", "COLLABORATION", "REVIEW"}
	for i := 0; i < 4; i++ {
		found := false
		for _, edge := range graph.Edges {
			if edge.Source == byStep[order[i]].ID && edge.Target == byStep[order[i+1]].ID && edge.SourceHandle == "" {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("Abee scenario steps must follow their configured order")
		}
	}
	for step, profile := range map[string]string{"BASIC_INFO": "ABEE_BASIC_INFO", "COLLABORATION": "ABEE_COLLABORATION"} {
		schema := byStep[step].OutputSchema
		if schema == nil || schema.Mode != "SCENARIO_FIELDS" || schema.Profile != profile {
			return fmt.Errorf("scenario step requires its field profile")
		}
	}
	contextOK, reviewOK, prdOK, prototypeOK, notesOK, packOK := false, false, false, false, false, false
	for _, out := range byStep["CONTEXT"].Outputs {
		cfg := out.ContextConfig
		if out.Presentation == "CONTEXT_LIST" && out.Required && cfg != nil && len(cfg.Categories) == 3 && cfg.RequireReason && cfg.AllowExclude && cfg.RequireVerifiedForCitation {
			contextOK = true
		}
	}
	for _, out := range byStep["REVIEW"].Outputs {
		cfg := out.ReviewConfig
		if out.Presentation == "REVIEW_MATERIALS" && cfg != nil && len(cfg.Sources) == 2 && cfg.AllowEmptyFinalSelection && cfg.FinalSelection == "USER_SELECT" {
			reviewOK = true
		}
	}
	for _, out := range byStep["PLAN"].Outputs {
		if out.ID == "prd" && out.Type == "MARKDOWN" && out.Required {
			prdOK = true
		}
		if out.ID == "prototype" && out.Type == "HTML" && out.Delivery == "MATERIALS" {
			prototypeOK = true
		}
	}
	for _, out := range byStep["COLLABORATION"].Outputs {
		if out.ID == "collaboration_notes" && out.Type == "MARKDOWN" {
			notesOK = true
		}
		if out.ID == "review_pack" && out.Type == "MARKDOWN" && out.Required {
			packOK = true
		}
	}
	if !contextOK || !reviewOK || !prdOK || !prototypeOK || !notesOK || !packOK {
		return fmt.Errorf("Abee scenario requires context rules, PRD, prototype, collaboration notes, review pack and user-selected final materials")
	}
	return nil
}
