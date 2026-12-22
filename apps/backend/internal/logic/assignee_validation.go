package logic

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

type assignableUserRow struct {
	ID string `gorm:"column:id"`
}

// validateAgentAssignableUsers holds stable user rows for Agent assignment
// writes without imposing an Agent-only status or project-membership policy.
func validateAgentAssignableUsers(ctx context.Context, svcCtx *svc.ServiceContext, userIDs []string) error {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	seen := make(map[string]struct{}, len(userIDs))
	ids := make([]string, 0, len(userIDs))
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return fmt.Errorf("%w: assignee_user_id is empty", ErrAgentValidation)
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return fmt.Errorf("%w: assignee_user_id is not a valid UUID: %s", ErrAgentValidation, id)
		}
		id = parsed.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)

	users := make([]assignableUserRow, 0, len(ids))
	if err := svcCtx.DefaultDB.WithContext(ctx).Table("users").Select("id").
		Clauses(clause.Locking{Strength: "SHARE"}).
		Where("id IN ? AND deleted_at IS NULL", ids).Order("id ASC").Find(&users).Error; err != nil {
		return err
	}
	if len(users) != len(ids) {
		return fmt.Errorf("%w: one or more assignee users do not exist", ErrAgentValidation)
	}
	return nil
}
