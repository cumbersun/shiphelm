package workflowexecution

import (
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/review"
	"maps"
)

// Business visibility is evaluated for each request, not frozen in a publication
// or an initialized step. Keep the published six-field profile unchanged.
func (r *Runtime) visibleFormFields(s Schema, fields []fieldwriter.Writer) []fieldwriter.Writer {
	if !isCollaboration(s) || !r.HideGatePay {
		return fields
	}
	visible := make([]fieldwriter.Writer, 0, len(fields))
	for _, field := range fields {
		if field.FieldKey != review.CollaborationFieldGatepay {
			visible = append(visible, field)
		}
	}
	return visible
}
func (r *Runtime) visibleFormValues(s Schema, values Values) Values {
	if !isCollaboration(s) || !r.HideGatePay {
		return values
	}
	visible := maps.Clone(values)
	delete(visible, review.CollaborationFieldGatepay)
	return visible
}
func (r *Runtime) formSnapshot(s Schema, snapshot Snapshot) Snapshot {
	snapshot.ResolvedFormSchema = r.visibleFormFields(s, snapshot.ResolvedFormSchema)
	if isCollaboration(s) && r.HideGatePay {
		snapshot.AIEnabled = maps.Clone(snapshot.AIEnabled)
		delete(snapshot.AIEnabled, review.CollaborationFieldGatepay)
	}
	return snapshot
}
func (r *Runtime) applyFormOutputPolicy(s Schema, out *Output) error {
	if !isCollaboration(s) {
		return nil
	}
	key := review.CollaborationFieldGatepay
	if r.HideGatePay {
		out.BaseValues = r.visibleFormValues(s, out.BaseValues)
		out.DraftValues = r.visibleFormValues(s, out.DraftValues)
		out.AISuggestions = maps.Clone(out.AISuggestions)
		delete(out.AISuggestions, key)
		out.FieldSources = maps.Clone(out.FieldSources)
		delete(out.FieldSources, key)
		return nil
	}
	// A previously hidden field becomes editable again after a lead-business change.
	_, hasBase := out.BaseValues[key]
	_, hasDraft := out.DraftValues[key]
	if hasBase && hasDraft {
		return nil
	}
	current, err := r.readFormValues(s)
	if err != nil {
		return err
	}
	if !hasBase {
		out.BaseValues = maps.Clone(out.BaseValues)
		if out.BaseValues == nil {
			out.BaseValues = Values{}
		}
		out.BaseValues[key] = current[key]
	}
	if !hasDraft {
		out.DraftValues = maps.Clone(out.DraftValues)
		if out.DraftValues == nil {
			out.DraftValues = Values{}
		}
		out.DraftValues[key] = current[key]
	}
	return nil
}
func (r *Runtime) readFormOutput(s Schema, stepID string) (Output, error) {
	var out Output
	if err := r.DB.Where("step_id=?", stepID).First(&out).Error; err != nil {
		return out, err
	}
	err := r.applyFormOutputPolicy(s, &out)
	return out, err
}
