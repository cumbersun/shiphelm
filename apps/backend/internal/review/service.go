package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/gorm"
)

type AIExecutor interface {
	Execute(context.Context, ReviewSourceSnapshot, string, string, string, string) (*LimenExecution, error)
}

type AIExecutorWithThreadObserver interface {
	ExecuteWithThreadObserver(context.Context, ReviewSourceSnapshot, string, string, string, string, LimenThreadCreatedObserver) (*LimenExecution, error)
}

type AIResultRecoverer interface {
	RecoverInformation(context.Context, string, string, string, string, string) (*LimenExecution, error)
}

type ConfirmationPGFinalizer func(context.Context, *gorm.DB, string, time.Time, string) error
type ConfirmationPGWriter func(context.Context, *gorm.DB, string, RequirementInfoValues, time.Time, string) (RequirementInfoValues, error)

type Service struct {
	db                    *gorm.DB
	store                 *MongoStore
	client                AIExecutor
	timeout               time.Duration
	now                   func() time.Time
	confirmationFinalizer ConfirmationPGFinalizer
	confirmationWriter    ConfirmationPGWriter
	confirmationGuard     func(context.Context, *gorm.DB, string) error
}

const insertRequirementInfoReviewConfirmationAuditSQL = `
	INSERT INTO audit_logs (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at)
	VALUES ('REQUIREMENT', ?, 'REQUIREMENT_INFO_REVIEW_CONFIRMED', NULLIF(?, '')::uuid, NULLIF(?, ''), NULL, ?::jsonb, ?::jsonb, ?)
`

const reviewFinalizationTimeout = 10 * time.Second

// NewFinalizationContext preserves trace values while giving persistence a
// short, independent window after the AI execution context has expired.
func NewFinalizationContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(parent), reviewFinalizationTimeout)
}

func (s *Service) SetConfirmationFinalizer(finalizer ConfirmationPGFinalizer) {
	s.confirmationFinalizer = finalizer
}

// SetConfirmationGuard coordinates source eligibility locks before the
// existing requirement/work-item row locks in the confirmation transaction.
func (s *Service) SetConfirmationGuard(guard func(context.Context, *gorm.DB, string) error) {
	s.confirmationGuard = guard
}

func (s *Service) SetConfirmationWriter(writer ConfirmationPGWriter) {
	s.confirmationWriter = writer
}

func NewService(db *gorm.DB, mongoDB *mongo.Database, client AIExecutor, timeout time.Duration) *Service {
	if timeout <= 0 {
		timeout = DefaultAttemptTimeout
	}
	return &Service{db: db, store: NewMongoStore(mongoDB), client: client, timeout: timeout, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) TriggerAsync(input TriggerInput) error {
	if s.store == nil {
		return NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	instance, err := s.store.GetInstanceByWorkItem(context.Background(), input.WorkItemID)
	if err != nil {
		return normalizeStoreError(err)
	}
	currentValues := map[string]any{}
	if instance != nil && instance.CurrentValues != nil {
		currentValues = instance.CurrentValues
	}
	snapshot, err := BuildSourceSnapshot(context.Background(), s.db, input.RequirementID, currentValues)
	if err != nil {
		return err
	}
	_, round, err := s.store.EnsureRound(context.Background(), input, snapshot)
	if err != nil {
		return normalizeStoreError(err)
	}
	if round == nil || round.ManualReview || len(round.Attempts) == 0 || round.Attempts[len(round.Attempts)-1].Status != AttemptQueued {
		return nil
	}
	if input.SkipAutomaticAI {
		logx.Infof("[requirement-review] automatic AI skipped requirement=%s workItem=%s actor=%s reason=USER_WHITELIST", input.RequirementID, input.WorkItemID, input.ActorUserID)
		return normalizeStoreError(s.store.MarkAttemptFailedForManualConfirmation(context.Background(), round.RoundID, round.CurrentAttemptNo, ReviewAttemptError{
			Code: "AI_PROVIDER_ERROR", Message: "automatic information review skipped by user whitelist",
		}))
	}
	go s.execute(round.RoundID, round.CurrentAttemptNo)
	return nil
}

func (s *Service) execute(roundID string, attemptNo int) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	started := s.now()
	if err := s.store.MarkAttemptRunning(ctx, roundID, attemptNo, started); err != nil {
		logx.Errorf("[requirement-review] AI start failed round=%s attempt=%d step=mark_running err=%v", roundID, attemptNo, err)
		return
	}
	round, err := s.store.GetRound(ctx, roundID)
	if err != nil {
		logx.Errorf("[requirement-review] AI start failed round=%s attempt=%d step=load_round err=%v", roundID, attemptNo, err)
		return
	}
	if round == nil || len(round.Attempts) == 0 {
		attemptCount := 0
		if round != nil {
			attemptCount = len(round.Attempts)
		}
		logx.Errorf("[requirement-review] AI start failed round=%s attempt=%d step=validate_round round_missing=%t attempt_count=%d", roundID, attemptNo, round == nil, attemptCount)
		return
	}
	attempt := round.Attempts[len(round.Attempts)-1]
	logx.Infof("[requirement-review] AI started requirement=%s workItem=%s round=%s attempt=%d trace=%s", round.RequirementID, round.WorkItemID, roundID, attemptNo, attempt.TraceID)
	if s.client == nil {
		_ = s.store.MarkAttemptFailedForManualConfirmation(context.Background(), roundID, attemptNo, ReviewAttemptError{Code: "AI_CONFIG_ERROR", Message: "AI client is not configured"})
		logx.Errorf("[requirement-review] AI failed requirement=%s workItem=%s round=%s attempt=%d trace=%s code=AI_CONFIG_ERROR message=%q retryable=false manual_fallback=true duration_ms=%d",
			round.RequirementID, round.WorkItemID, roundID, attemptNo, attempt.TraceID, "AI client is not configured", s.now().Sub(started).Milliseconds())
		return
	}
	gateUserID := ""
	if attempt.TriggeredBy.UserID != nil {
		gateUserID = strings.TrimSpace(*attempt.TriggeredBy.UserID)
	}
	result, execErr := s.recoverPreviousAttempt(ctx, round)
	if result == nil && execErr == nil {
		if executor, ok := s.client.(AIExecutorWithThreadObserver); ok {
			result, execErr = executor.ExecuteWithThreadObserver(ctx, round.SourceSnapshot, attempt.TraceID, attempt.MessageID, gateUserID, round.WorkItemID, func(threadID string) error {
				return s.store.SetAttemptProviderIDs(ctx, roundID, attemptNo, threadID, "", 0, 0)
			})
		} else {
			result, execErr = s.client.Execute(ctx, round.SourceSnapshot, attempt.TraceID, attempt.MessageID, gateUserID, round.WorkItemID)
		}
	}
	finalizeCtx, cancelFinalize := NewFinalizationContext(ctx)
	defer cancelFinalize()
	if execErr != nil {
		failure := ReviewAttemptError{Code: "AI_PROVIDER_ERROR", Message: "AI execution failed", Retryable: true}
		var threadID, repairMessageID string
		var runCount, repairCount int
		if typed, ok := execErr.(*LimenExecutionError); ok {
			threadID = typed.ThreadID
			repairMessageID = typed.FormatRepairMessageID
			runCount = typed.RunCount
			repairCount = typed.FormatRepairCount
			if err := s.store.SetAttemptProviderIDs(finalizeCtx, roundID, attemptNo, threadID, repairMessageID, runCount, repairCount); err != nil {
				logx.Errorf("[requirement-review] persist provider metadata failed round=%s attempt=%d thread=%s runs=%d repair=%d err=%v", roundID, attemptNo, threadID, runCount, repairCount, err)
			}
		}
		if typed, ok := execErr.(*LimenExecutionError); ok {
			failure.Code = typed.Code
			failure.Message = typed.Message
		} else if errors.Is(execErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			failure.Code = "AI_EXECUTION_TIMEOUT"
			failure.Message = "review execution exceeded the platform deadline"
		} else {
			failure.Message = execErr.Error()
		}
		failure.Retryable = false
		if err := s.store.MarkAttemptFailedForManualConfirmation(finalizeCtx, roundID, attemptNo, failure); err != nil {
			logx.Errorf("[requirement-review] persist AI failure failed round=%s attempt=%d code=%s err=%v", roundID, attemptNo, failure.Code, err)
		}
		logx.Errorf("[requirement-review] AI failed requirement=%s workItem=%s round=%s attempt=%d trace=%s code=%s message=%q thread=%s repair_message=%s runs=%d repair=%d retryable=%t manual_fallback=true duration_ms=%d",
			round.RequirementID, round.WorkItemID, roundID, attemptNo, attempt.TraceID, failure.Code, failure.Message,
			threadID, repairMessageID, runCount, repairCount, failure.Retryable, s.now().Sub(started).Milliseconds())
		return
	}
	if err := s.store.SetAttemptProviderIDs(finalizeCtx, roundID, attemptNo, result.ThreadID, result.FormatRepairMessageID, result.RunCount, result.FormatRepairCount); err != nil {
		logx.Errorf("[requirement-review] persist provider metadata failed round=%s attempt=%d thread=%s runs=%d repair=%d err=%v", roundID, attemptNo, result.ThreadID, result.RunCount, result.FormatRepairCount, err)
	}
	if err := s.store.MarkAttemptSucceeded(finalizeCtx, roundID, attemptNo, result.Suggestion); err != nil {
		logx.Errorf("[requirement-review] discard stale AI result round=%s attempt=%d err=%v", roundID, attemptNo, err)
		return
	}
	logx.Infof("[requirement-review] AI succeeded requirement=%s workItem=%s round=%s attempt=%d trace=%s thread=%s runs=%d repair=%d duration_ms=%d", round.RequirementID, round.WorkItemID, roundID, attemptNo, attempt.TraceID, result.ThreadID, result.RunCount, result.FormatRepairCount, s.now().Sub(started).Milliseconds())
}

func (s *Service) recoverPreviousAttempt(ctx context.Context, round *AIReviewRound) (*LimenExecution, error) {
	if round == nil || len(round.Attempts) < 2 {
		return nil, nil
	}
	recoverer, ok := s.client.(AIResultRecoverer)
	if !ok {
		return nil, nil
	}
	previous := round.Attempts[len(round.Attempts)-2]
	if previous.Status != AttemptFailed || strings.TrimSpace(previous.ThreadID) == "" {
		return nil, nil
	}
	gateUserID := ""
	if previous.TriggeredBy.UserID != nil {
		gateUserID = strings.TrimSpace(*previous.TriggeredBy.UserID)
	}
	if gateUserID == "" {
		return nil, nil
	}
	result, err := recoverer.RecoverInformation(ctx, previous.ThreadID, previous.TraceID, previous.MessageID, gateUserID, round.WorkItemID)
	if err != nil {
		logx.Infof("[requirement-review] previous result recovery failed; starting fresh AI review round=%s previous_attempt=%d thread=%s err=%v", round.RoundID, previous.AttemptNo, previous.ThreadID, err)
		return nil, nil
	}
	logx.Infof("[requirement-review] recovered previous result round=%s previous_attempt=%d thread=%s", round.RoundID, previous.AttemptNo, previous.ThreadID)
	return result, nil
}

func (s *Service) Retry(ctx context.Context, workItemID, roundID, actorUserID string) (*AIReviewRound, error) {
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if workItem.ReviewType != TypeRequirementInfo {
		return nil, NewError(409, "REVIEW_TYPE_UNSUPPORTED", "this review type is not implemented in phase one", false)
	}
	if strings.EqualFold(workItem.RequirementStatus, "TERMINATED") {
		return nil, NewError(409, "REQUIREMENT_TERMINATED", "terminated requirement cannot be retried", false)
	}
	instance, err := s.store.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if instance == nil || instance.CurrentRoundID == nil {
		if strings.TrimSpace(roundID) != "" {
			return nil, NewError(409, "REVIEW_ROUND_STALE", "review round does not exist", false)
		}
		input, loadErr := s.loadTriggerInputForMissingInstance(ctx, workItemID, actorUserID)
		if loadErr != nil {
			return nil, loadErr
		}
		if err := s.TriggerAsync(input); err != nil {
			return nil, err
		}
		instance, err = s.store.GetInstanceByWorkItem(ctx, workItemID)
		if err != nil {
			return nil, normalizeStoreError(err)
		}
		if instance == nil || instance.CurrentRoundID == nil {
			return nil, NewError(503, "REVIEW_INITIALIZATION_FAILED", "review execution was not initialized", true)
		}
		round, loadErr := s.store.GetRound(ctx, *instance.CurrentRoundID)
		if loadErr != nil {
			return nil, normalizeStoreError(loadErr)
		}
		if round == nil {
			return nil, NewError(503, "REVIEW_INITIALIZATION_FAILED", "review round was not initialized", true)
		}
		return round, nil
	}
	if strings.TrimSpace(roundID) == "" {
		return nil, NewError(400, "ROUND_ID_REQUIRED", "roundId is required", false)
	}
	if instance.CurrentRoundID == nil || *instance.CurrentRoundID != roundID {
		return nil, NewError(409, "REVIEW_ROUND_STALE", "only the current round can be retried", false)
	}
	round, err := s.store.GetRound(ctx, roundID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if round == nil {
		return nil, NewError(409, "REVIEW_ROUND_STALE", "review round does not exist", false)
	}
	if expired, expireErr := s.store.ExpireCurrentAttempt(ctx, round, s.now()); expireErr != nil {
		return nil, normalizeStoreError(expireErr)
	} else if expired {
		round, err = s.store.GetRound(ctx, roundID)
		if err != nil {
			return nil, normalizeStoreError(err)
		}
		if round == nil {
			return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review round disappeared during retry", true)
		}
	}
	if round.Status == RoundPendingConfirm || round.Status == RoundConfirming || round.Status == RoundCompleted {
		return nil, NewError(409, "AI_ALREADY_SUCCEEDED", "AI execution already succeeded", false)
	}
	if len(round.Attempts) == 0 {
		return nil, NewError(409, "AI_EXECUTION_IN_PROGRESS", "review attempt is unavailable", false)
	}
	last := round.Attempts[len(round.Attempts)-1]
	if last.Status == AttemptQueued || last.Status == AttemptRunning {
		return nil, NewError(409, "AI_EXECUTION_IN_PROGRESS", "AI execution is still in progress", false)
	}
	if last.Status == AttemptSucceeded {
		return nil, NewError(409, "AI_ALREADY_SUCCEEDED", "AI execution already succeeded", false)
	}
	attempt, err := s.newAttempt(round.CurrentAttemptNo+1, "user", actorUserID)
	if err != nil {
		return nil, err
	}
	updated, err := s.store.AppendRetryAttempt(ctx, roundID, attempt)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	go s.execute(roundID, updated.CurrentAttemptNo)
	return updated, nil
}

func (s *Service) GetCurrent(ctx context.Context, workItemID string, canRetry, canConfirm bool) (*CurrentReview, error) {
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	base := &CurrentReview{WorkItemID: workItemID, ReviewType: workItem.ReviewType, TaskStatus: workItem.Status, Permissions: map[string]bool{"canRetry": canRetry, "canConfirm": canConfirm}}
	if workItem.ReviewType == TypeRequirementQuality {
		base.ReviewStatus = InstancePending
		base.Permissions["canRetry"] = false
		base.Permissions["canConfirm"] = false
		return base, nil
	}
	base.LatestSites = append([]string{}, workItem.Sites...)
	base.LatestInfoFields = cloneRequirementInfoFields(workItem.InfoFields)
	if strings.EqualFold(workItem.RequirementStatus, "TERMINATED") {
		snapshot, err := BuildSourceSnapshot(ctx, s.db, workItem.RequirementID, nil)
		if err != nil {
			return nil, err
		}
		base.ReviewStatus = InstancePending
		base.SourceSnapshot = snapshot
		base.Permissions["canRetry"] = false
		base.Permissions["canConfirm"] = false
		return base, nil
	}
	if workItem.Status == "pending" {
		base.ReviewStatus = InstancePending
		base.Permissions["canRetry"] = false
		base.Permissions["canConfirm"] = false
		return base, nil
	}
	if workItem.Status == "completed" && workItem.AutoPassed {
		base.ReviewStatus = InstanceCompleted
		base.Permissions["canRetry"] = false
		base.Permissions["canConfirm"] = false
		return base, nil
	}
	instance, err := s.store.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if instance == nil || instance.CurrentRoundID == nil {
		if workItem.Status == "in_progress" {
			base.ReviewStatus = InstanceWaitingAI
			base.AIStatus = AttemptFailed
			base.Error = &ReviewAttemptError{Code: "REVIEW_INITIALIZATION_FAILED", Message: "review execution was not initialized", Retryable: true}
			base.Permissions["canRetry"] = canRetry
		} else {
			base.ReviewStatus = InstancePending
			base.Permissions["canRetry"] = false
		}
		base.Permissions["canConfirm"] = false
		return base, nil
	}
	base.ReviewStatus = instance.Status
	round, err := s.store.GetRound(ctx, *instance.CurrentRoundID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if round == nil {
		return nil, NewError(503, "REVIEW_INITIALIZATION_FAILED", "current review round is unavailable", true)
	}
	if isLegacyInformationFailure(round) {
		last := round.Attempts[len(round.Attempts)-1]
		promoted, promoteErr := s.store.PromoteLegacyFailureForManualConfirmation(ctx, round.RoundID, round.InstanceID, last.AttemptNo, last.Error)
		if promoteErr != nil {
			return nil, normalizeStoreError(promoteErr)
		}
		if promoted {
			normalizeLegacyInformationFailure(round)
			logx.Infof("[requirement-review] legacy AI failure promoted to manual confirmation requirement=%s workItem=%s round=%s attempt=%d", round.RequirementID, round.WorkItemID, round.RoundID, last.AttemptNo)
		} else {
			round, err = s.store.GetRound(ctx, round.RoundID)
			if err != nil {
				return nil, normalizeStoreError(err)
			}
			if round == nil {
				return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review round disappeared during legacy failure recovery", true)
			}
		}
	}
	if expired, expireErr := s.store.ExpireCurrentAttempt(ctx, round, s.now()); expireErr != nil {
		return nil, normalizeStoreError(expireErr)
	} else if expired {
		round, err = s.store.GetRound(ctx, round.RoundID)
		if err != nil {
			return nil, normalizeStoreError(err)
		}
		if round == nil {
			return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review round disappeared during status refresh", true)
		}
	}
	if round.Status == RoundConfirming && round.ConfirmRequest != nil && workItem.Status == "completed" {
		if err := s.store.MarkCompleted(ctx, round.RoundID, *round.ConfirmRequest); err != nil {
			return nil, normalizeStoreError(err)
		}
		round, err = s.store.GetRound(ctx, round.RoundID)
		if err != nil {
			return nil, normalizeStoreError(err)
		}
		if round == nil {
			return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review round disappeared during confirmation recovery", true)
		}
		base.ReviewStatus = InstanceCompleted
	}
	base.CurrentRound = round
	if round.ManualFallback {
		base.ReviewStatus = round.Status
	}
	base.SourceSnapshot = round.SourceSnapshot
	if usesLatestInformationContent(round) && round.Status == RoundPendingConfirm && workItem.Status != "completed" {
		content, err := loadRequirementInfoContent(ctx, s.db, workItem.RequirementID)
		if err != nil {
			return nil, err
		}
		base.LatestContent = content
	}
	base.AISuggestion = round.AISuggestion
	base.Confirmation = round.Confirmation
	if len(round.Attempts) > 0 {
		last := round.Attempts[len(round.Attempts)-1]
		base.AIStatus = last.Status
		base.Error = last.Error
	}
	base.Permissions["canRetry"] = canRetry && base.AIStatus == AttemptFailed && !round.ManualFallback
	base.Permissions["canConfirm"] = canConfirm && round.Status == RoundPendingConfirm && canConfirmInformationRound(round)
	return base, nil
}

func (s *Service) Confirm(ctx context.Context, workItemID, roundID, actorUserID, actorName string, values RequirementInfoValues, expectedContent *RequirementInfoContent, expectedSites *[]string, expectedInfoFields ...*RequirementInfoFields) (*ReviewConfirmation, error) {
	values = NormalizeRequirementInfoValues(values)
	if err := ValidateRequirementInfoValues(values); err != nil {
		return nil, NewError(400, "VALIDATION_FAILED", err.Error(), false)
	}
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if workItem.ReviewType != TypeRequirementInfo {
		return nil, NewError(409, "REVIEW_TYPE_UNSUPPORTED", "this review type is not implemented in phase one", false)
	}
	instance, err := s.store.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if instance == nil || instance.CurrentRoundID == nil || *instance.CurrentRoundID != roundID {
		return nil, NewError(409, "REVIEW_ROUND_STALE", "only the current round can be confirmed", false)
	}
	round, err := s.store.GetRound(ctx, roundID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if round == nil {
		return nil, NewError(404, "REVIEW_ROUND_NOT_FOUND", "review round not found", false)
	}
	if round.Status == RoundCompleted && round.Confirmation != nil {
		return round.Confirmation, nil
	}
	if round.Status != RoundPendingConfirm && round.Status != RoundConfirming {
		return nil, NewError(409, "AI_EXECUTION_REQUIRED", "AI execution must succeed before confirmation", false)
	}
	if !canConfirmInformationRound(round) {
		return nil, NewError(409, "AI_EXECUTION_REQUIRED", "AI execution must succeed before confirmation", false)
	}
	if round.Status == RoundPendingConfirm {
		if err := ValidateSites(values.Sites, true); err != nil {
			return nil, NewError(400, "VALIDATION_FAILED", err.Error(), false)
		}
		if expectedSites == nil {
			return nil, NewError(409, "REVIEW_SITES_CHANGED", "", false)
		}
	}
	if usesLatestInformationContent(round) && round.Status == RoundPendingConfirm && expectedContent == nil {
		return nil, NewError(409, "REVIEW_CONTENT_CHANGED", "", false)
	}
	var infoFieldsBaseline *RequirementInfoFields
	if round.Status == RoundPendingConfirm {
		if len(expectedInfoFields) > 0 {
			infoFieldsBaseline = cloneRequirementInfoFields(expectedInfoFields[0])
		}
		if infoFieldsBaseline == nil {
			if !infoFieldsUnset(workItem.InfoFields) {
				return nil, NewError(409, "REVIEW_INFO_FIELDS_CHANGED", "", false)
			}
			// Legacy pages with entirely unset fields keep their confirmation path,
			// but the all-NULL baseline is still checked under the requirement lock.
			infoFieldsBaseline = &RequirementInfoFields{}
		}
	}
	confirmation := ReviewConfirmation{}
	if round.Status == RoundConfirming {
		if round.ConfirmRequest == nil {
			return nil, NewError(409, "CONFIRMATION_RECOVERY_FAILED", "confirmation request is unavailable", true)
		}
		confirmation = *round.ConfirmRequest
		var completed bool
		if err := s.db.WithContext(ctx).Raw("SELECT status = 'completed' FROM work_items WHERE id = ? AND deleted_at IS NULL", workItemID).Scan(&completed).Error; err != nil {
			return nil, err
		}
		if completed {
			if err := s.store.MarkCompleted(ctx, roundID, confirmation); err != nil {
				return nil, normalizeStoreError(err)
			}
			return &confirmation, nil
		}
		if confirmation.ExpectedInfoFields == nil {
			confirmation.ExpectedInfoFields = historicalRequirementInfoFieldsBaseline(round.SourceSnapshot)
		}
		if err := s.validateConfirmPreconditions(ctx, s.db, workItem, false); err != nil {
			if revertErr := s.store.RevertConfirming(ctx, roundID, confirmation); revertErr != nil {
				return nil, normalizeStoreError(revertErr)
			}
			return nil, err
		}
	} else {
		if err := s.validateConfirmPreconditions(ctx, s.db, workItem, false); err != nil {
			return nil, err
		}
		sitesBaseline := append([]string{}, (*expectedSites)...)
		confirmation = ReviewConfirmation{
			ExpectedInfoFields: infoFieldsBaseline,
			ExpectedContent:    expectedContent,
			ExpectedSites:      &sitesBaseline,
			ConfirmedValues:    values,
			FieldChanges:       buildFieldChanges(round.SourceSnapshot, round.AISuggestion, values),
			ConfirmedBy:        map[string]string{"userId": actorUserID, "userName": actorName},
			ConfirmedAt:        s.now(),
		}
		if _, err := s.store.MarkConfirming(ctx, roundID, confirmation); err != nil {
			return nil, normalizeStoreError(err)
		}
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if s.confirmationGuard != nil {
			if err := s.confirmationGuard(ctx, tx, workItem.RequirementID); err != nil {
				return err
			}
		}
		confirmedValues := confirmation.ConfirmedValues
		if err := s.validateConfirmPreconditions(ctx, tx, workItem, true, confirmation.ExpectedInfoFields); err != nil {
			return err
		}
		// Re-read sites after the existing requirement lock. A sidebar save may
		// have committed after the work item was loaded. Older in-flight
		// confirmations predate this baseline and retain their recovery path.
		if err := validateRequirementSitesBaseline(ctx, tx, workItem.RequirementID, confirmation.ExpectedSites); err != nil {
			return err
		}
		// Historical confirmations already in progress may predate content baselines.
		if round.ManualReview || confirmation.ExpectedContent != nil {
			current, err := loadRequirementInfoContent(ctx, tx, workItem.RequirementID)
			if err != nil {
				return err
			}
			if err := validateRequirementInfoContent(current, confirmation.ExpectedContent, confirmedValues); err != nil {
				return err
			}
		}
		if s.confirmationWriter != nil {
			var err error
			confirmedValues, err = s.confirmationWriter(ctx, tx, workItem.RequirementID, confirmedValues, confirmation.ConfirmedAt, actorUserID)
			if err != nil {
				return err
			}
			confirmation.ConfirmedValues = confirmedValues
			confirmation.FieldChanges = buildFieldChanges(round.SourceSnapshot, round.AISuggestion, confirmedValues)
		} else if err := tx.Exec("UPDATE requirements SET title = ?, description = ?, priority = ?, updated_at = ?, updated_by = ? WHERE id = ? AND deleted_at IS NULL", confirmedValues.Title, confirmedValues.Description, confirmedValues.Priority, confirmation.ConfirmedAt, actorUserID, workItem.RequirementID).Error; err != nil {
			return err
		}
		result := tx.Exec("UPDATE work_items SET status = 'completed', completed_at = ?, updated_at = ?, updated_by = ? WHERE id = ? AND work_item_type = 'review' AND status <> 'completed' AND deleted_at IS NULL", confirmation.ConfirmedAt, confirmation.ConfirmedAt, actorUserID, workItemID)
		if result.Error != nil {
			return result.Error
		}
		previous, _ := json.Marshal(map[string]any{"sourceSnapshot": round.SourceSnapshot})
		contextValue, _ := json.Marshal(map[string]any{
			"requirementId": workItem.RequirementID, "workItemId": workItemID, "roundId": roundID,
			"reviewType": TypeRequirementInfo, "fieldChanges": confirmation.FieldChanges,
		})
		if err := tx.Exec(
			insertRequirementInfoReviewConfirmationAuditSQL,
			workItem.RequirementID,
			actorUserID,
			actorName,
			string(previous),
			string(contextValue),
			confirmation.ConfirmedAt,
		).Error; err != nil {
			return err
		}
		if s.confirmationFinalizer != nil {
			return s.confirmationFinalizer(ctx, tx, workItem.RequirementID, confirmation.ConfirmedAt, actorUserID)
		}
		return nil
	})
	if err != nil {
		var completed bool
		checkErr := s.db.WithContext(ctx).Raw("SELECT status = 'completed' FROM work_items WHERE id = ? AND deleted_at IS NULL", workItemID).Scan(&completed).Error
		if checkErr == nil && completed {
			if finalizeErr := s.store.MarkCompleted(context.Background(), roundID, confirmation); finalizeErr == nil {
				return &confirmation, nil
			}
		}
		if revertErr := s.store.RevertConfirming(context.Background(), roundID, confirmation); revertErr != nil {
			return nil, normalizeStoreError(revertErr)
		}
		return nil, err
	}
	if err := s.store.MarkCompleted(context.Background(), roundID, confirmation); err != nil {
		logx.Errorf("[requirement-review] PG confirmed but Mongo finalize failed workItem=%s round=%s err=%v", workItemID, roundID, err)
		return &confirmation, nil
	}
	return &confirmation, nil
}

func canConfirmInformationRound(round *AIReviewRound) bool {
	if round == nil || (round.Status != RoundPendingConfirm && round.Status != RoundConfirming) {
		return false
	}
	if round.ManualReview && round.ReviewType == TypeRequirementInfo {
		return true
	}
	if len(round.Attempts) == 0 {
		return false
	}
	status := round.Attempts[len(round.Attempts)-1].Status
	return status == AttemptSucceeded || (round.ManualFallback && status == AttemptFailed)
}

func isLegacyInformationFailure(round *AIReviewRound) bool {
	if round == nil || round.Status != RoundWaitingAI || round.ManualFallback || len(round.Attempts) == 0 {
		return false
	}
	return round.Attempts[len(round.Attempts)-1].Status == AttemptFailed
}

func normalizeLegacyInformationFailure(round *AIReviewRound) bool {
	if !isLegacyInformationFailure(round) {
		return false
	}
	round.Status = RoundPendingConfirm
	round.ManualFallback = true
	if round.Attempts[len(round.Attempts)-1].Error != nil {
		round.Attempts[len(round.Attempts)-1].Error.Retryable = false
	}
	return true
}

func (s *Service) validateConfirmPreconditions(ctx context.Context, db *gorm.DB, workItem *workItemRecord, lock bool, expectedInfoFields ...*RequirementInfoFields) error {
	if db == nil || workItem == nil {
		return NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}
	lockClause := ""
	if lock {
		lockClause = " FOR UPDATE"
	}
	var requirement struct {
		InfoFields requirementInfoFieldsRow `gorm:"embedded"`
		ID         string                   `gorm:"column:id"`
		Status     string                   `gorm:"column:status"`
	}
	columns := "id::text AS id, status"
	var baseline *RequirementInfoFields
	if lock && len(expectedInfoFields) > 0 && expectedInfoFields[0] != nil {
		baseline = expectedInfoFields[0]
		columns += ", info_review_requirement_type, info_review_complexity, info_review_client_types"
	}
	if err := db.WithContext(ctx).Raw("SELECT "+columns+" FROM requirements WHERE id = ? AND deleted_at IS NULL"+lockClause, workItem.RequirementID).Scan(&requirement).Error; err != nil {
		return err
	}
	if requirement.ID == "" {
		return NewError(404, "REQUIREMENT_NOT_FOUND", "requirement not found", false)
	}
	if strings.EqualFold(requirement.Status, "TERMINATED") {
		return NewError(409, "REQUIREMENT_TERMINATED", "terminated requirement cannot be confirmed", false)
	}
	if baseline != nil && !sameRequirementInfoFields(requirement.InfoFields.values(), baseline) {
		return NewError(409, "REVIEW_INFO_FIELDS_CHANGED", "", false)
	}
	return nil
}

func (s *Service) Supersede(ctx context.Context, workItemID string) error {
	if s.store == nil {
		return nil
	}
	return s.store.SupersedeByWorkItem(ctx, workItemID)
}

func (s *Service) SupersedeBefore(ctx context.Context, workItemID string, cutoff time.Time) error {
	if s.store == nil {
		return nil
	}
	return s.store.SupersedeByWorkItemBefore(ctx, workItemID, cutoff)
}

func (s *Service) ListRounds(ctx context.Context, workItemID string, offset, limit int) (*RoundList, error) {
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if workItem.ReviewType == TypeRequirementQuality {
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if offset < 0 {
			offset = 0
		}
		return &RoundList{Items: []ReviewRoundSummary{}, Total: 0, Offset: offset, Limit: limit}, nil
	}
	result, err := s.store.ListRounds(ctx, workItemID, offset, limit)
	return result, normalizeStoreError(err)
}

func (s *Service) GetRound(ctx context.Context, workItemID, roundID string) (*AIReviewRound, error) {
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if workItem.ReviewType == TypeRequirementQuality {
		return nil, NewError(404, "REVIEW_ROUND_NOT_FOUND", "review round not found", false)
	}
	round, err := s.store.GetRound(ctx, roundID)
	if err != nil {
		return nil, normalizeStoreError(err)
	}
	if round == nil || round.WorkItemID != workItemID {
		return nil, NewError(404, "REVIEW_ROUND_NOT_FOUND", "review round not found", false)
	}
	return round, nil
}

type workItemRecord struct {
	InfoFields        *RequirementInfoFields
	Sites             []string
	ID                string
	RequirementID     string
	NodeID            string
	NodeCode          string
	Status            string
	ReviewType        string
	CompletedAt       sql.NullTime
	RequirementStatus string
	AutoPassed        bool
}

func (s *Service) loadWorkItem(ctx context.Context, workItemID string) (*workItemRecord, error) {
	if s.db == nil {
		return nil, NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}
	var row struct {
		InfoFields        requirementInfoFieldsRow `gorm:"embedded"`
		Sites             pq.StringArray           `gorm:"column:info_review_sites;type:text[]"`
		ID                string                   `gorm:"column:id"`
		RequirementID     string                   `gorm:"column:requirement_id"`
		NodeID            string                   `gorm:"column:requirement_node_id"`
		NodeCode          string                   `gorm:"column:node_code"`
		Status            string                   `gorm:"column:status"`
		ReviewType        string                   `gorm:"column:review_type"`
		CompletedAt       sql.NullTime             `gorm:"column:completed_at"`
		RequirementStatus string                   `gorm:"column:requirement_status"`
		AutoPassed        bool                     `gorm:"column:auto_passed"`
	}
	// Auto-pass writes the same completion timestamp to the node, task and audit.
	// Compare persisted timestamps (PostgreSQL precision), not the nanosecond JSON string.
	// A past auto-pass must not hide a later manual review after rollback.
	err := s.db.WithContext(ctx).Raw(`
		SELECT wi.id, wi.requirement_id, wi.requirement_node_id, wi.status, r.info_review_sites,
		       r.info_review_requirement_type, r.info_review_complexity, r.info_review_client_types,
		       wi.extra #>> '{review,reviewType}' AS review_type,
		       rn.node_code, rn.completed_at, r.status AS requirement_status,
		       EXISTS (
		           SELECT 1 FROM audit_logs al
		           WHERE al.action_type = 'REQUIREMENT_INFO_REVIEW_AUTO_PASSED'
		             AND al.context ->> 'workItemId' = wi.id::text
		             AND wi.status = 'completed'
		             AND wi.completed_at = rn.completed_at
		             AND al.created_at = rn.completed_at
		       ) AS auto_passed
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL
		WHERE wi.id = ? AND wi.work_item_type = 'review' AND wi.deleted_at IS NULL
	`, workItemID).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if row.ID == "" {
		return nil, NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "review work item not found", false)
	}
	return &workItemRecord{InfoFields: row.InfoFields.values(), Sites: append([]string{}, row.Sites...), ID: row.ID, RequirementID: row.RequirementID, NodeID: row.NodeID, NodeCode: row.NodeCode, Status: row.Status, ReviewType: row.ReviewType, CompletedAt: row.CompletedAt, RequirementStatus: row.RequirementStatus, AutoPassed: row.AutoPassed}, nil
}

func (s *Service) loadTriggerInputForMissingInstance(ctx context.Context, workItemID, actorUserID string) (TriggerInput, error) {
	workItem, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return TriggerInput{}, err
	}
	if workItem.ReviewType != TypeRequirementInfo || !workItem.CompletedAt.Valid || workItem.Status != "in_progress" {
		return TriggerInput{}, NewError(409, "REVIEW_NOT_STARTED", "review node is not completed", false)
	}
	completedAt := workItem.CompletedAt.Time.UTC()
	return TriggerInput{
		RequirementID: workItem.RequirementID, WorkItemID: workItem.ID, RequirementNodeID: workItem.NodeID,
		NodeCode: workItem.NodeCode, CompletedAt: completedAt, CompletionVersion: completedAt.Format(time.RFC3339Nano), ActorUserID: actorUserID,
	}, nil
}

func (s *Service) newAttempt(number int, actorType, actorUserID string) (ReviewAttempt, error) {
	messageID, err := NewMessageID()
	if err != nil {
		return ReviewAttempt{}, err
	}
	traceID, err := NewTraceID()
	if err != nil {
		return ReviewAttempt{}, err
	}
	now := s.now()
	var userID *string
	if strings.TrimSpace(actorUserID) != "" {
		value := strings.TrimSpace(actorUserID)
		userID = &value
	}
	return ReviewAttempt{
		AttemptNo: number, Status: AttemptQueued, TraceID: traceID, MessageID: messageID,
		QueuedAt: now, ExpiresAt: now.Add(s.timeout), TriggeredBy: ReviewAttemptActor{Type: actorType, UserID: userID},
	}, nil
}

func buildFieldChanges(snapshot ReviewSourceSnapshot, suggestion *AISuggestion, values RequirementInfoValues) []FieldChange {
	confirmed := values.AIValues()
	aiValues := ConfirmValues{}
	if suggestion != nil {
		aiValues = suggestion.Values
	}
	fields := []struct {
		name      string
		source    any
		confirmed any
		ai        any
	}{
		{"title", snapshot.EditableFields.Title, confirmed.Title, aiValues.Title},
		{"description", snapshot.EditableFields.Description, confirmed.Description, aiValues.Description},
		{"priority", snapshot.EditableFields.Priority, confirmed.Priority, aiValues.Priority},
		{"complexity", snapshot.EditableFields.Complexity, confirmed.Complexity, aiValues.Complexity},
		{"requirementType", snapshot.EditableFields.RequirementType, confirmed.RequirementType, aiValues.RequirementType},
		{"clientTypes", normalizeStringSlice(snapshot.EditableFields.ClientTypes), normalizeStringSlice(confirmed.ClientTypes), normalizeStringSlice(aiValues.ClientTypes)},
	}
	changes := make([]FieldChange, 0, len(fields))
	for _, field := range fields {
		changes = append(changes, FieldChange{
			Field: field.name, SourceValue: field.source, AISuggestedValue: field.ai, ConfirmedValue: field.confirmed,
			ChangedFromSource: !fieldChangeValuesEqual(field.source, field.confirmed), ChangedFromSuggestion: !fieldChangeValuesEqual(field.ai, field.confirmed),
		})
	}
	return changes
}

func fieldChangeValuesEqual(left, right any) bool {
	leftText, leftString := left.(string)
	rightText, rightString := right.(string)
	if leftString || rightString {
		return leftString && rightString && leftText == rightText
	}
	leftValues := stringSliceValue(left)
	rightValues := stringSliceValue(right)
	if len(leftValues) != len(rightValues) {
		return false
	}
	for index := range leftValues {
		if leftValues[index] != rightValues[index] {
			return false
		}
	}
	return true
}

func IsReviewError(err error) (*Error, bool) {
	var target *Error
	ok := errors.As(err, &target)
	return target, ok
}

func (s *Service) DB() *gorm.DB { return s.db }

func normalizeStoreError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := IsReviewError(err); ok {
		return err
	}
	return NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", true)
}

// Called after validateConfirmPreconditions holds the requirement row lock when confirming.
func loadRequirementInfoContent(ctx context.Context, db *gorm.DB, requirementID string) (*RequirementInfoContent, error) {
	var rows []RequirementInfoContent
	if err := db.WithContext(ctx).Raw("SELECT title, COALESCE(description, '') AS description FROM requirements WHERE id = ? AND deleted_at IS NULL", requirementID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, NewError(404, "REQUIREMENT_NOT_FOUND", "", false)
	}
	return &rows[0], nil
}

func validateRequirementInfoContent(current, expected *RequirementInfoContent, submitted RequirementInfoValues) error {
	if expected == nil || current == nil ||
		(current.Title != expected.Title && strings.TrimSpace(current.Title) != submitted.Title) ||
		(current.Description != expected.Description && strings.TrimSpace(current.Description) != submitted.Description) {
		return NewError(409, "REVIEW_CONTENT_CHANGED", "", false)
	}
	return nil
}

func usesLatestInformationContent(round *AIReviewRound) bool {
	if round == nil || round.ReviewType != TypeRequirementInfo {
		return false
	}
	return canConfirmInformationRound(round)
}
