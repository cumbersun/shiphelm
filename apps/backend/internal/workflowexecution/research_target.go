// Research targets reuse Workflow permissions and never advance a node.
package workflowexecution

func (r *Runtime) ResearchTarget(instanceID, stepID string) (Values, error) {
	if r.CheckWritable == nil {
		return nil, fail(403, "FORBIDDEN", "缺少步骤写权限")
	}
	if err := r.CheckWritable(); err != nil {
		return nil, err
	}
	i, s, n, err := r.load(instanceID, stepID, false)
	if err != nil {
		return nil, err
	}
	var current string
	if err = r.DB.Model(&Instance{}).Select("id").Where("work_item_id=?", r.TaskID).Order("round_no DESC").Limit(1).Scan(&current).Error; err != nil {
		return nil, err
	}
	if current != i.ID {
		return nil, fail(409, "HISTORICAL_INSTANCE", "历史流程不可关联")
	}
	if err = writable(i, s, s.InputRevision); err != nil {
		return nil, err
	}
	if n.Type != "competitive-research" {
		return nil, fail(422, "INVALID_STEP", "请选择竞品调研节点")
	}
	if s.InputSnapshot.InitializedRevision != s.InputRevision {
		return nil, fail(409, "STEP_NOT_INITIALIZED", "请先在 Codrive 准备该节点")
	}
	return Values{"bindingKey": researchHash(r.ActorID + "\x00" + instanceID + "\x00" + stepID), "workItemId": r.TaskID, "instanceId": instanceID, "stepId": stepID, "stepName": n.Name, "expectedInputRevision": s.InputRevision, "outputIds": []string{"report", "evidence-images"}}, nil
}

// Selection exposes readable nodes even when delivery is currently unsupported.
// The binding endpoint still calls ResearchTarget for authoritative validation.
func (r *Runtime) ResearchTargetOption(instanceID, stepID string) (Values, error) {
	i, s, n, err := r.load(instanceID, stepID, false)
	if err != nil {
		return nil, err
	}
	out := Values{"workItemId": r.TaskID, "instanceId": i.ID, "stepId": s.ID, "stepName": n.Name, "nodeType": n.Type, "stepStatus": s.Status, "canDeliver": false}
	if n.Type != "competitive-research" {
		out["restriction"] = "该节点不是竞品调研节点，当前可查看和选择，暂不支持回传"
		return out, nil
	}
	// CheckWritable is the task/requirement lifecycle gate. Read access was
	// already checked by WorkflowExecution; a closed task stays selectable.
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			out["restriction"] = "当前需求或工作项不可写，暂不支持回传"
			return out, nil
		}
	}
	target, err := r.ResearchTarget(instanceID, stepID)
	if err != nil {
		if e, ok := err.(*Error); ok {
			out["restriction"] = e.Message
			return out, nil
		}
		return nil, err
	}
	for key, value := range target {
		out[key] = value
	}
	out["canDeliver"] = true
	return out, nil
}
