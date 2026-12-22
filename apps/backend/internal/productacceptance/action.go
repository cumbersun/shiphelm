package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrMissingResultConfirmation = errors.New("explicit confirmation required to complete without acceptance result")

// ValidateStatusChange is shared by ordinary PATCH and domain actions. Call it
// while holding the mission and acceptance record locks, before any writes.
func ValidateStatusChange(current, next string, result *Result) error {
	if current != next && next == "completed" && (result == nil || !result.Valid()) {
		return fmt.Errorf("%w: 请先选择验收结果，再将任务标记为已完成", ErrInvalidState)
	}
	return nil
}

type Action string

const (
	Complete       Action = "complete"
	Reopen         Action = "reopen"
	Cancel         Action = "cancel"
	Restore        Action = "restore"
	AssignReviewer Action = "assign_reviewer"
	Start          Action = "start"
	Edit           Action = "edit"
)

// CanManage is resolved from trusted server authorization, never request JSON.
type ActionInput struct {
	Priority              *string
	EstimateDays          *float64
	ClearEstimate         bool
	IterationID           *string
	MissionID, ActorID    string
	CanManage             bool
	Action                Action
	Reason, NewReviewerID string
	// Deprecated: only preserves fingerprints for replaying pre-upgrade requests.
	// Task writes never validate or persist this value.
	ExpectedMissionVersion int64
	ExpectedResultVersion  int64
	IdempotencyKey         string
	ConfirmMissingResult   bool
}
type ActionOutcome struct {
	Status             string `json:"status"`
	ResultVersion      int64  `json:"resultVersion"`
	ReviewerID         string `json:"reviewerId"`
	PreviousReviewerID string `json:"previousReviewerId,omitempty"`
	AssignmentState    string `json:"assignmentState"`
	Changed            bool   `json:"changed"`
}

func (s *Store) ApplyAction(ctx context.Context, input ActionInput, enqueue EventWriter) (ActionOutcome, error) {
	var outcome ActionOutcome
	if input.ActorID == "" || strings.TrimSpace(input.IdempotencyKey) == "" || len(input.IdempotencyKey) > 200 || input.ExpectedResultVersion < 0 || enqueue == nil {
		return outcome, fmt.Errorf("%w: action, result version, identity and idempotency key are required", ErrInvalidInput)
	}
	management := input.Action == Reopen || input.Action == Cancel || input.Action == Restore || input.Action == AssignReviewer
	if management && !input.CanManage {
		return outcome, ErrForbidden
	}
	if management && strings.TrimSpace(input.Reason) == "" {
		return outcome, fmt.Errorf("%w: action reason is required", ErrInvalidInput)
	}
	if input.Action == AssignReviewer {
		parsed, err := uuid.Parse(input.NewReviewerID)
		if err != nil || parsed == uuid.Nil {
			return outcome, ErrInvalidInput
		}
		input.NewReviewerID = parsed.String()
	}
	hash, err := fingerprint(input)
	if err != nil {
		return outcome, err
	}
	err = s.Transaction(ctx, func(tx *Store) error {
		mission, record, err := tx.lockRecord(ctx, input.MissionID)
		if err != nil {
			return err
		}
		if !management && record.ReviewerID != input.ActorID && !(input.Action == Edit && input.CanManage) {
			return ErrForbidden
		}
		receipt, err := tx.receipt(ctx, input.MissionID, input.IdempotencyKey, input.ActorID, hash)
		if err != nil {
			return err
		}
		if receipt != nil {
			return json.Unmarshal(receipt, &outcome)
		}
		if record.ResultVersion != input.ExpectedResultVersion {
			return ErrConflict
		}
		outcome = ActionOutcome{Status: mission.Status, ResultVersion: record.ResultVersion, ReviewerID: record.ReviewerID, AssignmentState: record.AssignmentState}
		var before model.Mission
		if err := tx.db.WithContext(ctx).Table("missions").Where("id=?", input.MissionID).Take(&before).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		updates := map[string]any{}
		switch input.Action {
		case Complete:
			if record.AssignmentState != "assigned" || mission.Status == "canceled" {
				return ErrInvalidState
			}
			if mission.Status != "completed" {
				outcome.Status = "completed"
				updates["completed_at"] = now
				updates["started_at"] = gorm.Expr("COALESCE(started_at, ?)", now)
			}
		case Start:
			if record.AssignmentState != "assigned" || mission.Status == "completed" || mission.Status == "canceled" {
				return ErrInvalidState
			}
			outcome.Status = "in_progress"
			if mission.Status != "in_progress" {
				updates["started_at"] = gorm.Expr("COALESCE(started_at, ?)", now)
			}
		case Reopen:
			if mission.Status != "completed" {
				return ErrInvalidState
			}
			outcome.Status = "pending"
			updates["completed_at"] = nil
		case Cancel:
			outcome.Status = "canceled"
		case Restore:
			if mission.Status != "canceled" {
				return ErrInvalidState
			}
			outcome.Status = "pending"
			updates["completed_at"] = nil
		case Edit:
			if input.Priority != nil {
				p := *input.Priority
				if p != "P0" && p != "P1" && p != "P2" && p != "P3" {
					return fmt.Errorf("%w: invalid priority", ErrInvalidInput)
				}
				if before.Priority != p {
					updates["priority"] = p
					outcome.Changed = true
				}
			}
			if input.ClearEstimate && input.EstimateDays != nil {
				return ErrInvalidInput
			}
			if input.ClearEstimate && before.EstimateDays.Valid {
				updates["estimate_days"] = nil
				outcome.Changed = true
			}
			if input.EstimateDays != nil {
				estimate := *input.EstimateDays
				if math.IsNaN(estimate) || math.IsInf(estimate, 0) || estimate < 0 || math.Abs(estimate*10-math.Round(estimate*10)) > 1e-8 {
					return fmt.Errorf("%w: estimate must be nonnegative in increments of 0.1", ErrInvalidInput)
				}
				previous, err := strconv.ParseFloat(before.EstimateDays.String, 64)
				if !before.EstimateDays.Valid || err != nil || previous != estimate {
					updates["estimate_days"] = estimate
					outcome.Changed = true
				}
			}
			if input.IterationID != nil {
				next := *input.IterationID
				if next != "" {
					parsed, err := uuid.Parse(next)
					if err != nil || parsed == uuid.Nil {
						return ErrInvalidInput
					}
					next = parsed.String()
				}
				if (next == "" && before.IterationID.Valid) || (next != "" && (!before.IterationID.Valid || before.IterationID.String != next)) {
					if next == "" {
						updates["iteration_id"] = nil
					} else {
						updates["iteration_id"] = next
					}
					outcome.Changed = true
				}
			}
		case AssignReviewer:
			if mission.Status == "completed" || mission.Status == "canceled" {
				return ErrInvalidState
			}
			if _, err := uuid.Parse(input.NewReviewerID); err != nil {
				return fmt.Errorf("%w: invalid reviewer ID: %v", ErrInvalidInput, err)
			}
			if input.NewReviewerID == record.ExecutionPDID {
				return ErrForbidden
			}
			if record.AssignmentState == "pending_pmo" && input.NewReviewerID == record.ReviewerID {
				return fmt.Errorf("%w: PMO placeholder must be transferred to another actual reviewer", ErrInvalidState)
			}
			active, err := tx.activeUser(ctx, input.NewReviewerID)
			if err != nil {
				return err
			}
			if !active {
				return fmt.Errorf("%w: reviewer must be an active platform account", ErrInvalidInput)
			}
			if input.NewReviewerID != record.ReviewerID || record.AssignmentState != "assigned" {
				outcome.PreviousReviewerID = record.ReviewerID
				outcome.ReviewerID = input.NewReviewerID
				outcome.AssignmentState = "assigned"
				outcome.Changed = true
				if err := tx.db.WithContext(ctx).Exec(`UPDATE mission_members SET deleted_at=?,updated_at=?,updated_by=? WHERE mission_id=? AND member_type='OWNER' AND deleted_at IS NULL`, now, now, input.ActorID, input.MissionID).Error; err != nil {
					return err
				}
				// The membership tuple stays unique after soft deletion. Restore its
				// original identity on a return assignment instead of inserting a duplicate.
				restored := tx.db.WithContext(ctx).Exec(`UPDATE mission_members SET deleted_at=NULL,joined_at=?,sort_order=0,updated_by=?,updated_at=? WHERE mission_id=? AND user_id=? AND member_type='OWNER'`, now, input.ActorID, now, input.MissionID, input.NewReviewerID)
				if restored.Error != nil {
					return restored.Error
				}
				if restored.RowsAffected == 0 {
					if err := tx.db.WithContext(ctx).Exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type,joined_at,sort_order,created_by,updated_by,created_at,updated_at) VALUES (?,?,?,'OWNER',?,0,?,?,?,?)`, uuid.NewString(), input.MissionID, input.NewReviewerID, now, input.ActorID, input.ActorID, now, now).Error; err != nil {
						return err
					}
				}
				if err := tx.db.WithContext(ctx).Exec(`UPDATE mission_acceptance_records SET reviewer_id=?,assignment_state='assigned',updated_at=? WHERE mission_id=?`, input.NewReviewerID, now, input.MissionID).Error; err != nil {
					return err
				}
				// The selection's locked allocation remains the original decision. Explicit
				// reassignments live on the current record and append-only action receipt.
			}
		default:
			return fmt.Errorf("%w: unsupported action %q", ErrInvalidInput, input.Action)
		}
		if outcome.Status != mission.Status {
			if err := ValidateStatusChange(mission.Status, outcome.Status, record.Result); err != nil {
				return err
			}
			outcome.Changed = true
		}
		if outcome.Changed {
			updates["status"] = outcome.Status
			updates["updated_at"] = now
			updates["updated_by"] = input.ActorID
			if err := tx.db.WithContext(ctx).Table("missions").Where("id=?", input.MissionID).Updates(updates).Error; err != nil {
				return err
			}
			var after model.Mission
			if err := tx.db.WithContext(ctx).Table("missions").Where("id=?", input.MissionID).Take(&after).Error; err != nil {
				return err
			}
			eventType := "product_acceptance.mission_changed"
			if input.Action == Complete {
				eventType = "product_acceptance.task_completed"
			}
			if err := tx.saveReceipt(ctx, input.MissionID, input.IdempotencyKey, input.ActorID, hash, string(input.Action), outcome, input.Reason); err != nil {
				return err
			}
			if err := enqueue(tx.db, Event{ID: uuid.NewString(), Type: eventType, RequirementID: record.RequirementID, MissionID: input.MissionID, ActorID: input.ActorID, OccurredAt: now, MissionChange: &MissionMutation{Before: &before, After: &after, BeforeReviewerID: record.ReviewerID, AfterReviewerID: outcome.ReviewerID, Reason: input.Reason}}); err != nil {
				return err
			}
			return nil
		}
		return tx.saveReceipt(ctx, input.MissionID, input.IdempotencyKey, input.ActorID, hash, string(input.Action), outcome, input.Reason)
	})
	return outcome, err
}
