package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

// Preserve the existing business row lock without acquiring a review source lock.
func findRequirementForUpdate(ctx context.Context, s *svc.ServiceContext, id string) (*model.Requirements, error) {
	if s == nil || s.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return s.RequirementsModel.FindOneForUpdate(ctx, id)
}
