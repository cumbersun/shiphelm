package logic

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *MulticaService) MissionBinding(ctx context.Context, userID, missionID string) (*MulticaBinding, error) {
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, strings.TrimSpace(userID))
	if _, err := NewMissionService(ctx, s.ctx).Get(missionID); err != nil {
		return nil, err
	}
	return s.findTargetBinding(ctx, multicaBindingTarget{MissionID: missionID})
}

func (s *MulticaService) CreateMissionIssue(ctx context.Context, userID, missionID string, req MulticaCreateIssueRequest) (*MulticaBinding, error) {
	if !s.cfg.IssueCreateEnabled {
		return nil, ErrMulticaDisabled
	}
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, strings.TrimSpace(userID))
	mission, err := NewMissionService(ctx, s.ctx).Get(missionID)
	if err != nil {
		return nil, err
	}
	if err := validateMulticaMissionExecution(mission, userID); err != nil {
		return nil, err
	}
	return s.createIssueForTarget(ctx, userID, multicaBindingTarget{MissionID: missionID}, req, func() (multica.IssueRequest, error) {
		documents, err := NewMissionArtifactService(ctx, s.ctx).List(missionID, types.ListMissionArtifactsQuery{})
		if err != nil {
			return multica.IssueRequest{}, err
		}
		refs := make([]multicaIssueArtifactRef, 0, len(documents.Artifacts))
		for _, doc := range documents.Artifacts {
			address := doc.SourceURL
			if doc.ArtifactKind != types.ArtifactKindLink {
				address = multicaAbsoluteCodriveAddress(s.cfg.CodriveBaseURL, "/api/missions/"+url.PathEscape(missionID)+"/artifacts/"+url.PathEscape(doc.ArtifactID)+"/content")
			}
			refs = append(refs, multicaIssueArtifactRef{Title: doc.Name, Address: address})
		}
		return buildMulticaMissionIssueRequest(mission, refs, s.cfg.CodriveBaseURL, req), nil
	})
}

func validateMulticaMissionExecution(mission *types.MissionData, userID string) error {
	if mission.TaskType != "normal" {
		return fmt.Errorf("%w: only normal missions support Multica", ErrMissionInvalidInput)
	}
	if strings.TrimSpace(userID) == "" || mission.AssigneeUserID != strings.TrimSpace(userID) {
		return ErrMissionPermissionDenied
	}
	if mission.Status != "pending" && mission.Status != "in_progress" {
		return fmt.Errorf("%w: mission is not executable", ErrMissionInvalidInput)
	}
	return nil
}

func buildMulticaMissionIssueRequest(mission *types.MissionData, refs []multicaIssueArtifactRef, baseURL string, req MulticaCreateIssueRequest) multica.IssueRequest {
	var out strings.Builder
	fmt.Fprintf(&out, "# Codrive 临时任务\n\n- 任务编号：%s\n- Mission ID：`%s`\n- 标题：%s\n- 经办人 ID：`%s`\n- 优先级：%s\n", mission.MissionNo, mission.ID, multicaTemplateInline(mission.Title), mission.AssigneeUserID, mission.Priority)
	for _, member := range mission.Members {
		if member.UserID == mission.AssigneeUserID {
			fmt.Fprintf(&out, "- 经办人：%s\n", multicaTemplateInline(member.Username))
		}
	}
	for _, business := range mission.Businesses {
		fmt.Fprintf(&out, "- 业务线（%s）：`%s`\n", business.BusinessType, business.BusinessID)
	}
	if mission.PlannedStartAt != nil {
		fmt.Fprintf(&out, "- 计划开始：%s\n", *mission.PlannedStartAt)
	}
	if mission.PlannedEndAt != nil {
		fmt.Fprintf(&out, "- 计划结束：%s\n", *mission.PlannedEndAt)
	}
	fmt.Fprintf(&out, "- 任务详情：%s\n\n## 任务描述\n\n%s\n\n## 已有文档\n\n", multicaAbsoluteCodriveAddress(baseURL, "/project-space/tasks?spaceId="+url.QueryEscape(mission.SpaceID)+"&independentTask="+url.QueryEscape(mission.ID)), mission.Description)
	writeMulticaArtifactRefs(&out, refs)
	fmt.Fprintf(&out, "\n本任务的 Codrive 对象类型为 Mission；第三方历史字段 work_item_id 和 origin_id 均承载 Mission ID `%s`，不是需求工作项 ID。通过 codrive.mission.get（mission_id=%s，include_sections=[documents]）获取最新任务及文档；通过 codrive.artifact.get 读取产物，使用 codrive.artifact.save 保存产物时指定 target.type=mission、target.id=%s。任务状态由 Multica Webhook 回写。", mission.ID, mission.ID, mission.ID)
	return multica.IssueRequest{Title: "[Codrive] " + mission.MissionNo + " " + mission.Title, Description: out.String(), WorkspaceID: req.WorkspaceID, AssigneeID: req.AgentID, OriginType: string(MulticaOriginCodrive), OriginID: mission.ID}
}

type missionMulticaStatusUpdater struct{ ctx *svc.ServiceContext }

func (s *missionMulticaStatusUpdater) UpdateStatus(ctx context.Context, userID, missionID, status string) (bool, error) {
	if s == nil || s.ctx == nil || s.ctx.DefaultDB == nil {
		return false, errors.New("mission service is not configured")
	}
	actorCtx := context.WithValue(ctx, ctxkey.UserIDKey, strings.TrimSpace(userID))
	changed := false
	// Read, permission check, business mutation and outbox share the row lock and transaction.
	err := NewLifecycleAPILogic(actorCtx, s.ctx).withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		var row model.Mission
		if err := tx.svcCtx.DefaultDB.WithContext(actorCtx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL", missionID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrMulticaWebhookBindingNotFound
			}
			return err
		}
		service := NewMissionService(actorCtx, tx.svcCtx)
		current, err := service.Get(missionID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(userID) == "" || (!callerMayDeleteMission(actorCtx, &row) && current.AssigneeUserID != strings.TrimSpace(userID)) {
			return ErrMissionPermissionDenied
		}
		if row.TaskType != "normal" {
			return ErrMissionInvalidInput
		}
		if status == "" || row.Status == status || row.Status == "completed" || row.Status == "canceled" {
			return nil
		}
		if _, err := service.Patch(missionID, &types.PatchMissionRequest{Status: &status}); err != nil {
			return err
		}
		changed = true
		return nil
	})
	return changed && err == nil, err
}
