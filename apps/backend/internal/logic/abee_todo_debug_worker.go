package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

var ErrAbeeTodoDebugExpired = errors.New("Abee TODO debug creation window expired; start a new run ID")

// RunAbeeTodoDebugGroup reuses the formal evidence and reviewed-submission
// path for one explicitly allowed test group. Historical topic coverage is
// established before the short window; an incomplete backfill never becomes
// an empty TODO result. The caller holds the app-scoped DB lease.
func RunAbeeTodoDebugGroup(ctx context.Context, chatID string, run AbeeTodoDebugRun,
	membership abeeTodoMembershipReader, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index abeeTodoThreadIndex,
	runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore,
	extractor, reviewer abeeTodoAgentAsker, input AbeeTodoAgentRunInput,
	now func() time.Time) (AbeeTodoProcessResult, error) {
	if now == nil || membership == nil || binding == nil || reader == nil || index == nil || runs == nil || items == nil ||
		input.Environment != "test" || input.RunKind != "debug" || input.DebugRunID != run.RunID ||
		!input.DebugCreateAfter.Equal(run.CreateAfter) || input.MembershipMaxAge <= 0 ||
		!run.WindowStart.Before(run.WindowEnd) || run.WindowEnd.Sub(run.WindowStart) > 30*time.Minute ||
		!run.CreateAfter.After(run.WindowEnd) || run.CreateAfter.Sub(run.WindowEnd) > time.Hour ||
		now().Before(run.WindowEnd) {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO debug group requires a completed isolated test window")
	}
	allowed := false
	for _, id := range run.ChatIDs {
		if id == chatID {
			allowed = true
			break
		}
	}
	if !allowed {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO debug group is outside the exact allowlist")
	}
	status, err := membership.Status(ctx, input.Environment, input.AppID, chatID, now(), input.MembershipMaxAge)
	if err != nil {
		return AbeeTodoProcessResult{}, fmt.Errorf("read Abee TODO debug membership: %w", err)
	}
	baseline, err := AbeeTodoFormalBaseline(status, now())
	if err != nil {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO debug window predates witnessed bot membership: %w", err)
	}
	if baseline.After(run.WindowStart) {
		// Rolling collection keeps the post-join part of the first slot. Its
		// frozen evidence and creation preflight must never include pre-join text.
		if input.DebugCreateDelay <= 0 || !baseline.Before(run.WindowEnd) {
			return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO debug window predates witnessed bot membership")
		}
		run.WindowStart = baseline
	}
	group, err := LoadAbeeTodoGroupContext(ctx, membership, binding, input.Environment, input.AppID, chatID, now(), input.MembershipMaxAge)
	if err != nil || group.MembershipGeneration != status.Generation {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO debug group changed during scheduling: %w", err)
	}
	recalledSources, _ := items.(abeeTodoRecalledSourceReader)
	window := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{
		Environment: input.Environment, AppID: input.AppID, Group: group,
		RunKind: input.RunKind, DebugRunID: input.DebugRunID, RetrySourceIDs: input.RetrySourceIDs,
		WindowStart: run.WindowStart, WindowEnd: run.WindowEnd,
		MembershipMaxAge: input.MembershipMaxAge, ResourceLookup: input.ResourceLookup, RecalledSources: recalledSources,
	}, Baseline: baseline}
	if baseline.Before(run.WindowStart) {
		if _, err := BackfillAbeeTodoThreads(ctx, reader, membership, index, window, 7, now); err != nil {
			return AbeeTodoProcessResult{}, err
		}
	}
	evidence, err := CollectAbeeTodoIndexedWindowEvidence(ctx, reader, membership, index, window, now)
	if err != nil {
		return AbeeTodoProcessResult{}, err
	}
	input.ReviewFailures, _ = index.(abeeTodoResourceFailureRecorder)
	result, err := ProcessAbeeTodoEvidence(ctx, membership, reader, runs, items, extractor, reviewer, evidence, input, now)
	if err != nil {
		return result, err
	}
	if result.Disposition == "deferred" {
		return result, ErrAbeeTodoWindowDeferred
	}
	return result, nil
}

// RunAbeeTodoDebugTick validates one complete membership snapshot before any
// group read. One failed group is reported without hiding another group's
// result. The configured run must still be within its short creation window.
func RunAbeeTodoDebugTick(ctx context.Context, membership abeeTodoJoinedSnapshotReader,
	environment, appID string, conf config.LarkAbeeConf, now time.Time, maxAge time.Duration,
	process func(context.Context, string, AbeeTodoDebugRun) (AbeeTodoProcessResult, error)) (AbeeTodoFormalTickResult, error) {
	if membership == nil || process == nil || now.IsZero() || maxAge <= 0 {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("Abee TODO debug tick requires membership, processor and clock")
	}
	if _, err := abeeTodoDebugWorkerConfig(environment, appID, conf); err != nil {
		return AbeeTodoFormalTickResult{}, err
	}
	ids, fresh, err := membership.JoinedChats(ctx, environment, appID, now, maxAge)
	if err != nil {
		return AbeeTodoFormalTickResult{}, err
	}
	if !fresh {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("Abee TODO debug joined-chat snapshot is stale")
	}
	joined := make([]larkopenapi.ChatSummary, 0, len(ids))
	for _, id := range ids {
		joined = append(joined, larkopenapi.ChatSummary{ChatID: id})
	}
	run, err := BuildAbeeTodoDebugRun(environment, conf, joined)
	if err != nil {
		return AbeeTodoFormalTickResult{}, err
	}
	result := AbeeTodoFormalTickResult{EligibleGroups: len(run.ChatIDs)}
	if now.Before(run.WindowEnd) {
		return result, nil
	}
	if !now.Before(run.CreateAfter) {
		return result, ErrAbeeTodoDebugExpired
	}
	var failures []error
	for _, chatID := range run.ChatIDs {
		if err := ctx.Err(); err != nil {
			return result, errors.Join(append(failures, err)...)
		}
		_, groupErr := process(ctx, chatID, run)
		if groupErr != nil {
			result.FailedGroups++
			failures = append(failures, fmt.Errorf("chat %s: %w", chatID, groupErr))
		} else {
			result.ProcessedGroups++
		}
	}
	return result, errors.Join(failures...)
}

// StartAbeeTodoDebugWorker is a test-only short-window entrance. It runs the
// same reviewed intent path as formal mode, never a Lark Task side effect.
func StartAbeeTodoDebugWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.LarkAbee.TodoDebugEnabled {
		return
	}
	conf := svcCtx.Config.LarkAbee
	environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID)
	maxAge, err := abeeTodoDebugWorkerConfig(environment, appID, conf)
	if err != nil || svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-todo] debug worker disabled: invalid scope, configuration, database or Lark client: %v", err)
		return
	}
	extractor, err := NewAbeeTodoExtractLimenClient(svcCtx.Config)
	if err != nil {
		logx.Severef("[abee-todo] debug worker disabled: extract expert: %v", err)
		return
	}
	reviewer, err := NewAbeeTodoReviewLimenClient(svcCtx.Config)
	if err != nil {
		logx.Severef("[abee-todo] debug worker disabled: review expert: %v", err)
		return
	}
	resources, err := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{
		AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL,
	})
	if err != nil {
		logx.Severef("[abee-todo] debug worker disabled: resource reader: %v", err)
		return
	}
	membership := repo.NewAbeeGroupMembershipRepository(svcCtx.DefaultDB)
	binding := repo.NewAbeeTodoGroupBindingReader(svcCtx.DefaultDB)
	threads := repo.NewAbeeTodoThreadRepository(svcCtx.DefaultDB)
	runs := repo.NewAbeeTodoRunRepository(svcCtx.DefaultDB, svcCtx.Config.LarkAbee.TodoInferenceMaxAttempts)
	items := repo.NewAbeeTodoRepository(svcCtx.DefaultDB)
	reader := svcCtx.LarkAbeeOpenAPIClient
	startAbeeTodoResourceRetryWorker(ctx, svcCtx, membership, binding, reader, threads, runs, items, extractor, reviewer, resources, maxAge)
	if conf.TodoDebugRollingEnabled {
		startAbeeTodoRollingWorker(ctx, svcCtx, membership, binding, threads, runs, items, reader, extractor, reviewer, resources, maxAge)
		return
	}
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: abeeTodoFormalLeaseName(environment, appID)}
	input := AbeeTodoAgentRunInput{ExpertCallsPerRun: conf.TodoExpertCallsPerRun, ReviewMaxSources: conf.TodoReviewMaxSources, ReviewConcurrency: conf.TodoReviewConcurrency,
		Environment: environment, AppID: appID, RunKind: "debug", DebugRunID: strings.TrimSpace(conf.TodoDebugRunID),
		ContractDigest: conf.TodoContractDigest, MembershipMaxAge: maxAge, ResourceLookup: resources, ObjectVerifier: newAbeeTodoObjectVerifier(svcCtx),
	}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		completed := make(map[string]bool, len(conf.TodoDebugChatIDs))
		for runCtx.Err() == nil {
			_, err := RunAbeeTodoDebugTick(runCtx, membership, environment, appID, conf,
				time.Now(), maxAge, func(groupCtx context.Context, chatID string, run AbeeTodoDebugRun) (AbeeTodoProcessResult, error) {
					if completed[chatID] {
						return AbeeTodoProcessResult{Disposition: "already_processed"}, nil
					}
					input.DebugCreateAfter = run.CreateAfter
					result, groupErr := RunAbeeTodoDebugGroup(groupCtx, chatID, run, membership, binding,
						reader, threads, runs, items, extractor, reviewer, input, time.Now)
					if groupErr == nil {
						completed[chatID] = true
						logx.Infof("[abee-todo] debug group reviewed: chat=%s run=%s disposition=%s items=%d",
							chatID, result.RunID, result.Disposition, len(result.Items))
					}
					return result, groupErr
				})
			if err != nil && runCtx.Err() == nil {
				logx.Errorf("[abee-todo] debug tick failed: %v", err)
			}
			if errors.Is(err, ErrAbeeTodoDebugExpired) || len(completed) == len(conf.TodoDebugChatIDs) {
				<-runCtx.Done()
				return nil
			}
			if !sleepOrDone(runCtx, abeeTodoFormalTickInterval) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func abeeTodoDebugWorkerConfig(environment, appID string, conf config.LarkAbeeConf) (time.Duration, error) {
	if environment != "test" || appID == "" || !conf.TodoDebugEnabled || conf.TodoEnabled ||
		!validAbeeTodoReviewDigest(conf.TodoContractDigest) {
		return 0, fmt.Errorf("Abee TODO debug requires isolated test mode, app scope and reviewed contract digest")
	}
	configured := make([]larkopenapi.ChatSummary, 0, len(conf.TodoDebugChatIDs))
	for _, id := range conf.TodoDebugChatIDs {
		configured = append(configured, larkopenapi.ChatSummary{ChatID: id})
	}
	if conf.TodoDebugRollingEnabled {
		if _, err := buildAbeeTodoRollingCampaign(environment, conf, conf.TodoDebugChatIDs); err != nil {
			return 0, err
		}
	} else if _, err := BuildAbeeTodoDebugRun(environment, conf, configured); err != nil {
		return 0, err
	}
	interval, err := abeeTodoMembershipRefreshInterval(conf.TodoMembershipRefreshMinutes)
	if err != nil {
		return 0, err
	}
	return 2 * interval, nil
}
