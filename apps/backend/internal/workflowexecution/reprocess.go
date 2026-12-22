package workflowexecution

import "gorm.io/gorm"

type ReprocessRequest struct {
	ExpectedInstanceVersion int64 `json:"expectedInstanceVersion"`
	ExpectedStepVersion     int64 `json:"expectedStepVersion"`
}

func reprocessTargets(steps []Step, order int, downstream bool) []string {
	ids := []string{}
	for _, s := range steps {
		if s.StepOrder == order || (s.Status == "CONFIRMED" && downstream && s.StepOrder > order) {
			ids = append(ids, s.ID)
		}
	}
	return ids
}
func (r *Runtime) Reprocess(instance, step string, req ReprocessRequest) (Values, error) {
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	if i.Status == "SUPERSEDED" || (s.Status != "CONFIRMED" && !(i.Status == "CANCELLED" && s.Status == "READY")) {
		return nil, fail(409, "REPROCESS_UNAVAILABLE", "只有已确认节点或已关闭流程中待处理的节点可以重新处理")
	}
	if i.StateVersion != req.ExpectedInstanceVersion || s.StateVersion != req.ExpectedStepVersion {
		return nil, fail(409, "STATE_VERSION_CONFLICT", "节点状态已变化，请刷新后重试")
	}
	if r.CheckReprocessable != nil {
		if err = r.CheckReprocessable(); err != nil {
			return nil, err
		}
	}
	var steps []Step
	if err = r.DB.Where("instance_id=?", instance).Order("step_order").Find(&steps).Error; err != nil {
		return nil, err
	}
	ids := reprocessTargets(steps, s.StepOrder, n.StepGate.AffectDownstream)
	// Keep revisions, conversations and successful projections. Running successors
	// are not restarted or invalidated; only confirmation state changes.
	if err = r.DB.Model(&Step{}).Where("id IN ?", ids).Updates(map[string]any{"status": "READY", "state_version": gorm.Expr("state_version+1")}).Error; err != nil {
		return nil, err
	}
	wasClosed := i.Status == "COMPLETED" || i.Status == "CANCELLED"
	i.Status = "ACTIVE"
	i.CompletedAt = nil
	i.CurrentStepID = &s.ID
	i.StateVersion++
	if err = r.DB.Save(i).Error; err != nil {
		return nil, err
	}
	if (wasClosed || r.TaskStatus == "completed" || r.TaskStatus == "cancelled" || r.TaskStatus == "skipped") && r.ReopenTask != nil {
		if err = r.ReopenTask(); err != nil {
			return nil, err
		}
	}
	return Values{"instanceVersion": i.StateVersion, "affectedStepIds": ids}, nil
}
