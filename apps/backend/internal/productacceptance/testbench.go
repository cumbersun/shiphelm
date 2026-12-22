package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"time"
)

const TestBenchPolicyPrefix = "testbench-v1/"

type TestBenchRow struct {
	ID                string          `json:"id"`
	RequirementID     string          `json:"requirementId,omitempty"`
	RequirementNo     string          `json:"requirementNo,omitempty"`
	Title             string          `json:"title,omitempty"`
	SpaceID           string          `json:"spaceId,omitempty"`
	Business          string          `json:"business,omitempty"`
	Grade             int             `json:"grade,omitempty"`
	PD                string          `json:"pd,omitempty"`
	State             string          `json:"state"`
	Reason            string          `json:"reason,omitempty"`
	Participation     string          `json:"participation,omitempty"`
	PDCompletedAt     *time.Time      `json:"pdCompletedAt,omitempty"`
	EligibleFrom      string          `json:"eligibleFrom,omitempty"`
	Role              string          `json:"role,omitempty"`
	Mode              string          `json:"mode,omitempty"`
	Reviewer          string          `json:"reviewer,omitempty"`
	MissionID         string          `json:"missionId,omitempty"`
	MissionNo         string          `json:"missionNo,omitempty"`
	MissionStatus     string          `json:"missionStatus,omitempty"`
	Result            *string         `json:"result,omitempty"`
	ScheduledAt       *time.Time      `json:"scheduledAt,omitempty"`
	ConfigFingerprint string          `json:"configFingerprint,omitempty"`
	GroupCounts       json.RawMessage `json:"group,omitempty"`
}
type TestBenchPage struct {
	Entries    []TestBenchRow `json:"entries"`
	HasMore    bool           `json:"hasMore"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

func (s *Store) TestBenchRun(ctx context.Context, id, environment string) (Run, error) {
	var run Run
	if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil {
		return run, ErrInvalidInput
	}
	err := s.db.WithContext(ctx).Where("id=? AND environment=? AND policy_key LIKE ?", id, environment, TestBenchPolicyPrefix+"%").Take(&run).Error
	return run, err
}

// Console manager views intentionally include unpublished self records.
// Formal management and publication paths retain their own visibility guards.
// No report bodies, asset keys, random seed or private SQL errors are returned.
func (s *Store) TestBenchPage(ctx context.Context, actor ManagementActor, environment, kind, runID, cursor, state string) (TestBenchPage, error) {
	out := TestBenchPage{Entries: []TestBenchRow{}}
	if err := authorizeManagement(actor); err != nil {
		return out, err
	}
	if strings.TrimSpace(environment) == "" {
		return out, ErrInvalidInput
	}
	if cursor != "" {
		if id, err := uuid.Parse(cursor); err != nil || id == uuid.Nil {
			return out, ErrInvalidInput
		}
	}
	var query string
	var args []any
	switch kind {
	case "candidates":
		switch state {
		case "", "eligible", "paused", "quarantined", "excluded", "participated", "manual":
		default:
			return out, ErrInvalidInput
		}
		if runID == "" {
			return out, nil
		}
		if _, err := s.TestBenchRun(ctx, runID, environment); err != nil {
			return out, err
		}
		query = `SELECT c.requirement_id::text AS id,c.requirement_id::text,
 (c.facts->>'grade')::integer AS grade,
 CASE WHEN c.facts->>'state'='eligible' AND cl.state='committed' THEN 'participated' ELSE c.facts->>'state' END AS state,
 COALESCE(c.facts->>'reason','') AS reason,c.facts->>'requirementNo' AS requirement_no,c.facts->>'title' AS title,c.facts->>'spaceId' AS space_id,
 COALESCE(b.name,c.facts->>'businessId','') AS business,COALESCE(u.username,c.facts->>'executionPdId','') AS pd,
 NULLIF(c.facts->>'pdCompletedAt','0001-01-01T00:00:00Z')::timestamptz AS pd_completed_at,c.facts->>'eligibleFromRunDate' AS eligible_from,COALESCE(cl.state,'') AS participation
 FROM product_acceptance_run_candidates c
 LEFT JOIN business b ON b.id::text=c.facts->>'businessId' LEFT JOIN users u ON u.id::text=c.facts->>'executionPdId'
 LEFT JOIN product_acceptance_claims cl ON cl.requirement_id=c.requirement_id AND cl.run_id=c.run_id
 WHERE c.run_id=? AND (?='' OR CASE WHEN c.facts->>'state'='eligible' AND cl.state='committed' THEN 'participated' ELSE c.facts->>'state' END=?)
 AND (?='' OR c.requirement_id>NULLIF(?,'')::uuid) ORDER BY c.requirement_id LIMIT 51`
		args = []any{runID, state, state, cursor, cursor}
	case "runs":
		query = `SELECT id::text,state,scheduled_at,policy_key AS title,config_fingerprint FROM product_acceptance_runs WHERE environment=? AND policy_key LIKE ? AND (?='' OR id>NULLIF(?,'')::uuid) ORDER BY id LIMIT 51`
		args = []any{environment, TestBenchPolicyPrefix + "%", cursor, cursor}
	case "selections", "tasks":
		if _, err := s.TestBenchRun(ctx, runID, environment); err != nil {
			return out, err
		}
		query = `SELECT se.id::text,se.requirement_id::text,se.role,se.mode,se.state,(se.group_counts->>'Grade')::integer AS grade,
 se.frozen_facts->>'requirementNo' AS requirement_no,se.frozen_facts->>'title' AS title,se.frozen_facts->>'spaceId' AS space_id,
 COALESCE(b.name,se.frozen_facts->>'businessId','') AS business,COALESCE(pd.username,se.frozen_facts->>'executionPdId','') AS pd,
 COALESCE(person.username,ar.reviewer_id::text,se.effective_reviewer_id::text,se.reviewer_id::text,'') AS reviewer,
 CASE WHEN se.diagnostic IS NOT NULL AND se.diagnostic<>'{}'::jsonb THEN 'generation_failed' ELSE COALESCE(se.assignment_reason,'') END AS reason,se.group_counts,
 COALESCE(m.id::text,'') AS mission_id,COALESCE(m.mission_no::text,'') AS mission_no,COALESCE(m.status,'') AS mission_status,ar.result
 FROM product_acceptance_selections se LEFT JOIN missions m ON m.id=se.mission_id AND m.deleted_at IS NULL
 LEFT JOIN mission_acceptance_records ar ON ar.mission_id=m.id
 LEFT JOIN business b ON b.id::text=se.frozen_facts->>'businessId' LEFT JOIN users pd ON pd.id::text=se.frozen_facts->>'executionPdId'
 LEFT JOIN users person ON person.id=COALESCE(ar.reviewer_id,se.effective_reviewer_id,se.reviewer_id)
 WHERE se.run_id=? AND (?='' OR se.id>NULLIF(?,'')::uuid)`
		if kind == "tasks" {
			query += ` AND se.mode<>'not_selected'`
		}
		query += ` ORDER BY se.id LIMIT 51`
		args = []any{runID, cursor, cursor}
	default:
		return out, ErrInvalidInput
	}
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&out.Entries).Error; err != nil {
		return out, err
	}
	if len(out.Entries) > 50 {
		out.HasMore = true
		out.Entries = out.Entries[:50]
		out.NextCursor = out.Entries[49].ID
	}
	return out, nil
}

// Every request uses a distinct owner; release only that owner's fenced lease.
// An interrupted process keeps its original run and can resume after expiry.
func (s *Store) ReleaseTestBenchLease(ctx context.Context, run Run, owner string) error {
	if !strings.HasPrefix(run.PolicyKey, TestBenchPolicyPrefix) {
		return fmt.Errorf("%w: not a test batch", ErrInvalidInput)
	}
	return s.ReleaseRunLease(ctx, run, owner)
}
