package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

// directReadableRequirementCondition mirrors the authenticated requirement
// readability contract closely enough for MCP-only SQL fast paths.
func (l *AgentMCPLogic) directReadableRequirementCondition(alias string) (string, []any, error) {
	return l.directReadableRequirementConditionWithScope(alias, true)
}

// directReadableRequirementConditionWithoutSpaceScope keeps the same direct
// relationship and business-line visibility as the ordinary query surface,
// but deliberately does not treat sharing a space as sufficient access. A
// space can contain multiple business lines, so using authorized_space_ids as
// an OR condition would allow a member of one business line to read another
// business line's requirements through Context V1.
func (l *AgentMCPLogic) directReadableRequirementConditionWithoutSpaceScope(alias string) (string, []any, error) {
	return l.directReadableRequirementConditionWithScope(alias, false)
}

func (l *AgentMCPLogic) directReadableRequirementConditionWithScope(alias string, includeSpaceScope bool) (string, []any, error) {
	if IsAdminFromCtx(l.ctx) {
		return "1 = 1", nil, nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", nil, err
	}
	parts := []string{
		fmt.Sprintf("%s.created_by = ?", alias),
		fmt.Sprintf("%s.pm_user_id = ?", alias),
		fmt.Sprintf("%s.proposer_user_id = ?", alias),
		fmt.Sprintf("coalesce(%s.extra::jsonb #>> '{lifecycle,creatorId}', '') = ?", alias),
		fmt.Sprintf(`EXISTS (
			SELECT 1
			FROM jsonb_array_elements(
				CASE
					WHEN jsonb_typeof(%s.extra::jsonb #> '{lifecycle,members}') = 'array'
					THEN %s.extra::jsonb #> '{lifecycle,members}'
					ELSE '[]'::jsonb
				END
			) AS role_group,
				jsonb_array_elements_text(
					CASE
						WHEN jsonb_typeof(role_group -> 'users') = 'array'
						THEN role_group -> 'users'
						ELSE '[]'::jsonb
					END
				) AS member_user_id
			WHERE member_user_id = ?
		)`, alias, alias),
		fmt.Sprintf("EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = %s.id AND rp.user_id = ? AND rp.deleted_at IS NULL)", alias),
		fmt.Sprintf("EXISTS (SELECT 1 FROM work_items wi_auth WHERE wi_auth.requirement_id = %s.id::text AND wi_auth.assignee_user_id = ? AND wi_auth.deleted_at IS NULL)", alias),
		fmt.Sprintf("EXISTS (SELECT 1 FROM requirement_node_members rnm JOIN requirement_nodes rn ON rn.id = rnm.requirement_node_id AND rn.deleted_at IS NULL WHERE rn.requirement_id = %s.id AND rnm.user_id = ? AND rnm.deleted_at IS NULL)", alias),
	}
	args := []any{userID, userID, userID, userID, userID, userID, userID, userID}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		if len(scope.BusinessIDs) > 0 {
			if includeSpaceScope {
				parts = append(parts,
					fmt.Sprintf("(%s.business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = %s.id AND rb.business_id IN ?))", alias, alias))
				args = append(args, scope.BusinessIDs, scope.BusinessIDs)
			} else {
				// Context V1 follows the ordinary /api/query business-line
				// contract, which includes both primary and lead business.
				parts = append(parts,
					fmt.Sprintf("(%s.business_id IN ? OR %s.lead_business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = %s.id AND rb.business_id IN ?))", alias, alias, alias))
				args = append(args, scope.BusinessIDs, scope.BusinessIDs, scope.BusinessIDs)
			}
		}
		if includeSpaceScope && len(scope.SpaceIDs) > 0 {
			parts = append(parts,
				fmt.Sprintf("EXISTS (SELECT 1 FROM projects p WHERE p.id = %s.project_id AND p.space_id IN ? AND p.deleted_at IS NULL)", alias))
			args = append(args, scope.SpaceIDs)
		}
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}
