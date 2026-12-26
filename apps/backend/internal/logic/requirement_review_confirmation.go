package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func (l *RequirementReviewLogic) sanitizeOptionalRequirementInfoValues(
	ctx context.Context,
	tx *gorm.DB,
	requirementID string,
	project lifecycleRequirementProjectContext,
	values review.RequirementInfoValues,
) review.RequirementInfoValues {
	api := NewLifecycleAPILogic(ctx, l.svcCtx)
	if values.InitiatingBusinessID != "" {
		if _, err := uuid.Parse(values.InitiatingBusinessID); err != nil {
			values.InitiatingBusinessID = ""
		} else if err := api.validateRequirementProjectScope("", values.InitiatingBusinessID, project); err != nil {
			values.InitiatingBusinessID = ""
		} else if err := api.ValidateBusinessSelectable(values.InitiatingBusinessID); err != nil {
			values.InitiatingBusinessID = ""
		}
	}

	validCollaborations := make([]string, 0, len(values.CollaborationBusinessIDs))
	for _, businessID := range values.CollaborationBusinessIDs {
		if _, err := uuid.Parse(businessID); err != nil {
			continue
		}
		if err := api.ValidateBusinessSelectable(businessID); err == nil {
			validCollaborations = append(validCollaborations, businessID)
		}
	}
	values.CollaborationBusinessIDs = validCollaborations

	if scope, hasScope := ctxkey.GetListScope(ctx); hasScope {
		allowed := make(map[string]struct{}, len(scope.BusinessIDs))
		for _, businessID := range scope.BusinessIDs {
			if businessID = strings.TrimSpace(businessID); businessID != "" {
				allowed[businessID] = struct{}{}
			}
		}
		if _, ok := allowed[values.InitiatingBusinessID]; !ok {
			values.InitiatingBusinessID = ""
		}
		validCollaborations = validCollaborations[:0]
		for _, businessID := range values.CollaborationBusinessIDs {
			if _, ok := allowed[businessID]; ok {
				validCollaborations = append(validCollaborations, businessID)
			}
		}
		values.CollaborationBusinessIDs = validCollaborations
	}

	if values.IterationID != "" {
		if _, err := uuid.Parse(values.IterationID); err != nil {
			values.IterationID = ""
		} else if err := validateIterationAgainstBusiness(ctx, l.svcCtx, values.LeadBusinessID, values.IterationID); err != nil {
			values.IterationID = ""
		}
	}

	validFollowers := make([]string, 0, len(values.FollowerUserIDs))
	for _, userID := range values.FollowerUserIDs {
		if _, err := uuid.Parse(userID); err != nil {
			continue
		}
		var found string
		if err := tx.WithContext(ctx).Raw(`
			SELECT id::text FROM users WHERE id = ? AND deleted_at IS NULL
		`, userID).Scan(&found).Error; err != nil || found == "" {
			continue
		}
		if _, err := resolveReviewFollowerRoleID(ctx, tx, requirementID, userID); err != nil {
			continue
		}
		validFollowers = append(validFollowers, userID)
	}
	values.FollowerUserIDs = validFollowers
	return values
}

// writeRequirementInfoInTx persists the complete information-review form in
// the same PostgreSQL transaction that completes the review work item.
func (l *RequirementReviewLogic) writeRequirementInfoInTx(
	ctx context.Context,
	tx *gorm.DB,
	requirementID string,
	values review.RequirementInfoValues,
	confirmedAt time.Time,
	actorID string,
) (review.RequirementInfoValues, error) {
	if tx == nil || l == nil || l.svcCtx == nil {
		return values, review.NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}
	api := NewLifecycleAPILogic(ctx, l.svcCtx)
	project, err := api.resolveRequirementProjectContext(values.ProjectID)
	if err != nil {
		return values, err
	}
	if err := api.ValidateBusinessSelectable(values.LeadBusinessID); err != nil {
		return values, review.NewError(400, "VALIDATION_FAILED", err.Error(), false)
	}
	businessIDs := append([]string{values.InitiatingBusinessID, values.LeadBusinessID}, values.CollaborationBusinessIDs...)
	if err := api.validateBusinessIDsAuthorized(businessIDs); err != nil {
		return values, review.NewError(403, "REVIEW_FORBIDDEN", err.Error(), false)
	}
	values = l.sanitizeOptionalRequirementInfoValues(ctx, tx, requirementID, project, values)

	var current struct {
		ProjectID      string `gorm:"column:project_id"`
		BusinessID     string `gorm:"column:business_id"`
		LeadBusinessID string `gorm:"column:lead_business_id"`
		Extra          string `gorm:"column:extra"`
	}
	if err := tx.WithContext(ctx).Raw(`
		SELECT COALESCE(business_id::text, '') AS business_id,
		       COALESCE(lead_business_id::text, '') AS lead_business_id,
		       COALESCE(extra::text, '{}') AS extra,
		       COALESCE(project_id::text, '') AS project_id
		FROM requirements
		WHERE id = ? AND deleted_at IS NULL
		FOR UPDATE
	`, requirementID).Scan(&current).Error; err != nil {
		return values, err
	}
	origDefaultDB := l.svcCtx.DefaultDB
	l.svcCtx.DefaultDB = tx
	defer func() {
		l.svcCtx.DefaultDB = origDefaultDB
	}()
	if err := NewLifecycleAPILogic(ctx, l.svcCtx).validateRequirementProjectAssignment(current.ProjectID, values.ProjectID); err != nil {
		return values, review.NewError(400, "VALIDATION_FAILED", err.Error(), false)
	}
	if current.ProjectID != values.ProjectID && strings.TrimSpace(project.ProjectID) == "" {
		return values, review.NewError(400, "VALIDATION_FAILED", "所属项目不存在", false)
	}
	var extra lifecycleRequirementExtra
	extraRoot, err := parseExtraBucket(current.Extra, &extra)
	if err != nil {
		return values, fmt.Errorf("parse requirement lifecycle extra: %w", err)
	}
	if values.ActualProposer == "" {
		extra.ActualProposer = nil
	} else {
		actualProposer := values.ActualProposer
		extra.ActualProposer = &actualProposer
	}
	extraText, err := writeExtraBucket(extraRoot, extra)
	if err != nil {
		return values, fmt.Errorf("write requirement lifecycle extra: %w", err)
	}
	if err := updateRequirementFromInformationReview(ctx, tx, requirementID, values, extraText, confirmedAt, actorID); err != nil {
		return values, err
	}

	businessLinkRepo := repo.NewBusinessLinkRepository(tx)
	existingBusinessIDs, err := businessLinkRepo.GetRequirementBusinessIDs(ctx, requirementID)
	if err != nil {
		return values, fmt.Errorf("load requirement business links: %w", err)
	}
	patchedCollaborations := values.CollaborationBusinessIDs
	mergedBusinessIDs := mergeRequirementBusinessLinePatchLinks(
		existingBusinessIDs,
		current.BusinessID,
		current.LeadBusinessID,
		values.InitiatingBusinessID,
		values.LeadBusinessID,
		&patchedCollaborations,
	)
	if err := businessLinkRepo.ReplaceRequirementBusinesses(ctx, requirementID, mergedBusinessIDs); err != nil {
		return values, fmt.Errorf("replace requirement business links: %w", err)
	}
	// 信息审查会同时改发起和主导。用本事务 tx 双写，跟随者写入失败时新表一并回滚。
	if err := replaceRequirementBusinessLinesDB(ctx, tx, requirementID, values.InitiatingBusinessID, values.LeadBusinessID, mergedBusinessIDs); err != nil {
		return values, err
	}
	if err := replaceRequirementReviewFollowers(ctx, tx, requirementID, values.FollowerUserIDs, confirmedAt, actorID); err != nil {
		return values, err
	}
	return values, nil
}

func updateRequirementFromInformationReview(
	ctx context.Context,
	tx *gorm.DB,
	requirementID string,
	values review.RequirementInfoValues,
	extraText string,
	confirmedAt time.Time,
	actorID string,
) error {
	return tx.WithContext(ctx).Exec(`
		UPDATE requirements
		SET title = ?, description = ?, priority = ?, project_id = ?,
		    iteration_id = NULLIF(?, '')::uuid,
		    business_id = NULLIF(?, '')::uuid, lead_business_id = ?,
		    extra = ?::jsonb,
		    info_review_client_types = ?::text[],
		    info_review_complexity = ?,
		    info_review_requirement_type = ?,
		    info_review_sites = COALESCE(?::text[], info_review_sites),
		    updated_at = ?, updated_by = NULLIF(?, '')::uuid
		WHERE id = ? AND deleted_at IS NULL
	`, values.Title, values.Description, values.Priority, values.ProjectID,
		values.IterationID, values.InitiatingBusinessID, values.LeadBusinessID,
		extraText, pq.Array(values.ClientTypes), values.Complexity,
		values.RequirementType, pq.Array(values.Sites), confirmedAt, actorID, requirementID).Error
}

func replaceRequirementReviewFollowers(
	ctx context.Context,
	tx *gorm.DB,
	requirementID string,
	userIDs []string,
	now time.Time,
	actorID string,
) error {
	if err := tx.WithContext(ctx).Exec(`
		UPDATE requirement_participants
		SET deleted_at = ?, updated_at = ?, updated_by = NULLIF(?, '')::uuid
		WHERE requirement_id = ? AND deleted_at IS NULL AND UPPER(member_type) = 'WATCHER'
	`, now, now, actorID, requirementID).Error; err != nil {
		return err
	}
	for index, userID := range userIDs {
		roleID, err := resolveReviewFollowerRoleID(ctx, tx, requirementID, userID)
		if err != nil {
			return err
		}
		var existingID string
		if err := tx.WithContext(ctx).Raw(`
			SELECT id::text
			FROM requirement_participants
			WHERE requirement_id = ? AND user_id = ? AND UPPER(member_type) = 'WATCHER'
			ORDER BY updated_at DESC, created_at DESC
			LIMIT 1
		`, requirementID, userID).Scan(&existingID).Error; err != nil {
			return err
		}
		if existingID != "" {
			if err := tx.WithContext(ctx).Exec(`
				UPDATE requirement_participants
				SET role_id = ?, member_type = 'WATCHER', is_primary = false,
				    sort_order = ?, joined_at = ?, deleted_at = NULL,
				    updated_at = ?, updated_by = NULLIF(?, '')::uuid
				WHERE id = ?
			`, roleID, index+1, now, now, actorID, existingID).Error; err != nil {
				return err
			}
			continue
		}
		if err := tx.WithContext(ctx).Exec(`
			INSERT INTO requirement_participants
			    (id, requirement_id, user_id, role_id, member_type, is_primary, sort_order,
			     joined_at, created_at, updated_at, created_by, updated_by, extra)
			VALUES (?, ?, ?, ?, 'WATCHER', false, ?, ?, ?, ?,
			        NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, '{}'::jsonb)
		`, uuid.NewString(), requirementID, userID, roleID, index+1, now, now, now, actorID, actorID).Error; err != nil {
			return err
		}
	}
	return nil
}

func resolveReviewFollowerRoleID(ctx context.Context, tx *gorm.DB, requirementID, userID string) (string, error) {
	var roleID string
	if err := tx.WithContext(ctx).Raw(`
		SELECT role_id FROM (
			SELECT rp.role_id::text AS role_id, 0 AS source_order, rp.updated_at AS ordered_at
			FROM requirement_participants rp
			WHERE rp.requirement_id = ? AND rp.user_id = ? AND UPPER(rp.member_type) = 'WATCHER'
			UNION ALL
			SELECT r.id::text AS role_id, 1 AS source_order, ur.created_at AS ordered_at
			FROM user_roles ur
			JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND UPPER(r.status) = 'ACTIVE'
			WHERE ur.user_id = ? AND ur.deleted_at IS NULL
		) candidates
		ORDER BY source_order ASC, ordered_at DESC
		LIMIT 1
	`, requirementID, userID, userID).Scan(&roleID).Error; err != nil {
		return "", err
	}
	if strings.TrimSpace(roleID) == "" {
		return "", review.NewError(400, "VALIDATION_FAILED", fmt.Sprintf("关注人没有可用角色：%s", userID), false)
	}
	return roleID, nil
}
