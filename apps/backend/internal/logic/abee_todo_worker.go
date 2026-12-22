package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	abeeTodoFormalTickInterval      = time.Minute
	abeeTodoDefaultGroupConcurrency = 2
)

// StartAbeeTodoFormalWorker runs only the evidence/review/queue half of the
// formal flow. The separate Task executor is deliberately not implicit here:
// TODO intents must not be sent until the exact source link and remote-result
// reconciliation gates are ready.
func StartAbeeTodoFormalWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.LarkAbee.TodoEnabled {
		return
	}
	conf := svcCtx.Config.LarkAbee
	environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID)
	maxAge, err := abeeTodoFormalWorkerConfig(environment, appID, conf)
	if err != nil || svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-todo] formal worker disabled: invalid scope, configuration, database or Lark client: %v", err)
		return
	}
	extractor, err := NewAbeeTodoExtractLimenClient(svcCtx.Config)
	if err != nil {
		logx.Severef("[abee-todo] formal worker disabled: extract expert: %v", err)
		return
	}
	reviewer, err := NewAbeeTodoReviewLimenClient(svcCtx.Config)
	if err != nil {
		logx.Severef("[abee-todo] formal worker disabled: review expert: %v", err)
		return
	}
	groupTimeout, _ := abeeTodoGroupTimeout(conf)
	concurrency, err := abeeTodoGroupConcurrency(conf)
	if err != nil {
		logx.Severef("[abee-todo] invalid group concurrency: %v", err)
		return
	}
	resources, err := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{
		AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL,
	})
	if err != nil {
		logx.Severef("[abee-todo] formal worker disabled: resource reader: %v", err)
		return
	}
	membership := repo.NewAbeeGroupMembershipRepository(svcCtx.DefaultDB)
	binding := repo.NewAbeeTodoGroupBindingReader(svcCtx.DefaultDB)
	threads := repo.NewAbeeTodoThreadRepository(svcCtx.DefaultDB)
	progress := repo.NewAbeeTodoWindowProgressRepository(svcCtx.DefaultDB)
	runs := repo.NewAbeeTodoRunRepository(svcCtx.DefaultDB, svcCtx.Config.LarkAbee.TodoInferenceMaxAttempts)
	items := repo.NewAbeeTodoRepository(svcCtx.DefaultDB)
	schedule, _ := ResolveAbeeTodoBatchSchedule(conf)
	testStart, testEnd, _ := abeeTodoBatchTestBounds(environment, conf)
	input := AbeeTodoAgentRunInput{BatchSchedule: &schedule, BatchTestStart: testStart, BatchTestEnd: testEnd, ExpertCallsPerRun: conf.TodoExpertCallsPerRun, ReviewMaxSources: conf.TodoReviewMaxSources, ReviewConcurrency: conf.TodoReviewConcurrency,
		Environment: environment, AppID: appID, RunKind: "daily",
		ContractDigest: conf.TodoContractDigest, MembershipMaxAge: maxAge,
		ResourceLookup: resources, ObjectVerifier: newAbeeTodoObjectVerifier(svcCtx),
	}
	reader := svcCtx.LarkAbeeOpenAPIClient
	startAbeeTodoResourceRetryWorker(ctx, svcCtx, membership, binding, reader, threads, runs, items, extractor, reviewer, resources, maxAge)
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: abeeTodoFormalLeaseName(environment, appID)}
	go RunAbeeTodoFormalLeasedLoop(ctx, lease, newLarkAbeeHolderID(), abeeTodoFormalTickInterval,
		func(runCtx context.Context) (AbeeTodoFormalTickResult, error) {
			return RunAbeeTodoFormalTick(runCtx, membership, environment, appID, time.Now(), maxAge,
				concurrency, func(groupCtx context.Context, chatID string) (bool, error) {
					startedAt := time.Now()
					result, processed, err := RunAbeeTodoFormalGroup(groupCtx, chatID, membership, binding,
						reader, threads, progress, runs, items, extractor, reviewer, input, time.Now)
					if err == nil && processed {
						logx.Infof("[abee-todo] reviewed group window: chat=%s disposition=%s run=%s items=%d duration_ms=%d concurrency=%d",
							chatID, result.Disposition, result.RunID, len(result.Items), time.Since(startedAt).Milliseconds(), concurrency)
					}
					return processed, err
				}, groupTimeout)
		}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func abeeTodoFormalWorkerConfig(environment, appID string, conf config.LarkAbeeConf) (time.Duration, error) {
	if !conf.TodoEnabled || conf.TodoDebugEnabled || strings.TrimSpace(environment) == "" || appID == "" ||
		!validAbeeTodoReviewDigest(conf.TodoContractDigest) {
		return 0, fmt.Errorf("Abee TODO formal mode requires isolated enabled mode, app scope and reviewed contract digest")
	}
	if _, err := ResolveAbeeTodoBatchSchedule(conf); err != nil {
		return 0, err
	}
	if _, _, err := abeeTodoBatchTestBounds(environment, conf); err != nil {
		return 0, err
	}
	if _, err := abeeTodoGroupConcurrency(conf); err != nil {
		return 0, err
	}
	interval, err := abeeTodoMembershipRefreshInterval(conf.TodoMembershipRefreshMinutes)
	if err != nil {
		return 0, err
	}
	return 2 * interval, nil
}

func abeeTodoGroupConcurrency(conf config.LarkAbeeConf) (int, error) {
	if _, err := abeeTodoGroupTimeout(conf); err != nil {
		return 0, err
	}
	n := conf.TodoGroupConcurrency
	if n == 0 {
		return abeeTodoDefaultGroupConcurrency, nil
	}
	if n < 1 || n > 64 {
		return 0, fmt.Errorf("TODO group concurrency must be between 1 and 64")
	}
	return n, nil
}

func abeeTodoGroupTimeout(conf config.LarkAbeeConf) (time.Duration, error) {
	n := conf.TodoGroupTimeoutSeconds
	if n == 0 {
		return 8 * time.Minute, nil
	}
	if n < 1 || n > 1800 {
		return 0, fmt.Errorf("TODO group timeout seconds must be between 1 and 1800")
	}
	return time.Duration(n) * time.Second, nil
}
