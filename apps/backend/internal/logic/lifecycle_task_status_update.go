package logic

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) errIfTaskRequirementNotMutable(requirementID string) error {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" || l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil
		}
		return err
	}
	if row == nil {
		return nil
	}
	return errIfRequirementNotMutable(row.Status)
}

func (l *LifecycleAPILogic) UpdateRequirementTaskStatus(taskID string, req *types.LifecycleUpdateTaskStatusRequest) (*types.LifecycleTask, error) {
	if l.svcCtx.TaskRepo == nil || l.svcCtx.RequirementTasksModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	taskID = strings.TrimSpace(taskID)

	statusInput := strings.TrimSpace(req.Status)
	if statusInput == "" {
		return nil, fmt.Errorf("status is required")
	}
	status, ok := repo.NormalizeExternalTaskStatus(statusInput)
	if !ok {
		return nil, fmt.Errorf("unsupported status: %s", statusInput)
	}

	prev, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		if errors.Is(err, repo.ErrTaskNotFound) {
			return nil, fmt.Errorf("task not found")
		}
		return nil, err
	}
	if err := l.errIfTaskRequirementNotMutable(prev.RequirementID); err != nil {
		return nil, err
	}

	// 权限校验：只有管理员或任务相关人可以操作任务状态
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isTaskRelated, err := IsTaskRelated(l.ctx, l.svcCtx, taskID, userID)
		if err != nil {
			return nil, err
		}
		if !isTaskRelated {
			return nil, ErrPermTaskStatus
		}
	}

	oldStatus := strings.TrimSpace(prev.Status)

	updatedTask, err := l.svcCtx.TaskRepo.UpdateStatus(l.ctx, taskID, status, "")
	if err != nil {
		if errors.Is(err, repo.ErrTaskNotFound) {
			return nil, fmt.Errorf("task not found")
		}
		return nil, err
	}
	if err := syncCompletedTaskMemberLifecycle(l.ctx, l.svcCtx, updatedTask); err != nil {
		return nil, err
	}

	out, err := l.buildTaskFromID(taskID)
	if err != nil {
		return nil, err
	}
	reqTitle, reqNo := "", ""
	reqZh := "—"
	cardZh := "—"
	cardID := strings.TrimSpace(out.CardID)
	cardName := out.TaskNo
	if cardID != "" {
		cardName = cardNotifyLabel(cardID)
		if nodeID := strings.TrimSpace(updatedTask.RequirementNodeID); nodeID != "" && l.svcCtx.RequirementNodesModel != nil {
			if node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID); err == nil && node != nil && !node.DeletedAt.Valid && node.RequirementId == out.RequirementID {
				cardName = cardNotifyLabel(cardID, node)
			}
		}
	}
	var nc notifyContext
	if row, extra, lerr := l.loadRequirementRow(out.RequirementID); lerr == nil {
		reqTitle = strings.TrimSpace(row.Title)
		reqNo = strings.TrimSpace(row.RequirementNo)
		reqZh = larknotify.FormatRequirementDBStatus(row.Status)
		if cardID != "" {
			if st, ok := extra.Cards[cardID]; ok {
				cardZh = larknotify.FormatCardStatus(string(st.Status))
			}
		}
		// 批量查询项目参与人，避免 N+1
		nc = l.buildNotifyContext("", "", extra.Members)
	} else {
		reqTitle, reqNo = l.requirementNotifySnapshot(out.RequirementID)
	}
	prevT := larknotify.FormatTaskStatus(oldStatus)
	newT := larknotify.FormatTaskStatus(out.Status)
	extras := []string{
		fmt.Sprintf("📎 归属：本需求 › 卡片「%s」› 任务「%s」", cardName, out.TaskNo),
		fmt.Sprintf("📊 快照：需求%s ｜ 卡片 %s（本次不变）｜ 任务 %s → %s（本次）", reqZh, cardZh, prevT, newT),
	}
	if ch := notifyCheatsheetLine(reqNo, out.TaskNo); ch != "" {
		extras = append(extras, ch)
	}
	larknotify.SendLifecyclePushAsync(l.ctx, l.svcCtx.ConfPtr(), larknotify.LifecyclePush{
		PostTitle:        "🔄 任务状态已更新",
		RequirementTitle: reqTitle,
		ActionLine: fmt.Sprintf(
			"\n1) 更新对象：本需求下的协作卡片「%s」\n2) 本次变更：任务执行状态 %s → %s",
			cardName, prevT, newT,
		),
		RequirementID:   out.RequirementID,
		StatusRaw:       out.Status,
		StatusKind:      larknotify.StatusKindTask,
		ShowStatus:      false,
		ExtraLines:      extras,
		FollowerUserIDs: nc.FollowerUserIDs,
		DMTargets:       nc.DMTargets,
		DMClient:        l.svcCtx.LarkOpenAPIClient,
	}, l.svcCtx.UsersModel)
	return out, nil
}
