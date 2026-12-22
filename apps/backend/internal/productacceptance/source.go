package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SourceOptions struct {
	TemplateKeys             []string
	ExcludedBusinesses       BusinessScope
	SkipLeaderBusinesses     BusinessScope
	SpaceIDs                 []string
	Schedule                 string
	ReadBusinessFromNewTable bool
	AssetSources             []AssetSource
}
type CandidateFacts struct {
	CompletionObservation json.RawMessage `json:"completionObservation,omitempty"`
	FrozenFacts
	Revision              int64     `json:"revision"`
	Grade                 int       `json:"grade"`
	State                 string    `json:"state"`
	Reason                string    `json:"reason,omitempty"`
	PDCompletedAt         time.Time `json:"pdCompletedAt"`
	EligibleFromRunDate   string    `json:"eligibleFromRunDate"`
	SourceTaskIDs         []string  `json:"sourceTaskIds"`
	PrimaryParticipantIDs []string  `json:"primaryParticipantIds"`
}
type sourceRequirement struct {
	TemplateName                                                              string
	ID, RequirementNo, Title, SpaceID, LeadBusinessID, Grade, RequirementType string
	DeletedAt                                                                 *time.Time
}
type sourceTask struct {
	CompletionObservation        json.RawMessage `gorm:"type:jsonb"`
	ID, Title, NodeTitle, Status string
	CompletedAt                  *time.Time
	IsPDAssignee                 bool
}

// Only tasks under testing verification qualify. A fixed-title task takes
// precedence; PD-assigned tasks are the fallback only when none exists there.
func selectTestPDTasks(tasks []sourceTask) []sourceTask {
	var named, fallback []sourceTask
	for _, task := range tasks {
		if strings.TrimSpace(task.NodeTitle) != "测试验证" {
			continue
		}
		if strings.TrimSpace(task.Title) == "PD验收" {
			named = append(named, task)
		}
		if task.IsPDAssignee {
			fallback = append(fallback, task)
		}
	}
	if len(named) > 0 {
		return named
	}
	return fallback
}

// RefreshRequirement evaluates live source evidence for an explicit batch or
// manual arrangement. It never writes qualification projections/history or
// mutates requirements, tasks, membership, permissions or notifications.
func (s *Store) RefreshRequirement(ctx context.Context, id string, observed time.Time, opts SourceOptions) (*CandidateFacts, error) {
	var out *CandidateFacts
	parsed, parseErr := uuid.Parse(id)
	if parseErr != nil || parsed == uuid.Nil {
		return nil, fmt.Errorf("%w: invalid requirement identity", ErrInvalidInput)
	}
	id = parsed.String()
	if observed.IsZero() {
		return nil, fmt.Errorf("observation time required")
	}
	err := s.Transaction(ctx, func(tx *Store) error {
		var requirement sourceRequirement
		if err := tx.db.WithContext(ctx).Raw(`SELECT r.id,r.requirement_no,r.title,r.requirement_type,COALESCE(r.template_name_snapshot,'') AS template_name,COALESCE(p.space_id::text,'') AS space_id,COALESCE(r.lead_business_id::text,'') AS lead_business_id,COALESCE(r.info_review_complexity,'') AS grade,r.deleted_at FROM requirements r LEFT JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL WHERE r.id=?`, id).Scan(&requirement).Error; err != nil {
			return err
		}
		if requirement.ID == "" {
			return gorm.ErrRecordNotFound
		}
		if len(opts.SpaceIDs) > 0 {
			allowed := false
			for _, space := range opts.SpaceIDs {
				if space == requirement.SpaceID {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil
			}
		}
		if requirement.RequirementType != "PRODUCT" {
			return nil
		}
		if opts.ReadBusinessFromNewTable {
			var ids []string
			if err := tx.db.WithContext(ctx).Table("requirement_business_line").Where("requirement_id=? AND business_type='LEAD' AND deleted_at IS NULL", id).Order("business_id").Pluck("business_id", &ids).Error; err != nil {
				return err
			}
			requirement.LeadBusinessID = ""
			if len(ids) == 1 {
				requirement.LeadBusinessID = ids[0]
			}
		}
		var businessPath []string
		if requirement.LeadBusinessID != "" {
			_, path, _, err := tx.businessRoot(ctx, requirement.LeadBusinessID)
			if err != nil {
				return err
			}
			businessPath = path
		}
		if opts.TemplateKeys != nil {
			var template struct{ Key string }
			// Resolve identity via the requirement's actual template, never its display name.
			if err := tx.db.WithContext(ctx).Raw(`SELECT t.template_key AS key FROM requirements r JOIN requirement_templates t ON t.id=r.template_id WHERE r.id=?`, id).Scan(&template).Error; err != nil {
				return err
			}
			if !templateKeyAllowed(template.Key, opts.TemplateKeys) || opts.ExcludedBusinesses.Matches(requirement.LeadBusinessID, businessPath) {
				return nil
			}
		} else if !reviewScopeAllowed(requirement.TemplateName, requirement.LeadBusinessID, businessPath, opts.ExcludedBusinesses) {
			// Pre-TemplateKeys batch snapshots retain their original qualification rule.
			return nil
		}
		var tasks []sourceTask
		// Node IDs are unique, but the legacy text-normalized expression join
		// does not carry that uniqueness into planner estimates. Bound each
		// lookup to one row to avoid a full node merge scan per requirement.
		if err := tx.db.WithContext(ctx).Raw(`WITH task_source AS (SELECT wi.id,wi.title,wi.status,wi.completed_at,COALESCE(rn.title,'') AS node_title,
    EXISTS(SELECT 1 FROM requirement_participants rp JOIN roles r ON r.id=rp.role_id AND r.deleted_at IS NULL
      WHERE rp.requirement_id=? AND rp.user_id::text=lower(wi.assignee_user_id::text) AND rp.deleted_at IS NULL AND r.status='ACTIVE'
        AND upper(trim(r.role_key))='PD' AND upper(COALESCE(rp.member_type,'PARTICIPANT')) IN ('OWNER','PARTICIPANT')) AS is_pd_assignee
    FROM work_items wi LEFT JOIN LATERAL (
      SELECT n.title FROM requirement_nodes n WHERE n.id::text=lower(wi.requirement_node_id::text) AND n.deleted_at IS NULL LIMIT 1
    ) rn ON true
    WHERE lower(wi.requirement_id::text)=? AND wi.deleted_at IS NULL AND wi.work_item_type NOT IN ('bug','review')  ) SELECT t.*, (SELECT `+completionObservationSQL("observed")+` FROM task_source observed) AS completion_observation FROM task_source t ORDER BY t.id`, id, id).Scan(&tasks).Error; err != nil {
			return err
		}
		eligible := []PDTaskEvidence{}
		taskIDs := []string{}
		missingCompletionTime := false
		selectedTasks := selectTestPDTasks(tasks)
		if requirement.RequirementType != "PRODUCT" {
			selectedTasks = nil
		}
		for _, task := range selectedTasks {
			evidence := PDTaskEvidence{ID: task.ID}
			taskIDs = append(taskIDs, task.ID)
			if task.Status == "completed" {
				evidence.CompletedAt = task.CompletedAt
				if task.CompletedAt == nil {
					missingCompletionTime = true
				} else {
					snapshot, err := tx.captureReportSnapshot(ctx, id, task.ID, *task.CompletedAt, observed, opts.AssetSources)
					if err != nil {
						return err
					}
					evidence.SnapshotID = snapshot
				}
			}
			eligible = append(eligible, evidence)
		}
		var primary []struct{ ID, UserID string }
		if err := tx.db.WithContext(ctx).Raw(`SELECT rp.id,rp.user_id FROM requirement_participants rp JOIN roles r ON r.id=rp.role_id
    WHERE rp.requirement_id=? AND rp.deleted_at IS NULL AND rp.is_primary=TRUE AND r.deleted_at IS NULL AND r.status='ACTIVE'
      AND upper(trim(r.role_key))='PD' AND upper(COALESCE(rp.member_type,'PARTICIPANT')) IN ('OWNER','PARTICIPANT') ORDER BY rp.id`, id).Scan(&primary).Error; err != nil {
			return err
		}
		pdIDs := []string{}
		participantIDs := []string{}
		for _, p := range primary {
			pdIDs = append(pdIDs, p.UserID)
			participantIDs = append(participantIDs, p.ID)
		}
		validPD := false
		if len(pdIDs) > 0 {
			var count int64
			if err := tx.db.WithContext(ctx).Table("users u").Joins("JOIN resource_pool_profiles p ON p.user_id=u.id").Where("u.id=? AND u.deleted_at IS NULL AND u.status='ACTIVE' AND p.in_sync_scope=TRUE AND p.employment_status='ACTIVE'", pdIDs[0]).Count(&count).Error; err != nil {
				return err
			}
			validPD = count == 1
		}
		validBusiness := ""
		if requirement.LeadBusinessID != "" {
			var count int64
			if err := tx.db.WithContext(ctx).Table("business").Where("id=? AND deleted_at IS NULL AND status='ACTIVE'", requirement.LeadBusinessID).Count(&count).Error; err != nil {
				return err
			}
			if count == 1 {
				validBusiness = requirement.LeadBusinessID
			}
		}
		grade, _ := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(requirement.Grade), "L"))
		evaluation := EvaluateEligibility(EligibilityInput{RequirementType: requirement.RequirementType, Grade: grade, BusinessID: validBusiness, PrimaryPDs: pdIDs, PrimaryPDValid: validPD, Tasks: eligible})
		if evaluation.State == "eligible" {
			if parsed, err := uuid.Parse(requirement.SpaceID); err != nil || parsed == uuid.Nil {
				evaluation.State = "quarantined"
				evaluation.Reason = "workspace_missing"
			} else {
				var count int64
				if err := tx.db.WithContext(ctx).Table("spaces").Where("id=? AND status='ACTIVE' AND deleted_at IS NULL", requirement.SpaceID).Count(&count).Error; err != nil {
					return err
				}
				if count != 1 {
					evaluation.State = "quarantined"
					evaluation.Reason = "workspace_missing"
				} else {
					if err := tx.db.WithContext(ctx).Table("space_business").Where("space_id=? AND business_id=? AND deleted_at IS NULL", requirement.SpaceID, validBusiness).Count(&count).Error; err != nil {
						return err
					}
					if count == 0 {
						evaluation.State = "quarantined"
						evaluation.Reason = "business_workspace_mismatch"
					}
				}
			}
			if strings.TrimSpace(requirement.Title) == "" || strings.TrimSpace(requirement.RequirementNo) == "" {
				evaluation.State = "quarantined"
				evaluation.Reason = "requirement_metadata_missing"
			}
		}
		if missingCompletionTime {
			evaluation.State = "quarantined"
			evaluation.Reason = "pd_completion_time_missing"
		}
		if requirement.DeletedAt != nil {
			evaluation.State = "paused"
			evaluation.Reason = "requirement_deleted"
		}
		var completionObservation json.RawMessage
		if len(tasks) > 0 {
			completionObservation = tasks[0].CompletionObservation
		}
		leaderExcluded := opts.SkipLeaderBusinesses.Matches(requirement.LeadBusinessID, businessPath)
		facts := CandidateFacts{CompletionObservation: completionObservation, FrozenFacts: FrozenFacts{LeaderReviewExcluded: leaderExcluded, RequirementID: id, RequirementNo: requirement.RequirementNo, Title: requirement.Title, SpaceID: requirement.SpaceID, BusinessID: validBusiness, ExecutionPDID: evaluation.PD, SnapshotIDs: evaluation.SnapshotIDs}, Grade: grade, State: evaluation.State, Reason: evaluation.Reason, PDCompletedAt: evaluation.CompletedAt, SourceTaskIDs: taskIDs, PrimaryParticipantIDs: participantIDs}
		// Revision is the frozen fact format version, not a per-requirement
		// qualification history. The batch owns its evaluation and cutoff.
		facts.Revision = 1
		out = &facts
		return nil
	})
	return out, err
}
