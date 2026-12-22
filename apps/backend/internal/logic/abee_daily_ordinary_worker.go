package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type ordinaryDailyProcessingStore interface {
	ordinaryDailyCollectionIndex
	LatestPublishedOrdinaryItems(context.Context, repo.AbeeDailySummaryJob) ([]byte, error)
	OrdinaryDailyPublicationQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error)
}

func validOrdinaryDailyRun(job repo.AbeeDailySummaryJob) bool {
	return job.RunKind == "daily" && job.DebugRunID == "" || job.Environment == "test" && job.RunKind == "debug" && strings.TrimSpace(job.DebugRunID) != ""
}

// Publication is independently authorized; the older prefill flag never sends.
// Formal discovery is explicit and never inherits a test campaign.
func validateAbeeOrdinaryPublicationConfig(environment string, c config.LarkAbeeConf) (map[string]bool, error) {
	if !c.DailySummaryOrdinaryEnabled || !c.DailySummaryTodoStatusEnabled || strings.TrimSpace(c.AppID) == "" || (environment != "test" && environment != "staging" && environment != "prod") {
		return nil, fmt.Errorf("ordinary publication requires enabled status checks, exact app/environment and 1..16 pinned chats")
	}
	if c.DailySummaryAllChatsEnabled {
		if err := validateDailyFormalAllChats(environment, c); err != nil {
			return nil, err
		}
		return map[string]bool{}, nil
	}
	if len(c.DailySummaryOrdinaryTestChatIDs) == 0 || len(c.DailySummaryOrdinaryTestChatIDs) > 16 {
		return nil, fmt.Errorf("ordinary pinned publication requires 1..16 chats")
	}
	if c.DailySummaryDebugAllChatsEnabled {
		if _, _, _, err := validateAbeeDailyRecurringStatus(environment, c); err != nil {
			return nil, err
		}
	}
	if _, err := abeeDailyDeliveryTime(time.Now(), c.DailySummarySendTime); err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, id := range c.DailySummaryOrdinaryTestChatIDs {
		if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || strings.TrimSpace(id) != id || allowed[id] {
			return nil, fmt.Errorf("invalid ordinary publication allowlist")
		}
		allowed[id] = true
	}
	if !c.DailySummaryDebugEnabled && (!c.DailySummaryEnabled || !c.DailySummaryCollectEnabled) {
		return nil, fmt.Errorf("ordinary formal publication requires scheduling and collection enabled")
	}
	if c.DailySummaryDebugEnabled && c.DailySummaryDebugIntervalMinutes > 0 {
		if _, _, _, err := validateAbeeDailyRecurringStatus(environment, c); err != nil {
			return nil, err
		}
		return allowed, nil
	}
	if c.DailySummaryDebugEnabled {
		start, e1 := time.Parse(time.RFC3339, c.DailySummaryDebugWindowStart)
		end, e2 := time.Parse(time.RFC3339, c.DailySummaryDebugWindowEnd)
		due, e3 := abeeDailyDeliveryTime(end, c.DailySummarySendTime)
		if environment != "test" || c.DailySummaryEnabled || c.DailySummaryCollectEnabled || c.DailySummaryManualTriggerEnabled || c.DailySummaryDebugIntervalMinutes != 0 || c.DailySummaryDebugWindowMinutes != 0 || c.DailySummaryDebugRunID == "" || c.DailySummaryDebugRunID != c.TodoDebugRunID || e1 != nil || e2 != nil || e3 != nil || !start.Before(end) || end.Sub(start) > 24*time.Hour || !due.After(end) {
			return nil, fmt.Errorf("ordinary debug requires one isolated test campaign of at most 24 hours, window before send, matching TODO run and formal scheduling off")
		}
		if c.DailySummaryDebugAllAutoChatsEnabled != (len(c.DailySummaryDebugChatIDs) > 0) || len(c.DailySummaryDebugChatIDs) > 16 {
			return nil, fmt.Errorf("parallel auto debug requires an explicit bounded auto chat allowlist")
		}
		seen := map[string]bool{}
		for _, id := range c.DailySummaryDebugChatIDs {
			if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || strings.TrimSpace(id) != id || allowed[id] || seen[id] {
				return nil, fmt.Errorf("ordinary and auto debug chat scopes must be explicit and disjoint")
			}
			seen[id] = true
		}
	}
	return allowed, nil
}

func (p *abeeDailySummaryProcessor) processOrdinaryOne(ctx context.Context, job repo.AbeeDailySummaryJob) error {
	if p.ordinary == nil || p.ordinaryAskerForJob == nil || p.todoStatus == nil || !validOrdinaryDailyRun(job) || job.Environment != p.environment || job.AppID != p.appID || p.formalTestChatID != "" && job.ChatID != p.formalTestChatID {
		return fmt.Errorf("ordinary daily processor requires exact scope, independent expert and two-phase delivery")
	}
	if p.debugScheduleOnly && (job.WindowStart.Before(p.debugCampaignStart) || job.WindowEnd.After(p.debugCampaignEnd)) {
		return fmt.Errorf("ordinary recurring job is outside its configured campaign")
	}
	if ok, err := p.jobs.SetPhase(ctx, job, "COLLECTING"); err != nil || !ok {
		return fmt.Errorf("ordinary collection claim unavailable: %v", err)
	}
	collection, err := p.regenerationCollection(ctx, job, func() (AbeeDailyCollection, error) {
		return CollectAbeeOrdinaryDailyJobMessages(ctx, p.history, p.ordinary, job, p.ordinaryMaxAge)
	})
	if err != nil {
		return err
	}
	// Match the auto-bound path: unsupported standalone media does not
	// invalidate other readable discussion or supply unverified transcripts.
	collection.Messages = excludeAbeeDailyUnsupportedMessages(ExcludeAbeeDailySelfMessages(collection.Messages, p.appID))
	collection.ContextMessages = excludeAbeeDailyUnsupportedMessages(collection.ContextMessages)
	all := append(append([]larkopenapi.ChatMessage(nil), collection.Messages...), collection.ContextMessages...)
	names := ResolveAbeeDailyDisplayNames(ctx, append(all, collection.RecentContextMessages...), p.resolver)
	attachments, warnings := CollectAbeeDailyAttachments(ctx, p.resources, all)
	warnings = append(warnings, collection.Warnings...)
	previousJSON, err := p.ordinary.LatestPublishedOrdinaryItems(ctx, job)
	if err != nil {
		return err
	}
	var previous []AbeeDailySummaryItem
	if err = json.Unmarshal(previousJSON, &previous); err != nil || previous == nil {
		return fmt.Errorf("invalid ordinary published baseline")
	}
	result := AbeeDailySummaryResult{SchemaVersion: "2", Outcome: "no_change", Items: []AbeeDailySummaryItem{}}
	reason := repo.AbeeDailyNoMessages
	if len(collection.Messages) > 0 || len(collection.RecalledMessageIDs) > 0 {
		asker, err := p.ordinaryAskerForJob(job)
		if err != nil {
			return err
		}
		input := AbeeDailySummaryInput{Environment: job.Environment, ChatID: job.ChatID, GroupScope: "unbound", LocalDate: job.LocalDate.Format(time.DateOnly), WindowStart: job.WindowStart, WindowEnd: job.WindowEnd, Messages: collection.Messages, ContextMessages: collection.ContextMessages, RecentContextMessages: collection.RecentContextMessages, UserDisplayNames: names, ForwardSourceNames: abeeDailyForwardSourceNames(ctx, p.history, job.ChatID, collection.ContextMessages), RecalledMessageIDs: collection.RecalledMessageIDs, PreviousItems: previous, Attachments: attachments, InputWarnings: warnings}
		input.lastProcessingAttempt = job.LastProcessingAttempt()
		input.correctionMessages = collection.Corrections
		input.reviewer = p.reviewer
		input.enrichmentMaxSeconds, input.jobID = p.enrichmentMaxSeconds, job.ID
		p.bindEditorCheckpoint(&input, job)
		input.verifiedObjectURL = abeeDailyObjectURLResolver(p.objectLinkContext)
		if p.objectLinkContext != nil {
			input.trustedObjectOrigin = p.objectLinkContext.Config.LarkAbee.BoardBaseURL
			input.sourceAppLinkHost = p.objectLinkContext.Config.LarkAbee.TodoTaskAppLinkHost
		}
		input = sanitizeAbeeDailyInputForJob(input, job.ID)
		input.DiscoveredReferences, err = DiscoverAbeeDailyReferences(ctx, asker, input)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			input.InputWarnings = append(input.InputWarnings, "本轮自然语言业务对象识别未完成；不能声称已核实或查无记录。")
		}
		result, err = generateAbeeDailyDraft(larkabee.WithTurnContext(ctx, larkabee.NewTurnContext("", job.ChatID)), p.verifier, asker, p.resolver, p.issuer, input, func(phase string) error {
			ok, err := p.jobs.SetPhase(ctx, job, phase)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("ordinary generation lease expired")
			}
			return nil
		})
		if err != nil {
			return err
		}
		ctx = abeeDailyPublicationContext(ctx, result)
		reason = repo.AbeeDailyAgentSkipped
	}
	if result.Outcome == "incomplete" {
		_, err := p.jobs.Finish(ctx, job, "INCOMPLETE", time.Now().Add(abeeDailyRetryDelay(job.AttemptCount)), "INPUT_INCOMPLETE")
		return err
	}
	prepared, err := PrepareAbeeDailyPublication(job.LocalDate.Format(time.DateOnly), job.ChatID, previousJSON, result, names)
	if err != nil {
		return err
	}
	prepared.GenerationEvidence, err = json.Marshal(collection)
	if err != nil {
		return err
	}
	prepared.BodySources, prepared.BodySourcesComplete = freezeDailyBodySources(append(append(append([]larkopenapi.ChatMessage(nil), all...), collection.RecentContextMessages...), collection.Corrections...), p.bodySourceLimit)
	qualified, err := p.ordinary.OrdinaryDailyJobQualified(ctx, job, p.ordinaryMaxAge)
	if err != nil || !qualified {
		return fmt.Errorf("ordinary group changed during generation: %v", err)
	}
	return p.stageDailyDraft(ctx, job, prepared, reason)
}

func newAbeeDailyOrdinaryWorkerClients(c config.Config) (*abeeDailyOrdinarySummaryLimenClient, abeeDailySummaryAsker, error) {
	summary, err := NewAbeeDailyOrdinarySummaryLimenClient(c)
	if err != nil {
		return nil, nil, err
	}
	var reviewer abeeDailySummaryAsker
	if strings.TrimSpace(c.Limen.DailySummaryEditorExpertKey) != "" {
		reviewer, err = NewAbeeDailyEditorLimenClient(c)
		if err != nil {
			return nil, nil, err
		}
	}
	return summary, reviewer, nil
}

// StartAbeeDailyOrdinaryWorker shares collection/verification/harness primitives,
// but never enters the auto-group creator-session or auto binding lookup path.
func StartAbeeDailyOrdinaryWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || !s.Config.LarkAbee.DailySummaryOrdinaryEnabled {
		return
	}
	c := s.Config.LarkAbee
	if _, err := dailyEnrichmentBudget(c.DailySummaryEnrichmentMaxSeconds); err != nil {
		logx.Severef("[abee-daily-ordinary] invalid enrichment configuration: %v", err)
		return
	}
	if _, err := dailyTaskCheckBudget(c.DailySummaryTaskCheckMaxSeconds); err != nil {
		logx.Severef("[abee-daily-ordinary] invalid task check configuration: %v", err)
		return
	}
	if err := validateDailyObjectRuntime(webhookEnvironment(s), c); err != nil {
		logx.Severef("[abee-daily-ordinary] invalid object status configuration: %v", err)
		return
	}
	env := webhookEnvironment(s)
	allowed, err := validateAbeeOrdinaryPublicationConfig(env, c)
	if err != nil || s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		logx.Errorf("[abee-daily-ordinary] disabled: scope or dependencies unavailable: %v", err)
		return
	}
	expert, reviewer, err := newAbeeDailyOrdinaryWorkerClients(s.Config)
	if err != nil {
		logx.Errorf("[abee-daily-ordinary] disabled: %v", err)
		return
	}
	concurrency, err := abeeDailyFormalConcurrency(c.DailySummaryConcurrency)
	if err != nil {
		logx.Errorf("[abee-daily-ordinary] disabled: %v", err)
		return
	}
	verifier, _ := NewAbeeDailyVerifyLimenClient(s.Config)
	resources, _ := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{AppID: c.AppID, AppSecret: c.AppSecret, OpenBaseURL: c.OpenBaseURL})
	var resolver larkabee.UserIdentityResolver
	if s.UsersModel != nil {
		if profiles, e := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{AppID: c.AppID, AppSecret: c.AppSecret, OpenBaseURL: c.OpenBaseURL}); e == nil {
			resolver = larkabee.NewUserIdentityResolver(profiles, s.UsersModel)
		}
	}
	var issuer larkabee.SessionIssuer
	if s.AuthCenter != nil {
		issuer = LarkSessionIssuer(s.AuthCenter, buildLarkAbeeRuntimeConfig(s.Config).SessionTTL)
	}
	runID := ""
	if c.DailySummaryDebugEnabled {
		runID = c.DailySummaryDebugRunID
	}
	recurring := c.DailySummaryDebugEnabled && c.DailySummaryDebugIntervalMinutes > 0
	var campaignStart, campaignEnd, campaignStop time.Time
	if recurring {
		campaignStart, campaignEnd, campaignStop, err = validateAbeeDailyRecurringStatus(env, c)
		if err != nil {
			return
		}
	}
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "ordinary-" + abeeDailyLeaseNameForApp(env, c.AppID)}
	run := func(runCtx context.Context) error {
		var workers sync.WaitGroup
		gate := make(chan struct{}, concurrency)
		started := map[string]bool{}
		snapshot := &dailyFormalInventory{env: env, app: c.AppID}
		deliveryGate := make(chan struct{}, concurrency)
		startGroup := func(groupCtx context.Context, chat string) {
			jobStore := repo.NewAbeeDailyOrdinaryScopedJobRepository(s.DefaultDB, env, c.AppID, chat, runID, c.DailySummarySendTime)
			if c.DailySummaryAllChatsEnabled {
				jobStore = repo.NewAbeeDailyAllChatsOrdinaryJobRepository(s.DefaultDB, env, c.AppID, chat, c.DailySummarySendTime)
			}
			if recurring {
				jobStore = repo.NewAbeeDailyOrdinaryRecurringJobRepository(s.DefaultDB, c.AppID, chat, runID, c.DailySummarySendTime, campaignStop)
			}
			store := ordinaryDailyDBStore{ordinaryDailyJobStore: jobStore, AbeeDailyThreadRepository: repo.NewAbeeDailyThreadRepositoryForChat(s.DefaultDB, chat)}
			p := &abeeDailySummaryProcessor{sourcePacer: abeeDailySharedSourcePacer, sourceGate: abeeDailySharedSourceGate, enrichmentMaxSeconds: c.DailySummaryEnrichmentMaxSeconds, preparationHealth: repo.NewAbeeDailyPreparationHealthRepository(s.DefaultDB, env, c.AppID, chat, 0), environment: env, appID: c.AppID, bodySourceCheckCap: c.DailySummarySourceCheckMaxSeconds, bodySourceLimit: dailyBodySourceLimit(c.DailySummarySourceMaxMessages), objectStatus: newAbeeDailyObjectSupport(s, resolver), jobs: store, ordinary: store, ordinaryMaxAge: 10 * time.Minute, ordinaryAskerForJob: expert.ForJob, formalTestChatID: chat, history: s.LarkAbeeOpenAPIClient, resources: resources, resolver: resolver, issuer: issuer, verifier: verifier, reviewer: reviewer, objectLinkContext: s, sender: s.LarkAbeeOpenAPIClient, deliveries: repo.NewAbeeDailyOrdinaryDeliveryRepository(s.DefaultDB, env, c.AppID, chat, runID, 10*time.Minute), deliveryClock: c.DailySummarySendTime, queuedDebug: runID != "", todoStatus: &abeeDailyTodoStatusSupport{checkConcurrency: c.DailySummaryTaskCheckConcurrency, readMaxSeconds: c.DailySummaryTaskCheckMaxSeconds, getter: s.LarkAbeeOpenAPIClient, snapshots: repo.NewAbeeDailyTodoStatusSnapshotRepository(s.DefaultDB), debugRunID: c.TodoDebugRunID, ordinaryCandidates: func(g int) abeeTodoStatusCandidatesReader {
				return repo.NewAbeeDailyOrdinaryTodoStatusReader(s.DefaultDB, g)
			}}}
			if recurring {
				p.deliveries = repo.NewAbeeDailyOrdinaryRecurringDeliveryRepository(s.DefaultDB, c.AppID, chat, runID, campaignStop, p.ordinaryMaxAge)
				p.debugInterval, p.debugWindow = time.Duration(c.DailySummaryDebugIntervalMinutes)*time.Minute, time.Duration(c.DailySummaryDebugWindowMinutes)*time.Minute
				p.debugBuffer, p.debugCadenceStart = abeeDailyQCBuffer(c), abeeDailyQCCadenceStart(c)
				p.debugPreviousInterval = abeeDailyQCPreviousInterval(c)
				p.debugCampaignStart, p.debugCampaignEnd, p.debugStopAt = campaignStart, campaignEnd, campaignStop
				p.debugScheduleOnly = true
				if c.DailySummaryDebugAllChatsEnabled && !allowed[chat] {
					p.debugCampaignStart = abeeDailyAllChatsExpansionStart(c)
				}
			}
			rt := ordinaryDailyRuntime{processor: p, store: store, inventory: repo.NewAbeeGroupMembershipRepository(s.DefaultDB), conf: c, gate: gate}
			if c.DailySummaryAllChatsEnabled {
				rt.inventory = dailyFormalGroupInventory{snapshot: snapshot, chat: chat}
				p.deliveries = repo.NewAbeeDailyAllChatsOrdinaryDeliveryRepository(s.DefaultDB, env, c.AppID, chat, p.ordinaryMaxAge)
				p.deliveryGate = deliveryGate
			}
			workers.Add(2)
			go func() { defer workers.Done(); p.runDeliveryQueue(groupCtx) }()
			go func() { defer workers.Done(); rt.run(groupCtx) }()
		}
		for chat := range allowed {
			started[chat] = true
			startGroup(runCtx, chat)
		}
		if c.DailySummaryAllChatsEnabled {
			inventory := repo.NewAbeeGroupMembershipRepository(s.DefaultDB)
			budget, _ := dailyFormalInventoryBudget(c)
			active := map[string]context.CancelFunc{}
			for runCtx.Err() == nil {
				observedAt := time.Now()
				rows, fresh, readErr := inventory.DailyChatCandidates(runCtx, env, c.AppID, observedAt, 10*time.Minute-2*abeeDailyWorkerTick, budget)
				if err := snapshot.replace(rows, readErr == nil && fresh, observedAt); err != nil {
					rows = nil
					if runCtx.Err() == nil {
						logx.Errorf("[abee-daily-ordinary] formal inventory unavailable: error_type=%T", err)
					}
				}
				reconcileDailyFormalGroups(runCtx, rows, active, startGroup)
				if !sleepOrDone(runCtx, abeeDailyWorkerTick) {
					break
				}
			}
			for _, cancel := range active {
				cancel()
			}
		}
		if c.DailySummaryDebugAllChatsEnabled {
			inventory := repo.NewAbeeGroupMembershipRepository(s.DefaultDB)
			for runCtx.Err() == nil {
				rows, fresh, err := inventory.DailyChatCandidates(runCtx, env, c.AppID, time.Now(), 10*time.Minute, 1000)
				if err == nil {
					err = startDiscoveredAbeeOrdinaryGroups(runCtx, rows, fresh, started, func(chat string) { startGroup(runCtx, chat) })
				}
				if err != nil && runCtx.Err() == nil {
					logx.Errorf("[abee-daily-ordinary] all-chat inventory unavailable: error_type=%T", err)
				}
				if !sleepOrDone(runCtx, abeeDailyWorkerTick) {
					break
				}
			}
		}
		workers.Wait()
		return nil
	}
	go func() {
		workerCtx := ctx
		if recurring {
			var stop context.CancelFunc
			workerCtx, stop = context.WithDeadline(ctx, campaignStop)
			defer stop()
		}
		runLarkAbeeWithLease(workerCtx, lease, newLarkAbeeHolderID(), run, func(f string, a ...any) { logx.Infof(f, a...) })
	}()
}

type ordinaryDailyDBStore struct {
	ordinaryDailyJobStore
	repo.AbeeDailyThreadRepository
}

// The narrowed ordinary job interface must not hide the underlying store's
// optional checkpoint capability from either binding or stage budgeting.
func (s ordinaryDailyDBStore) dailyEditorCheckpoints() repo.AbeeDailyEditorCheckpointRepository {
	store, _ := s.ordinaryDailyJobStore.(repo.AbeeDailyEditorCheckpointRepository)
	return store
}

// Preserve the interruption capability through the scoped ordinary wrapper.
// Otherwise processClaimed cannot release a cancelled pre-send attempt.
func (s ordinaryDailyDBStore) ReleaseInterruptedClaim(ctx context.Context, job repo.AbeeDailySummaryJob) (bool, error) {
	store, ok := s.ordinaryDailyJobStore.(interface {
		ReleaseInterruptedClaim(context.Context, repo.AbeeDailySummaryJob) (bool, error)
	})
	if !ok {
		return false, fmt.Errorf("ordinary interrupted claim repository unavailable")
	}
	return store.ReleaseInterruptedClaim(ctx, job)
}

type ordinaryDailyRuntimeStore interface {
	ordinaryDailyJobStore
	ordinaryDailyCollectionIndex
}

type ordinaryDailyJobStore interface {
	repo.AbeeDailySummaryJobRepository
	abeeOrdinaryThreadIndex
	OrdinaryDailyJobQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error)
	OrdinaryKnownThreadIDs(context.Context, repo.AbeeDailySummaryJob) ([]string, error)
	LatestPublishedOrdinaryItems(context.Context, repo.AbeeDailySummaryJob) ([]byte, error)
	OrdinaryDailyPublicationQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error)
	EnqueueOrdinaryDailyChat(context.Context, string, string, repo.AbeeDailyChatCandidate, time.Time, time.Time, time.Time, time.Time, time.Duration) (bool, error)
	EnqueueOrdinaryDebugChat(context.Context, repo.AbeeDailySummaryJob, time.Time, time.Duration) (bool, error)
	CancelInvalidOrdinaryDailyJobs(context.Context, string, string, time.Duration, ...string) (int64, error)
	ListOrdinaryBackfillJobs(context.Context, string, string, []string, int, time.Duration) ([]repo.AbeeDailySummaryJob, error)
	ClaimOrdinaryDailyJobs(context.Context, string, string, int, int, time.Duration) ([]repo.AbeeDailySummaryJob, error)
}
type ordinaryDailyRuntime struct {
	processor *abeeDailySummaryProcessor
	store     ordinaryDailyRuntimeStore
	inventory ordinaryDailyCandidateSource
	conf      config.LarkAbeeConf
	gate      chan struct{}
}

func (r ordinaryDailyRuntime) run(ctx context.Context) {
	if r.processor.debugScheduleOnly {
		go r.runPreparation(ctx)
	}
	for ctx.Err() == nil {
		if err := r.tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			logx.Errorf("[abee-daily-ordinary] group tick failed: chat_id=%s error_type=%T", r.processor.formalTestChatID, err)
		}
		if !sleepOrDone(ctx, abeeDailyWorkerTick) {
			return
		}
	}
}
func (r ordinaryDailyRuntime) tick(ctx context.Context, now time.Time) error {
	p := r.processor
	if !p.debugStopAt.IsZero() && !now.Before(p.debugStopAt) {
		return nil
	}
	rows, fresh, err := r.inventory.DailyChatCandidates(ctx, p.environment, p.appID, now, p.ordinaryMaxAge, 1000)
	if err != nil || !fresh {
		return fmt.Errorf("ordinary inventory unavailable: %v", err)
	}
	if _, err = r.store.CancelInvalidOrdinaryDailyJobs(ctx, p.environment, p.appID, p.ordinaryMaxAge, p.formalTestChatID); err != nil {
		return err
	}
	day := time.Date(now.In(abeeDailyZone).Year(), now.In(abeeDailyZone).Month(), now.In(abeeDailyZone).Day(), 0, 0, 0, 0, abeeDailyZone)
	for _, c := range rows {
		if c.ChatID != p.formalTestChatID || (c.Scope != "unbound" && !(r.conf.DailySummaryAllChatsEnabled && ordinaryFormalCandidate(c))) {
			continue
		}
		if p.debugScheduleOnly {
			if p.debugScheduleGen != c.Generation {
				p.debugScheduleGen = c.Generation
				p.debugScheduleCursor = time.Time{}
			}
			return p.scheduleRecurringWindows(ctx, now, r.conf.DailySummaryDebugRunID, "auto_requirement_chats", func(run AbeeDailyDebugRun) error {
				if !c.JoinedAt.Before(run.WindowEnd) {
					return nil
				}
				joined := c.JoinedAt
				_, err := r.store.EnqueueOrdinaryDebugChat(ctx, repo.AbeeDailySummaryJob{Environment: p.environment, AppID: p.appID, ChatID: c.ChatID, GroupScope: "unbound", RunKind: "debug", DebugRunID: run.RunID, LocalDate: time.Date(run.WindowStart.In(abeeDailyZone).Year(), run.WindowStart.In(abeeDailyZone).Month(), run.WindowStart.In(abeeDailyZone).Day(), 0, 0, 0, 0, abeeDailyZone), WindowStart: run.WindowStart, WindowEnd: run.WindowEnd, MembershipGeneration: c.Generation, MembershipJoinedAt: &joined}, now, p.ordinaryMaxAge)
				return err
			})
		}
		if !r.conf.DailySummaryDebugEnabled && c.JoinedAt.Before(day) {
			p.observePreparationDeadline(ctx, now, &c)
		}
		if r.conf.DailySummaryDebugEnabled {
			start, _ := time.Parse(time.RFC3339, r.conf.DailySummaryDebugWindowStart)
			end, _ := time.Parse(time.RFC3339, r.conf.DailySummaryDebugWindowEnd)
			id := r.conf.DailySummaryDebugRunID
			due, err := abeeDailyDeliveryTime(end, r.conf.DailySummarySendTime)
			if err != nil {
				return err
			}
			// Existing drafts remain recoverable after due; never retroactively
			// create a new campaign when a process first starts after its send time.
			if now.Before(end) || !now.Before(due) || !c.JoinedAt.Before(end) {
				continue
			}
			joined := c.JoinedAt
			_, enqueueErr := r.store.EnqueueOrdinaryDebugChat(ctx, repo.AbeeDailySummaryJob{Environment: p.environment, AppID: p.appID, ChatID: c.ChatID, GroupScope: "unbound", RunKind: "debug", DebugRunID: id, LocalDate: time.Date(start.In(abeeDailyZone).Year(), start.In(abeeDailyZone).Month(), start.In(abeeDailyZone).Day(), 0, 0, 0, 0, abeeDailyZone), WindowStart: start, WindowEnd: end, MembershipGeneration: c.Generation, MembershipJoinedAt: &joined}, now, p.ordinaryMaxAge)
			err = enqueueErr
		} else if now.In(abeeDailyZone).Hour() >= 6 && now.In(abeeDailyZone).Hour() < 8 && c.JoinedAt.Before(day) {
			_, err = r.store.EnqueueOrdinaryDailyChat(ctx, p.environment, p.appID, c, day.AddDate(0, 0, -1), day.AddDate(0, 0, -1), day, now, p.ordinaryMaxAge)
		}
		if err != nil {
			return err
		}
	}
	if p.debugScheduleOnly {
		return nil
	}
	return r.prepareNext(ctx)
}

func (r ordinaryDailyRuntime) runPreparation(ctx context.Context) {
	for ctx.Err() == nil && time.Now().Before(r.processor.debugStopAt) {
		if err := r.prepareNext(ctx); err != nil && ctx.Err() == nil {
			logx.Errorf("[abee-daily-ordinary] recurring preparation failed: chat_id=%s error_type=%T", r.processor.formalTestChatID, err)
		}
		if !sleepOrDone(ctx, abeeDailyWorkerTick) {
			return
		}
	}
}

func (r ordinaryDailyRuntime) prepareNext(ctx context.Context) error {
	p := r.processor
	if r.conf.DailySummaryAllChatsEnabled {
		select {
		case r.gate <- struct{}{}:
			defer func() { <-r.gate }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	backfills, err := r.store.ListOrdinaryBackfillJobs(ctx, p.environment, p.appID, []string{p.formalTestChatID}, 1, p.ordinaryMaxAge)
	if err != nil {
		return err
	}
	for _, j := range backfills {
		if _, err = BackfillAbeeOrdinaryThreads(ctx, p.history, r.store, j, 1, p.ordinaryMaxAge); err != nil && err != ErrAbeeBackfillBudgetExceeded {
			return err
		}
	}
	if !r.conf.DailySummaryAllChatsEnabled {
		select {
		case r.gate <- struct{}{}:
			defer func() { <-r.gate }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	jobs, err := r.store.ClaimOrdinaryDailyJobs(ctx, p.environment, p.appID, 1, abeeDailyClaimLeaseSecond, p.ordinaryMaxAge)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		p.processClaimed(ctx, j)
	}
	return nil
}
