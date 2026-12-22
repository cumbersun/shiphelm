package handler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type qualityReviewDurationDTO struct {
	Available  bool    `json:"available"`
	Count      int64   `json:"count"`
	AvgSeconds float64 `json:"avgSeconds"`
	AvgHours   float64 `json:"avgHours"`
	P50Seconds float64 `json:"p50Seconds"`
	P50Hours   float64 `json:"p50Hours"`
	P95Seconds float64 `json:"p95Seconds"`
	P95Hours   float64 `json:"p95Hours"`
}

type qualitySuggestionAdoptionDTO struct {
	Total        int64   `json:"total"`
	Valid        int64   `json:"valid"`
	Adopted      int64   `json:"adopted"`
	AdoptionRate float64 `json:"adoptionRate"`
}

type qualityCheckItemDistributionDTO struct {
	Type  string  `json:"type"`
	Label string  `json:"label"`
	Count int64   `json:"count"`
	Rate  float64 `json:"rate"`
}

type qualityReviewMetricsDTO struct {
	AIMetricsAvailable    bool                              `json:"aiMetricsAvailable"`
	ReviewDuration        qualityReviewDurationDTO          `json:"reviewDuration"`
	SuggestionAdoption    qualitySuggestionAdoptionDTO      `json:"suggestionAdoption"`
	CheckItemDistribution []qualityCheckItemDistributionDTO `json:"checkItemDistribution"`
}

func (f metricsFilter) qualityReviewWhere(startIndex int) (string, []any) {
	where, args := f.baseWhere(startIndex)
	if f.From != nil {
		where += fmt.Sprintf(" and wi.completed_at >= $%d", startIndex+len(args))
		args = append(args, *f.From)
	}
	if f.To != nil {
		where += fmt.Sprintf(" and wi.completed_at < $%d", startIndex+len(args))
		args = append(args, *f.To)
	}
	return where, args
}

func qualityReviewDurationQuery(scopedWhere string, autoPassArrayPlaceholder ...string) string {
	autoPassCondition := ""
	if len(autoPassArrayPlaceholder) > 0 && strings.TrimSpace(autoPassArrayPlaceholder[0]) != "" {
		autoPassCondition = "\n\t  and not (wi.id::text = any(" + autoPassArrayPlaceholder[0] + "::text[]))"
	}
	return `select
		count(*) as cnt,
		coalesce(avg(extract(epoch from (wi.completed_at - wi.started_at))), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by extract(epoch from (wi.completed_at - wi.started_at))), 0) as p50_seconds,
		coalesce(percentile_cont(0.95) within group (order by extract(epoch from (wi.completed_at - wi.started_at))), 0) as p95_seconds
	from work_items wi
	join requirements r on r.id::text = wi.requirement_id::text
	where ` + scopedWhere + `
	  and wi.deleted_at is null
	  and wi.work_item_type = 'review'
	  and wi.extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW'
	  and wi.status = 'completed'
	  and wi.started_at is not null
	  and wi.completed_at is not null
	  and wi.completed_at >= wi.started_at` + autoPassCondition
}

func qualityReviewAutoPassFilter() bson.M {
	return bson.M{
		"status":         review.QualityPassed,
		"autoPassReason": bson.M{"$exists": true, "$nin": bson.A{"", nil}},
	}
}

func loadQualityReviewAutoPassWorkItemIDs(ctx context.Context, db *mongo.Database, requirementIDs []string) ([]string, error) {
	if db == nil || len(requirementIDs) == 0 {
		return []string{}, nil
	}
	filter := qualityReviewAutoPassFilter()
	filter["requirementId"] = bson.M{"$in": requirementIDs}
	cursor, err := db.Collection(review.QualityUnitsCollection).Find(ctx, filter, options.Find().SetProjection(bson.M{"reviewWorkItemId": 1}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var rows []struct {
		ReviewWorkItemID string `bson:"reviewWorkItemId"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := strings.TrimSpace(row.ReviewWorkItemID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func qualityReviewRoundFilter(unitIDs []string, from, to *time.Time) bson.M {
	filter := bson.M{"unitId": bson.M{"$in": unitIDs}}
	createdAt := bson.M{}
	if from != nil {
		createdAt["$gte"] = *from
	}
	if to != nil {
		createdAt["$lt"] = *to
	}
	if len(createdAt) > 0 {
		filter["createdAt"] = createdAt
	}
	return filter
}

func loadQualityReviewRounds(ctx context.Context, db *mongo.Database, requirementIDs []string, from, to *time.Time) ([]review.QualityReviewRound, error) {
	if db == nil || len(requirementIDs) == 0 {
		return []review.QualityReviewRound{}, nil
	}
	unitCursor, err := db.Collection(review.QualityUnitsCollection).Find(ctx, bson.M{
		"requirementId": bson.M{"$in": requirementIDs},
		"status":        bson.M{"$nin": bson.A{review.QualityDeleted, review.QualityInvalidated}},
	}, options.Find().SetProjection(bson.M{"unitId": 1}))
	if err != nil {
		return nil, err
	}
	defer unitCursor.Close(ctx)
	var units []struct {
		UnitID string `bson:"unitId"`
	}
	if err := unitCursor.All(ctx, &units); err != nil {
		return nil, err
	}
	unitIDs := make([]string, 0, len(units))
	seen := make(map[string]struct{}, len(units))
	for _, unit := range units {
		id := strings.TrimSpace(unit.UnitID)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		unitIDs = append(unitIDs, id)
	}
	if len(unitIDs) == 0 {
		return []review.QualityReviewRound{}, nil
	}
	roundCursor, err := db.Collection(review.QualityRoundsCollection).Find(ctx, qualityReviewRoundFilter(unitIDs, from, to))
	if err != nil {
		return nil, err
	}
	defer roundCursor.Close(ctx)
	var rounds []review.QualityReviewRound
	if err := roundCursor.All(ctx, &rounds); err != nil {
		return nil, err
	}
	return rounds, nil
}

func summarizeQualityReviewRounds(rounds []review.QualityReviewRound) qualityReviewMetricsDTO {
	result := qualityReviewMetricsDTO{AIMetricsAvailable: true, CheckItemDistribution: []qualityCheckItemDistributionDTO{}}
	counts := make(map[string]int64)
	for _, round := range rounds {
		latestResolution := latestQualityResolutionActions(round.Resolutions)
		for _, finding := range round.AIResult.Findings {
			result.SuggestionAdoption.Total++
			action := latestResolution[finding.ID]
			valid, _ := qualityReviewFindingValidity(finding, action)
			if !valid {
				continue
			}
			result.SuggestionAdoption.Valid++
			if action == review.QualityResolutionApplied {
				result.SuggestionAdoption.Adopted++
			}
			counts[normalizeQualityCheckItemType(finding.Role)]++
		}
	}
	result.SuggestionAdoption.AdoptionRate = rate(result.SuggestionAdoption.Adopted, result.SuggestionAdoption.Valid)
	for itemType, count := range counts {
		result.CheckItemDistribution = append(result.CheckItemDistribution, qualityCheckItemDistributionDTO{
			Type: itemType, Label: qualityCheckItemLabel(itemType), Count: count,
			Rate: rate(count, result.SuggestionAdoption.Valid),
		})
	}
	sort.Slice(result.CheckItemDistribution, func(i, j int) bool {
		left := qualityCheckItemOrder(result.CheckItemDistribution[i].Type)
		right := qualityCheckItemOrder(result.CheckItemDistribution[j].Type)
		if left != right {
			return left < right
		}
		return result.CheckItemDistribution[i].Type < result.CheckItemDistribution[j].Type
	})
	return result
}

func latestQualityResolutionActions(resolutions []review.QualityResolution) map[string]string {
	actions := make(map[string]string, len(resolutions))
	for _, resolution := range resolutions {
		actions[resolution.FindingID] = resolution.Action
	}
	return actions
}

func qualityReviewFindingValidity(finding review.QualityFinding, action string) (bool, string) {
	switch {
	case finding.Status == review.QualityFindingWithdrawnFalsePositive:
		return false, "误报"
	case finding.Status == review.QualityFindingNotApplicable:
		return false, "不适用"
	case action == review.QualityResolutionNotApplicable:
		return false, "已标记不适用"
	default:
		return true, ""
	}
}

func normalizeQualityCheckItemType(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "OTHER"
	}
	return value
}

func qualityCheckItemLabel(itemType string) string {
	switch itemType {
	case "PD":
		return "产品完整性"
	case "RD":
		return "研发可实现性"
	case "QC":
		return "测试可验证性"
	case "DESIGN":
		return "设计完整性"
	case "COMPLIANCE":
		return "合规风险"
	default:
		return "其他"
	}
}

func qualityCheckItemOrder(itemType string) int {
	switch itemType {
	case "PD":
		return 0
	case "RD":
		return 1
	case "QC":
		return 2
	case "DESIGN":
		return 3
	case "COMPLIANCE":
		return 4
	default:
		return 5
	}
}
