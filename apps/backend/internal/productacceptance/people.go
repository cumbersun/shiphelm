package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

type OwnerIdentity struct {
	UserID        string `json:"userId"`
	SpaceID       string `json:"spaceId"`
	RoleBindingID string `json:"roleBindingId"`
	RoleKey       string `json:"roleKey"`
}
type ReviewerRoster struct {
	BusinessPaths   map[string][]string        `json:"businessPaths"`
	OwnerIdentities map[string][]OwnerIdentity `json:"ownerIdentities"`
	Owners          map[string][]string        `json:"owners"`
	Leaders         map[string]string          `json:"leaders"`
	PMOUserID       string                     `json:"pmoUserId"`
	Errors          map[string]string          `json:"leaderErrors"`
	OwnerErrors     map[string]string          `json:"ownerErrors"`
}

// requirementPMO resolves the fallback assignee from the requirement's active
// participants. Watchers are not assignees; multiple PMOs require explicit repair.
const activePMOParticipants = `FROM requirement_participants rp
 JOIN roles r ON r.id=rp.role_id AND r.deleted_at IS NULL AND r.status='ACTIVE'
 JOIN users u ON u.id=rp.user_id AND u.deleted_at IS NULL AND upper(u.status)='ACTIVE'
 WHERE rp.deleted_at IS NULL
 AND upper(trim(r.role_key)) IN ('PMO','PM')
 AND upper(COALESCE(rp.member_type,'PARTICIPANT')) IN ('OWNER','PARTICIPANT')`

func (s *Store) RequirementPMOIDs(ctx context.Context, requirementID string) ([]string, error) {
	var users []string
	err := s.db.WithContext(ctx).Raw(`SELECT DISTINCT rp.user_id `+activePMOParticipants+` AND rp.requirement_id=? ORDER BY rp.user_id`, requirementID).Scan(&users).Error
	return users, err
}

func (s *Store) IsRequirementPMO(ctx context.Context, userID, requirementID string) (bool, error) {
	var allowed bool
	err := s.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 `+activePMOParticipants+` AND rp.user_id::text=? AND (?='' OR rp.requirement_id=NULLIF(?,'')::uuid))`, userID, requirementID, requirementID).Scan(&allowed).Error
	return allowed, err
}

func (s *Store) requirementPMO(ctx context.Context, requirementID string) (string, error) {
	users, err := s.RequirementPMOIDs(ctx, requirementID)
	if err != nil {
		return "", err
	}
	if len(users) != 1 {
		return "", fmt.Errorf("requirement PMO missing or ambiguous: expected one active PMO, found %d", len(users))
	}
	return users[0], nil
}

func (s *Store) activeUser(ctx context.Context, id string) (bool, error) {
	if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil {
		return false, nil
	}
	var count int64
	err := s.db.WithContext(ctx).Table("users").Where("id=? AND deleted_at IS NULL AND upper(status)='ACTIVE'", id).Count(&count).Error
	return count == 1, err
}

// qualifiedOwners is shared by roster resolution and creation validation.
// It only validates current qualification; it never chooses a replacement.
// A second-level line without any Owner configuration uses its first-level
// parent. Existing child configuration takes priority even when unqualified.
func (s *Store) qualifiedOwners(ctx context.Context, business string) ([]OwnerIdentity, error) {
	var identities []OwnerIdentity
	err := s.db.WithContext(ctx).Raw(`WITH RECURSIVE membership AS (
	   SELECT rb.user_id,rb.space_id,b.id,b.parent_id,ARRAY[b.id]::uuid[] AS path FROM resource_pool_businesses rb JOIN business b ON b.id=rb.business_id AND b.deleted_at IS NULL AND b.status='ACTIVE'
	   JOIN spaces sp ON sp.id=rb.space_id AND sp.deleted_at IS NULL AND sp.status='ACTIVE'
	   JOIN space_business sb ON sb.space_id=rb.space_id AND sb.business_id=b.id AND sb.deleted_at IS NULL
	   UNION ALL SELECT m.user_id,m.space_id,b.id,b.parent_id,m.path||b.id FROM membership m JOIN business b ON b.id=m.parent_id AND b.deleted_at IS NULL AND b.status='ACTIVE'
	   JOIN space_business sb ON sb.space_id=m.space_id AND sb.business_id=b.id AND sb.deleted_at IS NULL WHERE NOT b.id=ANY(m.path)
	  ), owner_target AS (
    SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM resource_pool_business_owners configured WHERE configured.business_id=b.id)
      THEN COALESCE(parent.id,b.id) ELSE b.id END AS id
    FROM business b LEFT JOIN business parent ON parent.id=b.parent_id AND parent.parent_id IS NULL AND parent.deleted_at IS NULL AND parent.status='ACTIVE'
    WHERE b.id=? AND b.deleted_at IS NULL AND b.status='ACTIVE'
  ) SELECT DISTINCT u.id AS user_id,m.space_id,effective.binding_id AS role_binding_id,effective.role_key FROM resource_pool_business_owners o JOIN users u ON u.id=o.user_id
   JOIN resource_pool_profiles p ON p.user_id=u.id
	   JOIN membership m ON m.user_id=u.id AND m.id=o.business_id
   JOIN business lead_business ON lead_business.id=o.business_id AND lead_business.deleted_at IS NULL AND lead_business.status='ACTIVE'
   JOIN LATERAL(SELECT r.role_key,ur.id AS binding_id FROM user_roles ur JOIN roles r ON r.id=ur.role_id AND r.deleted_at IS NULL AND r.status='ACTIVE'
     WHERE ur.user_id=u.id AND ur.deleted_at IS NULL ORDER BY ur.created_at DESC NULLS LAST,ur.id DESC LIMIT 1) effective ON TRUE
   WHERE o.business_id=(SELECT id FROM owner_target) AND u.deleted_at IS NULL AND upper(u.status)='ACTIVE' AND p.in_sync_scope=TRUE AND p.employment_status='ACTIVE'
	    AND upper(trim(effective.role_key))='PD' ORDER BY u.id,m.space_id`, business).Scan(&identities).Error
	return identities, err
}

func (s *Store) validateCreationReviewer(ctx context.Context, selection SelectionRecord, facts FrozenFacts) error {
	active, err := s.activeUser(ctx, *selection.ReviewerID)
	if err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("%w: locked reviewer is no longer an active platform account", ErrInvalidState)
	}
	// Explicitly designated people and PMO placeholders need a valid account,
	// not a resource-pool Owner role. Original automated Owners retain that
	// qualification until creation; a failure leaves their frozen identity intact.
	if selection.Role != Owner || selection.Mode == "manual" || selection.EffectiveReviewerID != nil || *selection.AssignmentState == "pending_pmo" {
		return nil
	}
	owners, err := s.qualifiedOwners(ctx, facts.BusinessID)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		if owner.UserID == *selection.ReviewerID && owner.SpaceID == facts.SpaceID {
			return nil
		}
	}
	return fmt.Errorf("%w: locked Owner is no longer qualified for the frozen business; explicit reassignment required", ErrInvalidState)
}

func (s *Store) businessRoot(ctx context.Context, id string) (string, []string, string, error) {
	var path []string
	seen := map[string]bool{}
	for {
		if seen[id] {
			return "", path, "business_hierarchy_cycle", nil
		}
		seen[id] = true
		var b struct {
			ID       string
			ParentID *string
		}
		query := s.db.WithContext(ctx).Table("business").Select("id,parent_id").Where("id=? AND deleted_at IS NULL AND status='ACTIVE'", id)
		// Keep every observed ancestor stable until the roster is persisted.
		// An edit after commit remains valid and never rewrites a frozen roster.
		if s.inTx {
			query = query.Clauses(clause.Locking{Strength: "SHARE"})
		}
		res := query.Find(&b)
		if res.Error != nil {
			return "", path, "", res.Error
		}
		if res.RowsAffected != 1 {
			return "", path, "business_hierarchy_missing_or_inactive", nil
		}
		path = append(path, b.ID)
		if b.ParentID == nil {
			return b.ID, path, "", nil
		}
		id = *b.ParentID
	}
}

// ResolveRoster is the database boundary for a persisted batch roster. Leaders
// are explicit active platform accounts; they do not need a resource-pool PD
// role. Owners require an exact flag and the latest effective active PD role.
// Semantic mapping failures stay local to their role/business; SQL failures
// remain errors and never become empty maps.
func (s *Store) ResolveRoster(ctx context.Context, mapping map[string][]string, pmo string, businesses []string) (ReviewerRoster, error) {
	out := ReviewerRoster{BusinessPaths: map[string][]string{}, OwnerIdentities: map[string][]OwnerIdentity{}, Owners: map[string][]string{}, Leaders: map[string]string{}, Errors: map[string]string{}, OwnerErrors: map[string]string{}}
	valid, err := s.activeUser(ctx, pmo)
	if err != nil {
		return out, err
	}
	if valid {
		out.PMOUserID = pmo
	}
	reverse := map[string]string{}
	mappingErrors := map[string]string{}
	keys := map[string]bool{}
	for key, businessIDs := range mapping {
		normalized := strings.TrimSpace(key)
		if normalized == "" || keys[normalized] {
			return out, fmt.Errorf("%w: invalid or duplicate normalized Leader key", ErrInvalidInput)
		}
		keys[normalized] = true
		var users []string
		if err := s.db.WithContext(ctx).Table("users").Where("user_key=? AND deleted_at IS NULL AND upper(status)='ACTIVE'", normalized).Pluck("id", &users).Error; err != nil {
			return out, err
		}
		for _, id := range businessIDs {
			parsed, err := uuid.Parse(id)
			if err != nil || parsed == uuid.Nil {
				return out, ErrInvalidInput
			}
			id = parsed.String()
			if prior, ok := reverse[id]; ok && prior != normalized {
				return out, fmt.Errorf("%w: conflicting Leader business", ErrInvalidInput)
			}
			reverse[id] = normalized
			_, path, reason, err := s.businessRoot(ctx, id)
			if err != nil {
				return out, err
			}
			if reason != "" {
				mappingErrors[id] = reason
			} else if len(path) > 2 {
				mappingErrors[id] = "leader_mapping_requires_first_or_second_level_business"
			} else if len(users) != 1 {
				mappingErrors[id] = "leader_user_missing_inactive_or_ambiguous"
			} else {
				reverse[id] = normalized
			}
		}
	}
	userByKey := map[string]string{}
	for key := range keys {
		var ids []string
		if err := s.db.WithContext(ctx).Table("users").Where("user_key=? AND deleted_at IS NULL AND upper(status)='ACTIVE'", key).Pluck("id", &ids).Error; err != nil {
			return out, err
		}
		if len(ids) == 1 {
			userByKey[key] = ids[0]
		}
	}
	ids := append([]string(nil), businesses...)
	sort.Strings(ids)
	for _, business := range ids {
		out.Owners[business] = []string{}
		var exists int64
		if err := s.db.WithContext(ctx).Table("business").Where("id=? AND deleted_at IS NULL AND status='ACTIVE'", business).Count(&exists).Error; err != nil {
			return out, err
		}
		if exists != 1 {
			out.Errors[business] = "business_missing_or_inactive"
			out.OwnerErrors[business] = "business_missing_or_inactive"
			continue
		}
		// Membership and space evidence must hold for the selected Owner line:
		// the lead business, or its root parent when the child is unconfigured.
		identities, err := s.qualifiedOwners(ctx, business)
		if err != nil {
			return out, err
		}
		out.OwnerIdentities[business] = identities
		seenOwners := map[string]bool{}
		for _, identity := range identities {
			if !seenOwners[identity.UserID] {
				out.Owners[business] = append(out.Owners[business], identity.UserID)
				seenOwners[identity.UserID] = true
			}
		}
		root, path, reason, err := s.businessRoot(ctx, business)
		if err != nil {
			return out, err
		}
		out.BusinessPaths[business] = path
		if reason != "" {
			out.Errors[business] = reason
			continue
		}
		// A configured second-level line overrides its root, including for
		// deeper descendants. Only an absent mapping falls back; an invalid
		// explicit reviewer remains a diagnostic rather than changing people.
		if _, configured := reverse[business]; configured && len(path) > 2 {
			out.Errors[business] = mappingErrors[business]
			continue
		}
		mappingBusiness := root
		if len(path) >= 2 {
			secondary := path[len(path)-2]
			if _, configured := reverse[secondary]; configured {
				mappingBusiness = secondary
			}
		}
		if reason = mappingErrors[mappingBusiness]; reason != "" {
			out.Errors[business] = reason
			continue
		}
		key, ok := reverse[mappingBusiness]
		if !ok {
			out.Errors[business] = "leader_mapping_missing"
			continue
		}
		user, ok := userByKey[key]
		if !ok {
			out.Errors[business] = "leader_user_missing_inactive_or_ambiguous"
			continue
		}
		out.Leaders[business] = user
	}
	return out, nil
}

// SnapshotRunRoster resolves only the original batch configuration and freezes
// its database mapping. Recovery does not query mutable personnel again.
func (s *Store) SnapshotRunRoster(ctx context.Context, id, owner string, fence int64) (ReviewerRoster, error) {
	var out ReviewerRoster
	err := s.Transaction(ctx, func(tx *Store) error {
		run, err := tx.RequireRunFence(ctx, id, owner, fence)
		if err != nil {
			return err
		}
		if len(run.ReviewerRoster) > 0 {
			return json.Unmarshal(run.ReviewerRoster, &out)
		}
		if run.State != "snapshotting" || !run.CandidateSnapshotComplete {
			return ErrInvalidState
		}
		var config struct {
			LeaderBusinesses map[string][]string
		}
		if err := json.Unmarshal(run.ConfigSnapshot, &config); err != nil {
			return err
		}
		var businesses []string
		if err := tx.db.WithContext(ctx).Raw(`SELECT DISTINCT facts->>'businessId' FROM product_acceptance_run_candidates WHERE run_id=? AND COALESCE(facts->>'state','eligible')='eligible' ORDER BY 1`, id).Scan(&businesses).Error; err != nil {
			return err
		}
		out, err = tx.ResolveRoster(ctx, config.LeaderBusinesses, "", businesses)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_runs SET reviewer_roster=?::jsonb WHERE id=?`, string(raw), id).Error; err != nil {
			return err
		}
		_, err = tx.RequireRunFence(ctx, id, owner, fence)
		return err
	})
	return out, err
}

// AssignSelection serializes global load allocation and reserves the chosen
// assignee immediately. It never reselects an already locked decision.
func (s *Store) AssignSelection(ctx context.Context, id string, roster ReviewerRoster, owner string, fence int64, at time.Time) (Assignment, error) {
	var out Assignment
	err := s.Transaction(ctx, func(tx *Store) error {
		var identity struct{ RunID *string }
		if err := tx.db.WithContext(ctx).Table("product_acceptance_selections").Select("run_id").Where("id=?", id).Take(&identity).Error; err != nil {
			return err
		}
		var configFingerprint string
		if identity.RunID != nil {
			run, err := tx.RequireRunFence(ctx, *identity.RunID, owner, fence)
			if err != nil {
				return err
			}
			if run.State != "sampled" && run.State != "generating" && run.State != "completed_with_errors" {
				return ErrInvalidState
			}
			if len(run.ReviewerRoster) == 0 {
				return fmt.Errorf("batch reviewer roster is not frozen")
			}
			roster = ReviewerRoster{}
			if err := json.Unmarshal(run.ReviewerRoster, &roster); err != nil {
				return err
			}
			configFingerprint = run.ConfigFingerprint
		}
		var selection SelectionRecord
		if err := tx.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&selection).Error; err != nil {
			return err
		}
		if selection.Mode == "not_selected" {
			return ErrInvalidState
		}
		if selection.EffectiveReviewerID != nil {
			out = Assignment{ReviewerID: *selection.EffectiveReviewerID, Reason: "explicit_management_override"}
			return nil
		}
		var facts FrozenFacts
		if err := json.Unmarshal(selection.FrozenFacts, &facts); err != nil {
			return err
		}
		// A missing or duplicate Leader is a deliberate omission, not a PMO task or
		// generation error. Preserve the original sample and participation claim.
		// Already-created tasks and explicit management assignments retain their
		// existing identity; old uncreated PMO reservations are released without
		// rewriting immutable assignment identities or their frozen evidence.
		reason := roster.Errors[facts.BusinessID]
		skipReason := ""
		if selection.MissionID == nil && selection.Mode != "manual" && selection.Role == Leader {
			if reason == "leader_mapping_missing" || reason == "" && roster.Leaders[facts.BusinessID] == "" {
				skipReason = "leader_mapping_missing"
			} else if reason == "" && roster.Leaders[facts.BusinessID] != facts.ExecutionPDID &&
				(selection.AssignmentState == nil || *selection.AssignmentState == "assigned") {
				var err error
				skipReason, err = tx.sameOwnerLeaderSkip(ctx, selection, roster.Leaders[facts.BusinessID])
				if err != nil {
					return err
				}
			}
		}
		if selection.MissionID == nil && selection.Mode != "manual" && selection.Role == Leader &&
			skipReason != "" {
			out = Assignment{Skipped: true, Reason: skipReason}
			evidence, err := json.Marshal(struct {
				ConfigFingerprint string     `json:"configFingerprint"`
				Decision          Assignment `json:"decision"`
			}{configFingerprint, out})
			if err != nil {
				return err
			}
			if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_selections SET reservation_active=false,assignment_snapshot=COALESCE(assignment_snapshot,?::jsonb),assignment_reason=CASE WHEN reviewer_id IS NULL THEN ? ELSE assignment_reason END,diagnostic=NULL,state='selected',updated_at=? WHERE id=?`, string(evidence), out.Reason, at, id).Error; err != nil {
				return err
			}
			if identity.RunID != nil {
				_, err = tx.RequireRunFence(ctx, *identity.RunID, owner, fence)
				return err
			}
			return nil
		}
		if selection.ReviewerID != nil && selection.AssignmentState != nil {
			out = Assignment{ReviewerID: *selection.ReviewerID, PendingPMO: *selection.AssignmentState == "pending_pmo"}
			if selection.AssignmentReason != nil {
				out.Reason = *selection.AssignmentReason
			}
			return nil
		}
		if err := tx.db.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/allocation',0))`).Error; err != nil {
			return err
		}
		var err error
		var candidates []Reviewer
		if selection.Role == Owner {
			if reason := roster.OwnerErrors[facts.BusinessID]; reason != "" {
				return fmt.Errorf("Owner resolution: %s", reason)
			}
			ownerSpaces := map[string]map[string]bool{}
			for _, identity := range roster.OwnerIdentities[facts.BusinessID] {
				if identity.SpaceID == "" {
					continue
				}
				if ownerSpaces[identity.UserID] == nil {
					ownerSpaces[identity.UserID] = map[string]bool{}
				}
				ownerSpaces[identity.UserID][identity.SpaceID] = true
			}
			for _, user := range roster.Owners[facts.BusinessID] {
				if len(ownerSpaces[user]) == 0 {
					return fmt.Errorf("frozen Owner roster lacks workspace evidence")
				}
				if !ownerSpaces[user][facts.SpaceID] {
					continue
				}
				var load struct {
					Unfinished   int
					LastAssigned *time.Time
				}
				err := tx.db.WithContext(ctx).Raw(`SELECT
     (SELECT count(*) FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE ar.reviewer_id=? AND m.deleted_at IS NULL AND m.status NOT IN ('completed','canceled'))+
     (SELECT count(*) FROM product_acceptance_selections se WHERE COALESCE(se.effective_reviewer_id,se.reviewer_id)=? AND se.reservation_active=TRUE AND se.mission_id IS NULL) AS unfinished,
     GREATEST((SELECT max(o.created_at) FROM product_acceptance_action_receipts o JOIN product_acceptance_selections se ON se.id=o.selection_id WHERE o.receipt_scope='assignment' AND o.reviewer_id=? AND se.role='owner'),(SELECT max(assigned_at) FROM product_acceptance_selections WHERE reviewer_id=? AND role='owner'),
       (SELECT max(r.created_at) FROM product_acceptance_action_receipts r JOIN mission_acceptance_records ar ON ar.mission_id=r.mission_id WHERE ar.role='owner' AND r.action='assign_reviewer' AND r.response->>'reviewerId'=? AND r.response->>'changed'='true')) AS last_assigned`, user, user, user, user, user).Scan(&load).Error
				if err != nil {
					return err
				}
				candidates = append(candidates, Reviewer{ID: user, Unfinished: load.Unfinished, LastAssigned: load.LastAssigned})
			}
			out, err = AssignOwner(facts.ExecutionPDID, candidates)
		} else if selection.Role == Leader {
			leader := roster.Leaders[facts.BusinessID]
			reason := roster.Errors[facts.BusinessID]
			if reason != "" {
				leader = ""
			}
			pmo := ""
			if leader == "" || leader == facts.ExecutionPDID {
				pmo, err = tx.requirementPMO(ctx, selection.RequirementID)
				if err != nil {
					return err
				}
			}
			out, err = AssignLeader(facts.ExecutionPDID, leader, pmo)
			// Invalid configured accounts/hierarchies retain their existing PMO
			// repair path. Only an absent configuration is intentionally skipped.
			if out.Skipped && reason != "" {
				out, err = pmoFallback(pmo, reason)
			}
			if out.PendingPMO && reason != "" {
				out.Reason = reason
			}
		} else {
			return ErrInvalidState
		}
		if err != nil {
			return err
		}
		valid, err := tx.activeUser(ctx, out.ReviewerID)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("locked reviewer is not an active platform account")
		}
		state := "assigned"
		fallbackPMO := ""
		if out.PendingPMO {
			state = "pending_pmo"
			fallbackPMO = out.ReviewerID
		}
		evidence, err := json.Marshal(struct {
			ConfigFingerprint string          `json:"configFingerprint"`
			BusinessID        string          `json:"businessId"`
			LeaderID          string          `json:"leaderId"`
			PMOUserID         string          `json:"pmoUserId"`
			OwnerLoads        []Reviewer      `json:"ownerLoads"`
			BusinessPath      []string        `json:"businessPath"`
			OwnerIdentities   []OwnerIdentity `json:"ownerIdentities"`
			Decision          Assignment      `json:"decision"`
		}{ConfigFingerprint: configFingerprint, BusinessID: facts.BusinessID, LeaderID: roster.Leaders[facts.BusinessID], PMOUserID: fallbackPMO, OwnerLoads: candidates, BusinessPath: roster.BusinessPaths[facts.BusinessID], OwnerIdentities: roster.OwnerIdentities[facts.BusinessID], Decision: out})
		if err != nil {
			return err
		}
		if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_selections SET reviewer_id=?,assignment_state=?,reservation_active=true,assigned_at=?,assignment_snapshot=?::jsonb,assignment_reason=?,state='assigned',updated_at=? WHERE id=?`, out.ReviewerID, state, at, string(evidence), out.Reason, at, id).Error; err != nil {
			return err
		}
		if identity.RunID != nil {
			if _, err := tx.RequireRunFence(ctx, *identity.RunID, owner, fence); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// The run lock serializes automatic creation. Only a selected Owner in this
// batch can suppress its Leader counterpart; business roster membership alone
// is not evidence that the requirement received an Owner review.
func (s *Store) sameOwnerLeaderSkip(ctx context.Context, selection SelectionRecord, leader string) (string, error) {
	if selection.RunID == nil {
		return "", nil
	}
	if selection.AssignmentReason != nil && *selection.AssignmentReason == "leader_same_as_owner" {
		return "leader_same_as_owner", nil
	}
	var owner struct {
		ID         string
		ReviewerID *string
		MissionID  *string
	}
	result := s.db.WithContext(ctx).Raw(`SELECT se.id,COALESCE(ar.reviewer_id,se.effective_reviewer_id,se.reviewer_id) AS reviewer_id,se.mission_id
FROM product_acceptance_selections se
LEFT JOIN mission_acceptance_records ar ON ar.mission_id=se.mission_id
WHERE se.run_id=? AND se.requirement_id=? AND se.role='owner' AND se.mode IN ('random','mandatory')`, *selection.RunID, selection.RequirementID).Scan(&owner)
	if result.Error != nil {
		return "", result.Error
	}
	if owner.ID == "" {
		return "", nil
	}
	if owner.ReviewerID == nil {
		return "", fmt.Errorf("Owner review assignment must succeed before Leader generation")
	}
	if selection.ReviewerID != nil {
		leader = *selection.ReviewerID
	}
	if *owner.ReviewerID != leader {
		return "", nil
	}
	if owner.MissionID == nil {
		return "", fmt.Errorf("Owner review task must be created before skipping duplicate Leader")
	}
	return "leader_same_as_owner", nil
}
