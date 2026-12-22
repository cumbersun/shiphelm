package requirementstatus

import "fmt"

// ReviewPendingSQL accepts only a trusted node alias supplied by code. Review
// tasks can be created in advance: only a completed parent activates this step.
func ReviewPendingSQL(node string) string {
	return fmt.Sprintf(`(LOWER(BTRIM(%[1]s.status)) IN ('done','completed') AND EXISTS (
 SELECT 1 FROM work_items status_review
 WHERE status_review.requirement_node_id::text = %[1]s.id::text
 AND status_review.requirement_id::text = %[1]s.requirement_id::text
 AND status_review.work_item_type = 'review' AND status_review.deleted_at IS NULL
 AND LOWER(BTRIM(status_review.status)) NOT IN ('completed','done')
 AND status_review.extra #>> '{review,reviewType}' IN ('REQUIREMENT_INFO_REVIEW','REQUIREMENT_QUALITY_REVIEW')
 ))`, node)
}

// enabledRoleKeysJSON accepts a trusted requirement alias supplied by code and
// renders lifecycle.enabledRoleKeys as a jsonb array (non-array => empty array).
func enabledRoleKeysJSON(requirement string) string {
	return fmt.Sprintf(`(CASE WHEN jsonb_typeof(%[1]s.extra #> '{lifecycle,enabledRoleKeys}') = 'array' THEN %[1]s.extra #> '{lifecycle,enabledRoleKeys}' ELSE '[]'::jsonb END)`, requirement)
}

// nodeRuleRoleIDsJSON accepts a trusted node alias supplied by code and renders
// the node's default_task_rules as a jsonb array (NULL/non-array => empty array).
func nodeRuleRoleIDsJSON(node string) string {
	return fmt.Sprintf(`(CASE WHEN jsonb_typeof(%[1]s.default_task_rules) = 'array' THEN %[1]s.default_task_rules ELSE '[]'::jsonb END)`, node)
}

// EffectiveNodeSQL computes a read-only projection. No historical node/task or
// stored current_visible_node_id is rewritten by this expression.
//
// 可见性口径必须与 Go 侧 requirement_flow_visibility.go 的 ShouldShowFlowCardByRoleKeys
// 完全一致，否则流程图/需求列表可能"看得见某个节点，状态却定位不到它"：
//  1. skip_task_generation 节点无角色约束，始终参与；
//  2. 未配置 enabledRoleKeys 时不做角色过滤；
//  3. 否则取「节点自身 role_id ∪ default_task_rules[].roleId」换成 role_key 后求交集。
//
// 第 3 条是关键：只认自身 role_id 会把"说明里没启用、仅靠任务规则角色带出"的节点
// （如 测试验证 自身角色 QC 未启用、但带出 PD 的 PD验收 规则）判成不可见，需求状态
// 只能回退成节点标题/进行中——详情属性与需求列表于是显示错状态。
func EffectiveNodeSQL(requirement string) string {
	return fmt.Sprintf(`(SELECT status_node.id FROM requirement_nodes status_node
 JOIN requirement_phases status_phase ON status_phase.id = status_node.requirement_phase_id AND status_phase.deleted_at IS NULL
 LEFT JOIN roles status_role ON status_role.id = status_node.role_id AND status_role.deleted_at IS NULL
 WHERE status_node.requirement_id = %[1]s.id AND status_node.deleted_at IS NULL
 AND %[1]s.status NOT IN ('DONE','TERMINATED')
 AND (
 %[2]s OR (
 LOWER(BTRIM(status_node.status)) NOT IN ('done','completed','skipped','terminated')
 AND (COALESCE(status_node.skip_task_generation, false)
 OR COALESCE(%[1]s.extra #> '{lifecycle,enabledRoleKeys}', '[]'::jsonb) IN ('[]'::jsonb,'null'::jsonb)
 OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(%[3]s) enabled_role(value)
 WHERE UPPER(BTRIM(enabled_role.value)) = UPPER(BTRIM(status_role.role_key)))
 OR EXISTS (SELECT 1 FROM jsonb_array_elements(%[4]s) task_rule(rule_json)
 JOIN roles rule_role ON LOWER(BTRIM(rule_role.id::text)) = LOWER(BTRIM(task_rule.rule_json ->> 'roleId')) AND rule_role.deleted_at IS NULL
 WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(%[3]s) rule_enabled_role(value)
 WHERE UPPER(BTRIM(rule_enabled_role.value)) = UPPER(BTRIM(rule_role.role_key)))))
 )) ORDER BY status_phase.phase_order, status_node.sort_order, status_node.id LIMIT 1)`,
		requirement,
		ReviewPendingSQL("status_node"),
		enabledRoleKeysJSON(requirement),
		nodeRuleRoleIDsJSON("status_node"),
	)
}
