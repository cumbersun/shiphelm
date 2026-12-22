package logic

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

// resolveCanonicalBugSpaceID applies the single ownership rule for Bugs:
// requirement_id > project_id > primary_business_id. The selected relation is
// authoritative; a broken relation must not silently fall through to a lower
// priority field because that would route the Bug and its materials to a
// different Space.
func resolveCanonicalBugSpaceID(
	ctx context.Context,
	ctxSvc *svc.ServiceContext,
	requirementID string,
	projectID string,
	primaryBusinessID string,
) (string, error) {
	requirementID = strings.TrimSpace(requirementID)
	projectID = strings.TrimSpace(projectID)
	primaryBusinessID = strings.TrimSpace(primaryBusinessID)

	if ctxSvc == nil {
		return "", fmt.Errorf("resolve bug space: service context is nil")
	}
	if requirementID != "" {
		if ctxSvc.RequirementsModel == nil {
			return "", fmt.Errorf("resolve bug space from requirement %s: requirements model is not configured", requirementID)
		}
		spaceID, err := ctxSvc.RequirementsModel.GetSpaceIDByRequirementID(ctx, requirementID)
		if err != nil {
			return "", fmt.Errorf("resolve bug space from requirement %s: %w", requirementID, err)
		}
		if spaceID = strings.TrimSpace(spaceID); spaceID == "" {
			return "", fmt.Errorf("resolve bug space from requirement %s: empty space id", requirementID)
		}
		return spaceID, nil
	}

	if projectID != "" {
		if ctxSvc.ProjectsModel != nil {
			spaceID, err := ctxSvc.ProjectsModel.GetSpaceIDByProjectID(ctx, projectID)
			if err != nil {
				return "", fmt.Errorf("resolve bug space from project %s: %w", projectID, err)
			}
			if spaceID = strings.TrimSpace(spaceID); spaceID == "" {
				return "", fmt.Errorf("resolve bug space from project %s: empty space id", projectID)
			}
			return spaceID, nil
		}
		// ProjectRepo is retained for lightweight callers/tests that do not
		// initialise generated models. It resolves the same authoritative field.
		if ctxSvc.ProjectRepo != nil {
			project, err := ctxSvc.ProjectRepo.Get(ctx, projectID)
			if err != nil {
				return "", fmt.Errorf("resolve bug space from project %s: %w", projectID, err)
			}
			if spaceID := strings.TrimSpace(project.SpaceID); spaceID != "" {
				return spaceID, nil
			}
			return "", fmt.Errorf("resolve bug space from project %s: empty space id", projectID)
		}
		return "", fmt.Errorf("resolve bug space from project %s: project resolver is not configured", projectID)
	}

	if primaryBusinessID != "" {
		if ctxSvc.SpaceIDQueryRepo == nil {
			return "", fmt.Errorf("resolve bug space from business %s: space query repository is not configured", primaryBusinessID)
		}
		spaceID, err := ctxSvc.SpaceIDQueryRepo.GetSpaceIDByBusinessID(ctx, primaryBusinessID)
		if err != nil {
			return "", fmt.Errorf("resolve bug space from business %s: %w", primaryBusinessID, err)
		}
		if spaceID = strings.TrimSpace(spaceID); spaceID == "" {
			return "", fmt.Errorf("resolve bug space from business %s: empty space id", primaryBusinessID)
		}
		return spaceID, nil
	}

	return "", nil
}

func resolveCanonicalBugSpaceForBug(ctx context.Context, ctxSvc *svc.ServiceContext, bug *model.Bugs) (string, error) {
	if bug == nil {
		return "", fmt.Errorf("resolve bug space: bug is nil")
	}
	// F8 之后 Bug 自己就带空间归属，它是最权威的来源，必须先看。
	// 这个函数写在加 bugs.space_id 之前，只会从需求/项目/业务线三处**推断**空间；
	// 业务线可留空之后，三处可能同时为空，于是稳定报
	// "resolve bug space: bug has no resolvable ownership field"。
	if spaceID := strings.TrimSpace(bug.SpaceId.String); bug.SpaceId.Valid && spaceID != "" {
		return spaceID, nil
	}
	return resolveCanonicalBugSpaceID(
		ctx,
		ctxSvc,
		nullableStringOrEmpty(bug.RequirementId),
		nullableStringOrEmpty(bug.ProjectId),
		bug.PrimaryBusinessId,
	)
}

func resolveSpaceName(ctx context.Context, ctxSvc *svc.ServiceContext, spaceID string) string {
	spaceID = strings.TrimSpace(spaceID)
	if ctxSvc == nil || ctxSvc.SpaceRepo == nil || spaceID == "" {
		return ""
	}
	space, err := ctxSvc.SpaceRepo.Get(ctx, spaceID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(space.Name)
}
