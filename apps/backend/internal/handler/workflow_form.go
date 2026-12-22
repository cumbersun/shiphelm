package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/fieldwriter"
)

type workflowFormTarget struct {
	Value  string                 `json:"value"`
	Label  string                 `json:"label"`
	Fields []workflowFormFieldDTO `json:"fields"`
}

// workflowFormTargets 返回与业务更新字段对应的表单目录。
func workflowFormTargets() []workflowFormTarget {
	targets := []workflowFormTarget{}
	for _, entity := range []string{"requirement", "bug", "work_item", "mission"} {
		resource, _ := fieldwriter.Resource(entity)
		target := workflowFormTarget{Value: strings.ToUpper(entity), Label: resource.Label, Fields: []workflowFormFieldDTO{}}
		for _, writer := range fieldwriter.WorkflowCatalog(entity) {
			field := workflowFormFieldDTO{Key: writer.FieldKey, Label: writer.Label, Type: writer.FormType, Required: writer.Required, TargetField: writer.UpdateKey, OptionsSource: writer.OptionsSource, ExclusiveOption: writer.ExclusiveOption}
			if len(writer.Options) > 0 {
				field.OptionLabels = map[string]string{}
			}
			for _, option := range writer.Options {
				field.Options = append(field.Options, option.Value)
				field.OptionLabels[option.Value] = option.DisplayName
			}
			target.Fields = append(target.Fields, field)
		}
		targets = append(targets, target)
	}
	return targets
}

// Historical keys are translated once into schema references, never used as write keys.
var legacyWorkflowFieldKeys = map[string]string{
	"needsTranslation": "requires_translation", "expectedGoLive": "expected_release_at",
	"estimateDays": "estimate_days", "plannedStartAt": "planned_start_at", "plannedEndAt": "planned_end_at",
}

func canonicalWorkflowFieldKey(target, key string) string {
	if target == "WORK_ITEM" {
		if key == "plannedStartAt" {
			return "work_item_planned_start_at"
		}
		if key == "plannedEndAt" {
			return "work_item_planned_end_at"
		}
	}
	if value, ok := legacyWorkflowFieldKeys[key]; ok {
		return value
	}
	return key
}

// WorkflowFormFieldsHandler 提供已登录用户可配置的字段定义，不读取业务记录。
func WorkflowFormFieldsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWorkflowUserID(r) == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]interface{}{"list": workflowFormTargets()})
	}
}

// validateWorkflowBoundForm 限制已有字段映射与人工确认语义，保留历史表单。
func validateWorkflowBoundForm(node workflowNodeDTO) error {
	schema := node.OutputSchema
	invalid := func(message string) error {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", message)
	}
	if schema.Mode == "SCENARIO_FIELDS" {
		if err := validateScenarioForm(schema); err != nil {
			return invalid(err.Error())
		}
		return nil
	}
	if schema.Profile != "" {
		return invalid("profile requires SCENARIO_FIELDS")
	}
	if schema.ProfileVersion != 0 {
		return invalid("profileVersion requires SCENARIO_FIELDS")
	}
	if schema.Mode == "" {
		if schema.TargetType != "" || schema.SubmitMode != "" || schema.AISuggestions {
			return invalid("bound form must specify ENTITY_FIELDS mode")
		}
		return nil
	}
	if schema.Mode != "ENTITY_FIELDS" || schema.SubmitMode != "USER_CONFIRM" {
		return invalid("bound form requires ENTITY_FIELDS and USER_CONFIRM")
	}
	var fields []workflowFormFieldDTO
	for _, target := range workflowFormTargets() {
		if target.Value == schema.TargetType {
			fields = target.Fields
		}
	}
	if fields == nil {
		return invalid("bound form target type is invalid")
	}
	seen := map[string]bool{}
	for index, field := range schema.Fields {
		key := canonicalWorkflowFieldKey(schema.TargetType, field.Key)
		if seen[key] {
			return invalid("bound field must be unique")
		}
		seen[key] = true
		found := false
		for _, definition := range fields {
			if definition.Key == key {
				found = true
				// Client schema metadata is a display snapshot, never a write authority.
				definition.AISuggestions = field.AISuggestions
				schema.Fields[index] = definition
			}
		}
		if !found {
			return invalid("bound field is not in the target catalog")
		}
	}
	return nil
}

func hydrateWorkflowBoundForm(schema *workflowOutputSchemaDTO) error {
	if schema != nil && schema.Mode == "SCENARIO_FIELDS" {
		return hydrateScenarioForm(schema)
	}
	if schema == nil || schema.Mode != "ENTITY_FIELDS" {
		return nil
	}
	for index, field := range schema.Fields {
		key := canonicalWorkflowFieldKey(schema.TargetType, field.Key)
		for _, target := range workflowFormTargets() {
			if target.Value != schema.TargetType {
				continue
			}
			for _, definition := range target.Fields {
				if definition.Key == key {
					definition.AISuggestions = field.AISuggestions
					schema.Fields[index] = definition
				}
			}
		}
		if schema.Fields[index].Label == "" {
			schema.Fields[index].Label = field.Key
			schema.Fields[index].Type = "TEXT"
		}
	}
	return nil
}
