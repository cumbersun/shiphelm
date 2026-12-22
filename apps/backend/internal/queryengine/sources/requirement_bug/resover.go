package requirement_bug

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// MineAssignedBugResolver 解析「我经办的」需求缺陷。
// 口径：当前用户是经办人（bugs → bug_work_items → work_items.assignee_user_id）。
// 不含发现人/关注人；占位符由 FieldMine 注入当前登录用户 ID。
type MineAssignedBugResolver struct{}

func (MineAssignedBugResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "b"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf(
			`EXISTS (
				SELECT 1
				FROM bug_work_items bwi_mine_assigned
				INNER JOIN work_items wi_mine_assigned
					ON wi_mine_assigned.id = bwi_mine_assigned.work_item_id
					AND wi_mine_assigned.deleted_at IS NULL
				WHERE bwi_mine_assigned.bug_id = %s.id
					AND wi_mine_assigned.assignee_user_id = ?
			)`,
			alias,
		),
	}, nil
}
