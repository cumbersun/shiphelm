package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkflowOutputDeclarationsPersistenceAndValidation(t *testing.T) {
	node := workflowNodeDTO{ID: "a", Type: "agent", OutputTypes: []string{"MARKDOWN", "JSON"}, Outputs: []workflowoutput.Declaration{{ID: "report", Type: "MARKDOWN", Name: "报告", Required: true}, {ID: "data", Type: "JSON", Name: "数据", Required: true, JSONSchema: json.RawMessage(`{"type":"object"}`)}}}
	if err := validateWorkflowOutputContract(node, true); err != nil {
		t.Fatal(err)
	}
	raw, err := marshalWorkflowGraphForStorage(workflowGraphDTO{Nodes: []workflowNodeDTO{node}})
	if err != nil {
		t.Fatal(err)
	}
	var graph workflowGraphDTO
	if err = json.Unmarshal(raw, &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes[0].Outputs) != 2 || graph.Nodes[0].Outputs[0].ID != "report" {
		t.Fatalf("lost declaration %s", raw)
	}
	node.Outputs[1].Type = "HTML"
	if err := validateWorkflowOutputContract(node, false); err == nil {
		t.Fatal("mismatched selected type accepted")
	}
}
func TestWorkflowOutputPreviewHTTP(t *testing.T) {
	payload := `{"node":{"id":"a","type":"agent","outputType":"JSON","outputs":[{"id":"result","type":"JSON","name":"结论","required":true,"jsonSchema":{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"],"additionalProperties":false}}]},"results":[{"outputId":"result","type":"JSON","data":{"summary":"通过"}}]}`
	for _, test := range []struct {
		name, body string
		auth       bool
		status     int
	}{{"auth", payload, false, 401}, {"valid", payload, true, 200}, {"invalid", strings.Replace(payload, `"summary":"通过"`, `"summary":1`, 1), true, 400}, {"unknown", strings.Replace(payload, `"outputId":"result"`, `"outputId":"other"`, 1), true, 400}} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/workflows/output-contract:validate", strings.NewReader(test.body))
			if test.auth {
				r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "u"))
			}
			w := httptest.NewRecorder()
			ValidateWorkflowOutputResultsHandler()(w, r)
			if w.Code != test.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestFormOutputValidationDoesNotAcceptUndeclaredFields(t *testing.T) {
	schema := &workflowOutputSchemaDTO{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", Fields: []workflowFormFieldDTO{{Key: "priority", TargetField: "priority", Type: "SINGLE_SELECT", Required: true}}}
	for _, raw := range []string{`{}`, `{"priority":"UNKNOWN"}`, `{"priority":1}`, `{"priority":"P1","unknown":"x"}`} {
		var data map[string]any
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			t.Fatal(err)
		}
		if err := validateWorkflowFormResult(schema, data); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if err := validateWorkflowFormResult(schema, map[string]any{"priority": "P1"}); err != nil {
		t.Fatal(err)
	}
}

func TestMaterialPreviewNeverEvaluatesGateOrWritesBusiness(t *testing.T) {
	payload := `{"node":{"id":"a","type":"agent","outputType":"HTML","stepGate":{"mode":"USER_CONFIRM","actionLabel":"PRD已确认，开始识别协作方"},"outputs":[{"id":"prototype","type":"HTML","name":"原型","required":true,"delivery":"MATERIALS","presentation":"DOCUMENT"}]},"results":[{"outputId":"prototype","type":"HTML","materials":[{"artifactId":"index","version":1,"name":"index.html","type":"HTML","source":"GENERATED","fileId":"file-1"},{"artifactId":"index","version":2,"name":"index.html","type":"HTML","source":"GENERATED","fileId":"file-2"}]}]}`
	r := httptest.NewRequest("POST", "/api/workflows/output-contract:validate", strings.NewReader(payload)).WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "u"))
	w := httptest.NewRecorder()
	ValidateWorkflowOutputResultsHandler()(w, r)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var envelope struct {
		Data struct {
			StepGateEvaluated     bool                    `json:"stepGateEvaluated"`
			BusinessWritesApplied bool                    `json:"businessWritesApplied"`
			ValidationScope       string                  `json:"validationScope"`
			Outputs               []workflowoutput.Result `json:"outputs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.ValidationScope != "OUTPUT_STRUCTURE" || envelope.Data.StepGateEvaluated || envelope.Data.BusinessWritesApplied || len(envelope.Data.Outputs) != 1 {
		t.Fatalf("unexpected preview response %s", w.Body.String())
	}
	var req struct {
		Node workflowNodeDTO `json:"node"`
	}
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		t.Fatal(err)
	}
	graph, err := marshalWorkflowGraphForStorage(workflowGraphDTO{Nodes: []workflowNodeDTO{req.Node}})
	if err != nil || !strings.Contains(string(graph), `"stepGate"`) || !strings.Contains(string(graph), `"delivery":"MATERIALS"`) {
		t.Fatalf("lost config %s %v", graph, err)
	}
}

func TestEmptyDocumentGateSurvivesPublicationSerialization(t *testing.T) {
	var node workflowNodeDTO
	if err := json.Unmarshal([]byte(`{"id":"docs","type":"agent","stepGate":{"mode":"USER_CONFIRM","actionLabel":"确认并继续","allowEmptyDocuments":true}}`), &node); err != nil {
		t.Fatal(err)
	}
	if node.StepGate == nil || !node.StepGate.AllowEmptyDocuments {
		t.Fatal("gate lost during config decoding")
	}
	raw, err := json.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}
	var decoded workflowNodeDTO
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.StepGate.AllowEmptyDocuments {
		t.Fatal("publication serialization dropped gate")
	}
}
