package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

func agentArtifactTargetOperations(kind string) []string {
	switch kind {
	case "work_item", "mission":
		return []string{"upload", "link", "read", "edit_text", "finalize"}
	case "bug":
		return []string{"upload", "link", "read"}
	case "project":
		return []string{"upload", "read"}
	default:
		return []string{}
	}
}
func (l *AgentMCPLogic) resolveTypedArtifactTarget(target types.AgentArtifactTarget) (agentArtifactUploadBinding, error) {
	b := agentArtifactUploadBinding{Version: 2, TargetType: strings.TrimSpace(target.Type)}
	var err error
	switch b.TargetType {
	case "work_item":
		id, e := l.resolveAgentWorkItemRef(target.ID)
		if e != nil {
			return b, e
		}
		b, e = l.resolveAgentArtifactUploadTarget(id)
		if e != nil {
			return b, e
		}
		b.Version, b.TargetType, b.TargetID = 2, "work_item", id
		b.ProjectID, b.SpaceID = NewTaskArtifactLogic(l.ctx, l.svcCtx).resolveRequirementProjectAndSpace(b.RequirementID, "unknown")
	case "mission":
		b.TargetID, err = l.resolveAgentMissionRef(target.ID)
		if err != nil {
			return b, err
		}
		data, e := NewMissionService(l.ctx, l.svcCtx).Get(b.TargetID)
		if e != nil {
			return b, e
		}
		if !agentWorkbenchContains(missionCapabilities(l.ctx, data, false).AllowedActions, "update") {
			return b, ErrAgentArtifactNotFound
		}
		b.SpaceID = data.SpaceID
	case "bug":
		b.TargetID, err = l.resolveAgentBugRef(target.ID)
		if err != nil {
			return b, err
		}
		if err := l.lifecycle.EnsureBugReadable(b.TargetID); err != nil {
			return b, l.hideAgentArtifactVisibilityError(err)
		}
		row, e := loadBugForDocuments(l.ctx, l.svcCtx, b.TargetID)
		if e != nil {
			return b, e
		}
		if row.SpaceId.Valid {
			b.SpaceID = row.SpaceId.String
		}
		if row.ProjectId.Valid {
			b.ProjectID = row.ProjectId.String
		}
		if b.SpaceID == "" && b.ProjectID != "" && l.svcCtx.ProjectRepo != nil {
			p, e := l.svcCtx.ProjectRepo.Get(l.ctx, b.ProjectID)
			if e != nil {
				return b, e
			}
			b.SpaceID = p.SpaceID
		}
	case "project":
		b.TargetID, err = l.resolveAgentProjectRef(target.ID)
		if err != nil {
			return b, err
		}
		detail, e := l.GetProjectDetail(b.TargetID, nil)
		if e != nil {
			return b, e
		}
		if detail.Space != nil {
			b.SpaceID = detail.Space.ID
		}
		b.ProjectID = b.TargetID
	default:
		return b, fmt.Errorf("%w: target must be work_item, mission, bug or project", ErrAgentValidation)
	}
	if b.SpaceID == "" {
		return b, ErrAgentArtifactNotFound
	}
	return b, nil
}
func (l *AgentMCPLogic) PrepareArtifactTargetUpload(target types.AgentArtifactTarget, req types.AgentArtifactUploadPrepareRequest) (*types.AgentArtifactUploadPrepareResponse, error) {
	if _, err := GetUserIDFromCtx(l.ctx); err != nil {
		return nil, err
	}
	_, _, normalizedType, _, _, normalizeErr := normalizeAgentArtifactUploadRequest(req)
	if normalizeErr != nil {
		return nil, normalizeErr
	}
	binding, err := l.resolveTypedArtifactTarget(target)
	if err != nil {
		return nil, err
	}
	if target.Type == "project" && l.svcCtx.ImageBed != nil && !l.svcCtx.ImageBed.MimeAllowed(normalizedType) {
		return nil, ErrProjectMaterialMimeNotAllowed
	}
	return l.prepareAgentArtifactBinding(binding, req)
}
func (l *AgentMCPLogic) validateArtifactUploadTarget(binding agentArtifactUploadBinding, expected []types.AgentArtifactTarget) error {
	if len(expected) == 0 && binding.TargetType != "work_item" {
		return ErrAgentArtifactNotFound
	}
	if len(expected) > 1 {
		return ErrAgentValidation
	}
	if len(expected) == 1 {
		route, err := l.resolveTypedArtifactTarget(expected[0])
		if err != nil {
			return err
		}
		if route.TargetType != binding.TargetType || route.TargetID != binding.TargetID {
			return ErrAgentArtifactNotFound
		}
	}
	var rebound agentArtifactUploadBinding
	var err error
	if binding.TargetType == "work_item" {
		// Stored bindings already contain server-resolved stable IDs (including legacy IDs).
		rebound, err = l.resolveAgentArtifactUploadTarget(binding.WorkItemID)
		rebound.TargetID = binding.WorkItemID
		rebound.SpaceID = binding.SpaceID
	} else {
		rebound, err = l.resolveTypedArtifactTarget(types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID})
	}
	if err != nil {
		return err
	}
	if rebound.TargetID != binding.TargetID || rebound.RequirementID != binding.RequirementID || rebound.RequirementNodeID != binding.RequirementNodeID || binding.SpaceID != "" && rebound.SpaceID != binding.SpaceID {
		return ErrAgentArtifactNotFound
	}
	return nil
}
func artifactUploadAuditType(kind string) string {
	switch kind {
	case "mission":
		return "AGENT_MISSION_DOCUMENT_UPLOAD"
	case "bug":
		return "AGENT_BUG_DOCUMENT_UPLOAD"
	case "project":
		return "AGENT_PROJECT_MATERIAL_UPLOAD"
	default:
		return "AGENT_ARTIFACT_UPLOAD"
	}
}
