package workflowexecution

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func selectionWritable(i *Instance, s *Step, revision int64) error {
	if (i.Status != "ACTIVE" && i.Status != "COMPLETED") || (s.Status != "READY" && s.Status != "CONFIRMED") {
		return fail(409, "STEP_NOT_READY", "当前步骤不可修改，请刷新状态")
	}
	if revision != s.InputRevision {
		return fail(409, "INPUT_REVISION_CONFLICT", "步骤输入已变化，请刷新")
	}
	return nil
}

// Update future sends only. Run requests and already confirmed input snapshots remain immutable.
func (r *Runtime) refreshNextMaterialSelection(instance string, source *Step) error {
	if source.Status != "CONFIRMED" {
		return nil
	}
	var next Step
	err := r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("instance_id=? AND step_order > ?", instance, source.StepOrder).Order("step_order").First(&next).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if next.Status != "READY" || next.InputSnapshot.InitializedRevision != next.InputRevision {
		return nil
	}
	refs, err := r.upstreamMaterials(instance, next.StepOrder)
	if err != nil {
		return err
	}
	next.InputSnapshot.UpstreamMaterials = refs
	next.StateVersion++
	return r.DB.Save(&next).Error
}

// Reconcile live inputs with existing outputs so removed/superseded files and
// manual uploads in older snapshots cannot be silently reintroduced. Runs and
// confirmed snapshots remain immutable.
func (r *Runtime) InputMaterials(instance string, step *Step) ([]MaterialRef, error) {
	if step.Status != "READY" || step.InputSnapshot.InitializedRevision != step.InputRevision {
		return append([]MaterialRef{}, step.InputSnapshot.UpstreamMaterials...), nil
	}
	return r.upstreamMaterials(instance, step.StepOrder)
}
