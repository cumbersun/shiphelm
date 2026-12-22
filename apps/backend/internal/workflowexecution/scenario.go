package workflowexecution

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"maps"
)

func isCollaboration(s Schema) bool {
	return s.Mode == "SCENARIO_FIELDS" && s.Profile == "ABEE_COLLABORATION"
}
func resolveScenarioFields(s Schema) ([]fieldwriter.Writer, error) {
	if !isCollaboration(s) || s.TargetType != "REQUIREMENT" || s.SubmitMode != "USER_CONFIRM" {
		return nil, fail(422, "UNSUPPORTED_FORM", "暂不支持该场景表单")
	}
	raw, required, err := workflowoutput.ResolveScenario(s.Profile, s.ProfileVersion)
	if err != nil {
		return nil, fail(422, "UNSUPPORTED_FORM", err.Error())
	}
	var catalog struct {
		Fields []struct {
			Key, Label, Type string
			Required         bool
			Options          []string
			OptionLabels     map[string]string
			ExclusiveOption  string
		}
	}
	if err = json.Unmarshal(raw, &catalog); err != nil {
		return nil, err
	}
	definitions := map[string]fieldwriter.Writer{}
	for _, f := range catalog.Fields {
		w := fieldwriter.Writer{EntityType: "collaboration", FieldKey: f.Key, Label: f.Label, FormType: f.Type, Required: f.Required, ExclusiveOption: f.ExclusiveOption}
		for _, o := range f.Options {
			w.Options = append(w.Options, enums.EnumOption{Value: o, DisplayName: f.OptionLabels[o]})
		}
		definitions[f.Key] = w
	}
	seen := map[string]bool{}
	result := []fieldwriter.Writer{}
	for _, f := range s.Fields {
		w, ok := definitions[f.Key]
		if !ok || seen[f.Key] {
			return nil, fail(422, "UNSUPPORTED_FIELD", "不支持或重复的场景字段："+f.Key)
		}
		seen[f.Key] = true
		result = append(result, w)
	}
	for _, key := range required {
		if !seen[key] {
			return nil, fail(422, "UNSUPPORTED_FORM", "角色协同表单必须保留全部六项字段")
		}
	}
	return result, nil
}
func validateFieldValue(f fieldwriter.Writer, v any) error {
	if f.FormType != "MULTI_SELECT" || f.EntityType == "requirement" {
		return fieldwriter.ValidateValue(f, v)
	}
	// Only the versioned collaboration TS field is writable as a multi-select.
	if f.EntityType != "collaboration" || f.FieldKey != review.CollaborationFieldTS {
		return fmt.Errorf("unsupported multi-select")
	}
	var values []string
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &values); err != nil {
		return err
	}
	return review.ValidateTSNotificationForms(values)
}

// Use the existing domain validator; model-provided tag codes are never trusted.
func CollaborationValues(values Values) (review.CollaborationDecisionValues, error) {
	var result review.CollaborationDecisionValues
	raw, err := json.Marshal(values)
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, err
	}
	return result, review.ValidateCollaborationConfirmValues(result)
}
func (r *Runtime) readFormValues(s Schema) (Values, error) {
	if isCollaboration(s) {
		if r.ReadCollaboration == nil {
			return nil, fail(503, "COLLABORATION_UNAVAILABLE", "角色协同服务暂不可用")
		}
		values, err := r.ReadCollaboration()
		return r.visibleFormValues(s, values), err
	}
	return r.ReadValues()
}
func (r *Runtime) writeFormValues(s Schema, changes, full Values) error {
	if isCollaboration(s) {
		if r.WriteCollaboration == nil {
			return fail(503, "COLLABORATION_UNAVAILABLE", "角色协同服务暂不可用")
		}
		if r.HideGatePay {
			full = maps.Clone(full)
			if full == nil {
				full = Values{}
			}
			full[review.CollaborationFieldGatepay] = review.CollaborationValueNotInvolved
		}
		return r.WriteCollaboration(full)
	}
	fields, err := ResolveFields(s)
	if err != nil {
		return err
	}
	selected := fields[:0]
	for _, field := range fields {
		if _, changed := changes[field.FieldKey]; changed {
			selected = append(selected, field)
		}
	}
	if err = ValidateForm(selected, changes); err != nil {
		return err
	}
	return r.WriteValues(changes)
}
