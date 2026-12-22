package review

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

type snapshotRequirementRow struct {
	InfoReviewSites  pq.StringArray `gorm:"column:info_review_sites;type:text[]"`
	ID               string         `gorm:"column:id"`
	Title            string         `gorm:"column:title"`
	Description      string         `gorm:"column:description"`
	Priority         string         `gorm:"column:priority"`
	ProjectID        sql.NullString `gorm:"column:project_id"`
	ProjectName      sql.NullString `gorm:"column:project_name"`
	IterationID      sql.NullString `gorm:"column:iteration_id"`
	IterationName    sql.NullString `gorm:"column:iteration_name"`
	BusinessID       sql.NullString `gorm:"column:business_id"`
	BusinessName     sql.NullString `gorm:"column:business_name"`
	LeadBusinessID   sql.NullString `gorm:"column:lead_business_id"`
	LeadBusinessName sql.NullString `gorm:"column:lead_business_name"`
	ActualProposer   sql.NullString `gorm:"column:actual_proposer"`
	OwnerID          sql.NullString `gorm:"column:pm_user_id"`
	OwnerName        sql.NullString `gorm:"column:owner_name"`
	CreatedBy        sql.NullString `gorm:"column:created_by"`
	CreatedAt        time.Time      `gorm:"column:created_at"`
}

func BuildSourceSnapshot(ctx context.Context, db *gorm.DB, requirementID string, currentValues map[string]any) (ReviewSourceSnapshot, error) {
	if db == nil {
		return ReviewSourceSnapshot{}, fmt.Errorf("database is not configured")
	}
	var row snapshotRequirementRow
	err := db.WithContext(ctx).Raw(`
		SELECT r.id, r.title, r.description, r.priority, r.project_id, p.name AS project_name,
		       r.info_review_sites,
		       r.iteration_id, i.name AS iteration_name,
		       r.business_id, initiating_business.name AS business_name,
		       r.lead_business_id, lead_business.name AS lead_business_name,
		       r.extra::jsonb -> 'lifecycle' ->> 'actualProposer' AS actual_proposer,
		       r.pm_user_id, owner.username AS owner_name, r.created_by, r.created_at
		FROM requirements r
		LEFT JOIN projects p ON p.id::text = r.project_id::text AND p.deleted_at IS NULL
		LEFT JOIN iterations i ON i.id::text = r.iteration_id::text AND i.deleted_at IS NULL
		LEFT JOIN business initiating_business ON initiating_business.id::text = r.business_id::text AND initiating_business.deleted_at IS NULL
		LEFT JOIN business lead_business ON lead_business.id::text = r.lead_business_id::text AND lead_business.deleted_at IS NULL
		LEFT JOIN users owner ON owner.id::text = r.pm_user_id::text AND owner.deleted_at IS NULL
		WHERE r.id = ? AND r.deleted_at IS NULL
	`, requirementID).Scan(&row).Error
	if err != nil {
		return ReviewSourceSnapshot{}, err
	}
	if strings.TrimSpace(row.ID) == "" {
		return ReviewSourceSnapshot{}, fmt.Errorf("requirement not found")
	}
	value := func(key string) any {
		if currentValues == nil {
			return nil
		}
		return currentValues[key]
	}
	businessLines := loadBusinessLines(ctx, db, requirementID, row.LeadBusinessID.String)
	followers := loadFollowers(ctx, db, requirementID)
	return ReviewSourceSnapshot{
		EditableFields: ReviewSnapshotEditableFields{
			Title:                    row.Title,
			Description:              row.Description,
			Priority:                 row.Priority,
			Complexity:               valueOrEmptyString(value("complexity")),
			RequirementType:          valueOrEmptyString(value("requirementType")),
			ClientTypes:              stringSliceValue(value("clientTypes")),
			Sites:                    append([]string{}, row.InfoReviewSites...),
			ProjectID:                nullableStringValue(row.ProjectID),
			IterationID:              nullableStringValue(row.IterationID),
			InitiatingBusinessID:     nullableStringValue(row.BusinessID),
			LeadBusinessID:           nullableStringValue(row.LeadBusinessID),
			CollaborationBusinessIDs: namedValueIDs(businessLines),
			ActualProposer:           nullableStringValue(row.ActualProposer),
			FollowerUserIDs:          namedValueIDs(followers),
			RelatedVersionsText:      valueOrEmptyString(value("relatedVersionsText")),
			FeedbackTicketsText:      valueOrEmptyString(value("feedbackTicketsText")),
			InternalRequirementsText: valueOrEmptyString(value("internalRelatedRequirementsText")),
			ExternalRequirementsText: valueOrEmptyString(value("externalRelatedRequirementsText")),
			TestCaseSetsText:         valueOrEmptyString(value("testCaseSetsText")),
			TestPlansText:            valueOrEmptyString(value("testPlansText")),
		},
		ContextFields: ReviewSnapshotContextFields{
			Project:             nullableNamed(row.ProjectID, row.ProjectName),
			Iteration:           nullableNamed(row.IterationID, row.IterationName),
			InitiatingBusiness:  nullableNamed(row.BusinessID, row.BusinessName),
			LeadBusiness:        nullableNamed(row.LeadBusinessID, row.LeadBusinessName),
			Proposer:            nil,
			Owner:               nullableNamed(row.OwnerID, row.OwnerName),
			BusinessLines:       businessLines,
			Followers:           followers,
			Versions:            []ReviewNamedValue{},
			RelatedRequirements: []ReviewNamedValue{},
			FeedbackTickets:     []ReviewNamedValue{},
			TestCaseSets:        []ReviewNamedValue{},
			TestPlans:           []ReviewNamedValue{},
		},
		CapturedAt: time.Now().UTC(),
	}, nil
}

func nullableStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func valueOrEmptyString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func namedValueIDs(values []ReviewNamedValue) []string {
	ids := make([]string, 0, len(values))
	for _, value := range values {
		if id := strings.TrimSpace(value.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func nullableNamed(id, name sql.NullString) *ReviewNamedValue {
	if !id.Valid || strings.TrimSpace(id.String) == "" {
		return nil
	}
	return &ReviewNamedValue{ID: id.String, Name: name.String}
}

func loadBusinessLines(ctx context.Context, db *gorm.DB, requirementID, leadBusinessID string) []ReviewNamedValue {
	var values []ReviewNamedValue
	// requirement_business is the canonical multi-business relation; the
	// business table's display column is name in the current schema.
	if err := db.WithContext(ctx).Raw(`
		SELECT b.id::text AS id, b.name
		FROM requirement_business rb
		JOIN business b ON b.id::text = rb.business_id::text AND b.deleted_at IS NULL
		WHERE rb.requirement_id = ?
		ORDER BY b.name ASC
	`, requirementID).Scan(&values).Error; err != nil {
		return []ReviewNamedValue{}
	}
	filtered := make([]ReviewNamedValue, 0, len(values))
	for _, value := range values {
		// 发起方可显式参与协作；快照与详情、确认保存保持相同规则。
		if value.ID == strings.TrimSpace(leadBusinessID) {
			continue
		}
		filtered = append(filtered, value)
	}
	return filtered
}

func loadFollowers(ctx context.Context, db *gorm.DB, requirementID string) []ReviewNamedValue {
	var values []ReviewNamedValue
	if err := db.WithContext(ctx).Raw(`
		SELECT u.id::text AS id, u.username AS name
		FROM requirement_participants rp
		JOIN users u ON u.id::text = rp.user_id::text AND u.deleted_at IS NULL
		WHERE rp.requirement_id = ? AND rp.deleted_at IS NULL AND UPPER(rp.member_type) = 'WATCHER'
		ORDER BY rp.sort_order ASC, u.username ASC
	`, requirementID).Scan(&values).Error; err != nil {
		return []ReviewNamedValue{}
	}
	return values
}
