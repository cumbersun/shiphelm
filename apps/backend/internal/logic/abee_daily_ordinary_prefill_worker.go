package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type ordinaryDailyCandidateSource interface {
	DailyChatCandidates(context.Context, string, string, time.Time, time.Duration, int) ([]repo.AbeeDailyChatCandidate, bool, error)
}

type ordinaryDailyPrefillStore interface {
	EnqueueOrdinaryDailyChat(context.Context, string, string, repo.AbeeDailyChatCandidate, time.Time, time.Time, time.Time, time.Time, time.Duration) (bool, error)
	CancelInvalidOrdinaryDailyJobs(context.Context, string, string, time.Duration, ...string) (int64, error)
	ListOrdinaryBackfillJobs(context.Context, string, string, []string, int, time.Duration) ([]repo.AbeeDailySummaryJob, error)
	abeeOrdinaryThreadIndex
}

type ordinaryDailyPrefillProcessor struct {
	environment  string
	appID        string
	allowedChats map[string]bool
	inventory    ordinaryDailyCandidateSource
	jobs         ordinaryDailyPrefillStore
	history      AbeeDailyHistoryReader
	maxAge       time.Duration
}

func validateAbeeOrdinaryPrefillConfig(environment string, conf config.LarkAbeeConf) (map[string]bool, error) {
	if environment != "test" || !conf.DailySummaryOrdinaryPrefillEnabled || strings.TrimSpace(conf.AppID) == "" ||
		len(conf.DailySummaryOrdinaryTestChatIDs) == 0 || len(conf.DailySummaryOrdinaryTestChatIDs) > 16 ||
		strings.TrimSpace(conf.DailySummarySendTime) == "" {
		return nil, fmt.Errorf("ordinary Abee prefill requires test, app, delivery clock and 1..16 pinned chats")
	}
	if _, err := abeeDailyDeliveryTime(time.Now(), strings.TrimSpace(conf.DailySummarySendTime)); err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(conf.DailySummaryOrdinaryTestChatIDs))
	for _, chatID := range conf.DailySummaryOrdinaryTestChatIDs {
		if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= len("oc_") ||
			chatID != strings.TrimSpace(chatID) || allowed[chatID] {
			return nil, fmt.Errorf("ordinary Abee prefill has invalid or duplicate chat ID")
		}
		allowed[chatID] = true
	}
	return allowed, nil
}

// StartAbeeDailyOrdinaryPrefillWorker is test-only and never claims or sends a
// daily card. It may be enabled independently of the old auto-group worker.
func StartAbeeDailyOrdinaryPrefillWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.LarkAbee.DailySummaryOrdinaryPrefillEnabled {
		return
	}
	conf := svcCtx.Config.LarkAbee
	environment := webhookEnvironment(svcCtx)
	allowed, err := validateAbeeOrdinaryPrefillConfig(environment, conf)
	if err != nil || svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-daily-ordinary-prefill] disabled: invalid scope, database or Lark reader: %v", err)
		return
	}
	appID := strings.TrimSpace(conf.AppID)
	processor := ordinaryDailyPrefillProcessor{
		environment: environment, appID: appID, allowedChats: allowed,
		inventory: repo.NewAbeeGroupMembershipRepository(svcCtx.DefaultDB),
		jobs: repo.NewAbeeDailyOrdinaryJobRepository(svcCtx.DefaultDB, environment, appID,
			strings.TrimSpace(conf.DailySummarySendTime)),
		history: svcCtx.LarkAbeeOpenAPIClient, maxAge: 10 * time.Minute,
	}
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB,
		name: "lark-abee-daily-ordinary-prefill-" + abeeDailyLeaseNameForApp(environment, appID)}
	holder := newLarkAbeeHolderID()
	go runLarkAbeeWithLease(ctx, lease, holder, func(runCtx context.Context) error {
		ticker := time.NewTicker(abeeDailyWorkerTick)
		defer ticker.Stop()
		for {
			if err := processor.tick(runCtx, time.Now()); err != nil && runCtx.Err() == nil {
				logx.Errorf("[abee-daily-ordinary-prefill] tick failed: %v", err)
			}
			select {
			case <-runCtx.Done():
				return nil
			case <-ticker.C:
			}
		}
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func (p ordinaryDailyPrefillProcessor) tick(ctx context.Context, now time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if p.inventory == nil || p.jobs == nil || p.history == nil || len(p.allowedChats) == 0 || now.IsZero() ||
		p.maxAge < time.Second || p.maxAge > time.Hour {
		return fmt.Errorf("ordinary Abee prefill processor is incomplete")
	}
	candidates, fresh, err := p.inventory.DailyChatCandidates(ctx, p.environment, p.appID, now, p.maxAge, 1000)
	if err != nil {
		return fmt.Errorf("list ordinary Abee groups: %w", err)
	}
	if !fresh {
		return fmt.Errorf("ordinary Abee group inventory is stale")
	}
	today := time.Date(now.In(abeeDailyZone).Year(), now.In(abeeDailyZone).Month(), now.In(abeeDailyZone).Day(), 0, 0, 0, 0, abeeDailyZone)
	start := today.AddDate(0, 0, -1)
	var failures []error
	for _, candidate := range candidates {
		if !p.allowedChats[candidate.ChatID] || candidate.Scope != "unbound" || !candidate.JoinedAt.Before(today) {
			continue
		}
		if _, err := p.jobs.EnqueueOrdinaryDailyChat(ctx, p.environment, p.appID, candidate,
			start, start, today, now, p.maxAge); err != nil {
			failures = append(failures, fmt.Errorf("enqueue ordinary Abee group %s: %w", candidate.ChatID, err))
		}
	}
	chatIDs := make([]string, 0, len(p.allowedChats))
	for chatID := range p.allowedChats {
		chatIDs = append(chatIDs, chatID)
	}
	if _, err := p.jobs.CancelInvalidOrdinaryDailyJobs(ctx, p.environment, p.appID, p.maxAge, chatIDs...); err != nil {
		return errors.Join(append(failures, fmt.Errorf("cancel invalid ordinary Abee jobs: %w", err))...)
	}
	jobs, err := p.jobs.ListOrdinaryBackfillJobs(ctx, p.environment, p.appID, chatIDs, 16, p.maxAge)
	if err != nil {
		return errors.Join(append(failures, fmt.Errorf("list ordinary Abee backfill jobs: %w", err))...)
	}
	for _, job := range jobs {
		if !p.allowedChats[job.ChatID] {
			failures = append(failures, fmt.Errorf("ordinary Abee backfill job outside allowlist"))
			continue
		}
		if _, err := BackfillAbeeOrdinaryThreads(ctx, p.history, p.jobs, job, 1, p.maxAge); err != nil {
			failures = append(failures, fmt.Errorf("backfill ordinary Abee job %s: %w", job.ID, err))
		}
	}
	return errors.Join(failures...)
}
