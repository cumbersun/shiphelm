package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

var (
	ErrMulticaWebhookForbidden       = errors.New("multica webhook credential does not match binding")
	ErrMulticaWebhookBindingNotFound = errors.New("multica webhook binding not found")
	ErrMulticaWebhookValidation      = errors.New("invalid multica webhook payload")
)

type MulticaStatusWebhookRequest struct {
	Workspace  string `json:"workspace"`
	Identifier string `json:"identifier"`
	Status     string `json:"status"`
}

type MulticaStatusWebhookResult struct {
	// Legacy wire name: echoes the target ID sent to Multica, including Missions.
	WorkItemID string `json:"work_item_id"`
	Status     string `json:"status"`
	Changed    bool   `json:"changed"`
}

type multicaWebhookBinding struct {
	BugID            string
	MissionID        string
	WorkItemID       string
	CredentialID     string
	CredentialUserID string
}

type multicaWebhookBindingStore interface {
	FindBound(context.Context, string, string, string) (multicaWebhookBinding, error)
}

type multicaStatusUpdater interface {
	UpdateStatus(context.Context, string, string, string) (bool, error)
}

type dbMulticaWebhookBindingStore struct {
	db *gorm.DB
}

func (s *dbMulticaWebhookBindingStore) FindBound(ctx context.Context, endpointProfile, workspaceID, identifier string) (multicaWebhookBinding, error) {
	if s == nil || s.db == nil {
		return multicaWebhookBinding{}, errors.New("database not configured")
	}
	var binding multicaWebhookBinding
	err := s.db.WithContext(ctx).Table("work_item_multica_bindings AS b").
		Select("b.work_item_id, b.mission_id, b.bug_id, c.aicp_mcp_credential_id AS credential_id, c.aicp_mcp_credential_user_id AS credential_user_id").
		Joins("JOIN user_integration_credentials AS c ON c.user_id = b.created_by AND c.provider = ? AND c.endpoint_profile = b.endpoint_profile", MulticaProvider).
		Where("b.endpoint_profile = ? AND b.workspace_id = ? AND b.remote_identifier = ? AND b.state = ?", endpointProfile, workspaceID, identifier, MulticaBindingBound).
		Take(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return multicaWebhookBinding{}, ErrMulticaWebhookBindingNotFound
	}
	return binding, err
}

type workItemMulticaStatusUpdater struct {
	ctx *svc.ServiceContext
}

func (s *workItemMulticaStatusUpdater) UpdateStatus(ctx context.Context, userID, workItemID, status string) (bool, error) {
	if s == nil || s.ctx == nil || s.ctx.WorkItemsModel == nil {
		return false, errors.New("work item service is not configured")
	}
	item, err := s.ctx.WorkItemsModel.FindOne(ctx, workItemID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return false, ErrMulticaWebhookBindingNotFound
		}
		return false, err
	}
	current := strings.ToLower(strings.TrimSpace(item.Status))
	target := strings.ToLower(strings.TrimSpace(status))
	if current == target || current == "completed" {
		return false, nil
	}
	actorCtx := context.WithValue(ctx, ctxkey.UserIDKey, strings.TrimSpace(userID))
	if _, err := NewWorkItemService(actorCtx, s.ctx).Patch(workItemID, &types.PatchWorkItemRequest{Status: &target}); err != nil {
		return false, err
	}
	return true, nil
}

func (s *MulticaService) UpdateStatusFromWebhook(ctx context.Context, secret string, req MulticaStatusWebhookRequest) (MulticaStatusWebhookResult, error) {
	if s == nil || !s.cfg.Enabled {
		return MulticaStatusWebhookResult{}, ErrMulticaDisabled
	}
	if s.mcpCredentials == nil || s.webhookBindings == nil || s.statusUpdater == nil {
		return MulticaStatusWebhookResult{}, errors.New("multica webhook service is not configured")
	}
	workspace := strings.TrimSpace(req.Workspace)
	identifier := strings.TrimSpace(req.Identifier)
	remoteStatus := strings.ToLower(strings.TrimSpace(req.Status))
	if workspace == "" || identifier == "" || remoteStatus == "" {
		return MulticaStatusWebhookResult{}, fmt.Errorf("%w: workspace, identifier and status are required", ErrMulticaWebhookValidation)
	}
	identity, err := s.mcpCredentials.Authenticate(ctx, secret)
	if err != nil {
		return MulticaStatusWebhookResult{}, err
	}
	targetStatus, shouldUpdate, err := mapMulticaWebhookStatus(remoteStatus)
	if err != nil {
		return MulticaStatusWebhookResult{}, err
	}
	binding, err := s.webhookBindings.FindBound(ctx, s.cfg.EndpointProfile, workspace, identifier)
	if err != nil {
		return MulticaStatusWebhookResult{}, err
	}
	if strings.TrimSpace(binding.CredentialID) == "" || identity.CredentialID != binding.CredentialID || identity.UserID != binding.CredentialUserID {
		return MulticaStatusWebhookResult{}, ErrMulticaWebhookForbidden
	}
	if binding.BugID != "" {
		return MulticaStatusWebhookResult{WorkItemID: binding.BugID, Status: remoteStatus}, nil
	}
	target := multicaBindingTarget{WorkItemID: binding.WorkItemID, MissionID: binding.MissionID}
	result := MulticaStatusWebhookResult{WorkItemID: target.externalID(), Status: remoteStatus}
	updater, targetID := s.statusUpdater, binding.WorkItemID
	if binding.MissionID != "" {
		updater, targetID = s.missionStatusUpdater, binding.MissionID
	}
	if updater == nil {
		return MulticaStatusWebhookResult{}, errors.New("multica status updater is not configured")
	}
	if !shouldUpdate && binding.MissionID == "" {
		return result, nil
	}
	changed, err := updater.UpdateStatus(ctx, identity.UserID, targetID, targetStatus)
	if err != nil {
		return MulticaStatusWebhookResult{}, err
	}
	if shouldUpdate {
		result.Status = targetStatus
	}
	result.Changed = changed
	return result, nil
}

func mapMulticaWebhookStatus(status string) (string, bool, error) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "backlog", "todo":
		return "pending", true, nil
	case "in_progress", "review", "in_review", "blocked":
		return "in_progress", true, nil
	case "done":
		return "completed", true, nil
	case "cancelled":
		return "", false, nil
	default:
		return "", false, fmt.Errorf("%w: unsupported status %q", ErrMulticaWebhookValidation, status)
	}
}
