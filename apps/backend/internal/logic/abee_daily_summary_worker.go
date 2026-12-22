package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	abeeDailyWorkerTick       = 30 * time.Second
	abeeDailyBackfillWindows  = 1
	abeeDailyClaimLimit       = 5
	abeeDailyClaimLeaseSecond = 900
	abeeDailyHeartbeatEvery   = 60 * time.Second
)

type abeeDailySender interface {
	SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error)
}

type abeeDailySummaryProcessor struct {
	deliveryGate          chan struct{}
	requirementDebug      *repo.AbeeDailyRequirementDebugStores
	preparationHealth     abeeDailyPreparationHealthReader
	preparationReportDay  string
	preparationReports    map[string]bool
	bodySourceLimit       int
	bodySourceCheckCap    int
	sourcePacer           *abeeDailySourcePacer
	sourceGate            chan struct{}
	enrichmentMaxSeconds  int
	objectLinkContext     *svc.ServiceContext
	environment           string
	appID                 string
	jobs                  repo.AbeeDailySummaryJobRepository
	todoStatus            *abeeDailyTodoStatusSupport
	objectStatus          *abeeDailyObjectSupport
	ordinary              ordinaryDailyProcessingStore
	ordinaryMaxAge        time.Duration
	ordinaryAskerForJob   func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error)
	threads               repo.AbeeDailyThreadRepository
	intents               repo.AbeeDailySendIntentRepository
	deliveries            repo.AbeeDailyQueuedDeliveryRepository
	history               AbeeDailyHistoryReader
	resources             larkabee.LarkResourceLookup
	sender                abeeDailySender
	verifier              abeeDailyVerifyAsker
	summary               abeeDailySummaryAsker
	reviewer              abeeDailySummaryAsker
	resolver              larkabee.UserIdentityResolver
	issuer                larkabee.SessionIssuer
	debugCreatorUserKey   string
	debugRun              *AbeeDailyDebugRun
	debugInterval         time.Duration
	debugWindow           time.Duration
	debugBuffer           time.Duration
	debugCadenceStart     time.Time
	debugPreviousInterval time.Duration
	lastDebugRunID        string
	formalTestChatID      string
	debugTestChatID       string
	manualRunPrefix       string
	debugAllAuto          bool
	debugAllChats         bool
	debugAllChatsStart    time.Time
	debugChatIDs          []string
	queuedDebug           bool
	debugScheduleCursor   time.Time
	debugScheduleGen      int
	debugScheduleOnly     bool
	debugCampaignStart    time.Time
	debugCampaignEnd      time.Time
	debugStopAt           time.Time
	debugResumeOnly       bool
	formalConcurrency     int
	groupTimeout          time.Duration
	deliveryClock         string
	autoChatMaxAgeMonths  int
}

// StartAbeeDailySummaryWorker runs the durable daily queue inside Backend.
// Both opt-in switches are required: one enables silent source-coordinate
// observation, the other enables scheduling and publication.
func StartAbeeDailySummaryWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil {
		return
	}
	conf := svcCtx.Config.LarkAbee
	if _, err := dailyEnrichmentBudget(conf.DailySummaryEnrichmentMaxSeconds); err != nil {
		logx.Severef("[abee-daily-summary] invalid enrichment configuration: %v", err)
		return
	}
	if _, err := dailyTaskCheckBudget(conf.DailySummaryTaskCheckMaxSeconds); err != nil {
		logx.Severef("[abee-daily-summary] invalid task check configuration: %v", err)
		return
	}
	if err := validateDailyObjectRuntime(webhookEnvironment(svcCtx), conf); err != nil {
		logx.Severef("[abee-daily-summary] invalid object status configuration: %v", err)
		return
	}
	if conf.DailySummaryOrdinaryEnabled && conf.DailySummaryDebugEnabled && !conf.DailySummaryDebugAllAutoChatsEnabled && len(conf.DailySummaryDebugChatIDs) == 0 {
		// A scoped ordinary campaign must not activate the legacy default auto group.
		return
	}
	testChatID, scopeErr := abeeDailyFormalTestChatID(webhookEnvironment(svcCtx), conf)
	if scopeErr != nil {
		logx.Severef("[abee-daily-summary] disabled: %v", scopeErr)
		return
	}
	debugChatID, scopeErr := abeeDailyPreDebugChatID(webhookEnvironment(svcCtx), conf)
	if scopeErr != nil {
		logx.Severef("[abee-daily-summary] disabled: %v", scopeErr)
		return
	}
	debugEnabled := conf.DailySummaryDebugEnabled
	debugAllAuto := conf.DailySummaryDebugAllAutoChatsEnabled
	queuedDebug := debugAllAuto && conf.DailySummaryDebugIntervalMinutes == 0 && len(conf.DailySummaryDebugChatIDs) > 0 && strings.TrimSpace(conf.DailySummarySendTime) != ""
	recurringStatus := debugEnabled && conf.DailySummaryTodoStatusEnabled && conf.DailySummaryDebugIntervalMinutes > 0
	if conf.DailySummaryDebugAllChatsEnabled && (!recurringStatus || webhookEnvironment(svcCtx) != "test") {
		logx.Errorf("[abee-daily-summary] all-chat expansion requires bounded recurring test mode")
		return
	}
	var recurringStart, recurringEnd, recurringStop time.Time
	if recurringStatus {
		var err error
		recurringStart, recurringEnd, recurringStop, err = validateAbeeDailyRecurringStatus(webhookEnvironment(svcCtx), conf)
		if err != nil {
			logx.Severef("[abee-daily-summary] recurring status disabled: %v", err)
			return
		}
		queuedDebug = true
	}
	if debugAllAuto && (webhookEnvironment(svcCtx) != "test" || !debugEnabled || conf.DailySummaryEnabled || conf.DailySummaryCollectEnabled || conf.DailySummaryManualTriggerEnabled ||
		(conf.DailySummaryDebugIntervalMinutes <= 0 && !queuedDebug)) {
		logx.Severef("[abee-daily-summary] all-auto debug requires an isolated recurring test run or a scoped one-shot delayed test run")
		return
	}
	if len(conf.DailySummaryDebugChatIDs) > 0 && (!debugAllAuto || webhookEnvironment(svcCtx) != "test" || len(conf.DailySummaryDebugChatIDs) > 16) {
		logx.Severef("[abee-daily-summary] debug chat IDs require test all-auto mode and at most 16 groups")
		return
	}
	var manualRunPrefix string
	if conf.DailySummaryManualTriggerEnabled {
		manualRunPrefix, scopeErr = AbeeDailyManualRunPrefix(webhookEnvironment(svcCtx), conf)
		if scopeErr != nil {
			logx.Severef("[abee-daily-summary] disabled: %v", scopeErr)
			return
		}
	}
	if !conf.DailySummaryEnabled && !debugEnabled {
		return
	}
	if conf.DailySummaryTodoStatusEnabled && debugEnabled && !recurringStatus &&
		(webhookEnvironment(svcCtx) != "test" || conf.DailySummaryDebugIntervalMinutes != 0 ||
			strings.TrimSpace(conf.TodoDebugRunID) == "" || strings.TrimSpace(conf.TodoDebugRunID) != strings.TrimSpace(conf.DailySummaryDebugRunID)) {
		logx.Severef("[abee-daily-summary] TODO status debug mode requires one-shot test window and matching TODO run ID")
		return
	}
	formalConcurrency, concurrencyErr := abeeDailyFormalConcurrency(conf.DailySummaryConcurrency)
	if concurrencyErr != nil {
		logx.Severef("[abee-daily-summary] disabled: %v", concurrencyErr)
		return
	}
	groupTimeout, timeoutErr := abeeDailyGroupTimeout(conf.DailySummaryGroupTimeoutSeconds)
	if timeoutErr != nil {
		logx.Severef("[abee-daily-summary] disabled: %v", timeoutErr)
		return
	}
	deliveryClock := strings.TrimSpace(conf.DailySummarySendTime)
	if conf.DailySummaryTodoStatusEnabled && conf.DailySummaryEnabled && deliveryClock == "" {
		logx.Severef("[abee-daily-summary] formal TODO status requires configured publication time")
		return
	}
	if deliveryClock != "" {
		if _, err := abeeDailyDeliveryTime(time.Now(), deliveryClock); err != nil {
			logx.Severef("[abee-daily-summary] disabled: %v", err)
			return
		}
	}
	if conf.DailySummaryAutoChatMaxAgeMonths < 0 || conf.DailySummaryAutoChatMaxAgeMonths > 12 {
		logx.Severef("[abee-daily-summary] disabled: DailySummaryAutoChatMaxAgeMonths must be 0..12")
		return
	}
	var debugRun *AbeeDailyDebugRun
	var debugInterval, debugWindow time.Duration
	var debugResumeOnly bool
	if debugEnabled {
		if conf.DailySummaryDebugIntervalMinutes > 0 {
			debugInterval = time.Duration(conf.DailySummaryDebugIntervalMinutes) * time.Minute
			debugWindow = time.Duration(conf.DailySummaryDebugWindowMinutes) * time.Minute
			if conf.DailySummaryDebugWindowMinutes == 0 {
				debugWindow = debugInterval
			}
			chatName := conf.DailySummaryDebugChatName
			if debugAllAuto {
				chatName = "auto_requirement_chats"
			}
			run, err := BuildRecurringAbeeDailyDebugRun(time.Now(), webhookEnvironment(svcCtx), chatName,
				strings.TrimSpace(conf.DailySummaryDebugRunID), debugInterval, debugWindow)
			if conf.DailySummaryEnabled || conf.DailySummaryCollectEnabled || err != nil {
				logx.Severef("[abee-daily-summary] recurring debug mode requires normal scheduling and passive collection off, test environment, one configured group, safe run id prefix, interval >= 5 minutes, and window <= interval")
				return
			}
			debugRun = &AbeeDailyDebugRun{Environment: run.Environment, ChatName: run.ChatName, RunID: strings.TrimSpace(conf.DailySummaryDebugRunID)}
		} else {
			start, startErr := time.Parse(time.RFC3339, strings.TrimSpace(conf.DailySummaryDebugWindowStart))
			end, endErr := time.Parse(time.RFC3339, strings.TrimSpace(conf.DailySummaryDebugWindowEnd))
			run := AbeeDailyDebugRun{Environment: webhookEnvironment(svcCtx), ChatName: conf.DailySummaryDebugChatName,
				RunID: conf.DailySummaryDebugRunID, WindowStart: start, WindowEnd: end}
			if debugAllAuto {
				run.ChatName = "auto_requirement_chats"
			}
			if conf.DailySummaryDebugIntervalMinutes < 0 || conf.DailySummaryDebugWindowMinutes != 0 || conf.DailySummaryEnabled || conf.DailySummaryCollectEnabled || startErr != nil || endErr != nil || ValidateAbeeDailyDebugRun(run) != nil {
				logx.Severef("[abee-daily-summary] debug mode requires normal scheduling and passive collection off, test environment, one configured group, run id, and valid RFC3339 window")
				return
			}
			if queuedDebug {
				var err error
				debugResumeOnly, err = abeeDailyDebugResumeMode(run.WindowEnd, deliveryClock, time.Now())
				if err != nil {
					logx.Severef("[abee-daily-summary] invalid one-shot delivery: %v", err)
					return
				}
				if debugResumeOnly {
					logx.Infof("[abee-daily-summary] recovering existing past-due debug run only: run_id=%s", run.RunID)
				}
			}
			debugRun = &run
		}
		if debugRun == nil {
			logx.Severef("[abee-daily-summary] debug worker configuration is invalid")
			return
		}
	} else if !conf.DailySummaryCollectEnabled {
		logx.Severef("[abee-daily-summary] disabled: LarkAbee.DailySummaryCollectEnabled must also be true")
		return
	}
	if svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-daily-summary] disabled: database and ready LarkAbee OpenAPI client are required")
		return
	}
	if svcCtx.AuthCenter == nil {
		logx.Severef("[abee-daily-summary] disabled: AuthCenter is required to issue creator sessions")
		return
	}
	if debugEnabled && conf.DailySummaryDebugChatName == "@abee-test" && strings.TrimSpace(conf.DailySummaryDebugCreatorUserKey) == "" {
		logx.Severef("[abee-daily-summary] debug creator user key is required for @abee-test")
		return
	}
	summaryClient, err := NewAbeeDailySummaryLimenClient(svcCtx.Config)
	if err != nil {
		logx.Severef("[abee-daily-summary] disabled because summary expert configuration is invalid: %v", err)
		return
	}
	var reviewer abeeDailySummaryAsker
	if strings.TrimSpace(svcCtx.Config.Limen.DailySummaryEditorExpertKey) != "" {
		client, editorErr := NewAbeeDailyEditorLimenClient(svcCtx.Config)
		if editorErr != nil {
			logx.Errorf("[abee-daily-summary] invalid editor configuration: %v", editorErr)
			return
		}
		reviewer = client
	}
	var verifyClient abeeDailyVerifyAsker
	if client, err := NewAbeeDailyVerifyLimenClient(svcCtx.Config); err != nil {
		logx.Errorf("[abee-daily-summary] author verification unavailable; references will remain unverified: %v", err)
	} else {
		verifyClient = client
	}
	resourceLookup, err := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{
		AppID: svcCtx.Config.LarkAbee.AppID, AppSecret: svcCtx.Config.LarkAbee.AppSecret,
		OpenBaseURL: svcCtx.Config.LarkAbee.OpenBaseURL,
	})
	if err != nil {
		logx.Severef("[abee-daily-summary] disabled because Lark resource reader configuration is invalid: %v", err)
		return
	}
	var resolver larkabee.UserIdentityResolver
	if svcCtx.UsersModel != nil {
		profiles, profileErr := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{
			AppID: svcCtx.Config.LarkAbee.AppID, AppSecret: svcCtx.Config.LarkAbee.AppSecret,
			OpenBaseURL: svcCtx.Config.LarkAbee.OpenBaseURL,
		})
		if profileErr == nil {
			resolver = larkabee.NewUserIdentityResolver(profiles, svcCtx.UsersModel)
		}
	}
	issuer := LarkSessionIssuer(svcCtx.AuthCenter, buildLarkAbeeRuntimeConfig(svcCtx.Config).SessionTTL)
	deliveryRepo := repo.NewAbeeDailyQueuedDeliveryRepository(svcCtx.DefaultDB, webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID), testChatID, conf.DailySummaryAutoChatMaxAgeMonths)
	if conf.DailySummaryAllChatsEnabled {
		if err := validateDailyFormalAllChats(webhookEnvironment(svcCtx), conf); err != nil {
			logx.Errorf("[abee-daily-summary] invalid formal all-chat mode: %v", err)
			return
		}
		deliveryRepo = repo.NewAbeeDailyAllChatsRequirementDeliveryRepository(svcCtx.DefaultDB, webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID), conf.DailySummaryAutoChatMaxAgeMonths)
	}
	if queuedDebug {
		deliveryRepo = repo.NewAbeeDailyQueuedDebugDeliveryRepository(svcCtx.DefaultDB, strings.TrimSpace(conf.AppID), strings.TrimSpace(conf.DailySummaryDebugRunID))
	}
	if recurringStatus {
		deliveryRepo = repo.NewAbeeDailyQueuedRecurringDebugDeliveryRepository(svcCtx.DefaultDB, conf.AppID, conf.DailySummaryDebugRunID, recurringStop)
	}
	jobsRepo := repo.NewAbeeDailySummaryJobRepositoryForChat(svcCtx.DefaultDB, webhookEnvironment(svcCtx), strings.TrimSpace(svcCtx.Config.LarkAbee.AppID), testChatID, conf.DailySummaryAutoChatMaxAgeMonths)
	var todoStatus *abeeDailyTodoStatusSupport
	if conf.DailySummaryTodoStatusEnabled {
		todoStatus = &abeeDailyTodoStatusSupport{
			checkConcurrency: conf.DailySummaryTaskCheckConcurrency,
			readMaxSeconds:   conf.DailySummaryTaskCheckMaxSeconds,
			candidates:       repo.NewAbeeTodoRepository(svcCtx.DefaultDB),
			getter:           svcCtx.LarkAbeeOpenAPIClient,
			snapshots:        repo.NewAbeeDailyTodoStatusSnapshotRepository(svcCtx.DefaultDB),
			debugRunID:       strings.TrimSpace(conf.TodoDebugRunID),
		}
	}
	processor := &abeeDailySummaryProcessor{
		preparationHealth: repo.NewAbeeDailyPreparationHealthRepository(svcCtx.DefaultDB, webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID), testChatID, conf.DailySummaryAutoChatMaxAgeMonths),
		objectLinkContext: svcCtx,
		environment:       webhookEnvironment(svcCtx), appID: strings.TrimSpace(svcCtx.Config.LarkAbee.AppID),
		jobs:                 jobsRepo,
		objectStatus:         newAbeeDailyObjectSupport(svcCtx, resolver),
		todoStatus:           todoStatus,
		threads:              repo.NewAbeeDailyThreadRepositoryForChat(svcCtx.DefaultDB, testChatID, conf.DailySummaryAutoChatMaxAgeMonths),
		intents:              repo.NewAbeeDailySendIntentRepository(svcCtx.DefaultDB),
		deliveries:           deliveryRepo,
		enrichmentMaxSeconds: conf.DailySummaryEnrichmentMaxSeconds,
		sourcePacer:          abeeDailySharedSourcePacer, sourceGate: abeeDailySharedSourceGate,
		bodySourceCheckCap: conf.DailySummarySourceCheckMaxSeconds, bodySourceLimit: dailyBodySourceLimit(conf.DailySummarySourceMaxMessages), history: svcCtx.LarkAbeeOpenAPIClient, resources: resourceLookup,
		sender: svcCtx.LarkAbeeOpenAPIClient, verifier: verifyClient, summary: summaryClient, reviewer: reviewer,
		resolver: resolver, issuer: issuer,
		debugCreatorUserKey: strings.TrimSpace(conf.DailySummaryDebugCreatorUserKey),
		debugRun:            debugRun, debugInterval: debugInterval, debugWindow: debugWindow,
		debugBuffer: abeeDailyQCBuffer(conf), debugCadenceStart: abeeDailyQCCadenceStart(conf), debugPreviousInterval: abeeDailyQCPreviousInterval(conf),
		formalTestChatID: testChatID,
		debugTestChatID:  debugChatID,
		manualRunPrefix:  manualRunPrefix,
		debugAllAuto:     debugAllAuto,
		debugAllChats:    conf.DailySummaryDebugAllChatsEnabled, debugAllChatsStart: abeeDailyAllChatsExpansionStart(conf),
		debugChatIDs:       append([]string(nil), conf.DailySummaryDebugChatIDs...),
		queuedDebug:        queuedDebug,
		debugResumeOnly:    debugResumeOnly,
		debugScheduleOnly:  recurringStatus,
		debugCampaignStart: recurringStart, debugCampaignEnd: recurringEnd, debugStopAt: recurringStop,
		formalConcurrency:    formalConcurrency,
		groupTimeout:         groupTimeout,
		deliveryClock:        deliveryClock,
		autoChatMaxAgeMonths: conf.DailySummaryAutoChatMaxAgeMonths,
	}
	if conf.DailySummaryDebugAllChatsEnabled {
		stores, err := newAbeeDailyAllRequirementDebugStores(svcCtx.DefaultDB, webhookEnvironment(svcCtx), conf)
		if err != nil {
			logx.Errorf("[abee-daily-summary] invalid all-requirement campaign: %v", err)
			return
		}
		processor.requirementDebug = stores
		processor.jobs, processor.threads, processor.deliveries = stores.Jobs, stores.Threads, stores.Delivery
		if processor.objectStatus != nil {
			processor.objectStatus.history = stores.ObjectState(conf.DailySummaryObjectDebugCampaignID)
		}
	}
	if debugEnabled {
		if recurringStatus {
			go func() { runCtx, stop := context.WithDeadline(ctx, recurringStop); defer stop(); processor.run(runCtx) }()
		} else {
			go processor.run(ctx)
		}
		return
	}
	// A single leader lease makes the configured concurrency global across API replicas.
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: abeeDailyLeaseNameForApp(webhookEnvironment(svcCtx), conf.AppID)}
	holder := newLarkAbeeHolderID()
	go runLarkAbeeWithLease(ctx, lease, holder, func(runCtx context.Context) error {
		processor.run(runCtx)
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func abeeDailyLeaseNameForApp(environment, appID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(environment) + "|" + strings.TrimSpace(appID)))
	return "lark-abee-daily-" + hex.EncodeToString(sum[:12])
}

func abeeDailyFormalConcurrency(configured int) (int, error) {
	if configured == 0 {
		return 1, nil
	}
	if configured < 1 || configured > 32 {
		return 0, fmt.Errorf("LarkAbee.DailySummaryConcurrency must be between 1 and 32")
	}
	return configured, nil
}

func abeeDailyQueuedDeliveryTime(job repo.AbeeDailySummaryJob, clock string, queuedDebug bool) (time.Time, bool, error) {
	if clock == "" || (job.RunKind != "daily" && !(job.RunKind == "debug" && queuedDebug)) {
		return time.Time{}, false, nil
	}
	due, err := abeeDailyDeliveryTime(job.WindowEnd, clock)
	if err != nil {
		return time.Time{}, false, err
	}
	if job.RunKind == "debug" && !due.After(job.WindowEnd) {
		return time.Time{}, false, fmt.Errorf("debug delivery time must follow its source window")
	}
	return due, true, nil
}

func abeeDailyFormalTestChatID(environment string, conf config.LarkAbeeConf) (string, error) {
	if environment == "staging" {
		if !conf.DailySummaryEnabled && !conf.DailySummaryCollectEnabled {
			return "", nil
		}
		if conf.DailySummaryTestAllAutoChatsEnabled {
			return "", fmt.Errorf("pre daily summary cannot target all auto-bound chats")
		}
		chatID := strings.TrimSpace(conf.DailySummaryTestChatID)
		if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= len("oc_") {
			return "", fmt.Errorf("pre daily summary requires LarkAbee.DailySummaryTestChatID")
		}
		return chatID, nil
	}
	if environment != "test" || (!conf.DailySummaryEnabled && !conf.DailySummaryCollectEnabled) || conf.DailySummaryDebugEnabled {
		return "", nil
	}
	chatID := strings.TrimSpace(conf.DailySummaryTestChatID)
	if conf.DailySummaryTestAllAutoChatsEnabled {
		if chatID != "" {
			return "", fmt.Errorf("test formal daily summary requires either one chat or all auto chats, not both")
		}
		return "", nil
	}
	if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= len("oc_") {
		return "", fmt.Errorf("test formal daily summary requires LarkAbee.DailySummaryTestChatID or DailySummaryTestAllAutoChatsEnabled")
	}
	return chatID, nil
}

func abeeDailyPreDebugChatID(environment string, conf config.LarkAbeeConf) (string, error) {
	if environment != "staging" || !conf.DailySummaryDebugEnabled {
		return "", nil
	}
	chatID := strings.TrimSpace(conf.DailySummaryTestChatID)
	if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= len("oc_") || strings.TrimSpace(conf.DailySummaryDebugChatName) == "" || conf.DailySummaryDebugChatName == "@abee-test" ||
		conf.DailySummaryDebugAllAutoChatsEnabled || conf.DailySummaryManualTriggerEnabled || conf.DailySummaryEnabled || conf.DailySummaryCollectEnabled {
		return "", fmt.Errorf("pre debug requires exactly one pinned chat with formal and manual scheduling off")
	}
	return chatID, nil
}

func (p *abeeDailySummaryProcessor) run(ctx context.Context) {
	if p.debugRun == nil {
		p.runFormal(ctx)
		return
	}
	if p.queuedDebug {
		for range p.formalConcurrency {
			go p.runDeliveryQueue(ctx)
		}
	}
	if p.debugScheduleOnly {
		go p.runRecurringThreadBackfill(ctx)
		for range p.formalConcurrency {
			go p.runRecurringPreparation(ctx)
		}
	}
	ticker := time.NewTicker(abeeDailyWorkerTick)
	defer ticker.Stop()
	for {
		p.tick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Thread preparation advances durable coverage independently of model claims.
// A new/old group cannot spend its business retry budget discovering history.
func (p *abeeDailySummaryProcessor) runRecurringThreadBackfill(ctx context.Context) {
	for ctx.Err() == nil {
		p.backfillEligibleChats(ctx, time.Now())
		if !sleepOrDone(ctx, abeeDailyWorkerTick) {
			return
		}
	}
}

// The scheduler keeps ticking even if processing hundreds of groups takes past
// 08:00. Already queued jobs remain claimable until completion.
func (p *abeeDailySummaryProcessor) runFormal(ctx context.Context) {
	p.expireOldChats(ctx)
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		runAbeeDailyFormalQueue(ctx, p.jobs, p.formalConcurrency, func(ctx context.Context, job repo.AbeeDailySummaryJob) {
			if job.RunKind != "daily" || (p.formalTestChatID != "" && job.ChatID != p.formalTestChatID) {
				logx.Errorf("[abee-daily-summary] rejected job outside formal scope: job_id=%s", job.ID)
				return
			}
			p.processClaimed(ctx, job)
		})
	}()
	for range p.formalConcurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			p.runDeliveryQueue(ctx)
		}()
	}
	ticker := time.NewTicker(abeeDailyWorkerTick)
	defer ticker.Stop()
	for ctx.Err() == nil {
		p.expireOldChats(ctx)
		if _, err := ScheduleAbeeDailySummaryJobs(ctx, p.jobs, p.environment, p.appID, time.Now()); err != nil {
			logx.Errorf("[abee-daily-summary] schedule failed: %v", err)
		}
		p.observePreparationDeadline(ctx, time.Now(), nil)
		p.backfillEligibleChats(ctx, time.Now())
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	workers.Wait()
}

func (p *abeeDailySummaryProcessor) expireOldChats(ctx context.Context) {
	if p.autoChatMaxAgeMonths == 0 {
		return
	}
	if err := p.jobs.CancelExpiredDailyJobs(ctx, p.environment, p.appID); err != nil {
		logx.Errorf("[abee-daily-summary] cancel expired auto chats failed: %v", err)
	}
}

// Window scheduling must not wait for model preparation. Claims remain ordered
// per chat in PostgreSQL and each worker owns at most one model call at a time.
func (p *abeeDailySummaryProcessor) runRecurringPreparation(ctx context.Context) {
	claimer, ok := p.jobs.(interface {
		ClaimRecurringDebugPrefix(context.Context, string, int, int) ([]repo.AbeeDailySummaryJob, error)
	})
	if !ok {
		logx.Errorf("[abee-daily-summary] recurring ordered claims unavailable")
		return
	}
	for ctx.Err() == nil && time.Now().Before(p.debugStopAt) {
		jobs, err := claimer.ClaimRecurringDebugPrefix(ctx, p.debugRun.RunID, 1, abeeDailyClaimLeaseSecond)
		if err != nil {
			if ctx.Err() == nil {
				logx.Errorf("[abee-daily-summary] recurring preparation claim failed: %v", err)
			}
		} else if len(jobs) != 0 {
			job := jobs[0]
			if p.recurringJobAllowed(job) {
				p.processClaimed(ctx, job)
			} else {
				logx.Errorf("[abee-daily-summary] rejected recurring job outside pinned campaign: job_id=%s", job.ID)
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (p *abeeDailySummaryProcessor) recurringJobAllowed(job repo.AbeeDailySummaryJob) bool {
	if job.Environment != p.environment || job.AppID != p.appID || job.RunKind != "debug" || job.WindowStart.Before(p.debugCampaignStart) || job.WindowEnd.After(p.debugCampaignEnd) {
		return false
	}
	if p.debugAllChats && !job.WindowStart.Before(p.debugAllChatsStart) {
		return true
	}
	for _, chat := range p.debugChatIDs {
		if job.ChatID == chat {
			return true
		}
	}
	return false
}

func (p *abeeDailySummaryProcessor) runDeliveryQueue(ctx context.Context) {
	for ctx.Err() == nil {
		delivered, err := p.deliverNext(ctx)
		if err != nil {
			if ctx.Err() == nil {
				logx.Errorf("[abee-daily-summary] deliver due card failed: %v", err)
			}
		} else if delivered {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// A dependency panic belongs to this delivery attempt, not the API process.
// The durable claim/intent decides whether it can be retried; never resend here.
func (p *abeeDailySummaryProcessor) deliverNext(ctx context.Context) (claimed bool, err error) {
	if p.deliveryGate != nil {
		select {
		case p.deliveryGate <- struct{}{}:
			defer func() { <-p.deliveryGate }()
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	err = isolateAbeeDailyAttempt(func() error {
		var callErr error
		claimed, callErr = p.deliverNextAttempt(ctx)
		return callErr
	})
	return claimed, err
}

func (p *abeeDailySummaryProcessor) deliverNextAttempt(ctx context.Context) (bool, error) {
	if p.todoStatus != nil {
		return p.deliverDailyDraft(ctx)
	}
	card, err := p.deliveries.Claim(ctx)
	if err != nil || card == nil {
		return false, err
	}
	messageID, err := p.sender.SendMessageWithUUID(ctx, card.ChatID, "chat_id", "interactive", card.Content, card.IntentID)
	if err != nil {
		return true, fmt.Errorf("queued Abee daily send is uncertain for job %s: %w", card.JobID, err)
	}
	// A confirmed remote receipt must survive cancellation of the send's
	// caller, just as in the draft path. This never repeats the HTTP send.
	receiptCtx, stopReceipt := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stopReceipt()
	if err := p.deliveries.MarkSent(receiptCtx, card.JobID, messageID); err != nil {
		return true, fmt.Errorf("record queued Abee daily send for job %s: %w", card.JobID, err)
	}
	return true, nil
}

// Claim exactly one job per worker, immediately before processing it. A mutex
// prevents simultaneous claims from selecting two windows of the same chat.
func runAbeeDailyFormalQueue(ctx context.Context, jobs repo.AbeeDailySummaryJobRepository, concurrency int, process func(context.Context, repo.AbeeDailySummaryJob)) {
	var claims sync.Mutex
	var workers sync.WaitGroup
	for range concurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for ctx.Err() == nil {
				claims.Lock()
				claimed, err := jobs.Claim(ctx, 1, abeeDailyClaimLeaseSecond)
				claims.Unlock()
				if err != nil {
					if ctx.Err() == nil {
						logx.Errorf("[abee-daily-summary] claim failed: %v", err)
					}
				} else if len(claimed) != 0 {
					process(ctx, claimed[0])
					continue
				}
				select {
				case <-ctx.Done():
				case <-time.After(abeeDailyWorkerTick):
				}
			}
		}()
	}
	workers.Wait()
}

func (p *abeeDailySummaryProcessor) tick(ctx context.Context, now time.Time) {
	if p != nil && !p.debugStopAt.IsZero() && !now.Before(p.debugStopAt) {
		return
	}
	if p == nil || p.jobs == nil || p.threads == nil || p.history == nil {
		return
	}
	if p.debugScheduleOnly {
		err := p.scheduleRecurringWindows(ctx, now, p.debugRun.RunID, p.debugRun.ChatName, func(run AbeeDailyDebugRun) error {
			_, err := EnqueueAbeeDailyAllAutoDebugJobs(ctx, p.history, p.threads, p.jobs, run, p.appID, p.recurringTargetChats(run.WindowStart)...)
			return err
		})
		if err != nil {
			logx.Errorf("[abee-daily-summary] recurring window enqueue failed: %v", err)
		}
		return
	}
	var jobs []repo.AbeeDailySummaryJob
	var err error
	debugClaimLimit := abeeDailyClaimLimit
	if p.formalConcurrency > 0 && p.formalConcurrency < debugClaimLimit {
		debugClaimLimit = p.formalConcurrency
	}
	if p.debugRun != nil {
		run := *p.debugRun
		if p.queuedDebug && now.Before(run.WindowEnd) {
			return
		}
		if p.manualRunPrefix != "" {
			claimer, ok := p.jobs.(interface {
				ClaimDebugPrefix(context.Context, string, int, int) ([]repo.AbeeDailySummaryJob, error)
			})
			if !ok {
				logx.Errorf("[abee-daily-summary] repository does not support manual debug claims")
				return
			}
			jobs, err = claimer.ClaimDebugPrefix(ctx, p.manualRunPrefix, debugClaimLimit, abeeDailyClaimLeaseSecond)
		} else if p.debugInterval > 0 {
			run, err = BuildRecurringAbeeDailyDebugRun(now, p.debugRun.Environment, p.debugRun.ChatName,
				p.debugRun.RunID, p.debugInterval, p.debugWindow)
			if err != nil {
				logx.Errorf("[abee-daily-summary] recurring debug window rejected: %v", err)
				return
			}
		}
		withinCampaign := p.debugCampaignStart.IsZero() || !run.WindowStart.Before(p.debugCampaignStart) && !run.WindowEnd.After(p.debugCampaignEnd) && now.Before(p.debugStopAt)
		if withinCampaign && !p.debugResumeOnly && p.manualRunPrefix == "" && p.lastDebugRunID != run.RunID {
			var created bool
			var enqueueErr error
			if p.debugAllAuto {
				var count int
				count, enqueueErr = EnqueueAbeeDailyAllAutoDebugJobs(ctx, p.history, p.threads, p.jobs, run, p.appID, p.recurringTargetChats(run.WindowStart)...)
				created = count > 0
			} else if p.debugTestChatID != "" {
				created, enqueueErr = EnqueueAbeeDailyDebugJob(ctx, p.history, p.jobs, run, p.appID, p.debugTestChatID)
			} else {
				created, enqueueErr = EnqueueAbeeDailyDebugJob(ctx, p.history, p.jobs, run, p.appID)
			}
			if enqueueErr != nil {
				logx.Errorf("[abee-daily-summary] debug job enqueue failed: run_id=%s err=%v", run.RunID, enqueueErr)
				return
			}
			p.lastDebugRunID = run.RunID
			logx.Infof("[abee-daily-summary] debug job enqueued: run_id=%s created=%t window_start=%s window_end=%s", run.RunID, created,
				run.WindowStart.Format(time.RFC3339), run.WindowEnd.Format(time.RFC3339))
		}
		if p.debugScheduleOnly {
			return
		}
		if p.debugResumeOnly {
			claimer, ok := p.jobs.(interface {
				ClaimDebugWindow(context.Context, repo.AbeeDailySummaryJob, []string, int, int) ([]repo.AbeeDailySummaryJob, error)
			})
			if !ok {
				logx.Errorf("[abee-daily-summary] exact debug recovery is unavailable")
				return
			}
			jobs, err = claimer.ClaimDebugWindow(ctx, repo.AbeeDailySummaryJob{Environment: p.environment, AppID: p.appID, RunKind: "debug", DebugRunID: run.RunID, WindowStart: run.WindowStart, WindowEnd: run.WindowEnd}, p.debugChatIDs, debugClaimLimit, abeeDailyClaimLeaseSecond)
		} else if p.manualRunPrefix != "" {
			// A manual run was claimed above; no timer-based job is enqueued.
		} else if p.debugInterval > 0 {
			claimer, ok := p.jobs.(interface {
				ClaimDebugPrefix(context.Context, string, int, int) ([]repo.AbeeDailySummaryJob, error)
			})
			if !ok {
				logx.Errorf("[abee-daily-summary] repository does not support recurring debug claims")
				return
			}
			if !p.debugStopAt.IsZero() {
				ordered, ok := p.jobs.(interface {
					ClaimRecurringDebugPrefix(context.Context, string, int, int) ([]repo.AbeeDailySummaryJob, error)
				})
				if !ok {
					logx.Errorf("[abee-daily-summary] recurring ordered claims unavailable")
					return
				}
				jobs, err = ordered.ClaimRecurringDebugPrefix(ctx, p.debugRun.RunID, debugClaimLimit, abeeDailyClaimLeaseSecond)
			} else {
				jobs, err = claimer.ClaimDebugPrefix(ctx, p.debugRun.RunID, debugClaimLimit, abeeDailyClaimLeaseSecond)
			}
		} else {
			claimer, ok := p.jobs.(interface {
				ClaimDebug(context.Context, string, int, int) ([]repo.AbeeDailySummaryJob, error)
			})
			if !ok {
				logx.Errorf("[abee-daily-summary] repository does not support isolated debug claims")
				return
			}
			jobs, err = claimer.ClaimDebug(ctx, run.RunID, debugClaimLimit, abeeDailyClaimLeaseSecond)
		}
	} else {
		if _, err := ScheduleAbeeDailySummaryJobs(ctx, p.jobs, p.environment, p.appID, now); err != nil {
			logx.Errorf("[abee-daily-summary] schedule failed: %v", err)
		}
		p.backfillEligibleChats(ctx, now)
		// A formal run claims one job only. Claiming a batch before serial processing
		// can let later jobs expire while an earlier group is still using the LLM.
		jobs, err = p.jobs.Claim(ctx, 1, abeeDailyClaimLeaseSecond)
	}
	if err != nil {
		logx.Errorf("[abee-daily-summary] claim failed: %v", err)
		return
	}
	eligible := make([]repo.AbeeDailySummaryJob, 0, len(jobs))
	for _, job := range jobs {
		if !p.debugCampaignStart.IsZero() && !p.recurringJobAllowed(job) {
			logx.Errorf("[abee-daily-summary] rejected recurring job outside pinned campaign: job_id=%s", job.ID)
			continue
		}
		if p.debugRun == nil && job.RunKind != "daily" {
			logx.Errorf("[abee-daily-summary] rejected non-daily job in formal mode: job_id=%s", job.ID)
			continue
		}
		if p.formalTestChatID != "" && (job.ChatID != p.formalTestChatID || job.RunKind != "daily") {
			logx.Errorf("[abee-daily-summary] rejected job outside formal test chat scope: job_id=%s", job.ID)
			continue
		}
		if p.debugTestChatID != "" && (job.ChatID != p.debugTestChatID || job.RunKind != "debug") {
			logx.Errorf("[abee-daily-summary] rejected job outside pre debug chat scope: job_id=%s", job.ID)
			continue
		}
		eligible = append(eligible, job)
	}
	if p.debugRun == nil {
		runAbeeDailyFormalBatch(ctx, eligible, p.processClaimed)
	} else {
		runAbeeDailyClaimedBatchLimited(ctx, eligible, debugClaimLimit, p.processClaimed)
	}
}

func runAbeeDailyFormalBatch(ctx context.Context, jobs []repo.AbeeDailySummaryJob, process func(context.Context, repo.AbeeDailySummaryJob)) {
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		process(ctx, job)
	}
}

// A batch is bounded by abeeDailyClaimLimit. Different chats can progress in
// parallel, while windows for the same chat retain chronological state order.
func runAbeeDailyClaimedBatch(ctx context.Context, jobs []repo.AbeeDailySummaryJob, process func(context.Context, repo.AbeeDailySummaryJob)) {
	runAbeeDailyClaimedBatchLimited(ctx, jobs, len(jobs), process)
}

func runAbeeDailyClaimedBatchLimited(ctx context.Context, jobs []repo.AbeeDailySummaryJob, concurrency int, process func(context.Context, repo.AbeeDailySummaryJob)) {
	if concurrency < 1 {
		return
	}
	byChat := make(map[string][]repo.AbeeDailySummaryJob)
	for _, job := range jobs {
		byChat[job.ChatID] = append(byChat[job.ChatID], job)
	}
	var workers sync.WaitGroup
	slots := make(chan struct{}, concurrency)
	for _, chatJobs := range byChat {
		sort.SliceStable(chatJobs, func(i, j int) bool {
			return chatJobs[i].WindowStart.Before(chatJobs[j].WindowStart)
		})
		workers.Add(1)
		go func() {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			for _, job := range chatJobs {
				if ctx.Err() != nil {
					return
				}
				process(ctx, job)
			}
		}()
	}
	workers.Wait()
}

func (p *abeeDailySummaryProcessor) backfillEligibleChats(ctx context.Context, now time.Time) {
	chatIDs, err := p.threads.EligibleAutoChats(ctx)
	if err != nil {
		logx.Errorf("[abee-daily-summary] list eligible chats for thread backfill failed: %v", err)
		return
	}
	if len(chatIDs) == 0 {
		return
	}
	chats, err := p.history.ListChats(ctx)
	if err != nil {
		logx.Errorf("[abee-daily-summary] list current bot chats failed: %v", err)
		return
	}
	members := make(map[string]bool, len(chats))
	for _, chat := range chats {
		members[chat.ChatID] = true
	}
	through, _ := PreviousAbeeDailyWindow(now)
	if p.debugScheduleOnly && p.debugInterval > 0 {
		through = now.Truncate(p.debugInterval).Add(-p.debugInterval)
		if !p.debugCampaignEnd.IsZero() && through.After(p.debugCampaignEnd) {
			through = p.debugCampaignEnd
		}
	}
	prepare := func(ctx context.Context, chatID string) {
		if p.debugScheduleOnly {
			defer func() {
				if recover() != nil {
					logx.Errorf("[abee-daily-summary] thread backfill reader failed: chat_id=%s", chatID)
				}
			}()
		}
		if ctx.Err() != nil {
			return
		}
		if !members[chatID] {
			if p.jobs == nil {
				return
			}
			if err := p.jobs.CancelPendingDailyJobsForChat(ctx, p.environment, p.appID, chatID); err != nil {
				logx.Errorf("[abee-daily-summary] cancel jobs for removed chat failed: %v", err)
			}
			return
		}
		ready, err := p.threads.CoverageReady(ctx, p.environment, p.appID, chatID, through)
		if err != nil {
			logx.Errorf("[abee-daily-summary] inspect thread coverage failed: %v", err)
			return
		}
		if ready {
			return
		}
		backfillJob := repo.AbeeDailySummaryJob{Environment: p.environment, AppID: p.appID, ChatID: chatID, WindowStart: through}
		_, err = BackfillAbeeDailyThreads(ctx, p.history, p.threads, backfillJob, abeeDailyBackfillWindows)
		if err != nil && !errors.Is(err, ErrAbeeBackfillBudgetExceeded) && !errors.Is(err, ErrAbeeBackfillBeforeEligibleDay) {
			logx.Errorf("[abee-daily-summary] thread backfill failed: chat_id=%s: %v", chatID, err)
		}
	}
	if !p.debugScheduleOnly {
		for _, chatID := range chatIDs {
			prepare(ctx, chatID)
		}
		return
	}
	// Dedicated preparation workers never occupy model generation slots. Each
	// complete page/day commits coverage, while a failed page leaves it untouched.
	concurrency := p.formalConcurrency
	if concurrency < 1 || concurrency > 32 {
		concurrency = 1
	}
	queue := make(chan string, len(chatIDs))
	for _, chatID := range chatIDs {
		queue <- chatID
	}
	close(queue)
	var workers sync.WaitGroup
	for n := 0; n < concurrency && n < len(chatIDs); n++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for chatID := range queue {
				if ctx.Err() != nil {
					return
				}
				groupCtx, stop := context.WithTimeout(ctx, abeeDailyWorkerTick)
				prepare(groupCtx, chatID)
				stop()
			}
		}()
	}
	workers.Wait()
}

func (p *abeeDailySummaryProcessor) processClaimed(ctx context.Context, job repo.AbeeDailySummaryJob) {
	// This also contains a failure while persisting the attempt result. In that
	// case the existing durable lease expires; never pretend the write succeeded.
	if err := isolateAbeeDailyAttempt(func() error {
		p.processClaimedWithHeartbeat(ctx, job, abeeDailyHeartbeatEvery)
		return nil
	}); err != nil {
		logx.Errorf("[abee-daily-summary] attempt boundary failed; durable claim requires recovery: job_id=%s", job.ID)
	}
}

func (p *abeeDailySummaryProcessor) processClaimedWithHeartbeat(ctx context.Context, job repo.AbeeDailySummaryJob, heartbeatEvery time.Duration) {
	started := time.Now()
	defer func() {
		logx.Infof("[abee-daily-summary] processing attempt finished: job_id=%s chat_id=%s attempt=%d elapsed_ms=%d",
			job.ID, job.ChatID, job.AttemptCount, time.Since(started).Milliseconds())
	}()
	budget := p.groupTimeout
	if budget <= 0 {
		budget = 10 * time.Minute
	}
	// Collection cadence determines evidence windows, not the time needed to
	// process them. Preparation/editing retains the configured limit. Only a
	// persisted, revalidated checkpoint may start one independent audit stage;
	// the parent lease/cancellation and a two-stage upper bound still apply.
	totalBudget := budget
	checkpointCapable := abeeDailyEditorCheckpointStore(p.jobs) != nil && p.reviewer != nil
	if checkpointCapable {
		totalBudget = 2 * budget
	}
	workCtx, cancel := context.WithTimeout(ctx, totalBudget)
	defer cancel()
	heartbeatDone := make(chan struct{})
	leaseLost := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(heartbeatEvery)
		defer ticker.Stop()
		for {
			select {
			case <-workCtx.Done():
				return
			case <-ticker.C:
				var ok bool
				err := isolateAbeeDailyAttempt(func() error {
					var renewErr error
					ok, renewErr = p.jobs.ExtendLease(workCtx, job, abeeDailyClaimLeaseSecond)
					return renewErr
				})
				if err != nil || !ok {
					// A cancelled renewal does not prove ownership was lost. Let
					// the caller persist timeout/shutdown through the fenced store.
					if workCtx.Err() != nil {
						return
					}
					logx.Errorf("[abee-daily-summary] claim lease lost: job_id=%s", job.ID)
					close(leaseLost)
					cancel()
					return
				}
			}
		}
	}()
	attemptCtx := workCtx
	stopPreparation := func() {}
	if checkpointCapable {
		attemptCtx, stopPreparation = context.WithTimeout(workCtx, budget)
		attemptCtx = context.WithValue(attemptCtx, abeeDailyStageKey{}, abeeDailyStageParent{parent: workCtx, budget: budget})
	}
	err := isolateAbeeDailyAttempt(func() error { return p.processOne(attemptCtx, job) })
	stopPreparation()
	cancel()
	<-heartbeatDone
	select {
	case <-leaseLost:
		return
	default:
	}
	if ctx.Err() != nil {
		releaseCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		if releaseErr := releaseInterruptedDailyClaim(releaseCtx, p.jobs, job); releaseErr != nil {
			logx.Errorf("[abee-daily-summary] interrupted claim release failed: job_id=%s err=%v", job.ID, releaseErr)
		}
		return
	}
	if err == nil {
		if job.RunKind == "debug" {
			logx.Infof("[abee-daily-summary] debug job processed: run_id=%s job_id=%s", job.DebugRunID, job.ID)
		}
		return
	}
	if errors.Is(err, ErrAbeeNotInChat) {
		_, finishErr := p.jobs.Finish(ctx, job, "CANCELLED", time.Now(), "BOT_NOT_IN_CHAT")
		if finishErr != nil {
			logx.Errorf("[abee-daily-summary] cancel removed-chat job failed: job_id=%s err=%v", job.ID, finishErr)
		}
		return
	}
	availableAt := time.Now().Add(abeeDailyRetryDelay(job.AttemptCount))
	_, finishErr := p.jobs.Finish(ctx, job, "RETRYABLE", availableAt, "PROCESSING_ERROR")
	if finishErr != nil {
		logx.Errorf("[abee-daily-summary] record retry failed: job_id=%s err=%v", job.ID, finishErr)
	}
	logx.Errorf("[abee-daily-summary] job processing failed: run_id=%s job_id=%s err=%v", job.DebugRunID, job.ID, err)
}

func abeeDailyRetryDelay(attempt int) time.Duration {
	switch attempt {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	default:
		return 30 * time.Minute
	}
}

func (p *abeeDailySummaryProcessor) processOne(ctx context.Context, job repo.AbeeDailySummaryJob) error {
	if job.GroupScope == "unbound" {
		return p.processOrdinaryOne(ctx, job)
	}
	if p.debugTestChatID != "" && (job.ChatID != p.debugTestChatID || job.RunKind != "debug") {
		return fmt.Errorf("pre debug job is outside pinned chat scope")
	}
	if job.RunKind == "debug" && p.debugRun != nil {
		chats, err := p.history.ListChats(ctx)
		if err != nil {
			return fmt.Errorf("confirm Abee debug target: %w", err)
		}
		if p.debugAllAuto {
			joined := false
			for _, chat := range chats {
				if chat.ChatID == job.ChatID {
					joined = true
					break
				}
			}
			if !joined {
				return fmt.Errorf("Abee debug job group is no longer joined")
			}
			if _, _, err := p.jobs.CreatorForChat(ctx, job.ChatID); err != nil {
				return fmt.Errorf("Abee debug job group is no longer auto-bound: %w", err)
			}
		} else {
			chat, err := ResolveAbeeDailyDebugChat(chats, p.debugRun.ChatName)
			if err != nil {
				return err
			}
			if chat.ChatID != job.ChatID {
				return fmt.Errorf("Abee debug job does not match the configured group")
			}
		}
	}
	if ok, err := p.jobs.SetPhase(ctx, job, "COLLECTING"); err != nil || !ok {
		if err != nil {
			return err
		}
		return fmt.Errorf("Abee daily claim expired before collection")
	}
	var collection AbeeDailyCollection
	var err error
	// Both short and natural-day windows need the same durable topic coverage.
	if p.threads == nil {
		return fmt.Errorf("Abee daily thread index is unavailable")
	}
	ready, err := p.threads.CoverageReady(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart)
	if err != nil {
		return err
	}
	if !ready {
		if _, err = BackfillAbeeDailyThreads(ctx, p.history, p.threads, job, abeeDailyBackfillWindows); err != nil {
			return err
		}
	}
	collection, err = p.regenerationCollection(ctx, job, func() (AbeeDailyCollection, error) {
		return CollectAbeeDailyJobMessages(ctx, p.history, p.threads, job)
	})
	if err != nil {
		return err
	}
	collection.Messages = excludeAbeeDailyUnsupportedMessages(ExcludeAbeeDailySelfMessages(collection.Messages, p.appID))
	collection.ContextMessages = excludeAbeeDailyUnsupportedMessages(collection.ContextMessages)
	allEvidence := append(append([]larkopenapi.ChatMessage(nil), collection.Messages...), collection.ContextMessages...)
	displayNames := ResolveAbeeDailyDisplayNames(ctx, append(allEvidence, collection.RecentContextMessages...), p.resolver)
	attachments, warnings := CollectAbeeDailyAttachments(ctx, p.resources, allEvidence)
	warnings = append(warnings, collection.Warnings...)
	previousJSON, err := p.jobs.LatestPublishedItems(ctx, job)
	if err != nil {
		return err
	}
	var previous []AbeeDailySummaryItem
	if err := json.Unmarshal(previousJSON, &previous); err != nil || previous == nil {
		return fmt.Errorf("decode prior Abee daily item state")
	}
	var todoChange abeeDailyTodoStatusChange
	if p.todoStatus != nil && !p.twoPhaseDaily(job) {
		todoChange, err = p.todoStatus.prepare(ctx, job)
		if err != nil {
			return fmt.Errorf("collect Abee daily TODO status: %w", err)
		}
	}
	if len(collection.Messages) == 0 && len(collection.RecalledMessageIDs) == 0 && len(warnings) == 0 {
		prepared, err := PrepareAbeeDailyPublication(job.LocalDate.Format("2006-01-02"), job.ChatID, previousJSON, AbeeDailySummaryResult{SchemaVersion: "2", Outcome: "no_change", Items: []AbeeDailySummaryItem{}})
		if err != nil {
			return err
		}
		if p.twoPhaseDaily(job) {
			return p.stageDailyDraft(ctx, job, prepared, repo.AbeeDailyNoMessages)
		}
		if len(todoChange.changed) > 0 {
			logx.Infof("[abee-daily-summary] zero-message TODO status changes: run_id=%s job_id=%s chat_id=%s item_count=%d", job.DebugRunID, job.ID, job.ChatID, len(todoChange.changed))
			prepared.Outcome = "changes"
			prepared.CardContent, err = appendAbeeDailyTodoStatusCard(nil, job.LocalDate, job.ChatID, todoChange.changed)
			if err != nil {
				return err
			}
			return p.publishPrepared(ctx, job, prepared, todoChange)
		}
		if p.todoStatus != nil {
			if err := p.todoStatus.stage(ctx, job, todoChange); err != nil {
				return err
			}
		}
		logx.Infof("[abee-daily-summary] input outcome: run_id=%s job_id=%s chat_id=%s outcome=NO_CHANGE message_count=0 thread_count=%d recalled_count=0 attachment_count=0 warning_count=0",
			job.DebugRunID, job.ID, job.ChatID, len(collection.ThreadIDs))
		return p.finishNoChange(ctx, job, prepared.StateSnapshot, repo.AbeeDailyNoMessages)
	}
	input := AbeeDailySummaryInput{
		lastProcessingAttempt: job.LastProcessingAttempt(),
		correctionMessages:    collection.Corrections,
		Environment:           job.Environment, ChatID: job.ChatID, LocalDate: job.LocalDate.Format("2006-01-02"),
		WindowStart: job.WindowStart, WindowEnd: job.WindowEnd, Messages: collection.Messages,
		ContextMessages:       collection.ContextMessages,
		RecentContextMessages: collection.RecentContextMessages,
		ForwardSourceNames:    abeeDailyForwardSourceNames(ctx, p.history, job.ChatID, collection.ContextMessages),
		UserDisplayNames:      displayNames,
		RecalledMessageIDs:    collection.RecalledMessageIDs, PreviousItems: previous,
		InputWarnings: warnings, Attachments: attachments,
	}
	if p.objectLinkContext != nil && p.objectLinkContext.DefaultDB != nil {
		input.GroupScope, err = repo.AbeeGroupScopeForChat(ctx, p.objectLinkContext.DefaultDB, job.ChatID)
		if err != nil {
			return fmt.Errorf("resolve Abee daily group scope: %w", err)
		}
		if input.GroupScope == "auto_requirement" || p.requirementDebug != nil {
			bindings, lookupErr := repo.AbeeAutoRequirementsForChat(ctx, p.objectLinkContext.DefaultDB, job.ChatID)
			if p.requirementDebug != nil {
				bindings, input.GroupScope, lookupErr = p.requirementDebug.RequirementsForChat(ctx, job.ChatID)
			}
			if lookupErr != nil {
				return fmt.Errorf("resolve Abee daily group requirement: %w", lookupErr)
			}
			if len(bindings) == 1 {
				binding := bindings[0]
				linkCfg := abeeDailyObjectLinkConfig(p.objectLinkContext.Config)
				input.GroupRequirement = &AbeeDailyGroupRequirement{
					ID: binding.ID, No: binding.No, Title: binding.Title,
					URL: larknotify.ActivityObjectURL(&linkCfg, larknotify.ActivityObjectLink{ObjectType: "requirement", ObjectID: binding.ID, SpaceID: binding.SpaceID}),
				}
			}
		}
	}
	input.verifiedObjectURL = abeeDailyObjectURLResolver(p.objectLinkContext)
	if p.objectLinkContext != nil {
		input.trustedObjectOrigin = p.objectLinkContext.Config.LarkAbee.BoardBaseURL
		input.sourceAppLinkHost = p.objectLinkContext.Config.LarkAbee.TodoTaskAppLinkHost
	}
	input = sanitizeAbeeDailyInputForJob(input, job.ID)
	if len(input.Messages) > 0 || len(input.RecalledMessageIDs) > 0 {
		if p.issuer == nil {
			return fmt.Errorf("Abee daily summary creator session issuer is unavailable")
		}
		var userID, userKey string
		if job.RunKind == "debug" && (p.debugRun == nil || p.debugRun.ChatName == "@abee-test") {
			userID, userKey, err = p.jobs.UserForKey(ctx, p.debugCreatorUserKey)
		} else {
			userID, userKey, err = p.jobs.CreatorForChat(ctx, job.ChatID)
		}
		if err != nil {
			return fmt.Errorf("resolve Abee daily chat creator: %w", err)
		}
		input.CallerSessionToken, err = p.issuer.IssueSession(ctx, larkabee.UserIdentity{UserID: userID, UserKey: userKey})
		if err != nil {
			return fmt.Errorf("issue Abee daily creator session: %w", err)
		}
		if strings.TrimSpace(input.CallerSessionToken) == "" {
			return fmt.Errorf("issue Abee daily creator session: empty token")
		}
		input.CallerUserID = userID
	}
	turn := larkabee.NewTurnContext("", job.ChatID)
	if p.objectLinkContext != nil && input.CallerUserID != "" {
		if p.objectLinkContext.Redis == nil {
			return fmt.Errorf("daily history task scope requires Redis")
		}
		cleanup, scopeErr := registerDailyReadScope(ctx, p.objectLinkContext.Redis, turn.TurnID,
			abeeDailyReadScope{UserID: input.CallerUserID, Environment: job.Environment, AppID: job.AppID, ChatID: job.ChatID, Before: job.WindowStart},
			buildLarkAbeeRuntimeConfig(p.objectLinkContext.Config).SessionTTL)
		if scopeErr != nil {
			return scopeErr
		}
		defer cleanup()
	}
	summaryCtx := larkabee.WithTurnContext(ctx, turn)
	logx.Infof("[abee-daily-summary] input prepared: run_id=%s job_id=%s chat_id=%s trace_id=%s message_count=%d thread_count=%d recalled_count=%d attachment_count=%d warning_count=%d",
		job.DebugRunID, job.ID, job.ChatID, turn.TurnID, len(collection.Messages), len(collection.ThreadIDs), len(collection.RecalledMessageIDs), len(attachments), len(warnings))
	input.reviewer = p.reviewer
	input.enrichmentMaxSeconds, input.jobID = p.enrichmentMaxSeconds, job.ID
	p.bindEditorCheckpoint(&input, job)
	agentStarted := time.Now()
	if len(input.Messages) > 0 {
		input.DiscoveredReferences, err = DiscoverAbeeDailyReferences(summaryCtx, p.summary, input)
		if err != nil {
			if summaryCtx.Err() != nil {
				return summaryCtx.Err()
			}
			input.DiscoveredReferences = nil
			input.InputWarnings = append(input.InputWarnings, "本轮自然语言业务对象识别未完成；未附核实结果的提及只能作为群内说法，不能声称已核实或查无记录。")
			logx.Errorf("[abee-daily-summary] discovery unavailable: run_id=%s trace_id=%s error_type=%T", job.DebugRunID, turn.TurnID, err)
		}
		logx.Infof("[abee-daily-summary] discovery: run_id=%s job_id=%s trace_id=%s reference_count=%d",
			job.DebugRunID, job.ID, turn.TurnID, len(input.DiscoveredReferences))
	}

	result, err := generateAbeeDailyDraft(summaryCtx, p.verifier, p.summary, p.resolver, p.issuer, input, func(phase string) error {
		ok, err := p.jobs.SetPhase(ctx, job, phase)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("Abee daily job claim expired while changing phase")
		}
		return nil
	}, func(d AbeeDailyVerifyDiagnostics) {
		logx.Infof("[abee-daily-summary] verification: run_id=%s job_id=%s trace_id=%s authors=%d references=%d verified=%d linked=%d denied=%d not_found=%d ambiguous=%d unavailable=%d identity_errors=%d session_errors=%d limen_errors=%d parse_errors=%d tool_errors=%d",
			job.DebugRunID, job.ID, turn.TurnID, d.Authors, d.References, d.Verified, d.Linked, d.Denied, d.NotFound, d.Ambiguous, d.Unavailable, d.IdentityErrors, d.SessionErrors, d.LimenErrors, d.ParseErrors, d.ToolErrors)
	})
	if err != nil {
		logx.Errorf("[abee-daily-summary] summary request failed: run_id=%s job_id=%s chat_id=%s trace_id=%s agent_elapsed_ms=%d error_type=%T failure=%s", job.DebugRunID, job.ID, job.ChatID, turn.TurnID, time.Since(agentStarted).Milliseconds(), err, larkabee.FailureSummary(err))
		return err
	}
	ctx = abeeDailyPublicationContext(ctx, result)
	logx.Infof("[abee-daily-summary] summary result: run_id=%s job_id=%s chat_id=%s trace_id=%s outcome=%s item_count=%d warning_count=%d agent_elapsed_ms=%d",
		job.DebugRunID, job.ID, job.ChatID, turn.TurnID, result.Outcome, len(result.Items), len(result.InputWarnings), time.Since(agentStarted).Milliseconds())
	if result.Outcome == "incomplete" {
		ok, err := p.jobs.Finish(ctx, job, "INCOMPLETE", time.Now().Add(abeeDailyRetryDelay(job.AttemptCount)), "INPUT_INCOMPLETE")
		if err == nil && !ok {
			return fmt.Errorf("Abee daily incomplete job claim expired")
		}
		return err
	}
	prepared, err := PrepareAbeeDailyPublication(job.LocalDate.Format("2006-01-02"), job.ChatID, previousJSON, result, displayNames)
	if err != nil {
		return err
	}
	prepared.GenerationEvidence, err = json.Marshal(collection)
	if err != nil {
		return err
	}
	prepared.BodySources, prepared.BodySourcesComplete = freezeDailyBodySources(append(append(append([]larkopenapi.ChatMessage(nil), allEvidence...), collection.RecentContextMessages...), collection.Corrections...), p.bodySourceLimit)
	if prepared.Outcome == "no_change" && len(todoChange.changed) == 0 {
		reason := repo.AbeeDailyNoVisibleChange
		if result.Outcome == "no_change" {
			reason = repo.AbeeDailyAgentSkipped
		}
		if p.twoPhaseDaily(job) {
			return p.stageDailyDraft(ctx, job, prepared, reason)
		}
		if p.todoStatus != nil {
			if err := p.todoStatus.stage(ctx, job, todoChange); err != nil {
				return err
			}
		}
		return p.finishNoChange(ctx, job, prepared.StateSnapshot, reason)
	}
	if len(todoChange.changed) > 0 {
		prepared.CardContent, err = appendAbeeDailyTodoStatusCard(prepared.CardContent, job.LocalDate, job.ChatID, todoChange.changed)
		if err != nil {
			return err
		}
		prepared.Outcome = "changes"
	}
	return p.publishPrepared(ctx, job, prepared, todoChange)
}

func (p *abeeDailySummaryProcessor) publishPrepared(ctx context.Context, job repo.AbeeDailySummaryJob,
	prepared AbeeDailyPreparedPublication, todoChange abeeDailyTodoStatusChange,
) error {
	if p.twoPhaseDaily(job) {
		return p.stageDailyDraft(ctx, job, prepared, "")
	}
	var err error
	prepared.CardContent, err = labelAbeeDailyWindowCard(prepared.CardContent, job.WindowStart, job.WindowEnd)
	if err != nil {
		return err
	}
	if p.todoStatus != nil {
		if err := p.todoStatus.stage(ctx, job, todoChange); err != nil {
			return err
		}
	}
	deliverAt, queued, err := abeeDailyQueuedDeliveryTime(job, p.deliveryClock, p.queuedDebug)
	if err != nil {
		return err
	}
	if queued {
		if p.deliveries == nil {
			return fmt.Errorf("Abee daily queued delivery repository is unavailable")
		}
		return p.deliveries.Stage(ctx, job, string(prepared.CardContent), prepared.StateSnapshot, deliverAt)
	}
	if ok, err := p.jobs.SetPhase(ctx, job, "SENDING"); err != nil || !ok {
		if err != nil {
			return err
		}
		return fmt.Errorf("Abee daily claim expired before sending")
	}
	intent, err := p.intents.Prepare(ctx, repo.AbeeDailySendIntent{
		JobID: job.ID, ChatID: job.ChatID, IntentID: job.ID,
		Content: string(prepared.CardContent),
	})
	if err != nil {
		return err
	}
	switch intent.Status {
	case "SENT", "SEND_UNKNOWN":
		_, finishErr := p.jobs.Finish(ctx, job, "SEND_UNKNOWN", time.Now(), "SEND_RECONCILIATION_REQUIRED")
		return finishErr
	case "PREPARED":
	default:
		return fmt.Errorf("unexpected Abee send intent state")
	}
	if err := p.intents.MarkUnknown(ctx, job.ID); err != nil {
		return err
	}
	messageID, sendErr := p.sender.SendMessageWithUUID(ctx, job.ChatID, "chat_id", "interactive", string(prepared.CardContent), intent.IntentID)
	if sendErr != nil {
		_, finishErr := p.jobs.Finish(ctx, job, "SEND_UNKNOWN", time.Now(), "LARK_SEND_UNKNOWN")
		if finishErr != nil {
			return finishErr
		}
		return nil
	}
	if job.RunKind == "debug" {
		debugSender, ok := p.jobs.(interface {
			MarkDebugSentWithSnapshot(context.Context, repo.AbeeDailySummaryJob, string, []byte) error
		})
		if !ok {
			return fmt.Errorf("repository does not support isolated debug send completion")
		}
		if err := debugSender.MarkDebugSentWithSnapshot(ctx, job, messageID, prepared.StateSnapshot); err != nil {
			return err
		}
	} else if err := p.jobs.MarkSentWithSnapshot(ctx, job, messageID, prepared.StateSnapshot); err != nil {
		return err
	}
	return nil
}

func (p *abeeDailySummaryProcessor) finishNoChange(ctx context.Context, job repo.AbeeDailySummaryJob, snapshot []byte, reason string) error {
	if job.RunKind == "debug" {
		debugFinisher, ok := p.jobs.(interface {
			FinishDebugNoChangeWithSnapshot(context.Context, repo.AbeeDailySummaryJob, []byte, string) (bool, error)
		})
		if !ok {
			return fmt.Errorf("repository does not support isolated debug completion")
		}
		finished, err := debugFinisher.FinishDebugNoChangeWithSnapshot(ctx, job, snapshot, reason)
		if err != nil {
			return err
		}
		if !finished {
			return fmt.Errorf("Abee debug no-change job claim expired")
		}
		return nil
	}
	ok, err := p.jobs.FinishNoChangeWithSnapshot(ctx, job, snapshot, reason)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("Abee daily quiet job claim expired")
	}
	return nil
}

// A whole generation/review attempt is bounded independently of individual HTTP calls.
func abeeDailyGroupTimeout(seconds int) (time.Duration, error) {
	if seconds == 0 {
		return 10 * time.Minute, nil
	}
	if seconds < 1 || seconds > 3600 {
		return 0, fmt.Errorf("DailySummaryGroupTimeoutSeconds must be 1..3600 or zero for default")
	}
	return time.Duration(seconds) * time.Second, nil
}
