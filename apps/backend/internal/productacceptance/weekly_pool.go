package productacceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Scan live requirements at the scheduled creation boundary. Candidate cache
// presence and revision timestamps do not determine membership in this pool.
func (s *Store) freezeWeeklyRequirements(ctx context.Context, run Run) (int, error) {
	if err := s.requireTransaction(); err != nil {
		return 0, err
	}
	var options SourceOptions
	if err := json.Unmarshal(run.ConfigSnapshot, &options); err != nil {
		return 0, err
	}
	if len(options.SpaceIDs) == 0 {
		return 0, fmt.Errorf("%w: batch SpaceIDs must specify at least one space", ErrInvalidInput)
	}
	for i, raw := range options.SpaceIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || id == uuid.Nil {
			return 0, fmt.Errorf("%w: invalid batch space ID", ErrInvalidInput)
		}
		options.SpaceIDs[i] = id.String()
	}
	start := time.Date(run.InitialWeekStart.Year(), run.InitialWeekStart.Month(), run.InitialWeekStart.Day(), 0, 0, 0, 0, shanghai()).UTC()
	// Advance only past a durably frozen pool in this scheduling scope. Missed
	// runs and failed freezes leave no watermark, while downstream generation
	// failures recover their existing pool independently. Keep the shared endpoint
	// inclusive; participation claims prevent a boundary requirement being drawn twice.
	var previous struct{ CutoffAt time.Time }
	if err := s.db.WithContext(ctx).Model(&Run{}).Select("cutoff_at").
		Where("environment=? AND policy_key=? AND candidate_snapshot_complete=true AND cutoff_at>=? AND cutoff_at<?", run.Environment, run.PolicyKey, start, run.CutoffAt).
		Order("cutoff_at DESC").Limit(1).Find(&previous).Error; err != nil {
		return 0, err
	}
	if !previous.CutoffAt.IsZero() {
		start = previous.CutoffAt
	}
	initial := time.Date(run.InitialWeekStart.Year(), run.InitialWeekStart.Month(), run.InitialWeekStart.Day(), 0, 0, 0, 0, shanghai()).UTC()
	observed := s.now().UTC()
	count := 0
	cursor := uuid.Nil.String()
	for {
		var rows []struct {
			ID                            string
			PreviousCompletionObservation json.RawMessage
			NeedsRefresh                  bool
		}
		// The ordinary window is retained. The read-only backstop also finds
		// completion states a previous frozen pool never actually observed,
		// including transactions that committed after its scan or page cursor.
		// Only testing-task state is observed: fixing profiles or configuration
		// alone does not reopen an already observed historical completion.
		// Bound the input, not only the qualifying output. Materializing the
		// page's tasks lets PostgreSQL join/aggregate nodes once per page rather
		// than choosing a full node hash scan for each live requirement. Return
		// every page ID so an empty/nonqualifying page still advances the cursor.
		// Creator qualification follows the resource pool's latest active role,
		// independently of requirement participants and acceptance task assignees.
		err := s.db.WithContext(ctx).Raw(`WITH requirement_page AS MATERIALIZED (
 SELECT r.id FROM requirements r JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL
 WHERE p.space_id IN ? AND r.id>? AND r.deleted_at IS NULL AND r.requirement_type='PRODUCT'
 AND EXISTS (
   SELECT 1 FROM users creator
   JOIN LATERAL (
     SELECT role.role_key FROM user_roles ur JOIN roles role ON role.id=ur.role_id AND role.deleted_at IS NULL AND role.status='ACTIVE'
     WHERE ur.user_id=creator.id AND ur.deleted_at IS NULL ORDER BY ur.created_at DESC NULLS LAST,ur.id DESC LIMIT 1
   ) effective ON true
   WHERE creator.id=r.created_by AND creator.deleted_at IS NULL AND upper(creator.status)='ACTIVE' AND upper(trim(effective.role_key))='PD'
 )
 AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id=r.id)
 ORDER BY r.id LIMIT 200
 ), task_page AS MATERIALIZED (
 SELECT r.id AS requirement_id,wi.id,wi.title,wi.status,wi.completed_at,lower(wi.requirement_node_id::text) AS node_id
 FROM requirement_page r JOIN work_items wi ON lower(wi.requirement_id::text)=r.id::text
 WHERE wi.deleted_at IS NULL AND wi.work_item_type NOT IN ('bug','review')
 ), observation AS (
 SELECT task.requirement_id,`+completionObservationSQL("task")+` AS completion_observation,
   bool_or(task.status='completed' AND task.node_title LIKE '%测试验证%' AND task.completed_at BETWEEN ? AND ?) AS in_scope,
   bool_or(task.status='completed' AND task.node_title LIKE '%测试验证%' AND task.completed_at BETWEEN ? AND ?) AS in_window
 FROM (
   SELECT wi.*,COALESCE(rn.title,'') AS node_title FROM task_page wi
   LEFT JOIN requirement_nodes rn ON rn.id::text=wi.node_id AND rn.deleted_at IS NULL
 ) task GROUP BY task.requirement_id
 )
 SELECT r.id,previous.completion_observation AS previous_completion_observation,
 COALESCE(observation.in_scope AND (observation.in_window OR previous.completion_observation IS DISTINCT FROM observation.completion_observation),false) AS needs_refresh
 FROM requirement_page r LEFT JOIN observation ON observation.requirement_id=r.id
 LEFT JOIN LATERAL (
   SELECT c.facts->'completionObservation' AS completion_observation
   FROM product_acceptance_run_candidates c JOIN product_acceptance_runs old ON old.id=c.run_id
   WHERE c.requirement_id=r.id AND old.environment=? AND old.policy_key=?
     AND old.candidate_snapshot_complete=true AND old.cutoff_at<?
   ORDER BY old.cutoff_at DESC,old.id DESC LIMIT 1
 ) previous ON true
 ORDER BY r.id LIMIT 200`, options.SpaceIDs, cursor, initial, run.CutoffAt, start, run.CutoffAt, run.Environment, run.PolicyKey, run.CutoffAt).Scan(&rows).Error
		if err != nil {
			return 0, err
		}
		if len(rows) == 0 {
			return count, nil
		}
		for _, row := range rows {
			id := row.ID
			cursor = id
			if !row.NeedsRefresh {
				continue
			}
			var locked []string
			if err := s.db.WithContext(ctx).Raw(`SELECT id FROM requirements WHERE id=? FOR SHARE`, id).Scan(&locked).Error; err != nil {
				return 0, err
			}
			facts, err := s.RefreshRequirement(ctx, id, observed, options)
			if err != nil {
				return 0, err
			}
			if facts == nil {
				continue
			}
			alreadyObserved := len(row.PreviousCompletionObservation) > 0 && bytes.Equal(facts.CompletionObservation, row.PreviousCompletionObservation)
			if facts.State == "eligible" && (facts.PDCompletedAt.Before(initial) || facts.PDCompletedAt.After(run.CutoffAt) || facts.PDCompletedAt.Before(start) && alreadyObserved) {
				facts.State = "paused"
				facts.Reason = "pd_completion_outside_window"
			}
			facts.EligibleFromRunDate = run.ScheduledAt.In(shanghai()).Format("2006-01-02")
			hash, err := qualificationHash(*facts)
			if err != nil {
				return 0, err
			}
			if facts.State == "eligible" {
				_, won, err := s.Claim(ctx, Claim{RequirementID: id, Source: "automatic", RunID: &run.ID, State: "reserved"})
				if err != nil {
					return 0, err
				}
				if !won {
					continue
				}
				count++
			}
			body, err := json.Marshal(facts)
			if err != nil {
				return 0, err
			}
			if err := s.db.WithContext(ctx).Create(&RunCandidate{RunID: run.ID, RequirementID: id, Revision: facts.Revision, Facts: body, QualificationHash: hash}).Error; err != nil {
				return 0, err
			}
		}
	}
}

// All callers provide a constant SQL alias. This is observation equality, not a
// security hash: keeping exact JSON avoids hash collisions and timezone drift.
func completionObservationSQL(alias string) string {
	return `COALESCE(jsonb_agg(jsonb_build_array(` + alias + `.id::text,` + alias + `.title,` + alias + `.status,to_char(` + alias + `.completed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US')) ORDER BY ` + alias + `.id) FILTER (WHERE btrim(` + alias + `.node_title)='测试验证'),'[]'::jsonb)`
}
