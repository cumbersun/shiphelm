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

// ResolveAbeeTodoTaskDispatch recomputes the debug creation boundary on every
// tick. A failure must disable new creates while a separate cleanup path may
// continue deleting tasks for already-recalled sources.
func ResolveAbeeTodoTaskDispatch(ctx context.Context, joined abeeTodoJoinedSnapshotReader,
	environment, appID string, conf config.LarkAbeeConf, now time.Time) (AbeeTodoTaskTickInput, time.Duration, error) {
	input := AbeeTodoTaskTickInput{Environment: environment, AppID: appID,
		CleanupEnabled: conf.TodoTaskCleanupEnabled, LeaseSeconds: 120, RecoveryTasklistGUID: conf.TodoTaskRecoveryTasklistGUID,
		separateTasklistRecovery: true}
	if strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || now.IsZero() {
		return input, 0, fmt.Errorf("Abee TODO Task worker requires exact app scope and clock")
	}
	input.Concurrency = conf.TodoTaskConcurrency
	input.ItemTimeout = time.Duration(conf.TodoTaskTimeoutSeconds) * time.Second
	if input.Concurrency < 0 || input.Concurrency > 64 || conf.TodoTaskTimeoutSeconds < 0 || conf.TodoTaskTimeoutSeconds > 90 {
		return input, 0, fmt.Errorf("invalid TODO task worker concurrency/timeout")
	}
	if !conf.TodoTaskDispatchEnabled {
		return input, 0, nil
	}
	if !conf.TodoTaskCleanupEnabled ||
		(conf.TodoTaskAppLinkHost != "applink.feishu.cn" && conf.TodoTaskAppLinkHost != "applink.larksuite.com") {
		return input, 0, fmt.Errorf("Abee TODO task creation requires cleanup and approved AppLink host")
	}
	input.AppLinkHost = conf.TodoTaskAppLinkHost
	if conf.TodoDebugEnabled {
		maxAge, err := abeeTodoDebugWorkerConfig(environment, appID, conf)
		if err != nil {
			return input, 0, err
		}
		end, err := time.Parse(time.RFC3339, strings.TrimSpace(conf.TodoTaskDebugDispatchEnd))
		if err != nil {
			return input, 0, fmt.Errorf("Abee TODO debug dispatch end: %w", err)
		}
		if joined == nil {
			return input, 0, fmt.Errorf("Abee TODO debug dispatch requires joined-chat reader")
		}
		ids, fresh, err := joined.JoinedChats(ctx, environment, appID, now, maxAge)
		if err != nil {
			return input, 0, fmt.Errorf("Abee TODO debug joined-chat snapshot is unavailable: %w", err)
		}
		if !fresh {
			return input, 0, fmt.Errorf("Abee TODO debug joined-chat snapshot is stale")
		}
		chats := make([]larkopenapi.ChatSummary, 0, len(ids))
		for _, id := range ids {
			chats = append(chats, larkopenapi.ChatSummary{ChatID: id})
		}
		if conf.TodoDebugRollingEnabled {
			campaign, err := buildAbeeTodoRollingCampaign(environment, conf, ids)
			if err != nil {
				return input, 0, err
			}
			if !now.Before(campaign.start) && now.Before(campaign.dispatchEnd) {
				input.CreateEnabled = true
				input.RunKind = "debug"
				input.DebugRunID = campaign.id
				input.DebugWindowStart = campaign.start
				input.DebugWindowEnd = campaign.end
				input.DebugRolling = true
				input.DebugCreateDelay = campaign.createDelay()
				input.DebugWindowSize = campaign.interval
				input.DebugCadenceStart = campaign.cadenceStart
				input.DebugPreviousWindowSize = campaign.previousInterval
				input.DebugPreviousCreateDelay = campaign.previousBuffer
				input.AllowedChatIDs = campaign.chats
			}
			return input, maxAge, nil
		}
		run, err := BuildAbeeTodoDebugRun(environment, conf, chats)
		if err != nil {
			return input, 0, err
		}
		if !end.After(run.CreateAfter) || end.Sub(run.CreateAfter) > time.Hour {
			return input, 0, fmt.Errorf("Abee TODO debug dispatch requires an at-most-hour bounded interval")
		}
		if !now.Before(run.CreateAfter) && now.Before(end) {
			input.CreateEnabled = true
			input.RunKind = "debug"
			input.DebugRunID = run.RunID
			input.DebugWindowStart = run.WindowStart
			input.DebugWindowEnd = run.WindowEnd
			input.DebugCreateAfter = run.CreateAfter
			input.AllowedChatIDs = run.ChatIDs
		}
		return input, maxAge, nil
	}

	maxAge, err := abeeTodoFormalWorkerConfig(environment, appID, conf)
	if err != nil {
		return input, 0, err
	}
	schedule, _ := ResolveAbeeTodoBatchSchedule(conf)
	start, end, _ := abeeTodoBatchTestBounds(environment, conf)
	input.CreateEnabled = schedule.DispatchOpen(now) && (end.IsZero() || (!now.Before(schedule.SendAfterStart(start)) && now.Before(schedule.SendAfter(end).Add(time.Hour))))
	input.RunKind = "daily"
	return input, maxAge, nil
}

// StartAbeeTodoTaskWorker is deliberately independent of the recognition
// workers: stopping new creates must leave cancellation compensation alive.
// Both switches are off by default and read at Backend startup.
func StartAbeeTodoTaskWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil {
		return
	}
	conf := svcCtx.Config.LarkAbee
	if !conf.TodoTaskDispatchEnabled && !conf.TodoTaskCleanupEnabled {
		return
	}
	environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID)
	client := svcCtx.LarkAbeeOpenAPIClient
	if environment == "" || appID == "" || svcCtx.DefaultDB == nil || client == nil || !client.Ready() ||
		(conf.TodoTaskDispatchEnabled && !conf.TodoTaskCleanupEnabled) {
		logx.Severef("[abee-todo-task] worker disabled: invalid app scope, database, Lark client or cleanup switch")
		return
	}
	var resources larkabee.LarkResourceLookup
	if conf.TodoTaskDispatchEnabled {
		var err error
		resources, err = larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{
			AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL,
		})
		if err != nil {
			logx.Errorf("[abee-todo-task] new creates disabled: resource reader: %v", err)
		}
	}
	membership := repo.NewAbeeGroupMembershipRepository(svcCtx.DefaultDB)
	binding := repo.NewAbeeTodoGroupBindingReader(svcCtx.DefaultDB)
	threads := repo.NewAbeeTodoThreadRepository(svcCtx.DefaultDB)
	runs := repo.NewAbeeTodoRunRepository(svcCtx.DefaultDB, svcCtx.Config.LarkAbee.TodoInferenceMaxAttempts)
	items := repo.NewAbeeTodoRepository(svcCtx.DefaultDB)
	progressReviewer, progressErr := NewAbeeTodoReviewLimenClient(svcCtx.Config)
	if progressErr != nil {
		logx.Errorf("[abee-todo-task] latest progress review unavailable: %v", progressErr)
	}
	leaseScope := abeeTodoFormalLeaseName(environment, appID)
	if conf.TodoTaskCleanupEnabled && conf.TodoTaskRecoveryTasklistGUID != "" {
		recoveryLease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: "task-recovery-" + leaseScope}
		go runLarkAbeeWithLease(ctx, recoveryLease, newLarkAbeeHolderID(), func(recoveryCtx context.Context) error {
			for recoveryCtx.Err() == nil {
				_, err := RunAbeeTodoTasklistRecovery(recoveryCtx, items, client, environment, appID)
				if err != nil && recoveryCtx.Err() == nil {
					logx.Errorf("[abee-todo-task-recovery] tick failed: %v", err)
				}
				if !sleepOrDone(recoveryCtx, time.Minute) {
					break
				}
			}
			return nil
		}, logx.Infof)
	}
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: "task-" + leaseScope}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		var nextHealthRead time.Time
		for runCtx.Err() == nil {
			input, maxAge, scopeErr := ResolveAbeeTodoTaskDispatch(runCtx, membership,
				environment, appID, conf, time.Now())
			if scopeErr != nil {
				logx.Errorf("[abee-todo-task] new creates disabled this tick: %v", scopeErr)
				input = AbeeTodoTaskTickInput{Environment: environment, AppID: appID,
					CleanupEnabled: conf.TodoTaskCleanupEnabled, LeaseSeconds: 120, RecoveryTasklistGUID: conf.TodoTaskRecoveryTasklistGUID,
					separateTasklistRecovery: true}
			}
			if input.CreateEnabled && resources == nil {
				input.CreateEnabled = false
			}
			var preflight func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error)
			if input.CreateEnabled {
				preflight = func(checkCtx context.Context, item repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
					evidence, err := requireAbeeTodoReviewedEvidenceWithContracts(checkCtx, item, runs, membership, binding, client, threads, resources, conf.TodoContractDigest, time.Now, maxAge, false, conf.TodoCompatibleReviewedContractDigests, conf.TodoCompatibleSingleOwnerContractDigests...)
					if err != nil {
						if errors.Is(err, errAbeeTodoReviewedEvidenceChanged) {
							return AbeeTodoEvidence{}, &abeeTodoPrecheckRefreshRequest{cause: err, queue: func(persistCtx context.Context) error {
								return queueAbeeTodoPrecheckRefresh(persistCtx, item, runs, threads)
							}}
						}
						return AbeeTodoEvidence{}, err
					}
					var scopedProgress abeeTodoAgentAsker
					if progressErr == nil {
						scopedProgress, _ = scopeAbeeTodoAgent(progressReviewer, environment, appID, "pre-create-progress-"+item.ID+fmt.Sprint(item.Revision))
					}
					if err := RequireAbeeTodoLatestProgress(checkCtx, item, evidence, client, scopedProgress, time.Now); err != nil {
						return AbeeTodoEvidence{}, err
					}
					if err := RequireAbeeTodoSourceFreshness(checkCtx, client, evidence); err != nil {
						return AbeeTodoEvidence{}, err
					}
					if conf.TodoDoneEnabled && abeeTodoDoneCreationInScope(item, conf) {
						doneSettings, scopeErr := resolveAbeeTodoDoneSettings(environment, appID, conf, time.Now())
						if scopeErr != nil {
							return AbeeTodoEvidence{}, scopeErr
						}
						if !doneSettings.writesAllowed(time.Now()) {
							return AbeeTodoEvidence{}, fmt.Errorf("Done campaign inactive for this task creation scope")
						}
						if err := requireAbeeTodoDoneCreateGate(checkCtx, client, item, evidence, doneSettings, time.Now); err != nil {
							return AbeeTodoEvidence{}, err
						}
					}
					return evidence, nil
				}
			}
			result, err := RunAbeeTodoTaskTick(runCtx, items, client, preflight, input)
			if err != nil && runCtx.Err() == nil {
				logx.Errorf("[abee-todo-task] tick failed: %v", err)
			}
			if result.CreateClaims > 0 || result.DeleteClaims > 0 {
				logx.Infof("[abee-todo-task] tick claims: create=%d delete=%d", result.CreateClaims, result.DeleteClaims)
			}
			if !time.Now().Before(nextHealthRead) {
				health, healthErr := items.QueueHealth(runCtx, environment, appID)
				if healthErr != nil {
					logx.Errorf("[abee-todo-task] queue health unavailable: %v", healthErr)
				} else if health.PrecheckBlocked > 0 || health.CreateUnknown > 0 ||
					health.DeleteUnknown > 0 || health.CancelNoGUID > 0 || health.PendingDeletes > 0 {
					logx.Errorf("[abee-todo-task] unresolved queue states: precheck_blocked=%d create_unknown=%d delete_unknown=%d cancel_no_guid=%d pending_deletes=%d",
						health.PrecheckBlocked, health.CreateUnknown, health.DeleteUnknown, health.CancelNoGUID, health.PendingDeletes)
				}
				nextHealthRead = time.Now().Add(10 * time.Minute)
			}
			if result.CreateClaims > 0 && runCtx.Err() == nil {
				continue
			}
			if !sleepOrDone(runCtx, time.Minute) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
