package repo

import (
	"strings"

	"gorm.io/gorm"
)

// Phase order is an existing lifecycle order; node sort_order is presentation
// order, not proof of a dependency. Keep every personal task in the earliest
// unfinished phase for actionable tasks. Keep incomplete-information and other
// non-actionable results, all work already started/submitted and unlinked work.
// Resolve the phase before quick filters, counts, pagination and hydration so
// filtering by dates cannot promote a future task to the current stage.
func (r *workbenchBoardRepository) currentStageQuery(query *gorm.DB, userID, finalMaterialExists string) *gorm.DB {
	earliest := r.db.Table("work_items AS stage_wi").
		Select("stage_wi.requirement_id, MIN(stage_phase.phase_order) AS phase_order").
		Joins("JOIN requirement_nodes stage_node ON stage_node.id::text = stage_wi.requirement_node_id AND stage_node.requirement_id::text = stage_wi.requirement_id AND stage_node.deleted_at IS NULL").
		Joins("JOIN requirement_phases stage_phase ON stage_phase.id::text = stage_node.requirement_phase_id::text AND stage_phase.requirement_id::text = stage_wi.requirement_id AND stage_phase.deleted_at IS NULL").
		Where("stage_wi.assignee_user_id = ?", strings.TrimSpace(userID)).
		Where("stage_wi.deleted_at IS NULL AND stage_wi.work_item_type <> 'bug' AND stage_wi.status NOT IN ('completed', 'skipped')").
		Group("stage_wi.requirement_id")
	return query.
		Joins("LEFT JOIN requirement_nodes current_node ON current_node.id::text = wi.requirement_node_id AND current_node.requirement_id::text = wi.requirement_id AND current_node.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_phases current_phase ON current_phase.id::text = current_node.requirement_phase_id::text AND current_phase.requirement_id::text = wi.requirement_id AND current_phase.deleted_at IS NULL").
		Joins("LEFT JOIN (?) AS first_phase ON first_phase.requirement_id = wi.requirement_id", earliest).
		// Match taskProgressStatusLabel: SCHEDULE_MISSING is information to fill in,
		// even though action_required=true. Missing/stale assessments never hide work.
		Where("(NOT COALESCE(tpc.result_id IS NOT NULL AND tpc.action_required AND tpc.calculation_state = 'VALID' AND COALESCE(tpc.result_type, '') NOT IN ('SCHEDULE_MISSING', 'COMPLETED'), FALSE) OR wi.status IN ('completed', 'in_progress') OR " + finalMaterialExists + " OR current_phase.phase_order IS NULL OR first_phase.phase_order IS NULL OR current_phase.phase_order = first_phase.phase_order)")
}
