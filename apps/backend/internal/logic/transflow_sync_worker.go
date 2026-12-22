package logic

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/transflow"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"
)

const transflowSyncAdvisoryLockID int64 = 0x434F445452414E53 // "CODTRANS"
const transflowPendingWindow = 30 * 24 * time.Hour
const transflowSyncConcurrency = 10
const transflowSyncPageSize = 100
const transflowSyncScanSize = 100

type transflowListClient interface {
	List(ctx context.Context, requirementID string, page, pageSize int) (transflow.ListResult, error)
}

func StartTransflowSyncWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Conf().TransflowIntegration.Enabled ||
		!svcCtx.Conf().TransflowIntegration.Sync.Enabled || svcCtx.TransflowClient == nil || svcCtx.TranslationStore == nil {
		return
	}
	go func() {
		initial := time.NewTimer(30 * time.Second)
		defer initial.Stop()
		select {
		case <-ctx.Done():
			return
		case <-initial.C:
		}
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		cursor := ""
		run := func() {
			if err := svcCtx.TranslationStore.WithAdvisoryLock(ctx, transflowSyncAdvisoryLockID, func() error {
				next, err := syncTransflowOnce(ctx, svcCtx, cursor, time.Now().UTC())
				if err == nil {
					cursor = next
				}
				return err
			}); err != nil {
				logx.WithContext(ctx).Errorf("transflow sync failed cursor=%s err=%v", cursor, err)
			}
		}
		run()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

func syncTransflowOnce(ctx context.Context, svcCtx *svc.ServiceContext, cursor string, now time.Time) (string, error) {
	requirementIDs, err := svcCtx.TranslationStore.SyncCandidateRequirementIDs(ctx, now.Add(-transflowPendingWindow), cursor, transflowSyncScanSize)
	if err != nil {
		return cursor, err
	}
	if len(requirementIDs) == 0 {
		return "", nil
	}
	if err := runTransflowRequirementSync(ctx, requirementIDs, func(groupCtx context.Context, requirementID string) error {
		return syncTransflowRequirement(groupCtx, svcCtx, requirementID, now)
	}); err != nil {
		return cursor, err
	}
	if len(requirementIDs) < transflowSyncScanSize {
		return "", nil
	}
	return requirementIDs[len(requirementIDs)-1], nil
}

func syncTransflowRequirement(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, now time.Time) error {
	items, err := listTranslationOrdersForSync(ctx, svcCtx.TransflowClient, requirementID)
	if err != nil {
		return fmt.Errorf("list requirement=%s: %w", requirementID, err)
	}
	itemsByOrderID := make(map[string]transflow.ListItem, len(items))
	for _, item := range items {
		itemsByOrderID[item.OrderID] = item
		if transflow.FirstUnknownStatus(item.Status.Code) {
			logx.WithContext(ctx).Errorf("transflow unknown status observed statusCode=%s orderId=%s action=verify_terminal_status_map", item.Status.Code, item.OrderID)
		}
	}
	relations, err := svcCtx.TranslationStore.RelationsByRequirementID(ctx, requirementID)
	if err != nil {
		return fmt.Errorf("load relations requirement=%s: %w", requirementID, err)
	}
	pendingCutoff := now.Add(-transflowPendingWindow)
	for _, relation := range relations {
		if !workerRelationEligible(relation, pendingCutoff) {
			if relation.PendingOperation != nil && relation.PendingStartedAt != nil && relation.PendingStartedAt.Before(pendingCutoff) {
				metrics.IncTransflowPendingExpired(*relation.PendingOperation)
			}
			continue
		}
		var item *transflow.ListItem
		if found, ok := itemsByOrderID[relation.TranslationOrderID]; ok {
			found := found
			item = &found
		}
		result, err := svcCtx.TranslationStore.ReconcileListItem(ctx, relation.RequirementID, relation.TranslationOrderID, item, now)
		if err != nil {
			metrics.IncTransflowSyncOrder("failed")
			return fmt.Errorf("apply order=%s requirement=%s: %w", relation.TranslationOrderID, relation.RequirementID, err)
		}
		logx.WithContext(ctx).Infof("transflow sync applied orderId=%s requirementId=%s associationStatus=%s", relation.TranslationOrderID, relation.RequirementID, result.AssociationStatus)
		metrics.IncTransflowSyncOrder("success")
		if relation.PendingOperation != nil {
			metrics.IncTransflowSyncPending("processed")
		}
	}
	return nil
}

func listTranslationOrdersForSync(ctx context.Context, client transflowListClient, requirementID string) ([]transflow.ListItem, error) {
	items := make([]transflow.ListItem, 0)
	for page := 1; ; page++ {
		result, err := client.List(ctx, requirementID, page, transflowSyncPageSize)
		if err != nil {
			return nil, err
		}
		items = append(items, result.Items...)
		if !result.Pagination.HasNext {
			return items, nil
		}
	}
}

func runTransflowRequirementSync(ctx context.Context, requirementIDs []string, syncRequirement func(context.Context, string) error) error {
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(transflowSyncConcurrency)
	for _, requirementID := range requirementIDs {
		requirementID := requirementID
		group.Go(func() error {
			return syncRequirement(groupCtx, requirementID)
		})
	}
	return group.Wait()
}

func workerRelationEligible(relation transflow.Relation, pendingCutoff time.Time) bool {
	if relation.PendingOperation != nil {
		return relation.PendingStartedAt != nil && !relation.PendingStartedAt.Before(pendingCutoff)
	}
	return relation.AssociationStatus == transflow.AssociationActive && !relation.IsFinal
}
