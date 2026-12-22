package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
)

type ManagementActor struct {
	UserID            string
	CanManage         bool
	RequirementScoped bool
}
type ManualReviewInput struct {
	RequirementID  string `json:"requirementId"`
	Role           Role   `json:"role"`
	ReviewerID     string `json:"reviewerId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}
type ManagementOutcome struct {
	SelectionID       string `json:"selectionId"`
	SpaceID           string `json:"spaceId,omitempty"`
	MissionID         string `json:"missionId,omitempty"`
	Mode              string `json:"mode"`
	ReviewerID        string `json:"reviewerId,omitempty"`
	AssignmentVersion int64  `json:"assignmentVersion"`
	Existing          bool   `json:"existing"`
}

func authorizeManagement(actor ManagementActor) error {
	if !actor.CanManage || strings.TrimSpace(actor.UserID) == "" {
		return ErrForbidden
	}
	return nil
}
func validManagementReason(reason, key string) error {
	if strings.TrimSpace(reason) == "" || len(reason) > 2000 || strings.TrimSpace(key) == "" || len(key) > 200 {
		return ErrInvalidInput
	}
	return nil
}
func (s *Store) denyUnpublishedSelf(ctx context.Context, actor ManagementActor, req, executionPD string, published bool) error {
	if err := authorizeManagement(actor); err != nil {
		return err
	}
	if actor.RequirementScoped {
		allowed, err := s.IsRequirementPMO(ctx, actor.UserID, req)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
	}
	if published {
		return nil
	}
	if executionPD == actor.UserID {
		return ErrForbidden
	}
	var own bool
	if err := s.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM requirement_participants rp JOIN roles r ON r.id=rp.role_id WHERE rp.requirement_id=? AND rp.user_id::text=? AND rp.deleted_at IS NULL AND upper(trim(r.role_key))='PD' AND (rp.is_primary=TRUE OR ?='')) OR `+historicalPDVisibility("?"), req, actor.UserID, executionPD, actor.UserID, req).Scan(&own).Error; err != nil {
		return err
	}
	if own {
		return ErrForbidden
	}
	return nil
}
func (s *Store) managementReceipt(ctx context.Context, actor, key, hash string) (json.RawMessage, error) {
	var row struct {
		RequestFingerprint string
		Response           json.RawMessage
	}
	result := s.db.WithContext(ctx).Table("product_acceptance_action_receipts").Where("receipt_scope='management' AND scope_id=? AND idempotency_key=?", actor, key).Find(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	if row.RequestFingerprint != hash {
		return nil, ErrConflict
	}
	return row.Response, nil
}
func (s *Store) saveManagementReceipt(ctx context.Context, actor ManagementActor, key, hash, action, req, selection, reason string, response any) error {
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response) VALUES ('management',?,?,?,?,?,?,?,?,?::jsonb)`, actor.UserID, actor.UserID, key, hash, action, req, selection, reason, string(body)).Error
}
func (s *Store) publishedSelection(ctx context.Context, selection SelectionRecord) (bool, error) {
	if selection.MissionID == nil {
		return false, nil
	}
	var count int64
	err := s.db.WithContext(ctx).Table("missions").Where("id=? AND deleted_at IS NULL", *selection.MissionID).Count(&count).Error
	return count == 1, err
}

// Manual additions use the exact same requirement claim as automatic sampling.
// An existing arrangement is returned, never converted or silently reassigned.
func (s *Store) CreateManualReview(ctx context.Context, actor ManagementActor, input ManualReviewInput, source SourceOptions, link string, enqueue EventWriter) (ManagementOutcome, error) {
	out := ManagementOutcome{}
	if err := authorizeManagement(actor); err != nil {
		return out, err
	}
	req, err := uuid.Parse(input.RequirementID)
	if err != nil || req == uuid.Nil || (input.Role != Owner && input.Role != Leader) {
		return out, ErrInvalidInput
	}
	input.RequirementID = req.String()
	reviewer, err := uuid.Parse(input.ReviewerID)
	if err != nil || reviewer == uuid.Nil {
		return out, ErrInvalidInput
	}
	input.ReviewerID = reviewer.String()
	if err := validManagementReason(input.Reason, input.IdempotencyKey); err != nil {
		return out, err
	}
	hash, err := fingerprint(struct {
		Action string
		Input  ManualReviewInput
	}{"create_manual", input})
	if err != nil {
		return out, err
	}
	err = s.Transaction(ctx, func(tx *Store) error {
		var existing SelectionRecord
		found := tx.db.WithContext(ctx).Where("requirement_id=? AND role=?", input.RequirementID, input.Role).Find(&existing)
		if found.Error != nil {
			return found.Error
		}
		execution := ""
		spaceID := ""
		published := false
		if existing.ID != "" {
			var facts FrozenFacts
			if err := json.Unmarshal(existing.FrozenFacts, &facts); err != nil {
				return err
			}
			execution = facts.ExecutionPDID
			spaceID = facts.SpaceID
			var err error
			published, err = tx.publishedSelection(ctx, existing)
			if err != nil {
				return err
			}
		}
		if err := tx.denyUnpublishedSelf(ctx, actor, input.RequirementID, execution, published); err != nil {
			return err
		}
		receipt, err := tx.managementReceipt(ctx, actor.UserID, input.IdempotencyKey, hash)
		if err != nil {
			return err
		}
		if receipt != nil {
			return json.Unmarshal(receipt, &out)
		}
		if existing.ID != "" {
			if existing.Mode == "not_selected" {
				return fmt.Errorf("%w: frozen nonselection cannot become a manual sample", ErrConflict)
			}
			out = ManagementOutcome{SelectionID: existing.ID, SpaceID: spaceID, Mode: existing.Mode, Existing: true, AssignmentVersion: existing.OverrideVersion}
			if existing.MissionID != nil {
				out.MissionID = *existing.MissionID
			}
			if existing.EffectiveReviewerID != nil {
				out.ReviewerID = *existing.EffectiveReviewerID
			} else if existing.ReviewerID != nil {
				out.ReviewerID = *existing.ReviewerID
			}
			if published {
				var record Record
				if err := tx.db.WithContext(ctx).Where("mission_id=?", *existing.MissionID).Take(&record).Error; err != nil {
					return err
				}
				out.ReviewerID = record.ReviewerID
			}
			return tx.saveManagementReceipt(ctx, actor, input.IdempotencyKey, hash, "create_manual", input.RequirementID, existing.ID, input.Reason, out)
		}
		facts, err := tx.RefreshRequirement(ctx, input.RequirementID, tx.now().UTC(), source)
		if err != nil {
			return err
		}
		if facts == nil || facts.State != "eligible" {
			return fmt.Errorf("%w: requirement has no complete valid PD evidence", ErrInvalidState)
		}
		if input.Role == Leader && facts.LeaderReviewExcluded {
			return fmt.Errorf("%w: 该主导业务线已配置跳过 Leader 复验", ErrInvalidState)
		}
		if err := tx.denyUnpublishedSelf(ctx, actor, input.RequirementID, facts.ExecutionPDID, false); err != nil {
			return err
		}
		if input.ReviewerID == facts.ExecutionPDID {
			return ErrForbidden
		}
		active, err := tx.activeUser(ctx, input.ReviewerID)
		if err != nil {
			return err
		}
		if !active {
			return fmt.Errorf("%w: reviewer must be an active platform user", ErrInvalidInput)
		}
		claim, _, err := tx.Claim(ctx, Claim{RequirementID: input.RequirementID, Source: "manual", State: "committed"})
		if err != nil {
			return err
		}
		if claim.Source != "manual" {
			return fmt.Errorf("%w: requirement belongs to an automatic batch", ErrConflict)
		}
		if err := tx.db.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/allocation',0))`).Error; err != nil {
			return err
		}
		raw, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		now := tx.now().UTC()
		selection := uuid.NewString()
		audit, _ := json.Marshal(map[string]any{"source": "manual", "actorId": actor.UserID, "reason": input.Reason})
		if err := tx.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active,assigned_at,assignment_snapshot,assignment_reason,state) VALUES (?,?,?,?,'manual',?::jsonb,'{}',?,'assigned',true,?,?::jsonb,?,'assigned')`, selection, input.RequirementID, facts.Revision, input.Role, string(raw), input.ReviewerID, now, string(audit), input.Reason).Error; err != nil {
			return err
		}
		mission, err := tx.CreateReview(ctx, CreateReviewInput{SelectionID: selection, RequirementURL: link, CreatedAt: now}, enqueue)
		if err != nil {
			return err
		}
		out = ManagementOutcome{SelectionID: selection, SpaceID: mission.SpaceID, MissionID: mission.ID, Mode: "manual", ReviewerID: input.ReviewerID}
		return tx.saveManagementReceipt(ctx, actor, input.IdempotencyKey, hash, "create_manual", input.RequirementID, selection, input.Reason, out)
	})
	return out, err
}

// Visibility is applied in SQL before pagination, including for administrators.
// The published expression is role-specific, never "any role in this request".
// Uses frozen batch/selection evidence as well as current membership. A
// removed or replaced primary PD must not gain unpublished visibility merely
// because the latest invalid candidate no longer has an execution PD value.
func historicalPDVisibility(req string) string {
	return fmt.Sprintf(`EXISTS(SELECT 1 FROM (SELECT requirement_id,facts FROM product_acceptance_run_candidates UNION ALL SELECT requirement_id,frozen_facts AS facts FROM product_acceptance_selections) history
 CROSS JOIN (SELECT ?::text AS user_id) historical_actor
 WHERE history.requirement_id=%s AND (
 history.facts->>'executionPdId'=historical_actor.user_id
 OR EXISTS(SELECT 1 FROM requirement_participants prior
   WHERE prior.requirement_id=history.requirement_id AND prior.user_id::text=historical_actor.user_id
   AND COALESCE(history.facts->'primaryParticipantIds','[]'::jsonb) @> jsonb_build_array(prior.id::text))))`, req)
}
func managementVisibility(req, execution, published string) string {
	return fmt.Sprintf(`(%s OR (%s IS DISTINCT FROM ? AND NOT EXISTS(SELECT 1 FROM requirement_participants rp JOIN roles r ON r.id=rp.role_id WHERE rp.requirement_id=%s AND rp.user_id::text=? AND rp.deleted_at IS NULL AND upper(trim(r.role_key))='PD' AND (rp.is_primary=TRUE OR COALESCE(%s,'')='')) AND NOT %s))`, published, execution, req, execution, historicalPDVisibility(req))
}

// OverrideAssignmentInput changes only the effective recipient of an already
// sampled, unpublished role. Its immutable sampling facts remain untouched.
type OverrideAssignmentInput struct {
	SelectionID     string `json:"selectionId"`
	ReviewerID      string `json:"reviewerId"`
	Reason          string `json:"reason"`
	IdempotencyKey  string `json:"idempotencyKey"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

func (s *Store) OverrideSelectionAssignment(ctx context.Context, actor ManagementActor, input OverrideAssignmentInput) (ManagementOutcome, error) {
	var out ManagementOutcome
	if err := authorizeManagement(actor); err != nil {
		return out, err
	}
	selectionID, e := uuid.Parse(input.SelectionID)
	if e != nil || selectionID == uuid.Nil {
		return out, ErrInvalidInput
	}
	input.SelectionID = selectionID.String()
	reviewer, e := uuid.Parse(input.ReviewerID)
	if e != nil || reviewer == uuid.Nil {
		return out, ErrInvalidInput
	}
	input.ReviewerID = reviewer.String()
	if input.ExpectedVersion < 0 {
		return out, ErrInvalidInput
	}
	if err := validManagementReason(input.Reason, input.IdempotencyKey); err != nil {
		return out, err
	}
	hash, err := fingerprint(struct {
		Action string
		Input  OverrideAssignmentInput
	}{"override_assignment", input})
	if err != nil {
		return out, err
	}
	err = s.Transaction(ctx, func(tx *Store) error {
		var identity struct{ RunID *string }
		if err := tx.db.WithContext(ctx).Table("product_acceptance_selections").Select("run_id").Where("id=?", input.SelectionID).Take(&identity).Error; err != nil {
			return err
		}
		// Workers lock the run before its selection. Human repairs use the same
		// order, without acquiring or replacing the worker's lease.
		if identity.RunID != nil {
			var run Run
			if err := tx.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", *identity.RunID).Take(&run).Error; err != nil {
				return err
			}
		}
		var selected SelectionRecord
		if err := tx.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", input.SelectionID).Take(&selected).Error; err != nil {
			return err
		}
		var facts FrozenFacts
		if err := json.Unmarshal(selected.FrozenFacts, &facts); err != nil {
			return err
		}
		published, err := tx.publishedSelection(ctx, selected)
		if err != nil {
			return err
		}
		if err := tx.denyUnpublishedSelf(ctx, actor, selected.RequirementID, facts.ExecutionPDID, published); err != nil {
			return err
		}
		receipt, err := tx.managementReceipt(ctx, actor.UserID, input.IdempotencyKey, hash)
		if err != nil {
			return err
		}
		if receipt != nil {
			return json.Unmarshal(receipt, &out)
		}
		if selected.Mode == "not_selected" || selected.MissionID != nil {
			return ErrInvalidState
		}
		if selected.OverrideVersion != input.ExpectedVersion {
			return ErrConflict
		}
		if input.ReviewerID == facts.ExecutionPDID {
			return ErrForbidden
		}
		active, err := tx.activeUser(ctx, input.ReviewerID)
		if err != nil {
			return err
		}
		if !active {
			return ErrInvalidInput
		}
		if err := tx.db.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/allocation',0))`).Error; err != nil {
			return err
		}
		version := selected.OverrideVersion + 1
		now := tx.now().UTC()
		if err := tx.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,idempotency_key,selection_id,assignment_version,reviewer_id,actor_id,reason,created_at,action,request_fingerprint) VALUES ('assignment',?,?,?,?,?,?,?,?,'override_assignment',?)`, selected.ID, strconv.FormatInt(version, 10), selected.ID, version, input.ReviewerID, actor.UserID, input.Reason, now, hash).Error; err != nil {
			return err
		}
		if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_selections SET effective_reviewer_id=?,override_version=?,reservation_active=true,state='assigned',updated_at=? WHERE id=?`, input.ReviewerID, version, now, selected.ID).Error; err != nil {
			return err
		}
		out = ManagementOutcome{SelectionID: selected.ID, SpaceID: facts.SpaceID, Mode: selected.Mode, ReviewerID: input.ReviewerID, AssignmentVersion: version}
		return tx.saveManagementReceipt(ctx, actor, input.IdempotencyKey, hash, "override_assignment", selected.RequirementID, selected.ID, input.Reason, out)
	})
	return out, err
}
