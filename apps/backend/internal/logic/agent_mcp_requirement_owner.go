package logic

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"

	"gorm.io/gorm/clause"
)

// validateAgentRequirementOwner follows the canonical lifecycle API: the owner
// must be an existing platform user, but does not have to be a project
// member. When lockRows is true it is called only after the requirement row has
// been locked in the same transaction.
func (l *AgentMCPLogic) validateAgentRequirementOwner(
	requirement *model.Requirements,
	rawOwnerUserID string,
	lockRows bool,
) error {
	ownerUserID := strings.TrimSpace(rawOwnerUserID)
	if ownerUserID == "" {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil || l.svcCtx.DefaultDB == nil || requirement == nil {
		return fmt.Errorf("database not configured")
	}

	var user *model.Users
	if lockRows {
		users := make([]*model.Users, 0, 1)
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").
			Clauses(clause.Locking{Strength: "SHARE"}).
			Where("id = ? AND deleted_at IS NULL", ownerUserID).
			Order("id ASC").Find(&users).Error; err != nil {
			return err
		}
		if len(users) != 1 || users[0] == nil {
			return fmt.Errorf("%w: owner_user_id user not found", ErrAgentValidation)
		}
		user = users[0]
	} else {
		var err error
		user, err = l.svcCtx.UsersModel.FindOne(l.ctx, ownerUserID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return fmt.Errorf("%w: owner_user_id user not found", ErrAgentValidation)
			}
			return err
		}
	}
	if user.DeletedAt.Valid {
		return fmt.Errorf("%w: owner_user_id user not found", ErrAgentValidation)
	}
	return nil
}

// prepareAgentRequirementUpdateExecution establishes the global lock order for
// this write: requirement -> user, then validates all mutable dependencies
// before any business mutation.
func (l *AgentMCPLogic) prepareAgentRequirementUpdateExecution(
	arguments agentRequirementUpdateArguments,
) (*model.Requirements, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	requirement, err := findRequirementForUpdate(l.ctx, l.svcCtx, arguments.RequirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.ensureRequirementModifiableRow(arguments.RequirementID, requirement); err != nil {
		return nil, err
	}
	if arguments.Patch.OwnerUserID != nil {
		if err := l.validateAgentRequirementOwner(requirement, *arguments.Patch.OwnerUserID, true); err != nil {
			return nil, err
		}
	}
	return requirement, nil
}
