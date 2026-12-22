package logic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

var ErrFeedbackHistoryPagination = errors.New("invalid feedback history pagination")

type feedbackHistoryCursor struct {
	FeedbackID string `json:"feedbackId"`
	Version    int64  `json:"version"`
	ID         string `json:"id"`
}

// History is ordered by formal submission version and ID, so ordinary saves
// and invalidation never rewrite historical ordering or snapshots.
func ListFeedbackHistory(ctx context.Context, svcCtx *svc.ServiceContext, id, cursor string, pageSize int) (*types.FeedbackHistoryResponse, error) {
	ticket, err := readAuthorizedFeedback(ctx, svcCtx, id)
	if err != nil {
		return nil, err
	}
	if pageSize < 1 || pageSize > 100 {
		return nil, ErrFeedbackHistoryPagination
	}
	var before feedbackHistoryCursor
	if cursor != "" {
		if len(cursor) > 512 {
			return nil, ErrFeedbackHistoryPagination
		}
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(data, &before) != nil || before.FeedbackID != id || before.Version < 1 {
			return nil, ErrFeedbackHistoryPagination
		}
		if _, err := uuid.Parse(before.ID); err != nil {
			return nil, ErrFeedbackHistoryPagination
		}
	}
	rows, err := svcCtx.FeedbackRepo.Submissions(ctx, id, before.Version, before.ID, pageSize)
	if err != nil {
		return nil, err
	}
	validity := map[string]feedbackResultValidity{}
	if len(ticket.NodeResultValidity) > 0 {
		if err := json.Unmarshal(ticket.NodeResultValidity, &validity); err != nil {
			return nil, err
		}
	}
	result := &types.FeedbackHistoryResponse{Items: []types.FeedbackSubmission{}}
	for _, row := range rows {
		if row.FeedbackID != id || !json.Valid(row.Snapshot) {
			return nil, errors.New("invalid feedback submission record")
		}
		current := validity[row.ModuleKey]
		result.Items = append(result.Items, types.FeedbackSubmission{
			ID: row.ID, ModuleKey: row.ModuleKey, Action: row.Action, SubmittedBy: row.SubmittedBy,
			SubmittedAt: row.SubmittedAt, SubmittedVersion: row.SubmittedVersion, DisplayVersion: row.DisplayVersion,
			CycleNo: row.CycleNo, NodeAttempt: row.NodeAttempt, Snapshot: json.RawMessage(row.Snapshot),
			Valid: current.Valid && current.SubmissionID == row.ID,
		})
	}
	// A full page offers a continuation. The next page may be empty when this
	// was the last full page; no additional count or unscoped lookup is needed.
	if len(rows) == pageSize {
		last := rows[len(rows)-1]
		data, err := json.Marshal(feedbackHistoryCursor{FeedbackID: id, Version: last.SubmittedVersion, ID: last.ID})
		if err != nil {
			return nil, err
		}
		result.NextCursor = base64.RawURLEncoding.EncodeToString(data)
	}
	return result, nil
}
