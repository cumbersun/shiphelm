package productacceptance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"time"
)

type DiagnosticsQuery struct {
	RequirementID, Cursor string
	PageSize              int
}
type DiagnosticEntry struct {
	Kind              string     `json:"kind"`
	ID                string     `json:"id"`
	RequirementID     string     `json:"requirementId"`
	SpaceID           string     `json:"spaceId,omitempty"`
	RequirementNo     string     `json:"requirementNo"`
	Title             string     `json:"title"`
	Role              string     `json:"role,omitempty"`
	State             string     `json:"state"`
	Message           string     `json:"message,omitempty"`
	SelectionID       string     `json:"selectionId,omitempty"`
	MissionID         string     `json:"missionId,omitempty"`
	ReviewerID        string     `json:"reviewerId,omitempty"`
	AssignmentVersion int64      `json:"assignmentVersion"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	Attempts          int        `json:"attempts,omitempty"`
	NextAttemptAt     *time.Time `json:"nextAttemptAt,omitempty"`
}
type DiagnosticsPage struct {
	Entries    []DiagnosticEntry `json:"entries"`
	NextCursor string            `json:"nextCursor,omitempty"`
	HasMore    bool              `json:"hasMore"`
}
type diagnosticCursor struct{ Kind, ID string }

func (s *Store) Diagnostics(ctx context.Context, actor ManagementActor, input DiagnosticsQuery) (DiagnosticsPage, error) {
	out := DiagnosticsPage{Entries: []DiagnosticEntry{}}
	if err := authorizeManagement(actor); err != nil {
		return out, err
	}
	if input.RequirementID != "" {
		id, err := uuid.Parse(input.RequirementID)
		if err != nil || id == uuid.Nil {
			return out, ErrInvalidInput
		}
		input.RequirementID = id.String()
	}
	if input.PageSize < 1 {
		input.PageSize = 50
	}
	if input.PageSize > 100 {
		input.PageSize = 100
	}
	cursor := diagnosticCursor{}
	if input.Cursor != "" {
		if len(input.Cursor) > 512 {
			return out, ErrInvalidInput
		}
		raw, err := base64.RawURLEncoding.DecodeString(input.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || (cursor.Kind != "candidate" && cursor.Kind != "selection" && cursor.Kind != "delivery" && cursor.Kind != "source_change" && cursor.Kind != "identity_change") {
			return out, ErrInvalidInput
		}
		if _, err := uuid.Parse(cursor.ID); err != nil {
			return out, ErrInvalidInput
		}
	}
	candidates := `SELECT 'candidate' AS kind,c.requirement_id::text AS id,c.requirement_id,COALESCE(c.facts->>'spaceId','') AS space_id,c.facts->>'state' AS state,COALESCE(c.facts->>'requirementNo','') AS requirement_no,COALESCE(c.facts->>'title','') AS title,'' AS role,COALESCE(c.facts->>'reason','') AS message,'' AS selection_id,'' AS mission_id,'' AS reviewer_id,0::bigint AS assignment_version,c.updated_at FROM ` + latestBatchEvaluations("") + ` c WHERE c.facts->>'state'='quarantined' AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id=c.requirement_id AND cl.state='committed') AND ` + managementVisibility("c.requirement_id", "NULLIF(c.facts->>'executionPdId','')", "FALSE")
	selections := `SELECT 'selection' AS kind,se.id::text AS id,se.requirement_id,COALESCE(se.frozen_facts->>'spaceId','') AS space_id,se.state,COALESCE(se.frozen_facts->>'requirementNo','') AS requirement_no,COALESCE(se.frozen_facts->>'title','') AS title,se.role,COALESCE(se.diagnostic->>'message',se.assignment_reason,'') AS message,se.id::text AS selection_id,COALESCE(se.mission_id::text,'') AS mission_id,COALESCE(ar.reviewer_id::text,se.effective_reviewer_id::text,se.reviewer_id::text,'') AS reviewer_id,se.override_version AS assignment_version,se.updated_at FROM product_acceptance_selections se LEFT JOIN missions m ON m.id=se.mission_id AND m.deleted_at IS NULL LEFT JOIN mission_acceptance_records ar ON ar.mission_id=m.id WHERE se.mode<>'not_selected' AND NOT COALESCE(se.role='leader' AND se.assignment_reason IN ('leader_mapping_missing','leader_same_as_owner') AND se.state='selected' AND NOT se.reservation_active,FALSE) AND (se.mission_id IS NULL OR se.diagnostic IS NOT NULL OR ar.assignment_state='pending_pmo') AND ` + managementVisibility("se.requirement_id", "NULLIF(se.frozen_facts->>'executionPdId','')", "m.id IS NOT NULL")
	deliveries := `SELECT 'delivery' AS kind,d.id::text AS id,ar.requirement_id,m.space_id::text AS space_id,d.state,'' AS requirement_no,m.title,ar.role,'notification_failed' AS message,ar.selection_id::text AS selection_id,m.id::text AS mission_id,ar.reviewer_id::text AS reviewer_id,0::bigint AS assignment_version,d.created_at AS updated_at,d.attempt_count AS attempts,d.next_attempt_at FROM ` + taskDeliveryRows + ` d JOIN mission_acceptance_records ar ON ar.mission_id=d.mission_id JOIN missions m ON m.id=d.mission_id AND m.deleted_at IS NULL WHERE d.state='error' AND d.recipient_id=ar.reviewer_id AND m.status NOT IN ('canceled','completed')`
	active := fmt.Sprintf(`SELECT legacy.*,0::integer AS attempts,NULL::timestamptz AS next_attempt_at FROM (%s UNION ALL %s) legacy UNION ALL %s`, candidates, selections, deliveries)
	scope := ""
	if actor.RequirementScoped {
		scope = ` AND EXISTS(SELECT 1 ` + activePMOParticipants + ` AND rp.requirement_id=visible.requirement_id AND rp.user_id::text=?)`
	}
	query := fmt.Sprintf(`SELECT * FROM (%s) visible WHERE (?='' OR requirement_id=NULLIF(?,'')::uuid) AND (?='' OR (kind,id)>(?,?))%s ORDER BY kind,id LIMIT ?`, active, scope)
	rows := []DiagnosticEntry{}
	args := []any{actor.UserID, actor.UserID, actor.UserID, actor.UserID, actor.UserID, actor.UserID}
	args = append(args, input.RequirementID, input.RequirementID, cursor.Kind, cursor.Kind, cursor.ID)
	if actor.RequirementScoped {
		args = append(args, actor.UserID)
	}
	args = append(args, input.PageSize+1)
	err := s.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	if err != nil {
		return out, err
	}
	out.HasMore = len(rows) > input.PageSize
	if out.HasMore {
		rows = rows[:input.PageSize]
	}
	out.Entries = rows
	if out.HasMore {
		last := rows[len(rows)-1]
		raw, _ := json.Marshal(diagnosticCursor{last.Kind, last.ID})
		out.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return out, nil
}

// Before a candidate can be captured there may be no primary-PD snapshot.
// Retained, soft-deleted relations are still evidence of that actor's own work.
func reconciliationVisibility(requirement, execution string) string {
	return managementVisibility(requirement, execution, "FALSE") + fmt.Sprintf(` AND NOT EXISTS(
 SELECT 1 FROM requirement_participants prior JOIN roles role ON role.id=prior.role_id
 WHERE prior.requirement_id=%s AND prior.user_id::text=? AND upper(trim(role.role_key))='PD'
 AND (prior.is_primary=TRUE OR %s IS NULL))`, requirement, execution)
}
