package logic

import (
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

type activityCollabReconciliation struct {
	ChatID     string    `bson:"chat_id"`
	Generation int64     `bson:"generation"`
	Outcome    string    `bson:"outcome"`
	MessageID  string    `bson:"message_id,omitempty"`
	Evidence   string    `bson:"evidence"`
	OperatorID string    `bson:"operator_id"`
	RecordedAt time.Time `bson:"recorded_at"`
}

// ReconcileActivityCollab records independently verified delivery evidence. It
// never contacts Lark. A confirmed refusal only permits a later author retry.
func (l *ActivityLogic) ReconcileActivityCollab(itemType, id string, req types.ActivityCollabReconcileRequest) error {
	operator := l.currentUserID()
	if operator == "" {
		return ErrFeedbackAuthenticationRequired
	}
	if !IsSystemAdminFromCtx(l.ctx) {
		return ErrPermAuditLogAdmin
	}
	req.Evidence = strings.TrimSpace(req.Evidence)
	req.MessageID = strings.TrimSpace(req.MessageID)
	if (itemType != "comment" && itemType != "reply") || strings.TrimSpace(id) == "" ||
		strings.TrimSpace(req.ChatID) == "" || req.Generation < 1 || req.Evidence == "" || len(req.Evidence) > 1024 {
		return ErrActivityInvalidRequest
	}
	switch req.Outcome {
	case "delivered":
		if !strings.HasPrefix(req.MessageID, "om_") || len(req.MessageID) > 128 || req.SentAt <= 0 {
			return ErrActivityInvalidRequest
		}
	case "not_delivered":
		if req.MessageID != "" || req.SentAt != 0 {
			return ErrActivityInvalidRequest
		}
	default:
		return ErrActivityInvalidRequest
	}
	store, ok := l.store.(activityCollabDeliveryStore)
	if !ok {
		return ErrActivityStoreNotConfigured
	}
	doc, err := l.store.LookupComment(l.ctx, itemType, id)
	if err != nil {
		return err
	}
	if doc.CollabDelivery == nil {
		return ErrActivityNotFound
	}
	next := *doc.CollabDelivery
	idx := slices.IndexFunc(next.Targets, func(target activityCollabDeliveryRow) bool {
		return target.ChatID == req.ChatID && target.Generation == req.Generation
	})
	if idx < 0 {
		return ErrActivityConflict
	}
	next.Targets = slices.Clone(next.Targets)
	row := &next.Targets[idx]
	now := l.now()
	expired := row.State == "sending" && activityCollabNextAction(*row, now) == "stop" &&
		(row.LeaseUntil.IsZero() || !now.Before(row.LeaseUntil))
	if row.State != "unknown" && !expired {
		return ErrActivityConflict
	}
	if req.Outcome == "delivered" {
		sentAt := time.UnixMilli(req.SentAt)
		if sentAt.Before(row.StartedAt.Truncate(time.Millisecond)) || sentAt.After(now) {
			return ErrActivityInvalidRequest
		}
		row.State, row.MessageID, row.SentAt, row.Failure = "sent", req.MessageID, sentAt, ""
	} else {
		row.State, row.Failure = "failed", "verified_not_delivered"
	}
	next.Reconciliations = append(slices.Clone(next.Reconciliations), activityCollabReconciliation{
		ChatID: row.ChatID, Generation: row.Generation, Outcome: req.Outcome, MessageID: req.MessageID,
		Evidence: req.Evidence, OperatorID: operator, RecordedAt: now,
	})
	next.Version++
	saved, err := store.SaveCollabDelivery(l.ctx, doc, next, false)
	if err == nil && !saved {
		return ErrActivityConflict
	}
	return err
}
