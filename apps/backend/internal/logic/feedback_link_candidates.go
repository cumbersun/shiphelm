package logic

import (
	"context"
	"maps"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/lib/pq"
)

// The picker needs no descriptions, parent requirement titles or other
// details that the ordinary search endpoint includes in its hydrated rows.
func projectFeedbackLinkCandidates(items []map[string]any) {
	for _, item := range items {
		maps.DeleteFunc(item, func(key string, _ any) bool {
			switch key {
			case "id", "bugNo", "requirementNo", "title", "status", "statusText", "assigneeUserIds":
				return false
			}
			return true
		})
	}
}

func (l *SearchQueryLogic) feedbackLinkCandidateFilter(req *QuerySearchRequest) (string, []any, error) {
	row, err := readAuthorizedFeedback(l.ctx, l.svcCtx, req.FeedbackID)
	if err != nil {
		return "", nil, err
	}
	if feedbackLinksReadOnly(row) {
		return "", nil, ErrFeedbackActionDenied
	}
	if err := authorizeFeedbackLinkEditor(l.ctx, l.svcCtx, row); err != nil {
		return "", nil, err
	}
	for _, spaceID := range mergeSpaceIDs(req.SpaceID, req.SpaceIDs) {
		if spaceID != row.SpaceID {
			return "", nil, ErrFeedbackAssociationScope
		}
	}
	condition, args, err := feedbackLinkCandidateCondition(l.ctx, row, req.Entity)
	if err != nil {
		return "", nil, err
	}
	target := "fl.bug_id = b.id"
	if req.Entity == "requirement" {
		target = "fl.requirement_id = r.id"
	}
	return condition + " AND NOT EXISTS (SELECT 1 FROM feedback_links fl WHERE fl.feedback_id = ? AND fl.deleted_at IS NULL AND " + target + ")", append(args, row.ID), nil
}

// Used both before search pagination and when adding an existing target. The
// ticket has already passed authorizeFeedbackWrite, including its space grant.
func feedbackLinkCandidateCondition(ctx context.Context, row *repo.FeedbackTicketRecord, kind string) (string, []any, error) {
	if !feedbackSupportsLinkType(row, kind) {
		return "", nil, ErrFeedbackAssociationScope
	}
	if kind == "requirement" {
		// A requirement in this project space is readable through that same grant.
		return `r.deleted_at IS NULL AND EXISTS (
			SELECT 1 FROM projects p WHERE p.id = r.project_id AND p.deleted_at IS NULL AND p.space_id = ?
		)`, []any{row.SpaceID}, nil
	}
	condition := `b.deleted_at IS NULL AND (b.space_id = ? OR (b.space_id IS NULL AND ` +
		model.BugPrimaryBusinessInSpaceSQL("b.primary_business_id::text", "?") + `))`
	args := []any{row.SpaceID, row.SpaceID}
	if IsAdminFromCtx(ctx) {
		return condition, args, nil
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil {
		return "", nil, err
	}
	scope, _ := ctxkey.GetListScope(ctx)
	businesses, spaces := pq.Array(scope.BusinessIDs), pq.Array(scope.SpaceIDs)
	// EnsureBugReadable inherits the parent requirement's read grants. Only
	// standalone Bugs can use their own primary business to grant access.
	condition += ` AND (
		b.created_by = ? OR b.discoverer_id = ? OR b.assignee_user_id = ?
		OR EXISTS (SELECT 1 FROM bug_work_items bw JOIN work_items wi ON wi.id = bw.work_item_id
			WHERE bw.bug_id = b.id AND wi.deleted_at IS NULL AND wi.assignee_user_id = ?)
		OR (b.requirement_id IS NULL AND NULLIF(b.primary_business_id::text, '') = ANY(?))
		OR EXISTS (SELECT 1 FROM requirements r WHERE r.id = b.requirement_id AND r.deleted_at IS NULL AND (
			EXISTS (SELECT 1 FROM projects p WHERE p.id = r.project_id AND p.deleted_at IS NULL AND p.space_id = ANY(?))
			OR r.business_id = ANY(?) OR r.lead_business_id = ANY(?)
			OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id = ANY(?))
			OR r.created_by = ? OR r.pm_user_id = ? OR r.proposer_user_id = ?
			OR (r.extra #> '{lifecycle,members}') @> jsonb_build_array(jsonb_build_object('users', jsonb_build_array(?::text)))
			OR EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = r.id AND rp.deleted_at IS NULL AND rp.user_id = ?)
			OR EXISTS (SELECT 1 FROM work_items wi WHERE wi.requirement_id::text = r.id::text AND wi.deleted_at IS NULL AND wi.assignee_user_id = ?)
			OR EXISTS (SELECT 1 FROM requirement_node_members nm JOIN requirement_nodes n ON n.id = nm.requirement_node_id
				WHERE n.requirement_id = r.id AND n.deleted_at IS NULL AND nm.deleted_at IS NULL AND nm.user_id = ?)
		))
	)`
	return condition, append(args, userID, userID, userID, userID, businesses,
		spaces, businesses, businesses, businesses, userID, userID, userID, userID, userID, userID, userID), nil
}

func (l *LifecycleAPILogic) validateExistingFeedbackLinkCandidate(row *repo.FeedbackTicketRecord, kind, id string) error {
	if err := l.ensureFeedbackLinkTargetReadable(kind, id); err != nil {
		return err
	}
	condition, args, err := feedbackLinkCandidateCondition(l.ctx, row, kind)
	if err != nil {
		return err
	}
	table, target := "bugs b", "b.id"
	if kind == "requirement" {
		table, target = "requirements r", "r.id"
	}
	var matches int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).Where(target+" = ?", id).
		Where(condition, args...).Count(&matches).Error; err != nil {
		return err
	}
	if matches == 0 {
		return ErrFeedbackAssociationScope
	}
	return nil
}
