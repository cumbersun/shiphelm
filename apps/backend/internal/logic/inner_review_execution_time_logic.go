package logic

import (
	"context"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type informationReviewExecutionStore interface {
	ListExecutionRounds(context.Context, string) ([]review.AIReviewRound, error)
}

type qualityReviewExecutionStore interface {
	GetUnitBySource(context.Context, string, string) (*review.QualityReviewUnit, error)
	ListRoundsByUnit(context.Context, string) ([]review.QualityReviewRound, error)
}

type InnerReviewExecutionTimeLogic struct {
	ctx          context.Context
	db           *gorm.DB
	infoStore    informationReviewExecutionStore
	qualityStore qualityReviewExecutionStore
}

func NewInnerReviewExecutionTimeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InnerReviewExecutionTimeLogic {
	if svcCtx == nil {
		return newInnerReviewExecutionTimeLogic(ctx, nil, nil, nil)
	}
	return newInnerReviewExecutionTimeLogic(
		ctx,
		svcCtx.DefaultDB,
		review.NewMongoStore(svcCtx.MongoDB),
		review.NewQualityMongoStore(svcCtx.MongoDB),
	)
}

func newInnerReviewExecutionTimeLogic(
	ctx context.Context,
	db *gorm.DB,
	infoStore informationReviewExecutionStore,
	qualityStore qualityReviewExecutionStore,
) *InnerReviewExecutionTimeLogic {
	return &InnerReviewExecutionTimeLogic{ctx: ctx, db: db, infoStore: infoStore, qualityStore: qualityStore}
}

func (l *InnerReviewExecutionTimeLogic) Get(workItemID string) (*types.ReviewExecutionTimes, error) {
	workItemID = strings.TrimSpace(workItemID)
	if workItemID == "" {
		return nil, review.NewError(400, "VALIDATION_FAILED", "work_item_id is required", false)
	}
	if l.db == nil {
		return nil, review.NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}

	var item struct {
		ID               string `gorm:"column:id"`
		SourceWorkItemID string `gorm:"column:source_work_item_id"`
		ReviewType       string `gorm:"column:review_type"`
	}
	if err := l.db.WithContext(l.ctx).Raw(`
		SELECT id,
		       COALESCE(source_work_item_id::text, '') AS source_work_item_id,
		       COALESCE(extra #>> '{review,reviewType}', '') AS review_type
		FROM work_items
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		LIMIT 1
	`, workItemID).Scan(&item).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(item.ID) == "" {
		return nil, review.NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "review work item not found", false)
	}

	switch item.ReviewType {
	case review.TypeRequirementInfo:
		return l.getInformationReview(item.ID)
	case review.TypeRequirementQuality:
		return l.getQualityReview(item.ID, item.SourceWorkItemID)
	default:
		return nil, review.NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "review work item not found", false)
	}
}

func (l *InnerReviewExecutionTimeLogic) getInformationReview(workItemID string) (*types.ReviewExecutionTimes, error) {
	if l.infoStore == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	rounds, err := l.infoStore.ListExecutionRounds(l.ctx, workItemID)
	if err != nil {
		return nil, l.storageError("information rounds", workItemID, err)
	}
	rounds = append([]review.AIReviewRound(nil), rounds...)
	sort.SliceStable(rounds, func(i, j int) bool { return rounds[i].RoundNo > rounds[j].RoundNo })
	result := &types.ReviewExecutionTimes{WorkItemID: workItemID, ReviewType: review.TypeRequirementInfo, Executions: []types.ReviewExecutionTime{}}
	for roundIndex := range rounds {
		round := &rounds[roundIndex]
		attempts := append([]review.ReviewAttempt(nil), round.Attempts...)
		sort.SliceStable(attempts, func(i, j int) bool { return attempts[i].AttemptNo > attempts[j].AttemptNo })
		for attemptIndex := range attempts {
			attempt := &attempts[attemptIndex]
			item := executionTimeResponse(attempt.AttemptNo, attempt.Status, attempt.StartedAt, attempt.CompletedAt)
			roundID, roundNo := round.RoundID, round.RoundNo
			item.RoundID, item.RoundNo = &roundID, &roundNo
			result.Executions = append(result.Executions, item)
		}
	}
	if len(result.Executions) == 0 {
		return nil, reviewExecutionNotFound()
	}
	return result, nil
}

func (l *InnerReviewExecutionTimeLogic) getQualityReview(workItemID, sourceWorkItemID string) (*types.ReviewExecutionTimes, error) {
	if l.qualityStore == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	sourceWorkItemID = strings.TrimSpace(sourceWorkItemID)
	if sourceWorkItemID == "" {
		return nil, reviewExecutionNotFound()
	}
	unit, err := l.qualityStore.GetUnitBySource(l.ctx, workItemID, sourceWorkItemID)
	if err != nil {
		return nil, l.storageError("quality unit", workItemID, err)
	}
	if unit == nil || len(unit.Attempts) == 0 {
		return nil, reviewExecutionNotFound()
	}
	rounds, err := l.qualityStore.ListRoundsByUnit(l.ctx, unit.UnitID)
	if err != nil {
		return nil, l.storageError("quality rounds", workItemID, err)
	}
	roundByMessageID := make(map[string]review.QualityReviewRound, len(rounds))
	for index := range rounds {
		if messageID := strings.TrimSpace(rounds[index].AttemptMessageID); messageID != "" {
			roundByMessageID[messageID] = rounds[index]
		}
	}
	result := &types.ReviewExecutionTimes{WorkItemID: workItemID, ReviewType: review.TypeRequirementQuality, Executions: make([]types.ReviewExecutionTime, 0, len(unit.Attempts))}
	attempts := append([]review.QualityAttempt(nil), unit.Attempts...)
	sort.SliceStable(attempts, func(i, j int) bool { return attempts[i].AttemptNo > attempts[j].AttemptNo })
	for index := range attempts {
		attempt := &attempts[index]
		var startedAt *time.Time
		if !attempt.StartedAt.IsZero() {
			startedAt = &attempt.StartedAt
		}
		item := executionTimeResponse(attempt.AttemptNo, attempt.Status, startedAt, attempt.CompletedAt)
		cycleID := attempt.CycleID
		item.CycleID = &cycleID
		if round, ok := roundByMessageID[attempt.MessageID]; ok {
			roundID, roundNo := round.RoundID, round.RoundNo
			item.RoundID, item.RoundNo = &roundID, &roundNo
		}
		result.Executions = append(result.Executions, item)
	}
	return result, nil
}

func (l *InnerReviewExecutionTimeLogic) storageError(stage, workItemID string, err error) error {
	if typed, ok := review.IsReviewError(err); ok {
		return typed
	}
	logx.WithContext(l.ctx).Errorf("[review-execution-time] Mongo read failed: stage=%s work_item_id=%s error=%v", stage, workItemID, err)
	return review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
}

func executionTimeResponse(attemptNo int, status string, startedAt, completedAt *time.Time) types.ReviewExecutionTime {
	result := types.ReviewExecutionTime{
		Status:    status,
		AttemptNo: attemptNo,
	}
	if startedAt != nil && !startedAt.IsZero() {
		value := startedAt.Unix()
		result.StartedAt = &value
	}
	if completedAt != nil && !completedAt.IsZero() {
		value := completedAt.Unix()
		result.CompletedAt = &value
	}
	if result.StartedAt != nil && result.CompletedAt != nil && *result.CompletedAt >= *result.StartedAt {
		value := *result.CompletedAt - *result.StartedAt
		result.DurationSeconds = &value
	}
	return result
}

func reviewExecutionNotFound() error {
	return review.NewError(404, "REVIEW_EXECUTION_NOT_FOUND", "review execution not found", false)
}
