package workflowexecution

import "reflect"

// Confirmation requires saved, current business values; AI suggestions are optional.
func validateSavedForm(out Output, current Values) error {
	for key, value := range out.DraftValues {
		if !reflect.DeepEqual(value, out.BaseValues[key]) {
			return fail(409, "FORM_UNSAVED", "表单有未保存的修改，请先保存后再操作")
		}
		if !reflect.DeepEqual(value, current[key]) {
			return fail(409, "FORM_BASE_CONFLICT", "需求信息已更新，请刷新表单后再操作")
		}
	}
	return nil
}

type SaveFormRequest struct {
	ExpectedInputRevision int64 `json:"expectedInputRevision"`
	ExpectedDraftVersion  int64 `json:"expectedDraftVersion"`
}

// Save writes business values through the existing domain writer, independently
// of confirmation. The caller owns the transaction, including business updates.
func (r *Runtime) SaveForm(instance, step string, req SaveFormRequest) (Values, error) {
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
	if out.DraftVersion != req.ExpectedDraftVersion {
		return nil, fail(409, "DRAFT_VERSION_CONFLICT", "表单已变化，请刷新后再保存")
	}
	current, err := r.readFormValues(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	changes := Values{}
	for key, value := range out.DraftValues {
		if !reflect.DeepEqual(current[key], out.BaseValues[key]) && !reflect.DeepEqual(current[key], value) {
			return nil, fail(409, "FORM_BASE_CONFLICT", "需求字段已由其他操作修改，请刷新表单后再保存")
		}
		if !reflect.DeepEqual(current[key], value) {
			changes[key] = value
		}
	}
	if len(changes) > 0 || isCollaboration(n.OutputSchema) {
		if err = r.writeFormValues(n.OutputSchema, changes, out.DraftValues); err != nil {
			return nil, err
		}
	}
	applied, err := r.readFormValues(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	for key := range out.DraftValues {
		out.DraftValues[key] = applied[key]
		out.BaseValues[key] = applied[key]
	}
	out.DraftVersion++
	if err = r.DB.Save(&out).Error; err != nil {
		return nil, err
	}
	return Values{"draftVersion": out.DraftVersion, "draftValues": out.DraftValues, "baseValues": out.BaseValues}, nil
}
