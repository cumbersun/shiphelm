package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// Standalone task documents have no requirement permission to fall back to.
// Their Mission ownership and visibility remain mandatory on every read alias,
// even when the legacy requirement-content visibility switch is disabled.
func enforceMissionArtifactRead(ctx context.Context, service *svc.ServiceContext, record repo.ArtifactRecord) (bool, error) {
	if service == nil {
		return true, fmt.Errorf("artifact visibility: service context is not configured")
	}
	mission, err := NewTaskArtifactLogic(ctx, service).artifactRecordMission(record)
	if err != nil {
		return true, wrapArtifactVisibility(err)
	}
	if mission == "" {
		if strings.TrimSpace(record.RequirementID) != "" || strings.TrimSpace(record.WorkItemID) != "" || strings.TrimSpace(record.RequirementNodeID) != "" {
			return false, nil
		}
		if strings.TrimSpace(record.TaskID) != "" {
			if service.RequirementTasksModel == nil {
				return true, fmt.Errorf("artifact visibility: requirement task model is not configured")
			}
			task, err := service.RequirementTasksModel.FindOne(ctx, record.TaskID)
			if err != nil && !errors.Is(err, model.ErrNotFound) {
				return true, err
			}
			if err == nil && task != nil && task.RequirementId.Valid && strings.TrimSpace(task.RequirementId.String) != "" {
				return false, nil
			}
		}
		return true, ErrArtifactOwnerNotFound
	}
	if service.TaskArtifactRepo == nil {
		return true, repo.ErrTaskRepositoryNotConfigured
	}
	active, err := service.TaskArtifactRepo.ListByIDs(ctx, []string{record.ID})
	if err != nil {
		return true, err
	}
	var current *repo.ArtifactRecord
	for i := range active {
		if active[i].ID == record.ID {
			current = &active[i]
			break
		}
	}
	if current == nil {
		return true, ErrArtifactOwnerNotFound
	}
	if current.TaskID != "" && service.TaskOwnerBindingModel == nil {
		return true, fmt.Errorf("artifact visibility: task binding model is not configured")
	}
	currentMission, err := NewTaskArtifactLogic(ctx, service).artifactRecordMission(*current)
	if err != nil {
		return true, wrapArtifactVisibility(err)
	}
	if currentMission != mission {
		return true, ErrArtifactVisibilityDenied
	}
	return true, wrapArtifactVisibility(ensureMissionReadable(ctx, service, mission))
}
