package handler

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"io"
	"net/http"
	"strings"
)

// Legacy nodes remain readable without rewriting stored graphs or publications.
func workflowOutputDeclarations(node workflowNodeDTO) []workflowoutput.Declaration {
	if node.Outputs != nil {
		return node.Outputs
	}
	kinds := node.OutputTypes
	if kinds == nil {
		kinds = []string{node.OutputType}
		if node.OutputType == "" {
			kinds = []string{"TEXT"}
		}
	}
	rows := []workflowoutput.Declaration{}
	for i, kind := range kinds {
		name := kind
		if i == 0 && node.OutputName != "" {
			name = node.OutputName
		}
		row := workflowoutput.Declaration{ID: strings.ToLower(kind), Type: kind, Name: name, Required: true}
		if kind == "JSON" {
			row.JSONSchema = json.RawMessage(`{"type":"object"}`)
		}
		rows = append(rows, row)
	}
	return rows
}
func validateWorkflowFormResult(schema *workflowOutputSchemaDTO, data map[string]any) error {
	if schema == nil {
		return fmt.Errorf("form configuration is required")
	}
	if schema.Mode == "SCENARIO_FIELDS" {
		if err := validateScenarioForm(schema); err != nil {
			return err
		}
	}
	allowed := map[string]workflowFormFieldDTO{}
	for _, field := range schema.Fields {
		allowed[field.Key] = field
		if field.Required {
			if _, ok := data[field.Key]; !ok {
				return fmt.Errorf("form field %s is required", field.Key)
			}
		}
	}
	for key, value := range data {
		field, ok := allowed[key]
		if !ok {
			return fmt.Errorf("undeclared form field %s", key)
		}
		if schema.Mode == "ENTITY_FIELDS" {
			writer, ok := fieldwriter.WorkflowLookup(strings.ToLower(schema.TargetType), key)
			if !ok {
				return fmt.Errorf("form field %s is not writable", key)
			}
			if err := fieldwriter.ValidateValue(writer, value); err != nil {
				return err
			}
			continue
		}
		if field.Type == "MULTI_SELECT" {
			items, ok := value.([]any)
			if !ok {
				return fmt.Errorf("form field %s requires array", key)
			}
			seen := map[string]bool{}
			for _, item := range items {
				text, ok := item.(string)
				found := false
				for _, option := range field.Options {
					if option == text {
						found = true
					}
				}
				if !ok || (field.OptionsSource == "" && !found) || strings.TrimSpace(text) == "" || seen[text] {
					return fmt.Errorf("invalid form selection %s", key)
				}
				seen[text] = true
			}
			if field.ExclusiveOption != "" && seen[field.ExclusiveOption] && len(items) > 1 {
				return fmt.Errorf("%s exclusive option cannot be combined", key)
			}
			if field.Required && len(items) == 0 {
				return fmt.Errorf("form field %s is required", key)
			}
			continue
		}
		if field.OptionsSource != "" {
			text, ok := value.(string)
			if !ok || (field.Required && strings.TrimSpace(text) == "") {
				return fmt.Errorf("%s requires a nonempty resource identifier", key)
			}
			continue
		}
		writer := fieldwriter.Writer{FieldKey: key, FormType: field.Type, Required: field.Required}
		for _, option := range field.Options {
			writer.Options = append(writer.Options, enums.EnumOption{Value: option})
		}
		if err := fieldwriter.ValidateValue(writer, value); err != nil {
			return err
		}
	}
	return nil
}

// ValidateWorkflowOutputResultsHandler validates supplied preview data only.
// It does not load entities, execute HTML, call Agents or persist any artifact/value.
func ValidateWorkflowOutputResultsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWorkflowUserID(r) == "" {
			writeLifecycleError(r, w, 401, "authentication required")
			return
		}
		var req struct {
			Node    workflowNodeDTO         `json:"node"`
			Results []workflowoutput.Result `json:"results"`
		}
		d := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
		d.DisallowUnknownFields()
		if err := d.Decode(&req); err != nil {
			writeLifecycleError(r, w, 400, "invalid output validation payload")
			return
		}
		var extra any
		if err := d.Decode(&extra); err != io.EOF {
			writeLifecycleError(r, w, 400, "invalid trailing payload")
			return
		}
		if req.Node.Type != "agent" {
			writeLifecycleError(r, w, 400, "only Agent nodes declare outputs")
			return
		}
		if err := validateWorkflowOutputContract(req.Node, true); err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		rows, err := workflowoutput.ValidateResults(workflowOutputDeclarations(req.Node), req.Results, func(data map[string]any) error { return validateWorkflowFormResult(req.Node.OutputSchema, data) })
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{
			"valid": true, "outputs": rows, "validationScope": "OUTPUT_STRUCTURE",
			"stepGateEvaluated": false, "businessWritesApplied": false,
		})
	}
}
