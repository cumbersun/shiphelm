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

// 产物的对象级可见性。
//
// 背景（REQ-3732 第 ⑧ 段 8.1a，2026-09-15）：
// 人工路径 GET /api/artifacts/:artifact_id/content 的 logic 里**一直没有任何对象级判定**，
// 只 Find 一下就去读存储。它今天之所以没出事，是因为路由权限那层把非系统管理员挡在外面——
// 而这个"挡"本身是个意外：permission_items 里压根没有这条路由的权限项。
//
// 本期要给 Agent 侧的 artifact.get 放开权限（同事拿不到产物正文），
// 放开的前提就是这条：**先把对象级判定补上，再动路由权限**。顺序反了，
// 任何登录用户凭一个 id 就能读到任意产物。
//
// 判据与 Agent 侧完全同源：产物归属到工作项/节点/任务，再落到它所属的需求或 Bug，
// 用的就是页面上那份 EnsureRequirementReadable / EnsureBugReadable。
// 独立任务（mission）没有需求 ID：人工物料看 artifacts_owner_bindings，
// Agent 产物看 task_owner_bindings，再复用 ensureMissionReadable。
// 这不是另写一套规则，是把已有归属判定抽出来两边共用。

// ErrArtifactVisibilityDenied 当前用户看不到这份产物。
var ErrArtifactVisibilityDenied = errors.New("artifact is not visible to the current user")

// ErrArtifactOwnerNotFound 产物没有可判定的归属对象。
var ErrArtifactOwnerNotFound = errors.New("artifact has no readable owner")

// EnsureArtifactRecordReadable 判断当前 ctx 的用户能不能读这份产物。
//
// 返回 nil 表示可读；ErrArtifactVisibilityDenied / ErrArtifactOwnerNotFound 表示不可读；
// 其它错误是判定过程本身出了问题（库不可用等），调用方**不要**把它当成"不可读"，
// 否则一次数据库抖动会变成一片 403。
func EnsureArtifactRecordReadable(ctx context.Context, svcCtx *svc.ServiceContext, lifecycle *LifecycleAPILogic, record repo.ArtifactRecord) error {
	if scoped, err := enforceMissionArtifactRead(ctx, svcCtx, record); scoped || err != nil {
		return err
	}
	return ensureArtifactParentReadable(ctx, svcCtx, lifecycle, record)
}

func ensureArtifactParentReadable(ctx context.Context, svcCtx *svc.ServiceContext, lifecycle *LifecycleAPILogic, record repo.ArtifactRecord) error {
	if svcCtx == nil || lifecycle == nil {
		return fmt.Errorf("artifact visibility: service context is not configured")
	}
	if workItemID := strings.TrimSpace(record.WorkItemID); workItemID != "" {
		return ensureArtifactWorkItemReadable(ctx, svcCtx, lifecycle, workItemID)
	}
	if nodeID := strings.TrimSpace(record.RequirementNodeID); nodeID != "" {
		if svcCtx.RequirementNodesModel == nil {
			return fmt.Errorf("artifact visibility: requirement node model is not configured")
		}
		node, err := svcCtx.RequirementNodesModel.FindOne(ctx, nodeID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return ErrArtifactOwnerNotFound
			}
			return err
		}
		if node == nil || strings.TrimSpace(node.RequirementId) == "" {
			return ErrArtifactOwnerNotFound
		}
		return wrapArtifactVisibility(lifecycle.EnsureRequirementReadable(strings.TrimSpace(node.RequirementId)))
	}
	// 需求直属文档没有 work item、节点或 task，直接按所属需求校验可见性。
	if requirementID := strings.TrimSpace(record.RequirementID); requirementID != "" && strings.TrimSpace(record.TaskID) == "" {
		return wrapArtifactVisibility(lifecycle.EnsureRequirementReadable(requirementID))
	}
	if taskID := strings.TrimSpace(record.TaskID); taskID != "" {
		err := ensureArtifactTaskReadable(ctx, svcCtx, lifecycle, taskID)
		if err == nil || !errors.Is(err, ErrArtifactOwnerNotFound) {
			return err
		}
	}
	return ensureArtifactOwnerBindingReadable(ctx, svcCtx, record.ID)
}

func ensureArtifactTaskReadable(ctx context.Context, svcCtx *svc.ServiceContext, lifecycle *LifecycleAPILogic, taskID string) error {
	if svcCtx.RequirementTasksModel == nil {
		return fmt.Errorf("artifact visibility: requirement task model is not configured")
	}
	task, err := svcCtx.RequirementTasksModel.FindOne(ctx, taskID)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			return err
		}
	} else if task != nil && task.RequirementId.Valid && strings.TrimSpace(task.RequirementId.String) != "" {
		return wrapArtifactVisibility(lifecycle.EnsureRequirementReadable(strings.TrimSpace(task.RequirementId.String)))
	}
	return ensureArtifactMissionBindingByTask(ctx, svcCtx, taskID)
}

func ensureArtifactMissionBindingByTask(ctx context.Context, svcCtx *svc.ServiceContext, taskID string) error {
	if svcCtx.TaskOwnerBindingModel == nil {
		return ErrArtifactOwnerNotFound
	}
	binding, err := svcCtx.TaskOwnerBindingModel.FindByTaskID(ctx, taskID)
	if err != nil {
		if errors.Is(err, model.ErrTaskOwnerBindingNotFound) {
			return ErrArtifactOwnerNotFound
		}
		return err
	}
	if binding == nil {
		return ErrArtifactOwnerNotFound
	}
	return ensureArtifactMissionOwnerReadable(ctx, svcCtx, binding.OwnerType, binding.OwnerID)
}

func ensureArtifactOwnerBindingReadable(ctx context.Context, svcCtx *svc.ServiceContext, artifactID string) error {
	if svcCtx.ArtifactOwnerBindingModel == nil {
		return ErrArtifactOwnerNotFound
	}
	binding, err := svcCtx.ArtifactOwnerBindingModel.FindByArtifactID(ctx, artifactID)
	if err != nil {
		if errors.Is(err, model.ErrArtifactOwnerBindingNotFound) {
			return ErrArtifactOwnerNotFound
		}
		return err
	}
	if binding == nil {
		return ErrArtifactOwnerNotFound
	}
	return ensureArtifactMissionOwnerReadable(ctx, svcCtx, binding.OwnerType, binding.OwnerID)
}

func ensureArtifactMissionOwnerReadable(ctx context.Context, svcCtx *svc.ServiceContext, ownerType, ownerID string) error {
	if !strings.EqualFold(strings.TrimSpace(ownerType), taskOwnerTypeMission) {
		return ErrArtifactOwnerNotFound
	}
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return ErrArtifactOwnerNotFound
	}
	return wrapArtifactVisibility(NewMissionArtifactService(ctx, svcCtx).ensureMissionReadable(ownerID))
}

func ensureArtifactWorkItemReadable(ctx context.Context, svcCtx *svc.ServiceContext, lifecycle *LifecycleAPILogic, workItemID string) error {
	if svcCtx.WorkItemsModel == nil {
		return fmt.Errorf("artifact visibility: work item model is not configured")
	}
	workItem, err := svcCtx.WorkItemsModel.FindOne(ctx, workItemID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return ErrArtifactOwnerNotFound
		}
		return err
	}
	if workItem == nil {
		return ErrArtifactOwnerNotFound
	}
	if strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "bug") {
		if svcCtx.BugWorkItemsModel == nil {
			return fmt.Errorf("artifact visibility: bug work item model is not configured")
		}
		bugID, findErr := svcCtx.BugWorkItemsModel.FindBugIDByWorkItemID(ctx, workItemID)
		if findErr != nil {
			return findErr
		}
		if strings.TrimSpace(bugID) == "" {
			return ErrArtifactOwnerNotFound
		}
		return wrapArtifactVisibility(lifecycle.EnsureBugReadable(strings.TrimSpace(bugID)))
	}
	if requirementID := strings.TrimSpace(workItem.RequirementId); requirementID != "" {
		return wrapArtifactVisibility(lifecycle.EnsureRequirementReadable(requirementID))
	}
	return ErrArtifactOwnerNotFound
}

// wrapArtifactVisibility 把底层的"需求/Bug/临时任务不可读"统一成产物不可读。
// 判定过程本身的错误原样传出去——它不是"没权限"。
func wrapArtifactVisibility(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrAgentRequirementPermissionDenied) || errors.Is(err, ErrAgentBugPermissionDenied) || errors.Is(err, ErrMissionPermissionDenied) {
		return ErrArtifactVisibilityDenied
	}
	if errors.Is(err, model.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "not found") {
		return ErrArtifactOwnerNotFound
	}
	return err
}

// IsArtifactVisibilityRejection 判定结果是不是"看不到"（而不是判定本身失败）。
func IsArtifactVisibilityRejection(err error) bool {
	return errors.Is(err, ErrArtifactVisibilityDenied) || errors.Is(err, ErrArtifactOwnerNotFound)
}
