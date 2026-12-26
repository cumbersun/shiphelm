package logic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/limenproxy"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type RequirementQualityReviewLogic struct {
	ctx               context.Context
	svcCtx            *svc.ServiceContext
	store             *review.QualityMongoStore
	client            *review.LimenClient
	attemptTimeout    time.Duration
	limenCodriveToken string // from request cookie/DebugToken; passed into async runAI
}

type qualitySourceRow struct {
	ID          string     `gorm:"column:id"`
	Title       string     `gorm:"column:title"`
	AssigneeID  string     `gorm:"column:assignee_user_id"`
	Status      string     `gorm:"column:status"`
	CompletedAt *time.Time `gorm:"column:completed_at"`
}

type qualityParentRow struct {
	ID               string `gorm:"column:id"`
	RequirementID    string `gorm:"column:requirement_id"`
	NodeID           string `gorm:"column:requirement_node_id"`
	SourceWorkItemID string `gorm:"column:source_work_item_id"`
	Status           string `gorm:"column:status"`
	ReviewType       string `gorm:"column:review_type"`
}

type qualityInformationClassification struct {
	RequirementType string
	Complexity      string
	ClientTypes     []string
}

func NewRequirementQualityReviewLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RequirementQualityReviewLogic {
	if svcCtx == nil {
		return &RequirementQualityReviewLogic{ctx: ctx}
	}
	store := review.NewQualityMongoStore(svcCtx.MongoDB)
	conf := svcCtx.Conf().RequirementReviewAI
	qualityTimeoutSeconds := conf.QualityTimeoutSeconds
	if qualityTimeoutSeconds <= 0 {
		qualityTimeoutSeconds = 600
	}
	client := review.NewLimenClient(review.LimenConfig{
		SandboxBaseURL:   svcCtx.Conf().Limen.SandboxBaseURL,
		BaseURL:          conf.BaseURL,
		AssistantID:      conf.AssistantID,
		ModelName:        conf.ModelName,
		Token:            conf.LimenToken,
		CodriveToken:     strings.TrimSpace(svcCtx.Config.Limen.DebugToken),
		TimeoutSeconds:   qualityTimeoutSeconds,
		DebugLogPayloads: conf.DebugLogPayloads,
	})
	attemptTimeout := time.Duration(qualityTimeoutSeconds) * time.Second
	if attemptTimeout <= 0 {
		attemptTimeout = review.DefaultAttemptTimeout
	}
	return &RequirementQualityReviewLogic{
		ctx:               ctx,
		svcCtx:            svcCtx,
		store:             store,
		client:            client,
		attemptTimeout:    attemptTimeout,
		limenCodriveToken: strings.TrimSpace(svcCtx.Config.Limen.DebugToken),
	}
}

// NewRequirementQualityReviewLogicFromRequest mirrors Abee: prefer DebugToken,
// else read the platform session cookie for X-Limen-Codrive-Token on Limen calls.
func NewRequirementQualityReviewLogicFromRequest(r *http.Request, svcCtx *svc.ServiceContext) *RequirementQualityReviewLogic {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	logic := NewRequirementQualityReviewLogic(ctx, svcCtx)
	if svcCtx == nil {
		return logic
	}
	logic.limenCodriveToken = limenproxy.ResolveCodriveToken(r, svcCtx.Config.Limen.DebugToken, svcCtx.Config.Auth.CookieName)
	return logic
}

func (l *RequirementQualityReviewLogic) Get(reviewWorkItemID string) (*review.QualityReviewViewResponse, error) {
	parent, err := l.loadParent(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(parent.RequirementID); err != nil {
		return nil, review.NewError(403, "REVIEW_FORBIDDEN", "you cannot access this review task", false)
	}
	if l.store == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审查存储不可用", false)
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	unit, source, err := l.reconcile(parent, l.requirementActive(l.ctx, parent.RequirementID), actorID, "")
	if err != nil {
		return nil, err
	}
	if unit, err = l.recoverPendingWriteback(unit); err != nil {
		return nil, err
	}
	if unit.WorkingArtifact != nil && unit.Status != review.QualityWaitingAI && unit.Status != review.QualityInvalidated && unit.Status != review.QualityWaitingSource {
		if _, checkErr := l.validateCurrentFinal(unit); checkErr != nil {
			var reviewErr *review.Error
			if !errors.As(checkErr, &reviewErr) || reviewErr.Code != "QUALITY_ARTIFACT_STALE" {
				return nil, checkErr
			}
			if err := l.store.Invalidate(l.ctx, unit.UnitID, "当前主审 PRD 已删除或变更，请重新选择并审查"); err != nil {
				return nil, err
			}
			unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
			if err != nil {
				return nil, err
			}
			if err := l.syncReviewWorkItemStatus(l.ctx, parent.ID, unit.Status); err != nil {
				return nil, err
			}
		}
	}
	if unit.Status == review.QualityPassed {
		enqueueCollaborationAssessmentAfterQualityPassed(l.ctx, l.svcCtx, unit)
	}
	isOwner := actorID != "" && actorID == source.AssigneeID && strings.EqualFold(source.Status, "completed")
	if current, loadErr := l.loadParent(parent.ID); loadErr == nil {
		parent = current
	}
	return l.qualityView(parent, source, unit, isOwner)
}

// TriggerSourceAfterCommit is called by ordinary work-item lifecycle hooks.
// It reconciles the owning quality-review task and queues AI without blocking
// the status mutation request. preferredArtifactID is the user-confirmed FINAL
// document; when empty and candidates exist, AI waits for Start().
func TriggerQualityReviewSourceAfterCommit(svcCtx *svc.ServiceContext, sourceWorkItemID, actorID, preferredArtifactID string) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return
	}
	if svcCtx.MongoDB == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		logic := NewRequirementQualityReviewLogic(ctx, svcCtx)
		if err := logic.reconcileBySource(sourceWorkItemID, true, actorID, preferredArtifactID); err != nil {
			logx.WithContext(ctx).Errorf("[quality-review] reconcile source=%s err=%v", sourceWorkItemID, err)
		}
	}()
}

func InvalidateQualityReviewSourceAfterCommit(svcCtx *svc.ServiceContext, sourceWorkItemID string) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || svcCtx.MongoDB == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		logic := NewRequirementQualityReviewLogic(ctx, svcCtx)
		if err := logic.reconcileBySource(sourceWorkItemID, false, "", ""); err != nil {
			logx.WithContext(ctx).Errorf("[quality-review] invalidate source=%s err=%v", sourceWorkItemID, err)
		}
	}()
}

func DeleteQualityReviewAfterCommit(svcCtx *svc.ServiceContext, reviewWorkItemID string) {
	if svcCtx == nil || svcCtx.MongoDB == nil || strings.TrimSpace(reviewWorkItemID) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := review.NewQualityMongoStore(svcCtx.MongoDB).MarkReviewDeleted(ctx, reviewWorkItemID); err != nil {
			logx.WithContext(ctx).Errorf("[quality-review] delete review=%s err=%v", reviewWorkItemID, err)
		}
	}()
}

func (l *RequirementQualityReviewLogic) Apply(reviewWorkItemID, findingID string, submitted []review.QualityPatchChange, guard review.QualityMutationGuard) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityGuard(unit, guard); err != nil {
		return nil, err
	}
	currentRound, err := l.requireCurrentQualityRound(unit)
	if err != nil {
		return nil, err
	}
	finding, err := pendingQualityFinding(unit, currentRound, findingID)
	if err != nil {
		return nil, err
	}
	if finding.WritePlan.Mode != review.QualityWriteStructured {
		return nil, review.NewError(409, "QUALITY_WRITE_MODE_MISMATCH", "该问题不支持结构化写入", false)
	}
	changes, err := resolveSubmittedQualityChanges(finding.WritePlan.Changes, submitted)
	if err != nil {
		return nil, err
	}
	current, err := l.validateCurrentFinal(unit)
	if err != nil {
		return nil, err
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	if qualityUsesLarkWriteback(unit, currentRound, *finding) {
		larkCtx := l.resolveLarkContext(unit, currentRound)
		updated, err := l.executeLarkDocxWriteback(unit, current, *finding, changes, actorID, larkCtx)
		if err != nil {
			return nil, err
		}
		return l.qualityView(parent, source, updated, true)
	}
	updated, err := l.executeQualityWriteback(unit, current, *finding, changes, actorID)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, updated, true)
}

func (l *RequirementQualityReviewLogic) SaveManual(reviewWorkItemID, findingID string, request review.SaveManualQualityIssueRequest) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityGuard(unit, request.QualityMutationGuard); err != nil {
		return nil, err
	}
	currentRound, err := l.requireCurrentQualityRound(unit)
	if err != nil {
		return nil, err
	}
	finding, revision, err := editableManualQualityFinding(unit, currentRound, findingID)
	if err != nil {
		return nil, err
	}
	if finding.WritePlan.Mode != review.QualityWriteManual {
		return nil, review.NewError(409, "QUALITY_WRITE_MODE_MISMATCH", "该问题不支持编辑 PRD", false)
	}
	current, err := l.validateCurrentFinal(unit)
	if err != nil {
		return nil, err
	}
	if current.Format != "md" {
		return nil, review.NewError(409, "QUALITY_FORMAT_UNSUPPORTED", "只有 Markdown PRD 支持在线编辑", false)
	}
	body, err := l.downloadArtifact(current)
	if err != nil {
		return nil, qualityDocumentError(err)
	}
	updatedBody := []byte(request.Content)
	if bytes.Equal(body, updatedBody) {
		return nil, review.NewError(400, "QUALITY_CONTENT_UNCHANGED", "PRD 内容未发生变化", false)
	}
	if _, err := review.ExtractQualityDocumentSnapshot("md", updatedBody); err != nil {
		return nil, qualityDocumentError(err)
	}
	locationOverrides, err := validateManualQualityLocationOverrides(currentRound, request.LocationOverrides, string(updatedBody))
	if err != nil {
		return nil, review.NewError(400, "QUALITY_LOCATION_OVERRIDE_INVALID", "编辑后的定位信息无效，请重新打开编辑器后再试", false)
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	updated, err := l.executePreparedQualityWriteback(unit, current, *finding, nil, updatedBody, locationOverrides, actorID, revision)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, updated, true)
}

func (l *RequirementQualityReviewLogic) NotApplicable(reviewWorkItemID, findingID, reason string, guard review.QualityMutationGuard) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityGuard(unit, guard); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, review.NewError(400, "QUALITY_REASON_REQUIRED", "不适用原因不能为空", false)
	}
	currentRound, err := l.requireCurrentQualityRound(unit)
	if err != nil {
		return nil, err
	}
	if _, err := pendingQualityFinding(unit, currentRound, findingID); err != nil {
		return nil, err
	}
	if _, err := l.validateCurrentFinal(unit); err != nil {
		return nil, err
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	resolution := review.QualityResolution{ResolutionID: review.NewID(), FindingID: findingID, Action: review.QualityResolutionNotApplicable, Reason: reason, Changes: []review.QualityPatchChange{}, ActorID: actorID, CreatedAt: time.Now().UTC()}
	updated, err := l.store.AppendResolution(l.ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID, resolution)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, updated, true)
}

func (l *RequirementQualityReviewLogic) ConfirmAll(reviewWorkItemID string, guard review.QualityMutationGuard) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityGuard(unit, guard); err != nil {
		return nil, err
	}
	currentRound, err := l.requireCurrentQualityRound(unit)
	if err != nil {
		return nil, err
	}
	if currentRound.AIResult.ReviewState != "completed" {
		return nil, review.NewError(409, "QUALITY_MATERIAL_INSUFFICIENT", "当前 PRD 信息不足，请缩减或补充 PRD 后重试", true)
	}
	resolved := qualityResolvedFindingIDs(currentRound.Resolutions)
	for _, finding := range currentRound.AIResult.Findings {
		if finding.Status == review.QualityFindingPending {
			if _, ok := resolved[finding.ID]; ok {
				continue
			}
			return nil, review.NewError(409, "QUALITY_ISSUES_PENDING", "仍有问题未处理", false)
		}
	}
	current, err := l.validateCurrentFinal(unit)
	if err != nil {
		return nil, err
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	result, err := l.queueAttempt(unit, current, actorID)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, result, true)
}

func (l *RequirementQualityReviewLogic) Retry(reviewWorkItemID string, guard review.QualityMutationGuard) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	if unit.Status != review.QualityFailed && !(unit.Status == review.QualityPendingActions && currentRound != nil && currentRound.AIResult.ReviewState != "completed") {
		return nil, review.NewError(409, "QUALITY_NOT_RETRYABLE", "当前审查任务不处于失败状态", false)
	}
	if err := validateQualityGuard(unit, guard); err != nil {
		return nil, err
	}
	current, err := l.validateCurrentFinal(unit)
	if err != nil {
		return nil, err
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	result, err := l.queueAttempt(unit, current, actorID)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, result, true)
}

func (l *RequirementQualityReviewLogic) Reselect(reviewWorkItemID string, request review.QualityReselectRequest) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if unit.Status == review.QualityWaitingAI || unit.Status == review.QualityWaitingSource || unit.Status == review.QualityDeleted ||
		unit.CycleID != request.CycleID || unit.CurrentRoundID != request.RoundID ||
		qualityRefID(unit.WorkingArtifact) != request.ExpectedArtifactID ||
		qualityRefChecksum(unit.WorkingArtifact) != request.ExpectedChecksum {
		return nil, review.NewError(409, "QUALITY_CYCLE_STALE", "审查状态已变化，请刷新后重试", true)
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "")
	if err != nil {
		return nil, err
	}
	selected, err := selectedQualityArtifact(records, source.ID, request.ArtifactID)
	if err != nil {
		return nil, err
	}
	ref := qualityArtifactRefFromRecord(*selected, "md")
	body, err := l.downloadArtifact(ref)
	if err != nil {
		return nil, qualityDocumentError(err)
	}
	if _, err := review.ExtractQualityDocumentSnapshot("md", body); err != nil {
		return nil, qualityDocumentError(err)
	}
	updated, err := l.store.RestartCycle(l.ctx, unit, *ref)
	if err != nil {
		return nil, err
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	updated, err = l.queueAttempt(updated, ref, actorID)
	if err != nil {
		if failErr := l.failCycle(updated, "QUALITY_QUEUE_FAILED", "审查启动失败，请重试"); failErr != nil {
			return nil, failErr
		}
		return nil, err
	}
	if err := l.syncReviewWorkItemStatus(l.ctx, parent.ID, updated.Status); err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, updated, true)
}

func qualityRefID(ref *review.QualityArtifactRef) string {
	if ref == nil {
		return ""
	}
	return ref.ArtifactID
}

func qualityRefChecksum(ref *review.QualityArtifactRef) string {
	if ref == nil {
		return ""
	}
	return ref.Checksum
}

func (l *RequirementQualityReviewLogic) ConfirmFailure(reviewWorkItemID string, request review.ConfirmQualityFailureRequest) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityFailureGuard(unit, request); err != nil {
		return nil, err
	}
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	if !qualityFailureCanBeConfirmed(unit, currentRound) {
		return nil, review.NewError(409, "QUALITY_FAILURE_NOT_CONFIRMABLE", "当前质量审查不是可确认放行的失败状态", false)
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	actor := review.QualityManualPassActor{
		UserID:   actorID,
		UserName: NewLifecycleAPILogic(l.ctx, l.svcCtx).resolveLifecycleUserDisplayName(actorID),
	}
	updated, err := l.store.ConfirmFailure(l.ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID, unit.Status, actor)
	if err != nil {
		return nil, err
	}
	if err := l.syncReviewWorkItemStatus(l.ctx, unit.ReviewWorkItemID, review.QualityPassed); err != nil {
		return nil, err
	}
	if current, loadErr := l.loadParent(parent.ID); loadErr == nil {
		parent = current
	}
	logx.WithContext(l.ctx).Infof("[quality-review] failed review manually confirmed workItem=%s unit=%s cycle=%s round=%s actor=%s", parent.ID, unit.UnitID, unit.CycleID, unit.CurrentRoundID, actorID)
	return l.qualityView(parent, source, updated, true)
}

func (l *RequirementQualityReviewLogic) queueAttempt(unit *review.QualityReviewUnit, artifact *review.QualityArtifactRef, actorID string) (*review.QualityReviewUnit, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil, review.NewError(409, "AI_TRIGGER_USER_MISSING", "无法确认本次审查的触发用户，请重新发起审查", true)
	}
	messageID, err := review.NewMessageID()
	if err != nil {
		return nil, err
	}
	traceID := uuid.NewString()
	attempt := review.QualityAttempt{AttemptNo: len(unit.Attempts) + 1, CycleID: unit.CycleID, Status: review.AttemptRunning, MessageID: messageID, TraceID: traceID, TriggeredBy: actorID, StartedAt: time.Now().UTC()}
	if err := l.store.AppendAttempt(l.ctx, unit.UnitID, unit.CycleID, attempt); err != nil {
		return nil, err
	}
	// runAI checks the committed work-item projection before doing any work.
	// Start/Reselect may still have a pending task here; synchronize it before
	// dispatch, rather than racing their later response-side reconciliation.
	if err := l.syncReviewWorkItemStatus(l.ctx, unit.ReviewWorkItemID, review.QualityWaitingAI, actorID); err != nil {
		finalizeCtx, cancelFinalize := review.NewFinalizationContext(l.ctx)
		defer cancelFinalize()
		// The usual failAttempt guard requires the very projection that failed.
		// CompleteAttempt still fences this failure to the current running attempt.
		failure := &review.QualityReviewError{Code: "REVIEW_STORAGE_UNAVAILABLE", Message: "审查任务状态同步失败，请稍后重试", Retryable: true}
		if _, saveErr := l.store.CompleteAttempt(finalizeCtx, unit.UnitID, unit.CycleID, messageID, "", nil, review.QualityArtifactRef{}, nil, failure); saveErr != nil {
			logx.WithContext(finalizeCtx).Errorf("[quality-review] save dispatch failure unit=%s cycle=%s message_id=%s trace=%s err=%v", unit.UnitID, unit.CycleID, messageID, traceID, saveErr)
		}
		return nil, err
	}
	logx.WithContext(l.ctx).Infof("[quality-review] AI queued unit=%s cycle=%s attempt=%d trace=%s", unit.UnitID, unit.CycleID, attempt.AttemptNo, traceID)
	cycleID, unitID := unit.CycleID, unit.UnitID
	codriveToken := strings.TrimSpace(l.limenCodriveToken)
	go l.runAI(unitID, cycleID, artifact, messageID, traceID, codriveToken)
	return l.store.GetUnit(l.ctx, unit.UnitID)
}

func (l *RequirementQualityReviewLogic) runAI(unitID, cycleID string, artifact *review.QualityArtifactRef, messageID, traceID, codriveToken string) {
	startedAt := time.Now()
	timeout := l.attemptTimeout
	if timeout <= 0 {
		timeout = review.DefaultAttemptTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ctx = review.ContextWithLimenCodriveToken(ctx, codriveToken)
	unit, err := l.store.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return
	}
	if !l.qualityExecutionCurrent(ctx, unit, cycleID) {
		return
	}
	if _, err := l.validateCurrentFinalWithContext(ctx, unit); err != nil {
		l.failAttempt(ctx, unit, messageID, "", "QUALITY_ARTIFACT_STALE", "所选 PRD 已删除或变更，请重新选择", true)
		return
	}
	gateUserID := qualityAttemptTriggerUserID(unit, messageID)
	if gateUserID == "" {
		l.failAttempt(ctx, unit, messageID, "", "AI_TRIGGER_USER_MISSING", "无法确认本次审查的触发用户，请重新发起审查", true)
		return
	}
	currentRound, err := l.store.GetCurrentRound(ctx, unit)
	if err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] load current round unit=%s err=%v", unitID, err)
		l.failAttempt(ctx, unit, messageID, "", "QUALITY_ROUND_READ_FAILED", "审查轮次读取失败，请重试", true)
		return
	}
	if unit.CurrentRoundID != "" && currentRound == nil {
		l.failAttempt(ctx, unit, messageID, "", "QUALITY_ROUND_MISSING", "当前审查轮次不存在，请重试", true)
		return
	}
	var previous *review.QualityAIResult
	var resolutions []review.QualityResolution
	if currentRound != nil {
		previous = &currentRound.AIResult
		resolutions = currentRound.Resolutions
	}
	classification := l.optionalInformationClassification(ctx, unit.RequirementID)

	var snapshot review.QualityDocumentSnapshot
	var sourceMeta review.QualityReviewSourceMeta
	if review.IsLarkQualityFormat(artifact.Format) {
		sourceMeta, snapshot, err = l.buildLarkQualityExecutionSource(ctx, unit, artifact)
		if err != nil {
			logx.WithContext(ctx).Errorf("[quality-review] prepare lark source unit=%s err=%v", unitID, err)
			l.failAttempt(ctx, unit, messageID, "", "QUALITY_LARK_LINK_INVALID", err.Error(), true)
			return
		}
		artifact.ContentHash = snapshot.Hash
		_ = l.store.SetWorkingArtifact(ctx, unit.UnitID, unit.CycleID, *artifact, "")
	} else {
		body, downloadErr := l.downloadArtifactWithContext(ctx, artifact)
		if downloadErr != nil {
			logx.WithContext(ctx).Errorf("[quality-review] read artifact unit=%s err=%v", unitID, downloadErr)
			l.failAttempt(ctx, unit, messageID, "", "QUALITY_ARTIFACT_READ_FAILED", "最终产物读取失败，请重试", true)
			return
		}
		snapshot, err = review.ExtractQualityDocumentSnapshot(artifact.Format, body)
		if err != nil {
			logx.WithContext(ctx).Errorf("[quality-review] parse artifact unit=%s err=%v", unitID, err)
			l.failAttempt(ctx, unit, messageID, "", "QUALITY_DOCUMENT_INVALID", "PRD 无法读取或内容过大，请调整后重试", true)
			return
		}
		artifact.ContentHash = snapshot.Hash
		_ = l.store.SetWorkingArtifact(ctx, unit.UnitID, unit.CycleID, *artifact, "")
		sourceVersion, contentHash := unit.SourceCompletionVersion, snapshot.Hash
		sourceType := "plain_text"
		if artifact.Format == "md" {
			sourceType = "markdown"
		}
		title := strings.TrimSpace(artifact.FileName)
		if title == "" {
			title = strings.TrimSpace(unit.SourceTitle)
		}
		sourceMeta = review.QualityReviewSourceMeta{
			SourceID: artifact.ArtifactID, Title: title, SourceType: sourceType,
			SourceVersion: qualityOptionalString(sourceVersion), SnapshotID: qualityOptionalString(artifact.StorageObjectID), ContentHash: &contentHash,
		}
	}
	executionInput := review.QualityExecutionInput{
		TaskID: unit.ReviewWorkItemID, RoundNo: unit.CurrentRoundNo + 1,
		Owner: l.sourceAssignee(ctx, unit.SourceWorkItemID), RequirementType: classification.RequirementType, Complexity: classification.Complexity,
		ClientTypes: classification.ClientTypes,
		Source:      sourceMeta, Document: snapshot, Previous: previous, Resolutions: resolutions,
		TraceID: traceID, MessageID: messageID, GateUserID: gateUserID, CodriveToken: strings.TrimSpace(codriveToken),
	}
	logx.WithContext(ctx).Infof("[quality-review] AI started unit=%s cycle=%s message=%s trace=%s", unitID, cycleID, messageID, traceID)
	var execution *review.QualityLimenExecution
	if prior := previousFailedQualityAttempt(unit, messageID); prior != nil {
		execution, err = l.client.RecoverQuality(ctx, executionInput, prior.ThreadID, prior.MessageID, prior.TriggeredBy)
		if err != nil {
			logx.WithContext(ctx).Infof("[quality-review] previous result recovery failed; starting fresh AI review unit=%s cycle=%s previous_attempt=%d thread=%s err=%v", unitID, cycleID, prior.AttemptNo, prior.ThreadID, err)
			execution, err = nil, nil
		} else {
			logx.WithContext(ctx).Infof("[quality-review] recovered previous result unit=%s cycle=%s previous_attempt=%d thread=%s", unitID, cycleID, prior.AttemptNo, prior.ThreadID)
		}
	}
	if execution == nil && err == nil {
		execution, err = l.client.ExecuteQualityWithThreadObserver(ctx, executionInput, func(threadID string) error {
			return l.store.SetAttemptThreadID(ctx, unitID, cycleID, messageID, threadID)
		})
	}
	if err != nil {
		code := "AI_PROVIDER_ERROR"
		message := err.Error()
		threadID, repairMessageID := "", ""
		runCount, repairCount := 0, 0
		if typed, ok := err.(*review.LimenExecutionError); ok {
			if typed.Code != "" {
				code = typed.Code
			}
			if typed.Message != "" {
				message = typed.Message
			}
			threadID = typed.ThreadID
			repairMessageID = typed.FormatRepairMessageID
			runCount = typed.RunCount
			repairCount = typed.FormatRepairCount
		}
		logx.WithContext(ctx).Errorf("[quality-review] AI failed requirement=%s workItem=%s unit=%s cycle=%s message_id=%s trace=%s code=%s message=%q thread=%s repair_message=%s runs=%d repair=%d retryable=true duration_ms=%d",
			unit.RequirementID, unit.ReviewWorkItemID, unitID, cycleID, messageID, traceID, code, message,
			threadID, repairMessageID, runCount, repairCount, time.Since(startedAt).Milliseconds())
		// Preserve the existing user-facing failure text; the normalized message above is only for structured logs.
		l.failAttempt(ctx, unit, messageID, threadID, code, err.Error(), true)
		return
	}
	finalizeCtx, cancelFinalize := review.NewFinalizationContext(ctx)
	defer cancelFinalize()
	result := execution.Result
	if !l.qualityExecutionCurrent(finalizeCtx, unit, cycleID) {
		return
	}
	if _, err := l.validateCurrentFinalWithContext(finalizeCtx, unit); err != nil {
		l.failAttempt(finalizeCtx, unit, messageID, execution.ThreadID, "QUALITY_ARTIFACT_STALE", "所选 PRD 已删除或变更，请重新选择", true)
		return
	}
	updated, err := l.store.CompleteAttempt(finalizeCtx, unitID, cycleID, messageID, execution.ThreadID, &result, *artifact, carriedNotApplicableResolutions(resolutions), nil)
	if err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] save score unit=%s err=%v", unitID, err)
		return
	}
	// The AI goroutine has no HTTP auth context. Restore the user who started
	// this attempt so review activity and automatic completion use that actor.
	activityCtx := context.WithValue(finalizeCtx, ctxkey.UserIDKey, gateUserID)
	if err := l.syncReviewWorkItemStatus(activityCtx, updated.ReviewWorkItemID, updated.Status); err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] sync work item status review=%s err=%v", updated.ReviewWorkItemID, err)
	}
	if updated.Status == review.QualityPassed {
		enqueueCollaborationAssessmentAfterQualityPassed(ctx, l.svcCtx, updated)
	}
	logx.WithContext(ctx).Infof("[quality-review] AI succeeded unit=%s cycle=%s round=%d thread=%s duration_ms=%d", unitID, cycleID, updated.CurrentRoundNo, execution.ThreadID, time.Since(startedAt).Milliseconds())
}

func qualityAttemptTriggerUserID(unit *review.QualityReviewUnit, messageID string) string {
	if unit == nil {
		return ""
	}
	for _, attempt := range unit.Attempts {
		if attempt.MessageID == messageID {
			return strings.TrimSpace(attempt.TriggeredBy)
		}
	}
	return ""
}

func previousFailedQualityAttempt(unit *review.QualityReviewUnit, currentMessageID string) *review.QualityAttempt {
	if unit == nil {
		return nil
	}
	for index := range unit.Attempts {
		if unit.Attempts[index].MessageID != currentMessageID || index == 0 {
			continue
		}
		previous := &unit.Attempts[index-1]
		if previous.Status == review.AttemptFailed && strings.TrimSpace(previous.ThreadID) != "" && strings.TrimSpace(previous.TriggeredBy) != "" {
			return previous
		}
		return nil
	}
	return nil
}

func (l *RequirementQualityReviewLogic) failAttempt(parentCtx context.Context, unit *review.QualityReviewUnit, messageID, threadID, code, message string, retryable bool) {
	ctx, cancel := review.NewFinalizationContext(parentCtx)
	defer cancel()
	if unit == nil || !l.qualityExecutionCurrent(ctx, unit, unit.CycleID) {
		return
	}
	failure := &review.QualityReviewError{Code: code, Message: message, Retryable: retryable}
	_, err := l.store.CompleteAttempt(ctx, unit.UnitID, unit.CycleID, messageID, threadID, nil, review.QualityArtifactRef{}, nil, failure)
	if err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] save failure unit=%s err=%v", unit.UnitID, err)
	}
}

func (l *RequirementQualityReviewLogic) qualityExecutionCurrent(ctx context.Context, unit *review.QualityReviewUnit, cycleID string) bool {
	if unit == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil ||
		unit.CycleID != cycleID || unit.Status == review.QualityDeleted {
		return false
	}
	if !l.requirementActive(ctx, unit.RequirementID) {
		return false
	}
	var row qualitySourceRow
	err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT s.id, s.title, COALESCE(s.assignee_user_id::text, '') assignee_user_id, s.status, s.completed_at
		FROM work_items q
		JOIN work_items s ON s.id = q.source_work_item_id
		WHERE q.id = ? AND q.source_work_item_id = ?
		  AND q.work_item_type = 'review' AND q.status = 'in_progress' AND q.deleted_at IS NULL
		  AND s.work_item_type <> 'review' AND s.status = 'completed' AND s.deleted_at IS NULL
	`, unit.ReviewWorkItemID, unit.SourceWorkItemID).Scan(&row).Error
	return err == nil && row.ID != "" && qualityCompletionVersion(row) == unit.SourceCompletionVersion
}

func (l *RequirementQualityReviewLogic) reconcileBySource(sourceWorkItemID string, trigger bool, actorID, preferredArtifactID string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return review.NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}
	var parent qualityParentRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT q.id, q.requirement_id, q.requirement_node_id, q.source_work_item_id, q.status,
		       q.extra #>> '{review,reviewType}' AS review_type
		FROM work_items s JOIN work_items q ON q.source_work_item_id = s.id
		WHERE s.id = ? AND s.deleted_at IS NULL AND s.work_item_type <> 'review'
		  AND q.work_item_type = 'review' AND q.deleted_at IS NULL
		  AND q.extra #>> '{review,reviewType}' = ? LIMIT 1
	`, sourceWorkItemID, review.TypeRequirementQuality).Scan(&parent).Error
	if err != nil || parent.ID == "" {
		return err
	}
	if !l.requirementActive(l.ctx, parent.RequirementID) {
		return nil
	}
	_, _, err = l.reconcile(&parent, trigger, actorID, preferredArtifactID)
	return err
}

func (l *RequirementQualityReviewLogic) reconcile(parent *qualityParentRow, trigger bool, actorID, preferredArtifactID string) (*review.QualityReviewUnit, *qualitySourceRow, error) {
	source, err := l.loadSource(parent.SourceWorkItemID)
	if err != nil {
		return nil, nil, err
	}
	unit, err := l.store.EnsureUnit(l.ctx, review.QualityReviewUnit{
		RequirementID: parent.RequirementID, ReviewWorkItemID: parent.ID,
		SourceWorkItemID: source.ID, SourceTitle: source.Title,
	})
	if err != nil {
		return nil, nil, err
	}
	if unit.Status == review.QualityWaitingAI && unit.CycleID != "" {
		timeout := l.attemptTimeout
		if timeout <= 0 {
			timeout = review.DefaultAttemptTimeout
		}
		unit, err = l.store.ExpireRunningAttempt(l.ctx, unit.UnitID, unit.CycleID, time.Now().UTC().Add(-timeout))
		if err != nil {
			return nil, nil, err
		}
		if unit.Status == review.QualityWaitingAI && !review.HasRunningQualityAttempt(unit, unit.CycleID) {
			if err := l.store.SetCycleFailure(l.ctx, unit.UnitID, unit.CycleID, "QUALITY_ATTEMPT_MISSING", "AI 执行记录缺失，请重试", true); err != nil {
				return nil, nil, err
			}
			unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	if !strings.EqualFold(source.Status, "completed") {
		if unit.Status != review.QualityWaitingSource || unit.CycleID != "" {
			if err := l.store.MarkWaitingSource(l.ctx, unit.UnitID); err != nil {
				return nil, nil, err
			}
			unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
		}
		if syncErr := l.syncReviewWorkItemStatus(l.ctx, parent.ID, review.QualityWaitingSource); syncErr != nil {
			return nil, nil, syncErr
		}
		return unit, source, err
	}
	version := qualityCompletionVersion(*source)
	preferredArtifactID = strings.TrimSpace(preferredArtifactID)
	if trigger {
		needsPrepare := unit.SourceCompletionVersion != version ||
			unit.Status == review.QualityInvalidated ||
			unit.Status == review.QualityWaitingSource ||
			preferredArtifactID != ""
		if needsPrepare {
			if err := l.prepareOrStartCycle(unit, source, version, actorID, preferredArtifactID); err != nil {
				return nil, nil, err
			}
			unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	if trigger && unit.Status == review.QualityFailed && unit.Error != nil && unit.Error.Code == "QUALITY_PRD_REQUIRED" && l.svcCtx.TaskArtifactRepo != nil {
		// Recover only the old missing-PRD regression; real AI failures still block.
		records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "")
		if err != nil {
			return nil, nil, err
		}
		passed, err := l.autoPassWithoutMarkdown(unit, records, actorID)
		if err != nil {
			return nil, nil, err
		}
		if passed {
			unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	if err := l.syncReviewWorkItemStatus(l.ctx, parent.ID, unit.Status); err != nil {
		return nil, nil, err
	}
	return unit, source, nil
}

// prepareOrStartCycle starts AI when the user confirmed an artifact (or no
// eligible document remains for auto-pass). Otherwise it only acknowledges
// source completion and waits for Start().
func (l *RequirementQualityReviewLogic) prepareOrStartCycle(unit *review.QualityReviewUnit, source *qualitySourceRow, version, actorID, preferredArtifactID string) error {
	preferredArtifactID = strings.TrimSpace(preferredArtifactID)
	if preferredArtifactID != "" {
		return l.startCycle(unit, source, version, actorID, preferredArtifactID)
	}
	if l.svcCtx.TaskArtifactRepo == nil {
		return l.startCycle(unit, source, version, actorID, "")
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "FINAL")
	if err != nil {
		return err
	}
	if len(listQualityReviewCandidates(records)) == 0 {
		return l.startCycle(unit, source, version, actorID, "")
	}
	if unit.SourceCompletionVersion == version && unit.Status == review.QualityWaitingSource {
		return nil
	}
	return l.store.AcknowledgeSourceReady(l.ctx, unit.UnitID, version)
}

func (l *RequirementQualityReviewLogic) Start(reviewWorkItemID, artifactID string) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(source.Status, "completed") {
		return nil, review.NewError(409, "QUALITY_SOURCE_NOT_READY", "来源任务尚未完成，无法开始审查", true)
	}
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return nil, review.NewError(400, "QUALITY_ARTIFACT_REQUIRED", "请选择要审查的物料", false)
	}
	if unit.Status == review.QualityWaitingAI || unit.Status == review.QualityPendingActions || unit.Status == review.QualityPassed {
		return nil, review.NewError(409, "QUALITY_ALREADY_STARTED", "审查已开始，请刷新后查看", true)
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	version := qualityCompletionVersion(*source)
	if err := l.startCycle(unit, source, version, actorID, artifactID); err != nil {
		return nil, err
	}
	unit, err = l.store.GetUnit(l.ctx, unit.UnitID)
	if err != nil {
		return nil, err
	}
	if syncErr := l.syncReviewWorkItemStatus(l.ctx, parent.ID, unit.Status); syncErr != nil {
		return nil, syncErr
	}
	isOwner := actorID != "" && actorID == source.AssigneeID
	return l.qualityView(parent, source, unit, isOwner)
}

func (l *RequirementQualityReviewLogic) startCycle(unit *review.QualityReviewUnit, source *qualitySourceRow, version, actorID, preferredArtifactID string) error {
	if l.svcCtx.TaskArtifactRepo == nil {
		started, err := l.store.StartCycle(l.ctx, unit.UnitID, version, nil)
		if err != nil {
			return err
		}
		return l.failCycle(started, "ARTIFACT_STORAGE_UNAVAILABLE", "PRD 存储服务不可用")
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "")
	if err != nil {
		return err
	}
	finalRecords := make([]repo.ArtifactRecord, 0, len(records))
	for _, record := range records {
		if strings.EqualFold(record.ArtifactType, "FINAL") {
			finalRecords = append(finalRecords, record)
		}
	}
	preferredArtifactID = strings.TrimSpace(preferredArtifactID)
	var selected *qualitySelectedArtifact
	if preferredArtifactID != "" {
		selected, err = selectQualityReviewTargetByID(finalRecords, preferredArtifactID)
	} else {
		selected, err = selectQualityReviewTarget(finalRecords, source.Title)
	}
	if err != nil {
		if typed, ok := err.(*review.Error); ok && (typed.Code == "QUALITY_LARK_SOURCE_AMBIGUOUS" || typed.Code == "QUALITY_LARK_LINK_INVALID" || typed.Code == "QUALITY_ARTIFACT_NOT_FOUND" || typed.Code == "QUALITY_ARTIFACT_NOT_ELIGIBLE" || typed.Code == "QUALITY_ARTIFACT_REQUIRED") {
			if preferredArtifactID != "" {
				return typed
			}
			started, startErr := l.store.StartCycle(l.ctx, unit.UnitID, version, nil)
			if startErr != nil {
				return startErr
			}
			return l.failCycle(started, typed.Code, typed.Message)
		}
		return err
	}
	var ref *review.QualityArtifactRef
	if selected != nil {
		if review.IsLarkQualityFormat(selected.Format) {
			ref = qualityArtifactRefFromLarkLink(selected.Record, selected.Format, selected.Lark)
		} else {
			ref = qualityArtifactRefFromRecord(selected.Record, selected.Format)
		}
	}
	started, err := l.store.StartCycle(l.ctx, unit.UnitID, version, ref)
	if err != nil {
		return err
	}
	if selected == nil {
		if passed, err := l.autoPassWithoutMarkdown(started, records, actorID); passed || err != nil {
			return err
		}
		return l.failCycle(started, "QUALITY_PRD_REQUIRED", "请在产品方案设计任务上传并定稿 Markdown PRD")
	}
	if preferredArtifactID == "" && !review.IsLarkQualityFormat(selected.Format) && len(qualityMarkdownCandidates(finalRecords)) > 1 {
		return l.failCycle(started, "QUALITY_PRD_SELECTION_REQUIRED", "存在多份 Markdown 终稿，请指定本次审查的 PRD")
	}
	if !l.svcCtx.Conf().RequirementReviewAI.Enabled {
		return l.failCycle(started, "AI_DISABLED", "PRD 质量审查 AI 未启用")
	}
	conf := l.svcCtx.Conf().RequirementReviewAI
	if strings.TrimSpace(conf.BaseURL) == "" || strings.TrimSpace(conf.AssistantID) == "" || strings.TrimSpace(conf.ModelName) == "" {
		return l.failCycle(started, "AI_MISCONFIGURED", "PRD 质量审查 AI 配置不完整")
	}
	if !review.IsLarkQualityFormat(selected.Format) && (l.svcCtx.StorageClient == nil || l.svcCtx.TaskArtifactRepo == nil) {
		return l.failCycle(started, "ARTIFACT_STORAGE_UNAVAILABLE", "PRD 存储服务不可用")
	}
	_, err = l.queueAttempt(started, ref, actorID)
	return err
}

func (l *RequirementQualityReviewLogic) autoPassWithoutMarkdown(unit *review.QualityReviewUnit, records []repo.ArtifactRecord, actorID string) (bool, error) {
	if len(qualityMarkdownCandidates(records)) != 0 || len(listQualityReviewCandidates(records)) != 0 {
		return false, nil
	}
	reason := "FINAL_NOT_FOUND"
	for _, record := range records {
		if strings.EqualFold(record.ArtifactType, "FINAL") {
			reason = "UNSUPPORTED_ARTIFACT_TYPE"
			break
		}
	}
	// No PRD was selected. Keeping a non-Markdown working artifact would make
	// the next Get invalidate this automatic pass as a stale selected PRD.
	return true, l.autoPass(unit, reason, nil, actorID)
}

func (l *RequirementQualityReviewLogic) failCycle(unit *review.QualityReviewUnit, code, message string) error {
	if err := l.store.SetCycleFailure(l.ctx, unit.UnitID, unit.CycleID, code, message, true); err != nil {
		return err
	}
	return l.syncReviewWorkItemStatus(l.ctx, unit.ReviewWorkItemID, review.QualityFailed)
}

func (l *RequirementQualityReviewLogic) autoPass(unit *review.QualityReviewUnit, reason string, artifact *review.QualityArtifactRef, actorID string) error {
	if err := l.store.SetAutoPass(l.ctx, unit.UnitID, unit.CycleID, reason, artifact); err != nil {
		return err
	}
	return l.syncReviewWorkItemStatus(l.ctx, unit.ReviewWorkItemID, review.QualityPassed, actorID)
}

func (l *RequirementQualityReviewLogic) syncReviewWorkItemStatus(ctx context.Context, reviewWorkItemID, executionStatus string, actorUserID ...string) error {
	status := "in_progress"
	if executionStatus == review.QualityWaitingSource || executionStatus == review.QualityInvalidated || executionStatus == review.QualityDeleted {
		status = "pending"
	} else if executionStatus == review.QualityPassed {
		status = "completed"
	}
	now := time.Now().UTC()
	update := func(db *gorm.DB) error {
		return db.WithContext(ctx).Exec(review.QualityReviewWorkItemStatusUpdateSQL,
			status, status, now, status, now, now, reviewWorkItemID).Error
	}
	// Reconciliation may run repeatedly. Only an actual requirement status
	// transition produces an event, atomically with the review status update.
	var err error
	completionDisplayStatus := ""
	if l.svcCtx.ActivityOutboxRepo == nil {
		err = update(l.svcCtx.DefaultDB)
	} else {
		err = l.svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var requirementID string
			if err := tx.Raw("SELECT requirement_id FROM work_items WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL", reviewWorkItemID).Scan(&requirementID).Error; err != nil {
				return err
			}
			if requirementID == "" {
				return update(tx)
			}
			var lockedID string
			if err := tx.Raw("SELECT id FROM requirements WHERE id = ? AND deleted_at IS NULL FOR UPDATE", requirementID).Scan(&lockedID).Error; err != nil {
				return err
			}
			origDefaultDB := l.svcCtx.DefaultDB
			l.svcCtx.DefaultDB = tx
			defer func() {
				l.svcCtx.DefaultDB = origDefaultDB
			}()
			before, err := loadEffectiveRequirementStatuses(ctx, l.svcCtx, []string{requirementID})
			if err != nil {
				return err
			}
			completionDisplayStatus = before[requirementID]
			transitionKey := loadRequirementReviewGateTransitionKey(ctx, tx, reviewWorkItemID, now)
			if err := update(tx); err != nil {
				return err
			}
			after, err := loadEffectiveRequirementStatuses(ctx, l.svcCtx, []string{requirementID})
			if err != nil {
				return err
			}
			// 信息审查 + 质量审查 这组节点组合完成的边沿才发活动事件；
			// "已完成" 由 autoCompleteRequirementWhenAllCardsDone 独占收口，
			// 这里通过 gate 边沿判定自动跳过。
			// transitionKey 用锚点节点本轮的完成版本，回滚后再次完成不会被按需求去重吞掉。
			return enqueueRequirementReviewGateStatusEvent(ctx, l.svcCtx, requirementID, transitionKey, before[requirementID], after[requirementID], now, actorUserID...)
		})
	}
	if err != nil {
		return err
	}
	if status == "completed" {
		completionOptions := append([]string{completionDisplayStatus}, actorUserID...)
		l.autoCompleteRequirementAfterQualityReview(ctx, reviewWorkItemID, completionOptions...)
	}
	return nil
}

func (l *RequirementQualityReviewLogic) autoCompleteRequirementAfterQualityReview(ctx context.Context, reviewWorkItemID string, completionDisplayStatus ...string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return
	}
	var requirementID string
	if err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT requirement_id
		FROM work_items
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, reviewWorkItemID).Scan(&requirementID).Error; err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] load requirement for completion failed workItem=%s err=%v", reviewWorkItemID, err)
		return
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return
	}
	// Completing the last quality review advances the displayed requirement
	// status even when later workflow nodes are still unfinished.
	refreshCurrentVisibleNode(ctx, l.svcCtx, requirementID)
	api := NewLifecycleAPILogic(ctx, l.svcCtx)
	row, extra, err := api.loadRequirementRow(requirementID)
	if err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] load lifecycle for completion failed requirement=%s err=%v", requirementID, err)
		return
	}
	api.autoCompleteRequirementWhenAllCardsDone(requirementID, row, extra, completionDisplayStatus...)
}

func (l *RequirementQualityReviewLogic) authorizeUnit(reviewWorkItemID string) (*qualityParentRow, *review.QualityReviewUnit, *qualitySourceRow, error) {
	parent, err := l.loadParent(reviewWorkItemID)
	if err != nil {
		return nil, nil, nil, err
	}
	if !l.requirementActive(l.ctx, parent.RequirementID) {
		return nil, nil, nil, review.NewError(409, "REQUIREMENT_TERMINATED", "需求已终止或删除，不能操作质量审查", false)
	}
	if l.store == nil {
		return nil, nil, nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审查存储不可用", false)
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	source, err := l.loadSource(parent.SourceWorkItemID)
	if err != nil {
		return nil, nil, nil, err
	}
	if source.AssigneeID != actorID {
		return nil, nil, nil, review.NewError(403, "REVIEW_FORBIDDEN", "只有来源普通任务负责人可以操作", false)
	}
	unit, err := l.store.GetUnitBySource(l.ctx, reviewWorkItemID, source.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	if unit == nil {
		return nil, nil, nil, review.NewError(404, "QUALITY_EXECUTION_NOT_FOUND", "质量审查执行记录不存在", false)
	}
	unit, err = l.recoverPendingWriteback(unit)
	if err != nil {
		return nil, nil, nil, err
	}
	if !strings.EqualFold(source.Status, "completed") {
		return nil, nil, nil, review.NewError(409, "QUALITY_SOURCE_INCOMPLETE", "普通任务完成后才可处理质量审查", false)
	}
	return parent, unit, source, nil
}

func (l *RequirementQualityReviewLogic) loadParent(id string) (*qualityParentRow, error) {
	return l.loadParentWithContext(l.ctx, id)
}
func (l *RequirementQualityReviewLogic) loadParentWithContext(ctx context.Context, id string) (*qualityParentRow, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审查存储不可用", false)
	}
	var parent qualityParentRow
	if err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT id, requirement_id, requirement_node_id, source_work_item_id, status,
		       extra #>> '{review,reviewType}' AS review_type
		FROM work_items
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, id).Scan(&parent).Error; err != nil {
		return nil, err
	}
	if parent.ID == "" {
		return nil, review.NewError(404, "QUALITY_REVIEW_NOT_FOUND", "质量审查工作项不存在", false)
	}
	if parent.ReviewType != review.TypeRequirementQuality {
		return nil, review.NewError(409, "REVIEW_TYPE_MISMATCH", "this endpoint only supports quality review work items", false)
	}
	if strings.TrimSpace(parent.SourceWorkItemID) == "" {
		return nil, review.NewError(409, "QUALITY_SOURCE_RELATION_MISSING", "质量审查任务未关联来源普通任务", false)
	}
	return &parent, nil
}

func (l *RequirementQualityReviewLogic) loadSource(sourceWorkItemID string) (*qualitySourceRow, error) {
	var source qualitySourceRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id, title, COALESCE(assignee_user_id::text, '') assignee_user_id, status, completed_at
		FROM work_items WHERE id = ? AND deleted_at IS NULL AND work_item_type <> 'review'
	`, sourceWorkItemID).Scan(&source).Error; err != nil {
		return nil, err
	}
	if source.ID == "" {
		return nil, review.NewError(404, "QUALITY_SOURCE_NOT_FOUND", "来源任务不存在", false)
	}
	return &source, nil
}

func (l *RequirementQualityReviewLogic) qualityView(parent *qualityParentRow, source *qualitySourceRow, unit *review.QualityReviewUnit, canOperate bool) (*review.QualityReviewViewResponse, error) {
	if parent == nil || source == nil || unit == nil {
		return nil, nil
	}
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	if unit.CurrentRoundID != "" && currentRound == nil {
		return nil, review.NewError(409, "QUALITY_ROUND_MISSING", "当前审查轮次不存在，请重试", true)
	}
	setQualityUnitPermissions(unit, currentRound, canOperate)
	larkCtx := l.resolveLarkContext(unit, currentRound)
	if larkCtx != nil && canOperate && strings.TrimSpace(larkCtx.DocumentID) != "" {
		actorID, _ := GetUserIDFromCtx(l.ctx)
		if token, _, tokenErr := l.ensureLarkUserToken(actorID, larkCtx.DocumentID); tokenErr == nil && strings.TrimSpace(token) != "" {
			unit.Permissions["larkWriteAuthorized"] = true
		}
	}
	summaries := []review.QualityRoundSummary{}
	if unit.CycleID != "" {
		summaries, _ = l.store.ListRoundSummaries(l.ctx, unit.UnitID, unit.CycleID)
	}
	var collaborationWorkItemID string
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
        SELECT id FROM work_items
        WHERE source_work_item_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
          AND extra #>> '{review,reviewType}' = ?
        LIMIT 1
    `, source.ID, review.TypeRequirementCollaborationAssessment).Scan(&collaborationWorkItemID).Error
	candidates := []review.QualityReviewCandidateResponse{}
	needsSelection := false
	if strings.EqualFold(source.Status, "completed") && unit.Status == review.QualityWaitingSource && l.svcCtx.TaskArtifactRepo != nil {
		if records, listErr := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "FINAL"); listErr == nil {
			for _, item := range listQualityReviewCandidates(records) {
				candidates = append(candidates, review.QualityReviewCandidateResponse{
					ArtifactID: item.ArtifactID,
					Title:      item.Title,
					FileName:   item.FileName,
					Kind:       item.Kind,
					Format:     item.Format,
					Category:   item.Category,
				})
			}
			needsSelection = len(candidates) > 0
		}
	}
	if needsSelection {
		unit.Permissions["canStartArtifactSelection"] = canOperate
	}
	response := review.ToQualityReviewViewResponse(&review.QualityReviewView{
		WorkItemID: parent.ID, TaskStatus: parent.Status,
		SourceWorkItem: review.QualityReviewSource{
			WorkItemID: source.ID, Title: source.Title, AssigneeUserID: source.AssigneeID,
			Status: source.Status, CompletionVersion: qualityCompletionVersion(*source),
		},
		Unit: *unit, CurrentRound: currentRound, RoundSummaries: summaries,
		CollaborationWorkItemID: strings.TrimSpace(collaborationWorkItemID),
		NeedsArtifactSelection:  needsSelection,
		Candidates:              candidates,
		Lark:                    larkCtx,
	})
	response.AvailableArtifacts = []review.QualityArtifactRef{}
	if l.svcCtx.TaskArtifactRepo != nil {
		records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, source.ID, "")
		if err != nil {
			return nil, err
		}
		for _, record := range qualityMarkdownCandidates(records) {
			if record.WorkItemID == source.ID {
				response.AvailableArtifacts = append(response.AvailableArtifacts, *qualityArtifactRefFromRecord(record, "md"))
			}
		}
	}
	return response, nil
}

func setQualityUnitPermissions(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound, canOperate bool) {
	if unit == nil {
		return
	}
	completedReview := currentRound != nil && currentRound.AIResult.ReviewState == "completed" && currentRound.AIResult.SchemaVersion == review.QualitySchemaVersion
	larkSource := currentRound != nil && currentRound.AIResult.Source.SourceType == review.QualitySourceLark
	if !larkSource && unit.WorkingArtifact != nil {
		larkSource = review.IsLarkQualityFormat(unit.WorkingArtifact.Format)
	}
	unit.Permissions = map[string]bool{
		"canApplyStructured":     canOperate && unit.Status == review.QualityPendingActions && completedReview,
		"canEditManual":          canOperate && unit.Status == review.QualityPendingActions && completedReview && !larkSource,
		"canConfirmExternalEdit": canOperate && unit.Status == review.QualityPendingActions && completedReview && larkSource,
		"canMarkNotApplicable":   canOperate && unit.Status == review.QualityPendingActions && completedReview,
		"canConfirmAll":          canOperate && unit.Status == review.QualityPendingActions && completedReview,
		"canRetry":               canOperate && (unit.Status == review.QualityFailed || (unit.Status == review.QualityPendingActions && currentRound != nil && currentRound.AIResult.ReviewState != "completed")),
		"canConfirmFailure":      canOperate && qualityFailureCanBeConfirmed(unit, currentRound),
		"canReselect":            canOperate && unit.CycleID != "" && unit.Status != review.QualityWaitingAI && unit.Status != review.QualityWaitingSource && unit.Status != review.QualityDeleted,
	}
}

func (l *RequirementQualityReviewLogic) requireCurrentQualityRound(unit *review.QualityReviewUnit) (*review.QualityReviewRound, error) {
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	if currentRound == nil {
		return nil, review.NewError(409, "QUALITY_RESULT_MISSING", "当前没有可处理的审查结果", false)
	}
	return currentRound, nil
}

func qualityMarkdownCandidates(records []repo.ArtifactRecord) []repo.ArtifactRecord {
	candidates := make([]repo.ArtifactRecord, 0, len(records))
	for _, record := range records {
		if (strings.EqualFold(record.ArtifactType, "FINAL") || strings.EqualFold(record.ArtifactType, "DRAFT") || strings.EqualFold(record.ArtifactType, "WORK_ITEM_INPUT")) && strings.EqualFold(record.ArtifactKind, "FILE") && review.NormalizeQualityFormat(record.Format, record.FileName, record.MimeType) == "md" {
			candidates = append(candidates, record)
		}
	}
	return candidates
}

func selectInitialQualityArtifact(records []repo.ArtifactRecord) *repo.ArtifactRecord {
	candidates := make([]repo.ArtifactRecord, 0, len(records))
	for _, record := range qualityMarkdownCandidates(records) {
		if strings.EqualFold(record.ArtifactType, "FINAL") {
			candidates = append(candidates, record)
		}
	}
	if len(candidates) != 1 {
		return nil
	}
	return &candidates[0]
}

func selectedQualityArtifact(records []repo.ArtifactRecord, sourceID, artifactID string) (*repo.ArtifactRecord, error) {
	for _, record := range qualityMarkdownCandidates(records) {
		if record.ID == artifactID && record.WorkItemID == sourceID {
			return &record, nil
		}
	}
	return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "所选 PRD 已删除或不属于当前产品设计任务，请重新选择", true)
}

func (l *RequirementQualityReviewLogic) validateCurrentFinal(unit *review.QualityReviewUnit) (*review.QualityArtifactRef, error) {
	return l.validateCurrentFinalWithContext(l.ctx, unit)
}

func (l *RequirementQualityReviewLogic) validateCurrentFinalWithContext(ctx context.Context, unit *review.QualityReviewUnit) (*review.QualityArtifactRef, error) {
	if unit != nil && unit.WorkingArtifact != nil && review.IsLarkQualityFormat(unit.WorkingArtifact.Format) {
		return l.validateCurrentLarkFinal(unit)
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(ctx, unit.SourceWorkItemID, "")
	if err != nil {
		return nil, err
	}
	if unit.WorkingArtifact == nil {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "当前 PRD 已失效，请重新选择", true)
	}
	latest, err := selectedQualityArtifact(records, unit.SourceWorkItemID, unit.WorkingArtifact.ArtifactID)
	if err != nil {
		return nil, err
	}
	if latest.ChecksumSHA256 != unit.WorkingArtifact.Checksum {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	ref := qualityArtifactRefFromRecord(*latest, review.NormalizeQualityFormat(latest.Format, latest.FileName, latest.MimeType))
	return ref, nil
}

func (l *RequirementQualityReviewLogic) validateCurrentLarkFinal(unit *review.QualityReviewUnit) (*review.QualityArtifactRef, error) {
	if l.svcCtx == nil || l.svcCtx.TaskArtifactRepo == nil || unit == nil || unit.WorkingArtifact == nil {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, unit.WorkingArtifact.ArtifactID)
	if err != nil || strings.TrimSpace(record.ID) == "" {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	if !strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "LINK") {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	parsed, ok := review.ParseLarkURL(record.SourceURL)
	if !ok {
		return nil, review.NewError(409, "QUALITY_LARK_LINK_INVALID", "飞书链接无效或不受支持", true)
	}
	format := review.QualityFormatForLarkObjType(parsed.ObjType)
	if format == "" || format != unit.WorkingArtifact.Format {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	ref := qualityArtifactRefFromLarkLink(record, format, parsed)
	if ref.Checksum != unit.WorkingArtifact.Checksum {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_STALE", "最终产物已发生变化，请重新发起审查", true)
	}
	return ref, nil
}

func (l *RequirementQualityReviewLogic) buildLarkQualityExecutionSource(ctx context.Context, unit *review.QualityReviewUnit, artifact *review.QualityArtifactRef) (review.QualityReviewSourceMeta, review.QualityDocumentSnapshot, error) {
	var empty review.QualityReviewSourceMeta
	var snapshot review.QualityDocumentSnapshot
	if artifact == nil || unit == nil {
		return empty, snapshot, fmt.Errorf("飞书审查产物缺失")
	}
	record, err := l.svcCtx.TaskArtifactRepo.Find(ctx, artifact.ArtifactID)
	if err != nil || strings.TrimSpace(record.ID) == "" {
		return empty, snapshot, fmt.Errorf("飞书链接产物不存在")
	}
	parsed, ok := review.ParseLarkURL(record.SourceURL)
	if !ok {
		return empty, snapshot, fmt.Errorf("飞书链接无效或不受支持")
	}
	objType := review.LarkObjTypeFromFormat(artifact.Format)
	if objType == "" {
		objType = parsed.ObjType
	}
	if review.QualityFormatForLarkObjType(objType) == "" {
		return empty, snapshot, fmt.Errorf("当前飞书链接类型暂不支持审查，请使用 docx/sheet/bitable/妙记直链")
	}
	title := strings.TrimSpace(record.Title)
	if title == "" {
		title = strings.TrimSpace(artifact.FileName)
	}
	if title == "" {
		title = strings.TrimSpace(unit.SourceTitle)
	}
	sourceURL := parsed.URL
	contentHash := qualityLarkContentHash(sourceURL)
	snapshot = review.QualityDocumentSnapshot{
		Text: "",
		Hash: contentHash,
		Warnings: []string{
			"lark_mcp_fetch: PRD 正文未内嵌，请通过只读 Lark MCP 按 source.sourceUrl / source.objType 拉取后再评分",
		},
	}
	sourceVersion := unit.SourceCompletionVersion
	snapshotID := artifact.ArtifactID
	meta := review.QualityReviewSourceMeta{
		SourceID:      parsed.Token,
		Title:         title,
		SourceType:    review.QualitySourceLark,
		ObjType:       qualityOptionalString(objType),
		SourceURL:     qualityOptionalString(sourceURL),
		SourceVersion: qualityOptionalString(sourceVersion),
		SnapshotID:    qualityOptionalString(snapshotID),
		ContentHash:   &contentHash,
	}
	return meta, snapshot, nil
}

func (l *RequirementQualityReviewLogic) downloadArtifact(ref *review.QualityArtifactRef) ([]byte, error) {
	return l.downloadArtifactWithContext(l.ctx, ref)
}
func (l *RequirementQualityReviewLogic) downloadArtifactWithContext(ctx context.Context, ref *review.QualityArtifactRef) ([]byte, error) {
	if ref == nil {
		return nil, fmt.Errorf("artifact is missing")
	}
	objectKey := strings.TrimSpace(ref.ObjectKey)
	if objectKey == "" {
		record, err := l.svcCtx.TaskArtifactRepo.Find(ctx, ref.ArtifactID)
		if err != nil {
			return nil, err
		}
		objectKey = record.ObjectKey
	}
	body, err := l.svcCtx.StorageClient.Get(ctx, objectKey)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(body)
	actual := hex.EncodeToString(checksum[:])
	expected := strings.TrimSpace(ref.Checksum)
	if strings.HasPrefix(strings.ToLower(expected), "sha256:") {
		expected = expected[len("sha256:"):]
	}
	if expected != "" && !strings.EqualFold(expected, actual) {
		return nil, fmt.Errorf("artifact checksum mismatch")
	}
	return body, nil
}

func (l *RequirementQualityReviewLogic) persistQualityArtifact(unit *review.QualityReviewUnit, current *review.QualityArtifactRef, body []byte, actorID, operationID string) (*review.QualityArtifactRef, error) {
	writer, ok := l.svcCtx.TaskArtifactRepo.(repo.QualityArtifactWriteRepository)
	if !ok {
		return nil, review.NewError(503, "QUALITY_WRITEBACK_UNAVAILABLE", "artifact repository does not support recoverable quality writeback", true)
	}
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, current.ArtifactID)
	if err != nil {
		return nil, err
	}
	fileName := strings.TrimSpace(record.FileName)
	if fileName == "" {
		fileName = "prd." + current.Format
	}
	firstWrite := unit.SourceArtifact != nil && current.ArtifactID == unit.SourceArtifact.ArtifactID
	title := record.Title
	extra := record.Extra
	if firstWrite {
		artifacts, listErr := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, unit.SourceWorkItemID, "")
		if listErr != nil {
			return nil, listErr
		}
		version := nextQualityReviewArtifactVersion(artifacts)
		title, fileName = qualityReviewArtifactNames(title, fileName, version)
		extra = qualityReviewArtifactVersionExtra(version)
	}
	objectKey := storage.TaskArtifactObjectKey("quality-review", unit.RequirementID, record.RequirementNodeID, record.TaskID, uuid.NewString()+"-"+fileName)
	object, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{Key: objectKey, ContentType: record.MimeType, Body: body})
	if err != nil {
		return nil, err
	}
	input := repo.CreateArtifactInput{TaskID: record.TaskID, RequirementID: unit.RequirementID, RequirementNodeID: record.RequirementNodeID, WorkItemID: unit.SourceWorkItemID, ArtifactType: "FINAL", Format: record.Format, MimeType: record.MimeType, FileName: fileName, Title: title, CreatedBy: actorID, Object: object, Extra: extra}
	updated, err := writer.ApplyQualityWriteback(l.ctx, repo.QualityArtifactWriteInput{
		OperationID: operationID, ExpectedArtifactID: current.ArtifactID, ExpectedChecksum: current.Checksum,
		FirstWrite: firstWrite, Artifact: input,
	})
	if err != nil {
		return nil, err
	}
	return qualityArtifactRefFromRecord(updated, current.Format), nil
}

const (
	qualityReviewArtifactVersionKey = "qualityReviewVersion"
	qualityReviewArtifactNameLimit  = 512
	qualityReviewArtifactNameMarker = "-AI审查版-V"
)

func nextQualityReviewArtifactVersion(artifacts []repo.ArtifactRecord) int {
	maxVersion := 0
	for _, artifact := range artifacts {
		version := qualityReviewArtifactVersion(artifact.Extra)
		if version > maxVersion {
			maxVersion = version
		}
	}
	return maxVersion + 1
}

func qualityReviewArtifactVersion(extra string) int {
	var metadata struct {
		Version int `json:"qualityReviewVersion"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(extra)), &metadata) != nil || metadata.Version < 1 {
		return 0
	}
	return metadata.Version
}

func qualityReviewArtifactVersionExtra(version int) string {
	encoded, _ := json.Marshal(map[string]int{qualityReviewArtifactVersionKey: version})
	return string(encoded)
}

func qualityReviewArtifactNames(title, fileName string, version int) (string, string) {
	if version < 1 {
		version = 1
	}
	fileBase, extension := qualityReviewMarkdownFileParts(fileName)
	if extension == "" {
		extension = ".md"
	}
	fileBase = stripQualityReviewArtifactVersion(fileBase)
	if fileBase == "" {
		fileBase = "prd"
	}

	titleBase, _ := qualityReviewMarkdownFileParts(title)
	titleBase = stripQualityReviewArtifactVersion(titleBase)
	if titleBase == "" {
		titleBase = fileBase
	}
	suffix := qualityReviewArtifactNameMarker + strconv.Itoa(version)
	return appendQualityReviewArtifactSuffix(titleBase, suffix, ""), appendQualityReviewArtifactSuffix(fileBase, suffix, extension)
}

func qualityReviewMarkdownFileParts(value string) (string, string) {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	for _, extension := range []string{".markdown", ".md"} {
		if strings.HasSuffix(lower, extension) {
			return strings.TrimSpace(value[:len(value)-len(extension)]), value[len(value)-len(extension):]
		}
	}
	return value, ""
}

func stripQualityReviewArtifactVersion(value string) string {
	value = strings.TrimSpace(value)
	markerIndex := strings.LastIndex(value, qualityReviewArtifactNameMarker)
	if markerIndex < 0 {
		return value
	}
	versionText := value[markerIndex+len(qualityReviewArtifactNameMarker):]
	version, err := strconv.Atoi(versionText)
	if err != nil || version < 1 {
		return value
	}
	return strings.TrimSpace(value[:markerIndex])
}

func appendQualityReviewArtifactSuffix(base, suffix, extension string) string {
	baseRunes := []rune(strings.TrimSpace(base))
	ending := suffix + extension
	available := qualityReviewArtifactNameLimit - len([]rune(ending))
	if available < 0 {
		available = 0
	}
	if len(baseRunes) > available {
		baseRunes = baseRunes[:available]
	}
	return string(baseRunes) + ending
}

func (l *RequirementQualityReviewLogic) executeQualityWriteback(unit *review.QualityReviewUnit, current *review.QualityArtifactRef, finding review.QualityFinding, changes []review.QualityPatchChange, actorID string) (*review.QualityReviewUnit, error) {
	body, err := l.downloadArtifact(current)
	if err != nil {
		return nil, qualityDocumentError(err)
	}
	updatedBody, err := review.ApplyQualityChanges(current.Format, body, finding, changes)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[quality-review] locate writeback source unit=%s err=%v", unit.UnitID, err)
		return nil, review.NewError(409, "QUALITY_WRITEBACK_STALE", "内容写入状态已变化，请刷新后重试", true)
	}
	return l.executePreparedQualityWriteback(unit, current, finding, changes, updatedBody, nil, actorID, false)
}

func (l *RequirementQualityReviewLogic) executePreparedQualityWriteback(unit *review.QualityReviewUnit, current *review.QualityArtifactRef, finding review.QualityFinding, changes []review.QualityPatchChange, updatedBody []byte, locationOverrides []review.QualityLocationOverrideInput, actorID string, revision bool) (*review.QualityReviewUnit, error) {
	now := time.Now().UTC()
	changes = nonNilQualityChanges(changes)
	operation := review.QualityWritebackOperation{
		OperationID: review.NewID(), FindingID: finding.ID, CycleID: unit.CycleID, RoundID: unit.CurrentRoundID,
		Stage: review.QualityWritebackPrepared, ExpectedArtifact: *current, Changes: changes, Revision: revision,
		LocationOverrides: locationOverrides,
		Resolution:        review.QualityResolution{ResolutionID: review.NewID(), FindingID: finding.ID, Action: review.QualityResolutionApplied, Changes: changes, ActorID: actorID, CreatedAt: now},
		CreatedAt:         now, UpdatedAt: now,
	}
	if finding.WritePlan.Mode == review.QualityWriteManual {
		operation.UpdatedBody = append([]byte(nil), updatedBody...)
	}
	prepared, err := l.store.PrepareWriteback(l.ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID, operation)
	if err != nil {
		return nil, err
	}
	updatedArtifact, err := l.persistQualityArtifact(prepared, current, updatedBody, actorID, operation.OperationID)
	if err != nil {
		return nil, err
	}
	if _, err := l.store.RecordWritebackArtifact(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID, *updatedArtifact); err != nil {
		return nil, err
	}
	return l.store.CompletePreparedWriteback(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID)
}

func nonNilQualityChanges(changes []review.QualityPatchChange) []review.QualityPatchChange {
	if changes == nil {
		return []review.QualityPatchChange{}
	}
	return changes
}

func (l *RequirementQualityReviewLogic) recoverPendingWriteback(unit *review.QualityReviewUnit) (*review.QualityReviewUnit, error) {
	if unit == nil || unit.PendingWriteback == nil {
		return unit, nil
	}
	operation := unit.PendingWriteback
	if operation.CycleID != unit.CycleID {
		return nil, review.NewError(409, "QUALITY_WRITEBACK_STALE", "writeback belongs to an inactive cycle", true)
	}
	if operation.TargetArtifact == nil {
		writer, ok := l.svcCtx.TaskArtifactRepo.(repo.QualityArtifactWriteRepository)
		if !ok {
			return nil, review.NewError(503, "QUALITY_WRITEBACK_UNAVAILABLE", "artifact repository does not support writeback recovery", true)
		}
		record, findErr := writer.FindQualityWriteback(l.ctx, unit.SourceWorkItemID, operation.OperationID)
		if findErr == nil {
			target := qualityArtifactRefFromRecord(record, operation.ExpectedArtifact.Format)
			unit, findErr = l.store.RecordWritebackArtifact(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID, *target)
			if findErr != nil {
				return nil, findErr
			}
		} else if !errors.Is(findErr, repo.ErrTaskNotFound) {
			return nil, findErr
		} else {
			currentRound, roundErr := l.store.GetRound(l.ctx, unit.UnitID, unit.CycleID, operation.RoundID)
			if roundErr != nil {
				return nil, roundErr
			}
			if currentRound == nil {
				return nil, review.NewError(409, "QUALITY_ROUND_MISSING", "写回对应的审查轮次不存在", true)
			}
			finding, _, findingErr := editableManualOrPendingQualityFinding(unit, currentRound, operation.FindingID, operation.Revision)
			if findingErr != nil {
				return nil, findingErr
			}
			updatedBody := operation.UpdatedBody
			if finding.WritePlan.Mode != review.QualityWriteManual {
				body, bodyErr := l.downloadArtifact(&operation.ExpectedArtifact)
				if bodyErr != nil {
					return nil, qualityDocumentError(bodyErr)
				}
				var applyErr error
				updatedBody, applyErr = review.ApplyQualityChanges(operation.ExpectedArtifact.Format, body, *finding, operation.Changes)
				if applyErr != nil {
					logx.WithContext(l.ctx).Errorf("[quality-review] recover PRD writeback unit=%s err=%v", unit.UnitID, applyErr)
					return nil, review.NewError(409, "QUALITY_WRITEBACK_STALE", "内容写入状态已变化，请刷新后重试", true)
				}
			} else if len(updatedBody) == 0 {
				return nil, review.NewError(409, "QUALITY_WRITEBACK_STALE", "无法恢复人工编辑内容，请重新保存", true)
			}
			target, writeErr := l.persistQualityArtifact(unit, &operation.ExpectedArtifact, updatedBody, operation.Resolution.ActorID, operation.OperationID)
			if writeErr != nil {
				return nil, writeErr
			}
			unit, writeErr = l.store.RecordWritebackArtifact(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID, *target)
			if writeErr != nil {
				return nil, writeErr
			}
		}
	}
	return l.store.CompletePreparedWriteback(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID)
}

func qualityArtifactRefFromRecord(record repo.ArtifactRecord, format string) *review.QualityArtifactRef {
	return &review.QualityArtifactRef{ArtifactID: record.ID, StorageObjectID: record.StorageObjectID, ObjectKey: record.ObjectKey, Bucket: record.Bucket, Checksum: record.ChecksumSHA256, Format: format, MimeType: record.MimeType, FileName: record.FileName, SizeBytes: record.SizeBytes}
}

func (l *RequirementQualityReviewLogic) requirementActive(ctx context.Context, requirementID string) bool {
	var count int64
	err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT COUNT(*) FROM requirements WHERE id = ? AND deleted_at IS NULL AND UPPER(status) <> 'TERMINATED'`, requirementID).Scan(&count).Error
	return err == nil && count == 1
}

func validateQualityGuard(unit *review.QualityReviewUnit, guard review.QualityMutationGuard) error {
	if unit == nil || unit.WorkingArtifact == nil {
		return review.NewError(409, "QUALITY_ARTIFACT_MISSING", "当前没有可修改的最终产物", false)
	}
	if guard.CycleID != unit.CycleID || guard.RoundID != unit.CurrentRoundID || guard.ExpectedArtifactID != unit.WorkingArtifact.ArtifactID || guard.ExpectedChecksum != unit.WorkingArtifact.Checksum {
		return review.NewError(409, "QUALITY_SUBMIT_STALE", "审查轮次或最终产物已发生变化，请刷新", true)
	}
	return nil
}

func validateQualityFailureGuard(unit *review.QualityReviewUnit, request review.ConfirmQualityFailureRequest) error {
	if unit == nil || request.CycleID != unit.CycleID || request.RoundID != unit.CurrentRoundID {
		return review.NewError(409, "QUALITY_SUBMIT_STALE", "审查轮次已发生变化，请刷新", true)
	}
	return nil
}

func qualityFailureCanBeConfirmed(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound) bool {
	if unit == nil {
		return false
	}
	if unit.Status == review.QualityFailed {
		return true
	}
	return unit.Status == review.QualityPendingActions &&
		currentRound != nil &&
		currentRound.RoundID == unit.CurrentRoundID &&
		currentRound.AIResult.ReviewState != "completed"
}

func pendingQualityFinding(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound, findingID string) (*review.QualityFinding, error) {
	if unit == nil || currentRound == nil {
		return nil, review.NewError(409, "QUALITY_RESULT_MISSING", "当前没有可处理的审查结果", false)
	}
	if _, resolved := qualityResolvedFindingIDs(currentRound.Resolutions)[findingID]; resolved {
		return nil, review.NewError(409, "QUALITY_FINDING_STALE", "问题已处理或不存在", false)
	}
	for i := range currentRound.AIResult.Findings {
		if currentRound.AIResult.Findings[i].ID == findingID && currentRound.AIResult.Findings[i].Status == review.QualityFindingPending {
			return &currentRound.AIResult.Findings[i], nil
		}
	}
	return nil, review.NewError(409, "QUALITY_FINDING_STALE", "问题已处理或不存在", false)
}

func editableManualQualityFinding(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound, findingID string) (*review.QualityFinding, bool, error) {
	return editableManualOrPendingQualityFinding(unit, currentRound, findingID, true)
}

func editableManualOrPendingQualityFinding(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound, findingID string, allowRevision bool) (*review.QualityFinding, bool, error) {
	if unit == nil || currentRound == nil || unit.Status != review.QualityPendingActions {
		return nil, false, review.NewError(409, "QUALITY_RESULT_MISSING", "当前没有可编辑的审查结果", false)
	}
	var finding *review.QualityFinding
	for i := range currentRound.AIResult.Findings {
		if currentRound.AIResult.Findings[i].ID == findingID {
			finding = &currentRound.AIResult.Findings[i]
			break
		}
	}
	if finding == nil || finding.Status != review.QualityFindingPending {
		return nil, false, review.NewError(409, "QUALITY_FINDING_STALE", "问题已处理或不存在", false)
	}
	if finding.WritePlan.Mode != review.QualityWriteManual {
		return finding, false, nil
	}
	resolved := false
	for i := len(currentRound.Resolutions) - 1; i >= 0; i-- {
		resolution := currentRound.Resolutions[i]
		if resolution.FindingID != findingID {
			continue
		}
		if resolution.Action != review.QualityResolutionApplied || !allowRevision {
			return nil, false, review.NewError(409, "QUALITY_FINDING_STALE", "该问题不能重新编辑", false)
		}
		resolved = true
		break
	}
	return finding, resolved, nil
}

func qualityResolvedFindingIDs(resolutions []review.QualityResolution) map[string]struct{} {
	result := make(map[string]struct{}, len(resolutions))
	for _, resolution := range resolutions {
		result[resolution.FindingID] = struct{}{}
	}
	return result
}

func validateManualQualityLocationOverrides(
	currentRound *review.QualityReviewRound,
	overrides []review.QualityLocationOverrideInput,
	document string,
) ([]review.QualityLocationOverrideInput, error) {
	if len(overrides) == 0 {
		return []review.QualityLocationOverrideInput{}, nil
	}
	if currentRound == nil || len(overrides) > len(currentRound.AIResult.Findings) {
		return nil, fmt.Errorf("location overrides do not match the current round")
	}
	findings := make(map[string]review.QualityFinding, len(currentRound.AIResult.Findings))
	for _, finding := range currentRound.AIResult.Findings {
		findings[finding.ID] = finding
	}
	lastResolution := make(map[string]review.QualityResolution, len(currentRound.Resolutions))
	for _, resolution := range currentRound.Resolutions {
		lastResolution[resolution.FindingID] = resolution
	}
	seen := make(map[string]struct{}, len(overrides))
	validated := make([]review.QualityLocationOverrideInput, 0, len(overrides))
	for _, override := range overrides {
		if _, exists := seen[override.FindingID]; exists {
			return nil, fmt.Errorf("finding %s has duplicate location overrides", override.FindingID)
		}
		seen[override.FindingID] = struct{}{}
		finding, exists := findings[override.FindingID]
		if !exists || finding.Status != review.QualityFindingPending || finding.WritePlan.Mode != review.QualityWriteManual {
			return nil, fmt.Errorf("finding %s cannot update working locations", override.FindingID)
		}
		if resolution, resolved := lastResolution[override.FindingID]; resolved && resolution.Action != review.QualityResolutionApplied {
			return nil, fmt.Errorf("finding %s resolution cannot update working locations", override.FindingID)
		}
		validLocations := make([]review.QualityRebasedLocation, 0, len(override.Locations))
		seenLocationIndexes := make(map[int]struct{}, len(override.Locations))
		for _, location := range override.Locations {
			if _, duplicate := seenLocationIndexes[location.LocationIndex]; duplicate {
				continue
			}
			seenLocationIndexes[location.LocationIndex] = struct{}{}
			if err := review.ValidateQualityWorkingLocations(document, []review.QualityRebasedLocation{location}, len(finding.Locations)); err == nil {
				validLocations = append(validLocations, location)
			}
		}
		if len(validLocations) > 0 {
			override.Locations = validLocations
			validated = append(validated, override)
		}
	}
	return validated, nil
}

func resolveSubmittedQualityChanges(original, submitted []review.QualityPatchChange) ([]review.QualityPatchChange, error) {
	if len(submitted) == 0 {
		return append([]review.QualityPatchChange(nil), original...), nil
	}
	if len(submitted) != len(original) {
		return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "补丁数量不能改变", false)
	}
	byID := make(map[string]review.QualityPatchChange, len(submitted))
	for _, change := range submitted {
		byID[change.ChangeID] = change
	}
	resolved := make([]review.QualityPatchChange, len(original))
	for i, base := range original {
		edited, ok := byID[base.ChangeID]
		if !ok {
			return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "缺少补丁 "+base.ChangeID, false)
		}
		if edited.Action != "" && edited.Action != base.Action {
			return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "不能修改补丁操作", false)
		}
		if edited.LocationIndex != 0 && edited.LocationIndex != base.LocationIndex {
			return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "不能修改补丁位置", false)
		}
		if edited.ExpectedTargetText != "" && edited.ExpectedTargetText != base.ExpectedTargetText {
			return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "不能修改原文锚点", false)
		}
		if edited.NewContent != nil {
			content := strings.TrimSpace(*edited.NewContent)
			if base.Action != review.QualityPatchDelete && content == "" {
				return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "写入内容不能为空", false)
			}
			base.NewContent = &content
		}
		resolved[i] = base
	}
	return resolved, nil
}

func carriedNotApplicableResolutions(resolutions []review.QualityResolution) []review.QualityResolution {
	result := make([]review.QualityResolution, 0)
	for _, resolution := range resolutions {
		if resolution.Action == review.QualityResolutionNotApplicable {
			result = append(result, resolution)
		}
	}
	return result
}

func (l *RequirementQualityReviewLogic) optionalInformationClassification(ctx context.Context, requirementID string) qualityInformationClassification {
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return qualityInformationClassification{}
	}
	store := review.NewMongoStore(l.svcCtx.MongoDB)
	instance, err := store.GetInstanceByRequirement(ctx, requirementID, review.TypeRequirementInfo)
	if err != nil {
		logx.WithContext(ctx).Errorf("[quality-review] read optional information classification requirement=%s err=%v", requirementID, err)
		return qualityInformationClassification{}
	}
	if instance == nil || instance.Status != review.InstanceCompleted {
		return qualityInformationClassification{}
	}
	requirementType, _ := instance.CurrentValues["requirementType"].(string)
	complexity, _ := instance.CurrentValues["complexity"].(string)
	clientTypes := qualityConfirmedStringSlice(instance.CurrentValues["clientTypes"])
	requirementType = strings.TrimSpace(requirementType)
	complexity = strings.TrimSpace(complexity)
	if !qualityStringAllowed(requirementType, review.RequirementTypes) {
		requirementType = ""
	}
	if !qualityStringAllowed(complexity, review.Complexities) {
		complexity = ""
	}
	return qualityInformationClassification{RequirementType: requirementType, Complexity: complexity, ClientTypes: clientTypes}
}

func qualityConfirmedStringSlice(value any) []string {
	payload, err := json.Marshal(value)
	if err != nil {
		return []string{}
	}
	var values []any
	if err := json.Unmarshal(payload, &values); err != nil {
		return []string{}
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, rawValue := range values {
		value, ok := rawValue.(string)
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if !qualityStringAllowed(value, review.ClientTypes) {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func qualityStringAllowed(value string, allowed []string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func (l *RequirementQualityReviewLogic) sourceAssignee(ctx context.Context, sourceID string) string {
	var value string
	_ = l.svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT COALESCE(assignee_user_id::text, '') FROM work_items WHERE id = ?`, sourceID).Scan(&value).Error
	return value
}

func (l *RequirementQualityReviewLogic) GetRound(reviewWorkItemID, roundID string) (*review.QualityRoundDetail, error) {
	parent, err := l.loadParent(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(parent.RequirementID); err != nil {
		return nil, review.NewError(403, "REVIEW_FORBIDDEN", "you cannot access this review task", false)
	}
	if l.store == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审查存储不可用", false)
	}
	source, err := l.loadSource(parent.SourceWorkItemID)
	if err != nil {
		return nil, err
	}
	unit, err := l.store.GetUnitBySource(l.ctx, reviewWorkItemID, source.ID)
	if err != nil {
		return nil, err
	}
	if unit == nil || unit.CycleID == "" {
		return nil, review.NewError(404, "QUALITY_ROUND_NOT_FOUND", "审查轮次不存在", false)
	}
	round, err := l.store.GetRound(l.ctx, unit.UnitID, unit.CycleID, roundID)
	if err != nil {
		return nil, err
	}
	if round == nil {
		return nil, review.NewError(404, "QUALITY_ROUND_NOT_FOUND", "审查轮次不存在", false)
	}
	if review.IsLarkQualityFormat(round.Artifact.Format) {
		preview := ""
		if round.AIResult.Source.SourceURL != nil {
			preview = strings.TrimSpace(*round.AIResult.Source.SourceURL)
		}
		return &review.QualityRoundDetail{Round: *round, Preview: preview}, nil
	}
	body, err := l.downloadArtifact(&round.Artifact)
	if err != nil {
		return nil, qualityDocumentError(err)
	}
	snapshot, err := review.ExtractQualityDocumentSnapshot(round.Artifact.Format, body)
	if err != nil {
		return nil, qualityDocumentError(err)
	}
	return &review.QualityRoundDetail{Round: *round, Preview: snapshot.Text}, nil
}

func qualityDocumentError(err error) error {
	logx.Errorf("[quality-review] invalid PRD document: %v", err)
	return review.NewError(409, "QUALITY_DOCUMENT_INVALID", "PRD 无法读取或内容过大，请调整后重试", true)
}

func qualityCompletionVersion(source qualitySourceRow) string {
	if source.CompletedAt == nil || source.CompletedAt.IsZero() {
		return ""
	}
	completedAt := source.CompletedAt.UTC()
	return source.ID + ":" + completedAt.Format(time.RFC3339Nano)
}

func qualityOptionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func (l *RequirementQualityReviewLogic) selectFinalForQualityReview(sourceID, requirementHint string) (*qualitySelectedArtifact, *repo.ArtifactRecord, error) {
	records, err := l.svcCtx.TaskArtifactRepo.ListByWorkItem(l.ctx, sourceID, "FINAL")
	if err != nil {
		return nil, nil, err
	}
	_, latest := selectLatestFinalMarkdown(records)
	selected, err := selectQualityReviewTarget(records, requirementHint)
	return selected, latest, err
}

// selectLatestFinalMarkdown keeps quality review scoped to one document even
// when a work item has multiple FINAL outputs. Non-Markdown files and links do
// not participate in target selection; among Markdown files, the most recently
// updated artifact wins.
func selectLatestFinalMarkdown(records []repo.ArtifactRecord) (*repo.ArtifactRecord, *repo.ArtifactRecord) {
	var latest *repo.ArtifactRecord
	var latestMarkdown *repo.ArtifactRecord
	for i := range records {
		record := &records[i]
		if latest == nil || qualityArtifactNewer(record, latest) {
			latest = record
		}
		if !strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "FILE") {
			continue
		}
		if review.NormalizeQualityFormat(record.Format, record.FileName, record.MimeType) == "" {
			continue
		}
		if latestMarkdown == nil || qualityArtifactNewer(record, latestMarkdown) {
			latestMarkdown = record
		}
	}
	return latestMarkdown, latest
}

func qualityArtifactNewer(candidate, current *repo.ArtifactRecord) bool {
	if candidate.UpdatedAt != current.UpdatedAt {
		return candidate.UpdatedAt > current.UpdatedAt
	}
	if candidate.CreatedAt != current.CreatedAt {
		return candidate.CreatedAt > current.CreatedAt
	}
	return candidate.ID > current.ID
}
