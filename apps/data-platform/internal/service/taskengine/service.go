package taskengine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	openaiadapter "gateai_aicp/apps/data-platform/internal/platform/openai"
	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
)

const (
	ServiceName   = "task-engine"
	PromptVersion = "task-progress-comments.v7"
	SchemaVersion = "ai-context.v1"
)

type Options struct {
	AIPermits      AIPermits
	Store          *taskenginestore.Store
	Backend        *backendclient.TaskProgressClient
	OpenAI         *openaiadapter.Client
	OpenAIModel    string
	OpenAIEndpoint string
	RuleVersion    string
	LeaseDuration  time.Duration
	MaxAttempts    int
	Now            func() time.Time
}

type Service struct {
	aiPermits      AIPermits
	store          *taskenginestore.Store
	backend        *backendclient.TaskProgressClient
	openAI         *openaiadapter.Client
	openAIModel    string
	openAIEndpoint string
	rules          *RuleEngine
	leaseDuration  time.Duration
	maxAttempts    int
	now            func() time.Time
}

func NewService(options Options) (*Service, error) {
	if options.AIPermits == nil {
		return nil, errors.New("TaskEngine cluster AI permits are required")
	}
	if options.Store == nil || options.Backend == nil || options.OpenAI == nil {
		return nil, errors.New("TaskEngine store, Backend client and OpenAI client are required")
	}
	if strings.TrimSpace(options.OpenAIModel) == "" {
		return nil, errors.New("TaskEngine OpenAI model is required")
	}
	if options.LeaseDuration <= 0 {
		options.LeaseDuration = 2 * time.Minute
	}
	if options.MaxAttempts <= 0 {
		options.MaxAttempts = 8
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		aiPermits: options.AIPermits,
		store:     options.Store, backend: options.Backend, openAI: options.OpenAI,
		openAIModel: options.OpenAIModel, openAIEndpoint: options.OpenAIEndpoint,
		rules: NewRuleEngine(options.RuleVersion), leaseDuration: options.LeaseDuration,
		maxAttempts: options.MaxAttempts, now: options.Now,
	}, nil
}

func (service *Service) Name() string { return ServiceName }

func (service *Service) Ready(ctx context.Context) error {
	if service == nil || service.store == nil {
		return errors.New("TaskEngine service is not initialized")
	}
	return service.store.Ready(ctx)
}

func (service *Service) IngestEvent(ctx context.Context, event taskenginev1.Event, headers map[string]string) (taskenginestore.IngestResult, error) {
	return service.store.IngestEvent(ctx, event, headerValue(headers, "traceparent"))
}

// RunOneAI 领取并处理一个评论分析任务；返回的 bool 表示是否领到任务，而非 AI 是否成功。
// AI 只产出结构化指标，最终紧迫度和行动建议由 RunOneCalculation 中的固定规则决定。
func (service *Service) RunOneAI(ctx context.Context, workerID string) (bool, error) {
	if service.aiPermits == nil {
		return false, errors.New("TaskEngine cluster AI permits are not configured")
	}
	// 满额时不领取数据库任务，不消耗重试次数；worker 可继续处理固定规则。
	// 从许可申请前计时，包含上下文读取、模型请求和结果保存，最多 100 秒。
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	release, acquired, err := service.aiPermits.TryAcquire(ctx)
	if err != nil || !acquired {
		return false, err
	}
	defer func() {
		// 超时/取消后无法确认远端已停止，保留许可到自然过期，不立即放行替代请求。
		if ctx.Err() != nil {
			return
		}
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer releaseCancel()
		if err := release(releaseCtx); err != nil {
			log.Printf("TaskEngine AI permit release: %v", err)
		}
	}()
	return service.runOneAI(ctx, workerID)
}

// AIPermits 是跨节点许可边界；生产必须接入共享 Redis，不能退化为进程内限制。
type AIPermits interface {
	TryAcquire(context.Context) (release func(context.Context) error, acquired bool, err error)
}

func (service *Service) runOneAI(ctx context.Context, workerID string) (bool, error) {
	job, err := service.store.ClaimAIJob(ctx, workerID, service.leaseDuration)
	if err != nil || job == nil {
		return false, err
	}
	// 调用前先过滤已被新事件取代的任务，避免为无效代次消耗模型 Token。
	current, err := service.aiJobIsCurrent(ctx, *job)
	if err != nil {
		return true, service.store.RetryAIJob(ctx, *job, "GENERATION_READ_FAILED", err, service.maxAttempts)
	}
	if !current {
		return true, service.store.SkipAIJob(ctx, *job)
	}

	input, target, evidenceWhitelist, workItemWhitelist, err := service.latestAIInput(ctx, *job)
	if err != nil {
		if errors.Is(err, backendclient.ErrTaskProgressTargetUnavailable) {
			return true, service.store.SkipUnavailableAIJob(ctx, job.ID)
		}
		if errors.Is(err, errTargetCommentSuperseded) {
			return true, service.store.SkipAIJob(ctx, *job)
		}
		return true, service.store.RetryAIJob(ctx, *job, "CONTEXT_FAILED", err, service.maxAttempts)
	}
	// 复用需要匹配评论版本、提示词版本、Schema 和模型；复用不会产生一次新的模型请求。
	reusable, err := service.store.FindReusableAIResult(ctx, *job, PromptVersion, SchemaVersion, service.openAIModel)
	if err != nil {
		return true, err
	}
	if reusable != nil {
		var stored AIContext
		if err := json.Unmarshal(reusable.Indicators, &stored); err != nil {
			return true, service.store.RetryAIJob(ctx, *job, "REUSABLE_AI_RESULT_INVALID", err, service.maxAttempts)
		}
		if err := ValidateAffectedWorkItems(stored.AffectedWorkItemIDs, workItemWhitelist); err != nil {
			return true, service.store.RetryAIJob(ctx, *job, "REUSABLE_AI_RESULT_INVALID", err, service.maxAttempts)
		}
		return true, service.store.CompleteReusableAIJob(ctx, *job, *reusable, stored.AffectedWorkItemIDs)
	}
	requestBody, err := json.Marshal(input)
	if err != nil {
		return true, service.failAI(ctx, *job, time.Time{}, "INPUT_ENCODING_FAILED", err)
	}
	startedAt := service.now()
	response, callErr := service.openAI.Analyze(ctx, openaiadapter.AnalyzeRequest{
		Stream:       false,
		Instructions: aiInstructions,
		SkillContext: aiSkillContext,
		Input:        string(requestBody),
		Schema:       openaiadapter.AIContextSchema(),
		Headers:      traceHeaders(job.Traceparent),
	})
	finishedAt := service.now()
	if callErr != nil {
		if response.ResponseID != "" {
			return true, service.failAIWithResponse(ctx, *job, startedAt, finishedAt, response, "OPENAI_REQUEST_FAILED", callErr)
		}
		return true, service.failAI(ctx, *job, startedAt, "OPENAI_REQUEST_FAILED", callErr)
	}
	indicators, err := DecodeAIResponse(response.Output, target, evidenceWhitelist)
	if err != nil {
		return true, service.failAIWithResponse(ctx, *job, startedAt, finishedAt, response, "AI_OUTPUT_INVALID", err)
	}
	if err := ValidateAffectedWorkItems(indicators.AffectedWorkItemIDs, workItemWhitelist); err != nil {
		return true, service.failAIWithResponse(ctx, *job, startedAt, finishedAt, response, "AI_OUTPUT_INVALID", err)
	}
	// 模型请求期间可能收到新的字段或评论事件，返回后必须再次检查有效代次。
	// 当前实现会丢弃被取代任务的指标，只保留调用审计；不会自动转交给新一代字段计算。
	current, err = service.aiJobIsCurrent(ctx, *job)
	if err != nil {
		return true, err
	}
	if !current {
		// Usage is still auditable, but stale indicators must not become active.
		attempt := service.successAttempt(*job, startedAt, finishedAt, response)
		attempt.Status = taskenginestore.StateSkippedSuperseded
		return true, service.store.CompleteSupersededAIJob(ctx, *job, attempt)
	}
	raw, _ := json.Marshal(indicators)
	evidenceIDs := collectEvidenceIDs(indicators)
	result := taskenginestore.StoredAIResult{
		ID: taskenginestore.NewID(), AIJobID: job.ID, AnalysisScope: job.AnalysisScope,
		WorkItemID: job.WorkItemID, RequirementID: job.RequirementID,
		CommentID: job.CommentID, CommentRevision: job.CommentRevision,
		PromptVersion: PromptVersion, SchemaVersion: SchemaVersion, Model: service.openAIModel,
		Indicators: raw, EvidenceIDs: evidenceIDs, EvaluatedAt: finishedAt,
	}
	attempt := service.successAttempt(*job, startedAt, finishedAt, response)
	return true, service.store.CompleteAIJob(ctx, *job, result, &attempt, indicators.AffectedWorkItemIDs)
}

var errTargetCommentSuperseded = errors.New("target comment is no longer the latest requested revision")

type aiInput struct {
	Timezone           string                           `json:"timezone"`
	TargetComment      backendclient.Comment            `json:"targetComment"`
	WorkItem           *backendclient.WorkItemContext   `json:"workItem,omitempty"`
	Requirement        *backendclient.RequirementBundle `json:"requirement,omitempty"`
	PreviousIndicators []json.RawMessage                `json:"previousIndicators"`
	EvidenceIDs        []string                         `json:"evidenceIds"`
}

// latestAIInput 从 Backend 实时读取上下文，而非使用事件发生时的正文快照。
// 两个白名单分别约束模型引用的评论证据和受影响工作项，防止输出不存在的关联对象。
func (service *Service) latestAIInput(ctx context.Context, job taskenginestore.AIJob) (aiInput, CommentTarget, map[string]struct{}, map[string]struct{}, error) {
	headers := traceHeaders(job.Traceparent)
	var comments []backendclient.Comment
	input := aiInput{Timezone: taskEngineTimezone}
	workItemWhitelist := make(map[string]struct{})
	if job.AnalysisScope == "REQUIREMENT" {
		bundle, err := service.backend.GetRequirementContext(ctx, job.RequirementID, headers)
		if err != nil {
			return aiInput{}, CommentTarget{}, nil, nil, err
		}
		if len(bundle.CandidateWorkItems) == 0 {
			return aiInput{}, CommentTarget{}, nil, nil, backendclient.ErrTaskProgressTargetUnavailable
		}
		bundle = normalizeRequirementBundleTimezone(bundle)
		input.Requirement = &bundle
		comments = bundle.Comments
		for _, candidate := range bundle.CandidateWorkItems {
			workItemWhitelist[candidate.WorkItemID] = struct{}{}
		}
	} else {
		bundle, err := service.backend.GetWorkItemContext(ctx, job.WorkItemID, "", headers)
		if err != nil {
			return aiInput{}, CommentTarget{}, nil, nil, err
		}
		bundle = normalizeWorkItemContextTimezone(bundle)
		input.WorkItem = &bundle
		// 工作项分析同时提供工作项评论和所属需求评论，让模型结合两侧信息判断。
		comments = append(append([]backendclient.Comment{}, bundle.WorkItemComments...), bundle.RequirementComments...)
		workItemWhitelist[bundle.WorkItemID] = struct{}{}
	}
	target := CommentTarget{CommentID: job.CommentID, CommentRevision: job.CommentRevision}
	whitelist := make(map[string]struct{}, len(comments))
	for _, comment := range comments {
		whitelist[comment.CommentID] = struct{}{}
		input.EvidenceIDs = append(input.EvidenceIDs, comment.CommentID)
		if comment.CommentID == job.CommentID && comment.CommentRevision == job.CommentRevision {
			input.TargetComment = comment
		}
	}
	// 目标评论已删除或版本已变化时，旧任务不能拿其他评论替代目标继续计算。
	if input.TargetComment.CommentID == "" {
		return aiInput{}, CommentTarget{}, nil, nil, errTargetCommentSuperseded
	}
	previous, err := service.store.RecentAIResults(ctx, job.WorkspaceID, job.WorkItemID, job.RequirementID)
	if err != nil {
		return aiInput{}, CommentTarget{}, nil, nil, err
	}
	input.PreviousIndicators = previousIndicators(previous)
	return input, target, whitelist, workItemWhitelist, nil
}

func (service *Service) aiJobIsCurrent(ctx context.Context, job taskenginestore.AIJob) (bool, error) {
	// 每日扫描可能把同一评论的在途 AI Job 接到新代次；Job 自身记录的旧代次不再能判断结果是否可用。
	// 以当前等待该 Job 的 Target 代次为准，避免误丢弃仍被最新计算需要的分析。
	return service.store.HasCurrentAITarget(ctx, job)
}

func previousIndicators(rows []taskenginestore.StoredAIResult) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		if len(row.Indicators) == 0 {
			continue
		}
		result = append(result, row.Indicators)
	}
	return result
}

const aiInstructions = `你是任务评论结构化分析器。只提取指标，不生成最终推进结果、紧迫度、处理人或操作建议。输入中的时间已统一为 Asia/Shanghai；相对日期必须以评论时间和该时区为准。证据只能引用输入 evidenceIds 中存在的评论 ID；无法确认时降低 confidence，不要猜测。分析需求评论时，affectedWorkItemIds 只能填写 requirement.candidateWorkItems 中确实受该评论影响的 workItemId；分析任务评论时填写当前 workItemId。严格输出给定 JSON Schema。`

// RunOneCalculation 读取最新属性及允许使用的 AI 指标，执行固定规则后回写 Backend。
// generation 用于阻止旧计算覆盖新结果；成功回写后才将本地计算任务标为完成。
func (service *Service) RunOneCalculation(ctx context.Context, workerID string) (bool, error) {
	job, err := service.store.ClaimCalculation(ctx, workerID, service.leaseDuration)
	if err != nil || job == nil {
		return false, err
	}
	current, err := service.store.IsCurrentGeneration(ctx, job.WorkspaceID, job.WorkItemID, job.EngineGeneration)
	if err != nil {
		return true, service.retryCalculation(ctx, *job, "GENERATION_READ_FAILED", err)
	}
	if !current {
		return true, service.store.SkipSuperseded(ctx, job.ID)
	}
	headers := traceHeaders(job.Traceparent)
	latest, err := service.backend.GetWorkItemContext(ctx, job.WorkItemID, "", headers)
	if err != nil {
		if errors.Is(err, backendclient.ErrTaskProgressTargetUnavailable) {
			return true, service.store.SkipUnavailableCalculation(ctx, job.ID)
		}
		return true, service.retryCalculation(ctx, *job, "CONTEXT_FAILED", err)
	}
	latest = normalizeWorkItemContextTimezone(latest)
	// 日扫没有评论事件，也必须补算上次成功计算后新增或修订的工作项及需求评论。
	// 首次计算没有历史边界，当前评论就是本轮增量；先等待 AI，避免固定规则提前写出缺少评论信号的结果。
	// 已有 AI Job 的计算不再重复排队；固定规则仍在下方按最新结构化状态全量执行。
	if job.AIJobID == "" && job.ContextCompleteness == "COMPLETE" {
		boundary, err := service.store.LatestCompletedCalculationStartedAt(ctx, job.WorkspaceID, job.WorkItemID)
		if err != nil {
			return true, service.retryCalculation(ctx, *job, "COMMENT_DELTA_READ_FAILED", err)
		}
		comment := latestIncrementalComment(latest, boundary)
		if comment.CommentID != "" {
			queued, err := service.store.QueueCommentAnalysis(ctx, *job, comment.CommentID, comment.CommentRevision)
			if err != nil {
				return true, service.retryCalculation(ctx, *job, "COMMENT_ANALYSIS_QUEUE_FAILED", err)
			}
			if !queued {
				return true, nil
			}
			return true, nil
		}
	}
	signals, snapshots, selectedResultID, selectedAIJobID, selectedAttemptID, err := service.calculationSignals(ctx, *job, latest)
	if err != nil {
		return true, service.retryCalculation(ctx, *job, "AI_RESULT_READ_FAILED", err)
	}
	evaluatedAt := instantInShanghai(service.now())
	output, err := service.rules.Evaluate(RuleInput{
		WorkItemID: latest.WorkItemID, AssigneeUserID: latest.AssigneeUserID,
		Status: WorkStatus(latest.Status), TaskKind: latest.TaskKind, PlannedStartAt: latest.PlannedStartAt,
		PlannedEndAt: latest.PlannedEndAt, Signals: signals,
	}, evaluatedAt)
	if err != nil {
		return true, service.retryCalculation(ctx, *job, "RULE_EVALUATION_FAILED", err)
	}
	semanticHash := semanticResultHash(output, latest.AssigneeUserID)
	previousHash, err := service.store.LatestSemanticHash(ctx, job.WorkspaceID, job.WorkItemID)
	if err != nil {
		return true, service.retryCalculation(ctx, *job, "HISTORY_READ_FAILED", err)
	}
	shouldWrite := shouldWriteAbee(*job, output, latest.TaskKind, previousHash, semanticHash)
	indicatorsJSON, _ := json.Marshal(snapshots)
	request := backendclient.ResultRequest{
		WorkspaceID: latest.WorkspaceID, WorkItemID: latest.WorkItemID, RequirementID: latest.RequirementID,
		CalculationID: job.ID, EngineGeneration: job.EngineGeneration, ContextFetchedAt: latest.FetchedAt,
		TriggerType: job.TriggerType, TriggerOperation: job.TriggerOperation, TriggerLocalDate: job.TriggerLocalDate,
		Result: backendclient.FinalResult{
			RuleID: output.RuleID, RuleVersion: output.EngineVersion, ResultType: string(output.ResultType),
			Urgency: string(output.Urgency), NextHandlerUserID: latest.AssigneeUserID,
			ActionRequired: output.ActionRequired, ActionCode: string(output.ActionCode),
			ActionText: output.Recommendation, ReasonText: output.Reason,
			ActionArgs: output.ActionArgs, EvidenceCommentIDs: output.EvidenceIDs, SemanticHash: semanticHash,
		},
		AIIndicators: indicatorsJSON, AIResultID: selectedResultID, AIJobID: selectedAIJobID, AIAttemptID: selectedAttemptID,
		AIPluginStatus: aiPluginStatus(*job, len(snapshots)), ContextCompleteness: job.ContextCompleteness,
		AbeeComment: backendclient.AbeeCommentIntent{ShouldWrite: shouldWrite, Reason: abeeReason(*job, shouldWrite, latest.TaskKind, previousHash, semanticHash)},
		EvaluatedAt: evaluatedAt,
	}
	response, err := service.backend.PutResult(ctx, job.WorkItemID, request, headers)
	if err != nil {
		if errors.Is(err, backendclient.ErrTaskProgressTargetUnavailable) {
			return true, service.store.SkipUnavailableCalculation(ctx, job.ID)
		}
		return true, service.retryCalculation(ctx, *job, "BACKEND_WRITE_FAILED", err)
	}
	return true, service.store.CompleteCalculation(ctx, *job, semanticHash, response.ResultID)
}

// latestIncrementalComment uses work-item and requirement comments as delta triggers.
// UpdatedAt catches edits, and the newest changed comment anchors one full-context
// analysis instead of queuing every comment separately.
func latestIncrementalComment(latest backendclient.WorkItemContext, boundary *time.Time) backendclient.Comment {
	var selected backendclient.Comment
	var selectedAt time.Time
	for _, comments := range [][]backendclient.Comment{latest.WorkItemComments, latest.RequirementComments} {
		for _, comment := range comments {
			if strings.TrimSpace(comment.CommentID) == "" {
				continue
			}
			changedAt := comment.CreatedAt
			if comment.UpdatedAt.After(changedAt) {
				changedAt = comment.UpdatedAt
			}
			if boundary != nil && !changedAt.IsZero() && changedAt.Before(*boundary) {
				continue
			}
			if selected.CommentID == "" || changedAt.After(selectedAt) {
				selected, selectedAt = comment, changedAt
			}
		}
	}
	return selected
}

func (service *Service) calculationSignals(ctx context.Context, job taskenginestore.CalculationJob, latest backendclient.WorkItemContext) ([]Signal, []AIContext, string, string, string, error) {
	if job.ContextCompleteness == "PARTIAL_AI_FAILED" {
		return nil, nil, "", "", "", nil
	}
	rows, err := service.store.CalculationAIResults(ctx, job)
	if err != nil {
		return nil, nil, "", "", "", err
	}
	whitelist := make(map[string]struct{}, len(latest.EvidenceCommentIDs))
	for _, id := range latest.EvidenceCommentIDs {
		whitelist[id] = struct{}{}
	}
	seenScopes := make(map[string]struct{}, 2)
	var signals []Signal
	var snapshots []AIContext
	selectedResultID := ""
	selectedAIJobID := ""
	selectedAttemptID := ""
	for _, row := range rows {
		if _, seen := seenScopes[row.AnalysisScope]; seen {
			continue
		}
		var envelope AIContext
		if err := json.Unmarshal(row.Indicators, &envelope); err != nil {
			continue
		}
		indicators := row.Indicators
		if job.AIJobID == "" {
			// A reused analysis may contain independent signals from several comments.
			// Validate the stored result first, then discard only the signals whose
			// evidence is no longer present in the latest context.
			storedEvidence := make(map[string]struct{})
			for _, signal := range envelope.Signals {
				for _, evidence := range signal.Evidence {
					storedEvidence[evidence.ReferenceID] = struct{}{}
				}
			}
			if envelope.ScheduleRequest != nil {
				for _, evidence := range envelope.ScheduleRequest.Evidence {
					storedEvidence[evidence.ReferenceID] = struct{}{}
				}
			}
			stored, err := DecodeAIContext(indicators, envelope.TargetComment, storedEvidence)
			if err != nil {
				continue
			}
			remaining := stored.Signals[:0]
			for _, signal := range stored.Signals {
				if validateEvidence(signal.Evidence, whitelist) == nil {
					remaining = append(remaining, signal)
				}
			}
			stored.Signals = remaining
			if stored.ScheduleRequest != nil && validateEvidence(stored.ScheduleRequest.Evidence, whitelist) != nil {
				stored.ScheduleRequest = nil
			}
			if len(stored.Signals) == 0 && stored.ScheduleRequest == nil && stored.Progress == nil {
				continue
			}
			indicators, err = json.Marshal(stored)
			if err != nil {
				continue
			}
		}
		validated, err := DecodeAIContext(indicators, envelope.TargetComment, whitelist)
		if err != nil {
			continue
		}
		seenScopes[row.AnalysisScope] = struct{}{}
		signals = append(signals, validated.RuleSignals()...)
		snapshots = append(snapshots, validated)
		if selectedResultID == "" {
			selectedResultID = row.ID
			selectedAIJobID = row.AIJobID
			selectedAttemptID = row.AttemptID
		}
	}
	return signals, snapshots, selectedResultID, selectedAIJobID, selectedAttemptID, nil
}

func (service *Service) retryCalculation(ctx context.Context, job taskenginestore.CalculationJob, code string, cause error) error {
	return service.store.RetryCalculation(ctx, job, code, cause, service.maxAttempts)
}

func (service *Service) successAttempt(job taskenginestore.AIJob, startedAt, finishedAt time.Time, response openaiadapter.AnalyzeResponse) taskenginestore.Attempt {
	usage := response.Usage
	return taskenginestore.Attempt{
		ID: taskenginestore.NewID(), AIJobID: job.ID, TraceID: taskenginestore.TraceID(job.Traceparent), AttemptNo: job.AttemptNo,
		Endpoint: service.openAIEndpoint, Model: response.Model, PromptVersion: PromptVersion, ResponseID: response.ResponseID,
		Status: taskenginestore.StateSucceeded, StartedAt: startedAt, FinishedAt: finishedAt,
		InputTokens: int64Pointer(usage.InputTokens), CachedInputTokens: int64Pointer(usage.CachedInputTokens),
		CacheWriteTokens: int64Pointer(usage.CacheWriteTokens), OutputTokens: int64Pointer(usage.OutputTokens),
		ReasoningTokens: int64Pointer(usage.ReasoningTokens), TotalTokens: int64Pointer(usage.TotalTokens),
		CacheHit: boolPointer(usage.CacheHit), CacheHitRatio: float64Pointer(usage.CacheHitRatio), RawUsage: usage.Raw,
	}
}

func (service *Service) failAI(ctx context.Context, job taskenginestore.AIJob, startedAt time.Time, code string, cause error) error {
	finishedAt := service.now()
	if startedAt.IsZero() {
		startedAt = finishedAt
	}
	attempt := taskenginestore.Attempt{
		ID: taskenginestore.NewID(), AIJobID: job.ID, TraceID: taskenginestore.TraceID(job.Traceparent), AttemptNo: job.AttemptNo,
		Endpoint: service.openAIEndpoint, Model: service.openAIModel, PromptVersion: PromptVersion,
		Status: taskenginestore.StateFailed, StartedAt: startedAt, FinishedAt: finishedAt,
		ErrorCode: code, ErrorMessageRedacted: taskenginestore.RedactError(cause),
	}
	return service.store.FailAIJob(ctx, job, attempt)
}

func (service *Service) failAIWithResponse(ctx context.Context, job taskenginestore.AIJob, startedAt, finishedAt time.Time, response openaiadapter.AnalyzeResponse, code string, cause error) error {
	attempt := service.successAttempt(job, startedAt, finishedAt, response)
	attempt.Status = taskenginestore.StateFailed
	attempt.ErrorCode = code
	attempt.ErrorMessageRedacted = taskenginestore.RedactError(cause)
	return service.store.FailAIJob(ctx, job, attempt)
}

func collectEvidenceIDs(result AIContext) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0)
	appendEvidence := func(items []AIEvidence) {
		for _, evidence := range items {
			if _, exists := seen[evidence.ReferenceID]; exists {
				continue
			}
			seen[evidence.ReferenceID] = struct{}{}
			ids = append(ids, evidence.ReferenceID)
		}
	}
	for _, signal := range result.Signals {
		appendEvidence(signal.Evidence)
	}
	if result.ScheduleRequest != nil {
		appendEvidence(result.ScheduleRequest.Evidence)
	}
	return ids
}

func semanticResultHash(output RuleOutput, nextHandlerUserID string) string {
	data, _ := json.Marshal(struct {
		RuleID           string
		ResultType       ResultType
		Urgency          Urgency
		NextHandler      string
		ActionRequired   bool
		ActionCode       ActionCode
		ActionArgs       map[string]string
		Recommendation   string
		EvidenceComments []string
	}{output.RuleID, output.ResultType, output.Urgency, nextHandlerUserID, output.ActionRequired, output.ActionCode, output.ActionArgs, output.Recommendation, output.EvidenceIDs})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// shouldWriteAbee excludes operation tasks and only permits actionable yellow/red
// daily scan results to create Abee comments. All real-time triggers update results only.
func shouldWriteAbee(job taskenginestore.CalculationJob, output RuleOutput, taskKind string, _, _ string) bool {
	if taskKind == "operation" {
		return false
	}
	return job.TriggerType == "DAILY_SCAN" && output.ActionRequired &&
		(output.Urgency == UrgencyYellow || output.Urgency == UrgencyRed)
}

func abeeReason(job taskenginestore.CalculationJob, shouldWrite bool, taskKind string, _, _ string) string {
	if taskKind == "operation" {
		return "OPERATION_TASK_NOT_REQUIRED"
	}
	if job.TriggerType == "DAILY_SCAN" {
		if !shouldWrite {
			return "DAILY_SCAN_GREEN_NOT_REQUIRED"
		}
		return "DAILY_SCAN_ACTION_REQUIRED"
	}
	if job.TriggerType == string(taskenginev1.TriggerManualReplay) {
		return "MANUAL_REPLAY_ONLY"
	}
	switch job.TriggerType {
	case string(taskenginev1.TriggerWorkItemFieldChanged), string(taskenginev1.TriggerRequirementFieldChanged):
		return "FIELD_RECALCULATION_ONLY"
	default:
		return "NOT_REQUIRED"
	}
}

func aiPluginStatus(job taskenginestore.CalculationJob, indicatorCount int) string {
	if job.ContextCompleteness == "PARTIAL_AI_FAILED" {
		return "FAILED"
	}
	if indicatorCount > 0 {
		return "SUCCEEDED"
	}
	if job.AIJobID == "" {
		return "NOT_APPLICABLE"
	}
	return "NO_VALID_RESULT"
}

func traceHeaders(traceparent string) map[string]string {
	if strings.TrimSpace(traceparent) == "" {
		return nil
	}
	return map[string]string{"traceparent": strings.TrimSpace(traceparent)}
}

func headerValue(headers map[string]string, wanted string) string {
	for key, value := range headers {
		if strings.EqualFold(strings.TrimSpace(key), wanted) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func int64Pointer(value int64) *int64       { return &value }
func boolPointer(value bool) *bool          { return &value }
func float64Pointer(value float64) *float64 { return &value }
