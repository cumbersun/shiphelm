package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

// StartAbeeBackgroundWorkers applies the per-instance Abee stop switch to all
// Abee workers. Unrelated API and business workers remain independently wired.
func StartAbeeBackgroundWorkers(ctx context.Context, s *svc.ServiceContext) {
	startAbeeBackgroundWorkers(ctx, s, []func(context.Context, *svc.ServiceContext){
		StartLarkAbeeWorker,
		StartAbeeTodoMembershipWorker,
		StartAbeeTodoFormalWorker,
		StartAbeeTodoDebugWorker,
		StartAbeeTodoTaskWorker,
		StartAbeeTodoSourceRecheckWorker,
		StartAbeeMessageReactionWorker,
		StartAbeeTodoDoneWorker,
		StartAbeeTodoTaskStatusSyncWorker,
		StartLarkDocUnfurlWorker,
		StartAbeeDailySummaryWorker,
		StartAbeeDailyOrdinaryPrefillWorker,
		StartAbeeDailyOrdinaryWorker,
		StartAbeeDailyUnknownReconcileWorker,
		StartAbeeDailyCardRepairWorker,
	})
}

func startAbeeBackgroundWorkers(ctx context.Context, s *svc.ServiceContext, starters []func(context.Context, *svc.ServiceContext)) {
	// This is only an explicit instance veto. Do not use Nacos Enabled here:
	// dispatch cleanup and reconciliation may intentionally outlive recognition.
	if !larkAbeeEnabled(true) {
		logx.Infof("[lark-abee] instance override disables all Abee background workers; API business services remain enabled")
		return
	}
	for _, start := range starters {
		start(ctx, s)
	}
}
