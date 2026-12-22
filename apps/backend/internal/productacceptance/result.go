package productacceptance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidInput = errors.New("invalid acceptance request")
	ErrConflict     = errors.New("acceptance version or idempotency conflict")
	ErrForbidden    = errors.New("acceptance operation forbidden")
	ErrInvalidState = errors.New("acceptance operation invalid in current task state")
)

type Result string

const (
	Passed            Result = "passed"
	ConditionalPassed Result = "conditional_passed"
	Failed            Result = "failed"
	NotRequired       Result = "not_required"
)

func (r Result) Valid() bool {
	return r == Passed || r == ConditionalPassed || r == Failed || r == NotRequired
}

// ActorID is populated from authenticated context, never request JSON.
type ResultInput struct {
	MissionID, ActorID string
	Result             Result
	Explanation        string `json:",omitempty"`
	ExpectedVersion    int64
	IdempotencyKey     string
	// Deprecated: retained only for old idempotency fingerprints, never validated.
	ExpectedMissionVersion *int64 `json:",omitempty"`
}
type ResultOutcome struct {
	Status        string `json:"status,omitempty"`
	Result        Result `json:"result"`
	Explanation   string `json:"explanation,omitempty"`
	ResultVersion int64  `json:"resultVersion"`
	Changed       bool   `json:"changed"`
}
type Event struct {
	MissionChange                               *MissionMutation
	ReviewerID, ReviewerName                    string
	ID, Type, RequirementID, MissionID, ActorID string
	OldResult                                   *Result
	NewResult                                   *Result
	Version                                     int64
	OccurredAt                                  time.Time
}
type MissionMutation struct {
	Before, After                             *model.Mission
	BeforeReviewerID, AfterReviewerID, Reason string
}
type EventWriter func(*gorm.DB, Event) error

type Record struct {
	MissionID       string `gorm:"primaryKey;column:mission_id"`
	SelectionID     string
	RequirementID   string
	Role            Role
	ReviewerID      string
	ExecutionPDID   string
	AssignmentState string
	SnapshotIDs     json.RawMessage `gorm:"type:jsonb"`
	Result          *Result
	Explanation     string
	ResultVersion   int64
}

func (Record) TableName() string { return "mission_acceptance_records" }

type missionState struct {
	ID       string
	Status   string
	TaskType string
}

func (missionState) TableName() string { return "missions" }

func (s *Store) lockRecord(ctx context.Context, id string) (missionState, Record, error) {
	var mission missionState
	var record Record
	if err := s.requireTransaction(); err != nil {
		return mission, record, err
	}
	if err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL", id).Take(&mission).Error; err != nil {
		return mission, record, err
	}
	if mission.TaskType != "acceptance" {
		return mission, record, ErrInvalidState
	}
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("mission_id=?", id).Take(&record).Error
	return mission, record, err
}
func fingerprint(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}
func (s *Store) receipt(ctx context.Context, mission, key, actor, hash string) ([]byte, error) {
	var row struct {
		RequestFingerprint string
		ActorID            string
		Response           []byte
	}
	err := s.db.WithContext(ctx).Table("product_acceptance_action_receipts").Where("receipt_scope='mission' AND scope_id=? AND idempotency_key=?", mission, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.RequestFingerprint != hash || row.ActorID != actor {
		return nil, ErrConflict
	}
	return row.Response, nil
}
func (s *Store) saveReceipt(ctx context.Context, mission, key, actor, hash, action string, response any, reason ...string) error {
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	text := ""
	if len(reason) > 0 {
		text = reason[0]
	}
	return s.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action,response,reason) VALUES ('mission',?,?,?,?,?,?,?::jsonb,?)`, mission, mission, key, hash, actor, action, string(body), text).Error
}

// SaveResult atomically saves the result and completes the review task, including
// both event intents and idempotency receipts on the same transaction.
func (s *Store) SaveResult(ctx context.Context, input ResultInput, enqueue EventWriter) (ResultOutcome, error) {
	var outcome ResultOutcome
	input.Explanation = strings.TrimSpace(input.Explanation)
	if input.Result == NotRequired && input.Explanation == "" {
		return outcome, fmt.Errorf("%w: 不需要复验时说明必填", ErrInvalidInput)
	}
	if input.Result != NotRequired {
		input.Explanation = ""
	}
	if !input.Result.Valid() || input.ExpectedVersion < 0 || strings.TrimSpace(input.IdempotencyKey) == "" || len(input.IdempotencyKey) > 200 || input.ActorID == "" || enqueue == nil {
		return outcome, fmt.Errorf("%w: result, version, identity and idempotency key are required", ErrInvalidInput)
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
		if record.ReviewerID != input.ActorID {
			return ErrForbidden
		}
		receipt, err := tx.receipt(ctx, input.MissionID, input.IdempotencyKey, input.ActorID, hash)
		if err != nil {
			return err
		}
		if receipt != nil {
			return json.Unmarshal(receipt, &outcome)
		}
		if record.AssignmentState != "assigned" || mission.Status == "canceled" {
			return ErrInvalidState
		}
		if record.ResultVersion != input.ExpectedVersion {
			return ErrConflict
		}
		outcome = ResultOutcome{Result: input.Result, Explanation: input.Explanation, ResultVersion: record.ResultVersion}
		if record.Result == nil || *record.Result != input.Result || record.Explanation != input.Explanation {
			outcome.Changed = true
			outcome.ResultVersion++
			now := time.Now().UTC()
			eventID := uuid.NewString()
			eventType := "product_acceptance.result_confirmed"
			if record.Result != nil {
				eventType = "product_acceptance.result_changed"
			}
			if err := tx.db.WithContext(ctx).Exec(`UPDATE mission_acceptance_records SET result=?,explanation=?,result_version=?,updated_at=? WHERE mission_id=?`, input.Result, input.Explanation, outcome.ResultVersion, now, input.MissionID).Error; err != nil {
				return err
			}
			if err := tx.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,old_result,new_result,result_version,actor_id,event_id,created_at,explanation,action) VALUES ('result_history',?,?,?,?,?,?,?,?,?,?,?,'result_history')`, input.MissionID, input.MissionID, input.IdempotencyKey, hash, record.Result, input.Result, outcome.ResultVersion, input.ActorID, eventID, now, input.Explanation).Error; err != nil {
				return err
			}
			newResult := input.Result
			if err := enqueue(tx.db, Event{ID: eventID, Type: eventType, RequirementID: record.RequirementID, MissionID: input.MissionID, ActorID: input.ActorID, OldResult: record.Result, NewResult: &newResult, Version: outcome.ResultVersion, OccurredAt: now}); err != nil {
				return err
			}
		}
		completed, err := tx.ApplyAction(ctx, ActionInput{
			MissionID: input.MissionID, ActorID: input.ActorID, Action: Complete,
			ExpectedResultVersion: outcome.ResultVersion,
			IdempotencyKey:        "result-complete:" + hash,
		}, enqueue)
		if err != nil {
			return err
		}
		outcome.Status = completed.Status
		return tx.saveReceipt(ctx, input.MissionID, input.IdempotencyKey, input.ActorID, hash, "result", outcome)
	})
	return outcome, err
}
