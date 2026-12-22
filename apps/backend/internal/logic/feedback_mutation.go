package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
)

var ErrFeedbackIdempotencyConflict = errors.New("feedback idempotency key was used for a different request")

type FeedbackVersionConflictError struct{ CurrentVersion int64 }

func (e *FeedbackVersionConflictError) Error() string { return repo.ErrFeedbackVersionConflict.Error() }
func (e *FeedbackVersionConflictError) Unwrap() error { return repo.ErrFeedbackVersionConflict }

type feedbackMutationInput struct {
	FeedbackID      string
	Key             string
	Fingerprint     string
	Action          string
	ExpectedVersion *int64
	// Only the existing requirement creation branch may append a link using the
	// latest locked version, without adding a new field to its existing body.
	AppendRequirementLink bool
}

type feedbackMutationResult struct {
	CollaborationGroups []types.FeedbackCollaborationGroup
	Ticket              *repo.FeedbackTicketRecord
	RequirementID       string
	BugID               string
	LinkID              string
	SubmissionID        string
	AttachmentID        string
	HTTPStatus          int
	Changes             []ActivityFieldChange
}

// The callbacks validate current write/read permissions and execute the
// domain-specific change. Business data, receipt and delivery intent always
// share the actual SQL transaction. Replay returns IDs, never an old detail.
func (l *LifecycleAPILogic) withFeedbackMutation(
	input feedbackMutationInput,
	authorizeWrite func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) error,
	authorizeRead func(*LifecycleAPILogic, repo.FeedbackMutationReceipt) error,
	mutate func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) (feedbackMutationResult, error),
) (repo.FeedbackMutationReceipt, error) {
	var empty repo.FeedbackMutationReceipt
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.FeedbackRepo == nil || l.svcCtx.ActivityOutboxRepo == nil || authorizeWrite == nil || authorizeRead == nil || mutate == nil {
		return empty, repo.ErrFeedbackTransactionRequired
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil || strings.TrimSpace(actor) == "" {
		return empty, errors.New("feedback mutation requires authentication")
	}
	key, err := feedback.IdempotencyKey(input.Key, "")
	if err != nil {
		return empty, err
	}
	input.Key = key
	if input.Fingerprint == "" || input.Action == "" {
		return empty, errors.New("feedback mutation requires fingerprint and action")
	}
	replay := func(tx *LifecycleAPILogic) (*repo.FeedbackMutationReceipt, error) {
		record, err := tx.svcCtx.FeedbackRepo.FindReceipt(tx.ctx, actor, input.Key)
		if err != nil || record == nil {
			return nil, err
		}
		if record.RequestFingerprint != input.Fingerprint || (input.FeedbackID != "" && record.Receipt.FeedbackID != input.FeedbackID) {
			return nil, ErrFeedbackIdempotencyConflict
		}
		if err := authorizeRead(tx, record.Receipt); err != nil {
			return nil, err
		}
		return &record.Receipt, nil
	}
	if receipt, err := replay(l); err != nil {
		return empty, err
	} else if receipt != nil {
		if e := agentFeedbackReplayAudit(l, *receipt); e != nil {
			return empty, e
		}
		return *receipt, nil
	}
	var output repo.FeedbackMutationReceipt
	err = l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var current *repo.FeedbackTicketRecord
		var err error
		if input.FeedbackID != "" {
			current, err = tx.svcCtx.FeedbackRepo.Lock(tx.ctx, input.FeedbackID)
			if err != nil {
				return err
			}
		}
		if receipt, err := replay(tx); err != nil {
			return err
		} else if receipt != nil {
			output = *receipt
			return agentFeedbackAfter(tx, current, output, true)
		}
		if err := authorizeWrite(tx, current); err != nil {
			return err
		}
		if err := agentFeedbackBefore(tx, current); err != nil {
			return err
		}
		versionBefore := int64(0)
		prevState := repo.JSONBytes("{}")
		if current != nil {
			versionBefore = current.Version
			if !input.AppendRequirementLink && (input.ExpectedVersion == nil || *input.ExpectedVersion != current.Version) {
				return &FeedbackVersionConflictError{CurrentVersion: current.Version}
			}
			prior, err := json.Marshal(map[string]any{"stage": current.Stage, "currentStep": current.CurrentStep, "version": current.Version})
			if err != nil {
				return err
			}
			prevState = repo.JSONBytes(prior)
		}
		result, err := mutate(tx, current)
		if err != nil {
			return err
		}
		if result.Ticket == nil || result.Ticket.ID == "" || (current != nil && result.Ticket.ID != current.ID) {
			return errors.New("feedback mutation returned an invalid ticket")
		}
		result.Ticket.UpdatedBy = actor
		if current != nil {
			if err := tx.svcCtx.FeedbackRepo.Save(tx.ctx, result.Ticket, versionBefore); err != nil {
				return err
			}
		}
		if err := repo.NewFeedbackProgressionRepository(tx.svcCtx.DefaultDB).Schedule(tx.ctx, result.Ticket, input.Action == "submit_processing" || input.Action == "submit_issue_evaluation"); err != nil {
			return err
		}
		operationID := activityOperationID(tx.ctx)
		status := result.HTTPStatus
		if status == 0 {
			status = 200
			if current == nil {
				status = 201
			}
		}
		output = repo.FeedbackMutationReceipt{FeedbackID: result.Ticket.ID, RequirementID: result.RequirementID, BugID: result.BugID, LinkID: result.LinkID, SubmissionID: result.SubmissionID, AttachmentID: result.AttachmentID, OperationID: operationID, HTTPStatus: status}
		result.Changes = normalizeFeedbackActivityJSONChanges(result.Changes)
		for i := range result.Changes {
			result.Changes[i] = enrichFeedbackActivityLink(tx.ctx, tx.svcCtx, result.Ticket, result.Changes[i])
		}
		changes, err := json.Marshal(result.Changes)
		if err != nil {
			return err
		}
		if err := tx.svcCtx.FeedbackRepo.AppendReceipt(tx.ctx, repo.FeedbackReceiptInput{
			FeedbackID: result.Ticket.ID, ActorID: actor, Action: input.Action, PrevState: prevState,
			Context: repo.FeedbackAuditContext{SpaceID: result.Ticket.SpaceID, OperationID: operationID, IdempotencyKey: input.Key, RequestFingerprint: input.Fingerprint, VersionBefore: versionBefore, VersionAfter: result.Ticket.Version, Changes: changes, Receipt: output},
		}); err != nil {
			return err
		}
		eventType := "feedback_" + input.Action
		var notification *FeedbackNotification
		if feedbackNotificationAction(input.Action) && !((input.Action == "submit_processing" || input.Action == "submit_issue_evaluation") && result.Ticket.Stage == "processing") {
			people, err := tx.svcCtx.FeedbackRepo.Participants(tx.ctx, result.Ticket.ID)
			if err != nil {
				return err
			}
			notification = feedbackNotificationForAction(result.Ticket, input.Action, actor, people)
			if notification != nil {
				notification.BaseURL = feedbackNotificationOrigin(tx.ctx)
				if input.Action == "create" {
					notification.CollaborationGroups = result.CollaborationGroups
					card, err := tx.feedbackCreationCard(result.Ticket, people, notification)
					if err != nil {
						return err
					}
					notification.CreationCard = card
				}
			}
		}
		dedupeKey := fmt.Sprintf("feedback:%s:%d:%s", result.Ticket.ID, result.Ticket.Version, eventType)
		if (input.Action == "submit_processing" || input.Action == "submit_issue_evaluation") && result.Ticket.Stage == "pending_confirmation" {
			dedupeKey = feedbackProgressionKey(result.Ticket.ID, result.Ticket.ProcessingGeneration)
		}
		if err := WriteOutboxInTransaction(tx.ctx, tx.svcCtx.ActivityOutboxRepo, tx.svcCtx.DefaultDB, CreateActivityEventCommand{
			ObjectType: "feedback", ObjectID: result.Ticket.ID, EventType: eventType, ActionType: input.Action,
			Actor: ActivityEventActorInput{Type: activityActorUser, UserID: actor}, Source: activitySourceFromContext(tx.ctx),
			OperationID: operationID, DedupeKey: dedupeKey,
			FeedbackNotification: notification,
			Detail:               &ActivityEventDetailInput{Changes: result.Changes, DetailTarget: map[string]any{"feedbackId": result.Ticket.ID, "submissionId": result.SubmissionID, "processing_generation": result.Ticket.ProcessingGeneration, "trigger": "manual", "sourceEventId": operationID, "progressionKey": dedupeKey}},
		}); err != nil {
			return err
		}
		return agentFeedbackAfter(tx, result.Ticket, output, false, result.Changes...)
	})
	if err != nil && feedbackReceiptUniqueConflict(err) {
		// PostgreSQL rejects further reads in a failed transaction. The shared
		// wrapper has rolled back before we read the concurrent winner here.
		if receipt, replayErr := replay(l); replayErr != nil {
			return empty, replayErr
		} else if receipt != nil {
			if e := agentFeedbackReplayAudit(l, *receipt); e != nil {
				return empty, e
			}
			return *receipt, nil
		}
	}
	if err != nil {
		return empty, err
	}
	return output, nil
}

func feedbackReceiptUniqueConflict(err error) bool {
	var pqError *pq.Error
	if errors.As(err, &pqError) {
		return pqError.Code == "23505" && pqError.Constraint == "uk_feedback_audit_receipt"
	}
	var pgxError *pgconn.PgError
	return errors.As(err, &pgxError) && pgxError.Code == "23505" && pgxError.ConstraintName == "uk_feedback_audit_receipt"
}
