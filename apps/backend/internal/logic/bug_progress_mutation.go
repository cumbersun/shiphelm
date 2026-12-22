package logic

import (
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"
)

// One wrapper for all Bug source mutations. Existing Agent/feedback callers
// already bind sqlx and GORM to their transaction and are reused directly.
func (l *BugLogic) withBugProgressMutation(id string, mutate func(*BugLogic) (*types.BugData, error)) (*types.BugData, error) {
	if l == nil || l.svcCtx == nil || !l.svcCtx.Conf().TaskProgress.BugEnabled {
		return mutate(l)
	}
	if l.svcCtx.TaskProgress == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("bug progress transaction is not configured")
	}
	run := func(tx *BugLogic) (*types.BugData, error) {
		var before *taskprogress.BugSnapshot
		var err error
		if id != "" {
			before, err = tx.svcCtx.TaskProgress.CaptureBugMutation(tx.ctx, id)
			if err != nil {
				return nil, err
			}
		}
		result, err := mutate(tx)
		if err != nil {
			return nil, err
		}
		bugID := id
		if bugID == "" && result != nil {
			bugID = result.Id
		}
		if bugID == "" {
			return nil, fmt.Errorf("bug mutation returned no subject")
		}
		if err := tx.svcCtx.TaskProgress.CompleteBugMutation(tx.ctx, before, bugID, time.Time{}); err != nil {
			return nil, err
		}
		return result, nil
	}
	if l.afterCommit != nil {
		clone := *l
		clone.strictRelatedWrites = true
		return run(&clone)
	}
	var result *types.BugData
	err := NewLifecycleAPILogic(l.ctx, l.svcCtx).withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		bound := *l
		bound.ctx = tx.ctx
		bound.svcCtx = tx.svcCtx
		bound.afterCommit = tx.afterCommit
		bound.strictRelatedWrites = true
		var err error
		result, err = run(&bound)
		return err
	})
	return result, err
}

func (l *BugLogic) Create(req *types.CreateBugReq, requireAssignee, suppressNotification bool) (*types.BugData, error) {
	return l.withBugProgressMutation("", func(tx *BugLogic) (*types.BugData, error) {
		return tx.create(req, requireAssignee, suppressNotification)
	})
}
func (l *BugLogic) Update(id string, req *types.UpdateBugReq) (*types.BugData, error) {
	return l.withBugProgressMutation(id, func(tx *BugLogic) (*types.BugData, error) { return tx.update(id, req) })
}
func (l *BugLogic) UpdateStatus(id string, req *types.UpdateBugStatusReq) (*types.BugData, error) {
	return l.withBugProgressMutation(id, func(tx *BugLogic) (*types.BugData, error) { return tx.updateStatus(id, req) })
}
func (l *BugLogic) Delete(id string) error {
	_, err := l.withBugProgressMutation(id, func(tx *BugLogic) (*types.BugData, error) { return nil, tx.delete(id) })
	return err
}
func (l *BugLogic) SyncStatusFromWorkItem(id, status string) error {
	_, err := l.withBugProgressMutation(id, func(tx *BugLogic) (*types.BugData, error) { return nil, tx.syncStatusFromWorkItem(id, status) })
	return err
}

func (s *WorkItemService) captureBugProgress(id string) (*taskprogress.BugSnapshot, error) {
	if !s.svcCtx.Conf().TaskProgress.BugEnabled {
		return nil, nil
	}
	if s.svcCtx.TaskProgress == nil {
		return nil, taskprogress.ErrNotConfigured
	}
	return s.svcCtx.TaskProgress.CaptureBugWorkItemMutation(s.ctx, id)
}

func (s *WorkItemService) completeBugProgress(before *taskprogress.BugSnapshot, at time.Time) error {
	if before == nil {
		return nil
	}
	return s.svcCtx.TaskProgress.CompleteBugMutation(s.ctx, before, before.Context.BugID, at)
}
