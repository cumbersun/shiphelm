package workflowexecution

import (
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"reflect"
)

// Adoption uses the server's current suggestion, never a client draft value.
type AdoptFormRequest struct {
	ExpectedInputRevision     int64    `json:"expectedInputRevision"`
	ExpectedSuggestionVersion int64    `json:"expectedSuggestionVersion"`
	FieldKeys                 []string `json:"fieldKeys"`
}

// The existing lifecycle transaction includes the domain write and display snapshot.
func (r *Runtime) AdoptForm(instance, step string, req AdoptFormRequest) (Values, error) {
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err = r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if !IsForm(n) {
		return nil, fail(422, "NOT_FORM", "当前节点不是业务表单")
	}
	out, err := r.readFormOutput(n.OutputSchema, step)
	if err != nil {
		return nil, err
	}
	if err = r.adoptFormValues(n.OutputSchema, s, &out, req); err != nil {
		return nil, err
	}
	out.DraftVersion++
	out.DraftUpdatedBy = &r.ActorID
	if err = r.DB.Save(&out).Error; err != nil {
		return nil, err
	}
	return Values{"draftVersion": out.DraftVersion, "draftValues": out.DraftValues, "baseValues": out.BaseValues, "fieldSources": out.FieldSources}, nil
}

func (r *Runtime) adoptFormValues(schema Schema, step *Step, out *Output, req AdoptFormRequest) error {
	if len(req.FieldKeys) == 0 {
		return fail(422, "INVALID_CHANGE", "请选择要采纳的字段")
	}
	if req.ExpectedSuggestionVersion != out.SuggestionVersion {
		return fail(409, "SUGGESTION_VERSION_CONFLICT", "AI 建议已更新，请刷新后重新采纳")
	}
	fields := map[string]fieldwriter.Writer{}
	for _, f := range r.visibleFormFields(schema, step.InputSnapshot.ResolvedFormSchema) {
		fields[f.FieldKey] = f
	}
	selected := []fieldwriter.Writer{}
	values := Values{}
	for _, key := range req.FieldKeys {
		field, exists := fields[key]
		if !exists {
			return fail(422, "INVALID_CHANGE", "仅允许采纳配置中的表单字段")
		}
		if _, duplicate := values[key]; duplicate {
			return fail(422, "INVALID_CHANGE", "采纳字段不能重复")
		}
		suggestion, exists := out.AISuggestions[key]
		if !exists || !step.InputSnapshot.AIEnabled[key] {
			return fail(409, "SUGGESTION_VERSION_CONFLICT", "AI 建议不可用，请刷新后重新采纳")
		}
		selected = append(selected, field)
		values[key] = suggestion.Value
	}
	if err := ValidateForm(selected, values); err != nil {
		return err
	}
	current, err := r.readFormValues(schema)
	if err != nil {
		return err
	}
	full := Values{}
	for key, value := range current {
		full[key] = value
	}
	changes := Values{}
	for key, value := range values {
		if !reflect.DeepEqual(current[key], out.BaseValues[key]) && !reflect.DeepEqual(current[key], value) {
			return fail(409, "FORM_BASE_CONFLICT", "需求字段已由其他操作修改，请刷新表单后再采纳")
		}
		full[key] = value
		if !reflect.DeepEqual(current[key], value) {
			changes[key] = value
		}
	}
	if len(changes) > 0 {
		if err = r.writeFormValues(schema, changes, full); err != nil {
			return err
		}
	}
	applied, err := r.readFormValues(schema)
	if err != nil {
		return err
	}
	if out.BaseValues == nil {
		out.BaseValues = Values{}
	}
	if out.DraftValues == nil {
		out.DraftValues = Values{}
	}
	if out.FieldSources == nil {
		out.FieldSources = Values{}
	}
	for key := range values {
		out.BaseValues[key] = applied[key]
		out.DraftValues[key] = applied[key]
		out.FieldSources[key] = Values{"kind": "AI", "runId": out.SourceRunID, "suggestionVersion": out.SuggestionVersion, "value": applied[key]}
	}
	return nil
}
