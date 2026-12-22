package handler

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/lib/pq"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

type qualityReviewDetailUnit struct {
	RequirementID    string `bson:"requirementId"`
	ReviewWorkItemID string `bson:"reviewWorkItemId"`
}

type qualityReviewRequirementDetail struct {
	RequirementID string `gorm:"column:requirement_id"`
	RequirementNo string `gorm:"column:requirement_no"`
	Title         string `gorm:"column:title"`
}

type qualityReviewDetailItemDTO struct {
	RequirementID    string     `json:"requirementId"`
	RequirementNo    string     `json:"requirementNo"`
	RequirementTitle string     `json:"requirementTitle"`
	RequirementURL   string     `json:"requirementUrl"`
	ReviewWorkItemID string     `json:"reviewWorkItemId,omitempty"`
	UnitID           string     `json:"unitId,omitempty"`
	RoundID          string     `json:"roundId,omitempty"`
	RoundNo          int        `json:"roundNo,omitempty"`
	FindingID        string     `json:"findingId,omitempty"`
	FindingTitle     string     `json:"findingTitle,omitempty"`
	Suggestion       string     `json:"suggestion,omitempty"`
	ItemType         string     `json:"itemType,omitempty"`
	ItemLabel        string     `json:"itemLabel,omitempty"`
	Severity         string     `json:"severity,omitempty"`
	Status           string     `json:"status,omitempty"`
	Action           string     `json:"action,omitempty"`
	ResolutionReason string     `json:"resolutionReason,omitempty"`
	Valid            bool       `json:"valid"`
	Adopted          bool       `json:"adopted"`
	ExclusionReason  string     `json:"exclusionReason,omitempty"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
	RoundCreatedAt   *time.Time `json:"roundCreatedAt,omitempty"`
	DurationSeconds  float64    `json:"durationSeconds,omitempty"`
	DurationHours    float64    `json:"durationHours,omitempty"`
}

type qualityReviewDetailsResp struct {
	Available bool                         `json:"available"`
	Metric    string                       `json:"metric"`
	ItemType  string                       `json:"itemType,omitempty"`
	Total     int                          `json:"total"`
	Limit     int                          `json:"limit"`
	Offset    int                          `json:"offset"`
	HasMore   bool                         `json:"hasMore"`
	Items     []qualityReviewDetailItemDTO `json:"items"`
}

func qualityReviewDurationDetailsQuery(scopedWhere string, page metricsPage, autoPassArrayPlaceholder ...string) string {
	autoPassCondition := ""
	if len(autoPassArrayPlaceholder) > 0 && strings.TrimSpace(autoPassArrayPlaceholder[0]) != "" {
		autoPassCondition = "\n\t  and not (wi.id::text = any(" + autoPassArrayPlaceholder[0] + "::text[]))"
	}
	return `select
		r.id::text as requirement_id,
		coalesce(r.requirement_no, '') as requirement_no,
		coalesce(r.title, '') as title,
		wi.id::text as work_item_id,
		wi.started_at,
		wi.completed_at,
		extract(epoch from (wi.completed_at - wi.started_at)) as duration_seconds,
		count(*) over() as total_count
	from work_items wi
	join requirements r on r.id::text = wi.requirement_id::text
	where ` + scopedWhere + `
	  and wi.deleted_at is null
	  and wi.work_item_type = 'review'
	  and wi.extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW'
	  and wi.status = 'completed'
	  and wi.started_at is not null
	  and wi.completed_at is not null
	  and wi.completed_at >= wi.started_at` + autoPassCondition + `
	order by duration_seconds desc, wi.completed_at desc
	limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset)
}

func buildQualityReviewFindingDetails(
	rounds []review.QualityReviewRound,
	units map[string]qualityReviewDetailUnit,
	requirements map[string]qualityReviewRequirementDetail,
	metric string,
	itemType string,
) []qualityReviewDetailItemDTO {
	filterType := normalizeQualityCheckItemType(itemType)
	if strings.TrimSpace(itemType) == "" {
		filterType = ""
	}
	items := make([]qualityReviewDetailItemDTO, 0)
	for _, round := range rounds {
		unit, ok := units[round.UnitID]
		if !ok {
			continue
		}
		requirement := requirements[unit.RequirementID]
		resolutions := make(map[string]review.QualityResolution, len(round.Resolutions))
		for _, resolution := range round.Resolutions {
			resolutions[resolution.FindingID] = resolution
		}
		for _, finding := range round.AIResult.Findings {
			resolution := resolutions[finding.ID]
			action := resolution.Action
			valid, exclusionReason := qualityReviewFindingValidity(finding, action)
			normalizedType := normalizeQualityCheckItemType(finding.Role)
			if metric == "check_item" && (!valid || (filterType != "" && normalizedType != filterType)) {
				continue
			}
			createdAt := round.CreatedAt
			items = append(items, qualityReviewDetailItemDTO{
				RequirementID: unit.RequirementID, RequirementNo: requirement.RequirementNo,
				RequirementTitle: requirement.Title, RequirementURL: codriveRequirementURL(unit.RequirementID),
				ReviewWorkItemID: unit.ReviewWorkItemID, UnitID: round.UnitID, RoundID: round.RoundID, RoundNo: round.RoundNo,
				FindingID: finding.ID, FindingTitle: finding.Title, Suggestion: finding.Suggestion,
				ItemType: normalizedType, ItemLabel: qualityCheckItemLabel(normalizedType), Severity: finding.Severity,
				Status: finding.Status, Action: action, ResolutionReason: strings.TrimSpace(resolution.Reason), Valid: valid, Adopted: action == review.QualityResolutionApplied,
				ExclusionReason: exclusionReason, RoundCreatedAt: &createdAt,
			})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.RoundCreatedAt != nil && right.RoundCreatedAt != nil && !left.RoundCreatedAt.Equal(*right.RoundCreatedAt) {
			return left.RoundCreatedAt.After(*right.RoundCreatedAt)
		}
		if left.RequirementNo != right.RequirementNo {
			return left.RequirementNo < right.RequirementNo
		}
		if left.RoundNo != right.RoundNo {
			return left.RoundNo > right.RoundNo
		}
		return left.FindingID < right.FindingID
	})
	return items
}

func loadQualityReviewDetailUnits(ctx context.Context, db *mongo.Database, requirementIDs []string) (map[string]qualityReviewDetailUnit, []string, error) {
	result := make(map[string]qualityReviewDetailUnit)
	if db == nil || len(requirementIDs) == 0 {
		return result, []string{}, nil
	}
	cursor, err := db.Collection(review.QualityUnitsCollection).Find(ctx, bson.M{
		"requirementId": bson.M{"$in": requirementIDs},
		"status":        bson.M{"$nin": bson.A{review.QualityDeleted, review.QualityInvalidated}},
	})
	if err != nil {
		return nil, nil, err
	}
	defer cursor.Close(ctx)
	var rows []review.QualityReviewUnit
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, nil, err
	}
	unitIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.UnitID) == "" {
			continue
		}
		result[row.UnitID] = qualityReviewDetailUnit{RequirementID: row.RequirementID, ReviewWorkItemID: row.ReviewWorkItemID}
		unitIDs = append(unitIDs, row.UnitID)
	}
	return result, unitIDs, nil
}

func GetQualityReviewDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		if !svcCtx.Conf().Auth.DisableMiddleware {
			userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
			if svcCtx.RoleAssignmentsModel == nil {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
			isAdmin, err := svcCtx.RoleAssignmentsModel.IsSystemAdmin(r.Context(), userID)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			if !isAdmin {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
		}

		metric := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("metric")))
		if metric != "duration" && metric != "suggestion" && metric != "check_item" {
			writeLifecycleError(r, w, http.StatusBadRequest, "metric must be duration, suggestion or check_item")
			return
		}
		page := parseMetricsPage(r)
		filter := parseMetricsFilter(r)
		ctx := r.Context()
		db := svcCtx.DefaultDB.WithContext(ctx)
		itemType := normalizeQualityCheckItemType(r.URL.Query().Get("itemType"))
		if strings.TrimSpace(r.URL.Query().Get("itemType")) == "" {
			itemType = ""
		}

		if svcCtx.MongoDB == nil {
			writeLifecycleSuccess(r, w, http.StatusOK, qualityReviewDetailsResp{Available: false, Metric: metric, ItemType: itemType, Limit: page.Limit, Offset: page.Offset, Items: []qualityReviewDetailItemDTO{}})
			return
		}
		baseWhere, baseArgs := filter.baseWhere(1)
		var requirementRows []struct {
			ID            string `gorm:"column:id"`
			RequirementNo string `gorm:"column:requirement_no"`
			Title         string `gorm:"column:title"`
		}
		if err := db.Raw(`select r.id::text as id, coalesce(r.requirement_no, '') as requirement_no, coalesce(r.title, '') as title from requirements r where `+baseWhere, baseArgs...).Scan(&requirementRows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		requirementIDs := make([]string, 0, len(requirementRows))
		requirements := make(map[string]qualityReviewRequirementDetail, len(requirementRows))
		for _, row := range requirementRows {
			requirementIDs = append(requirementIDs, row.ID)
			requirements[row.ID] = qualityReviewRequirementDetail{RequirementID: row.ID, RequirementNo: row.RequirementNo, Title: row.Title}
		}

		if metric == "duration" {
			where, args := filter.qualityReviewWhere(1)
			autoPassIDs, err := loadQualityReviewAutoPassWorkItemIDs(ctx, svcCtx.MongoDB, requirementIDs)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			autoPassPlaceholder := ""
			if len(autoPassIDs) > 0 {
				autoPassPlaceholder = pgPlaceholder(len(args) + 1)
				args = append(args, pq.Array(autoPassIDs))
			}
			var rows []struct {
				RequirementID string     `gorm:"column:requirement_id"`
				RequirementNo string     `gorm:"column:requirement_no"`
				Title         string     `gorm:"column:title"`
				WorkItemID    string     `gorm:"column:work_item_id"`
				StartedAt     *time.Time `gorm:"column:started_at"`
				CompletedAt   *time.Time `gorm:"column:completed_at"`
				Duration      float64    `gorm:"column:duration_seconds"`
				TotalCount    int        `gorm:"column:total_count"`
			}
			if err := db.Raw(qualityReviewDurationDetailsQuery(where, page, autoPassPlaceholder), args...).Scan(&rows).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			items := make([]qualityReviewDetailItemDTO, 0, len(rows))
			total := 0
			for _, row := range rows {
				total = row.TotalCount
				items = append(items, qualityReviewDetailItemDTO{
					RequirementID: row.RequirementID, RequirementNo: row.RequirementNo, RequirementTitle: row.Title,
					RequirementURL: codriveRequirementURL(row.RequirementID), ReviewWorkItemID: row.WorkItemID,
					StartedAt: row.StartedAt, CompletedAt: row.CompletedAt,
					DurationSeconds: round2(row.Duration), DurationHours: round2(row.Duration / 3600), Valid: true,
				})
			}
			writeLifecycleSuccess(r, w, http.StatusOK, qualityReviewDetailsResp{Available: true, Metric: metric, Total: total, Limit: page.Limit, Offset: page.Offset, HasMore: page.Offset+len(items) < total, Items: items})
			return
		}

		units, unitIDs, err := loadQualityReviewDetailUnits(ctx, svcCtx.MongoDB, requirementIDs)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		rounds := []review.QualityReviewRound{}
		if len(unitIDs) > 0 {
			cursor, findErr := svcCtx.MongoDB.Collection(review.QualityRoundsCollection).Find(ctx, qualityReviewRoundFilter(unitIDs, filter.From, filter.To))
			if findErr != nil {
				writeLifecycleError(r, w, http.StatusInternalServerError, findErr.Error())
				return
			}
			if err = cursor.All(ctx, &rounds); err != nil {
				cursor.Close(ctx)
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			cursor.Close(ctx)
		}
		allItems := buildQualityReviewFindingDetails(rounds, units, requirements, metric, itemType)
		total := len(allItems)
		start := page.Offset
		if start > total {
			start = total
		}
		end := start + page.Limit
		if end > total {
			end = total
		}
		items := allItems[start:end]
		writeLifecycleSuccess(r, w, http.StatusOK, qualityReviewDetailsResp{Available: true, Metric: metric, ItemType: itemType, Total: total, Limit: page.Limit, Offset: page.Offset, HasMore: end < total, Items: items})
	}
}
