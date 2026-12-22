/**
 * @file apps/local-gateway/internal/conversation/supervisor/recovery.go
 * @module local-gateway/conversation/supervisor
 * @description 新 boot 读取旧活动账本，仅在进程身份可验证时清理进程组并生成 orphan 对账事实。
 * @owner Snow-Web3-BE
 */
package supervisor

import (
	"context"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type ProcessVerifier interface {
	Matches(context.Context, store.ActiveRun) bool
	KillGroup(context.Context, store.ActiveRun) error
}

func (s *Supervisor) RecoverOrphans(ctx context.Context, verifier ProcessVerifier) ([]protocol.OrphanedRun, error) {
	active, err := s.store.ActiveRuns(ctx)
	if err != nil {
		return nil, err
	}
	for _, run := range active {
		reason := "process_identity_unverified"
		if verifier.Matches(ctx, run) {
			if err := verifier.KillGroup(ctx, run); err != nil {
				return nil, err
			}
			reason = "orphan_process_group_reaped"
		}
		if err := s.store.RecordOrphan(ctx, protocol.OrphanedRun{RunID: run.RunID, ExecutionBootID: run.ExecutionBootID, Reason: reason}); err != nil {
			return nil, err
		}
	}
	return s.store.PendingOrphans(ctx)
}
