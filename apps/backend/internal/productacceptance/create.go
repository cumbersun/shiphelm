package productacceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

// FrozenFacts is the persisted creation contract. Never replace its fields
// with the current mutable requirement when recovering a sampled batch.
type FrozenFacts struct {
	LeaderReviewExcluded bool     `json:"leaderReviewExcluded,omitempty"`
	RequirementID        string   `json:"requirementId"`
	RequirementNo        string   `json:"requirementNo"`
	Title                string   `json:"title"`
	SpaceID              string   `json:"spaceId"`
	BusinessID           string   `json:"businessId"`
	ExecutionPDID        string   `json:"executionPdId"`
	SnapshotIDs          []string `json:"snapshotIds"`
}
type CreateReviewInput struct {
	RunOwner                    string
	FencingToken                int64
	SelectionID, RequirementURL string
	CreatedAt                   time.Time
}
type SelectionRecord struct {
	RunID               *string
	ID                  string `gorm:"primaryKey"`
	RequirementID       string
	Role                Role
	Mode                string
	FrozenFacts         json.RawMessage `gorm:"type:jsonb"`
	EffectiveReviewerID *string
	OverrideVersion     int64
	ReviewerID          *string
	AssignmentState     *string
	AssignmentReason    *string
	MissionID           *string
	State               string
}

func (SelectionRecord) TableName() string { return "product_acceptance_selections" }

func (s *Store) CreateReview(ctx context.Context, input CreateReviewInput, enqueue EventWriter) (*model.Mission, error) {
	if enqueue == nil {
		return nil, fmt.Errorf("acceptance event writer required")
	}
	link, err := url.Parse(input.RequirementURL)
	if err != nil || link.Host == "" || (link.Scheme != "http" && link.Scheme != "https") {
		return nil, fmt.Errorf("%w: invalid source requirement URL", ErrInvalidInput)
	}
	var outcome *model.Mission
	err = s.Transaction(ctx, func(tx *Store) error {
		var identity struct{ RunID *string }
		if err := tx.db.WithContext(ctx).Table("product_acceptance_selections").Select("run_id").Where("id=?", input.SelectionID).Take(&identity).Error; err != nil {
			return err
		}
		if identity.RunID != nil {
			run, err := tx.RequireRunFence(ctx, *identity.RunID, input.RunOwner, input.FencingToken)
			if err != nil {
				return err
			}
			if run.State != "sampled" && run.State != "generating" && run.State != "completed_with_errors" {
				return ErrInvalidState
			}
		}
		var selection SelectionRecord
		if err := tx.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", input.SelectionID).Take(&selection).Error; err != nil {
			return err
		}
		missions := model.NewMissionModel(tx.db)
		if selection.MissionID != nil {
			var err error
			outcome, err = missions.FindOne(ctx, *selection.MissionID)
			return err
		}
		var claim Claim
		if err := tx.db.WithContext(ctx).Where("requirement_id=?", selection.RequirementID).Take(&claim).Error; err != nil {
			return err
		}
		if claim.State != "committed" {
			return ErrInvalidState
		}
		if selection.EffectiveReviewerID != nil {
			selection.ReviewerID = selection.EffectiveReviewerID
			state := "assigned"
			selection.AssignmentState = &state
		}
		if selection.Mode == "not_selected" || selection.ReviewerID == nil || selection.AssignmentState == nil {
			return ErrInvalidState
		}
		if *selection.AssignmentState != "assigned" && *selection.AssignmentState != "pending_pmo" {
			return ErrInvalidState
		}
		var facts FrozenFacts
		if err := json.Unmarshal(selection.FrozenFacts, &facts); err != nil {
			return err
		}
		if facts.RequirementID != selection.RequirementID || strings.TrimSpace(facts.Title) == "" || len(facts.SnapshotIDs) == 0 {
			return fmt.Errorf("invalid frozen review facts")
		}
		for _, id := range append([]string{facts.RequirementID, facts.SpaceID, facts.BusinessID, facts.ExecutionPDID, *selection.ReviewerID}, facts.SnapshotIDs...) {
			if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil {
				return fmt.Errorf("invalid identity in frozen review facts")
			}
		}
		if *selection.AssignmentState == "assigned" && *selection.ReviewerID == facts.ExecutionPDID {
			return ErrForbidden
		}
		if err := tx.validateCreationReviewer(ctx, selection, facts); err != nil {
			return err
		}
		if err := tx.validateCreationScope(ctx, facts); err != nil {
			return err
		}
		now := input.CreatedAt.UTC()
		if now.IsZero() {
			now = time.Now().UTC()
		}
		workingDays := 5
		if selection.Mode == "mandatory" {
			workingDays = 3
		}
		start, due := ReviewDates(now, workingDays)
		mission := &model.Mission{ID: uuid.NewString(), SpaceID: facts.SpaceID, TaskType: "acceptance", Title: "【产品验收复核】" + strings.TrimSpace(facts.RequirementNo+" "+facts.Title), Description: input.RequirementURL, Priority: "P2", Status: "pending", EstimateDays: sql.NullString{String: "1.5", Valid: true}, PlannedStartAt: sql.NullTime{Time: start, Valid: true}, PlannedEndAt: sql.NullTime{Time: due, Valid: true}, Extra: `{"systemSource":"product_acceptance_review"}`, CreatedAt: now, UpdatedAt: now}
		member := model.MissionMember{ID: uuid.NewString(), UserID: *selection.ReviewerID, MemberType: "OWNER", JoinedAt: now, CreatedAt: now, UpdatedAt: now}
		business := model.MissionBusiness{BusinessID: facts.BusinessID, BusinessType: "LEAD", CreatedAt: now, UpdatedAt: now}
		if err := missions.Create(ctx, mission, []model.MissionBusiness{business}, []model.MissionMember{member}); err != nil {
			return err
		}
		snapshots, err := json.Marshal(facts.SnapshotIDs)
		if err != nil {
			return err
		}
		if err := tx.db.WithContext(ctx).Exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?::jsonb,?,?)`, mission.ID, selection.ID, selection.RequirementID, selection.Role, *selection.ReviewerID, facts.ExecutionPDID, *selection.AssignmentState, string(snapshots), now, now).Error; err != nil {
			return err
		}
		if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_selections SET mission_id=?,state='created',diagnostic=NULL,reservation_active=false,updated_at=? WHERE id=?`, mission.ID, now, selection.ID).Error; err != nil {
			return err
		}
		event := Event{ID: uuid.NewString(), Type: "product_acceptance.task_created", ReviewerID: *selection.ReviewerID, RequirementID: selection.RequirementID, MissionID: mission.ID, OccurredAt: now, Version: 1}
		if err := enqueue(tx.db, event); err != nil {
			return err
		}

		if err := tx.validateCreationReviewer(ctx, selection, facts); err != nil {
			return err
		}
		if err := tx.validateCreationScope(ctx, facts); err != nil {
			return err
		}
		if identity.RunID != nil {
			if _, err := tx.RequireRunFence(ctx, *identity.RunID, input.RunOwner, input.FencingToken); err != nil {
				return err
			}
		}
		tx.taskCreated(mission, []model.MissionMember{member})
		outcome = mission
		return nil
	})
	return outcome, err
}
