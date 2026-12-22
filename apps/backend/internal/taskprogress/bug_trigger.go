package taskprogress

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
)

// CaptureBugMutation must precede all source/relation writes. Callers share a
// single SQL transaction across their sqlx models and this GORM service.
func (s *Service) CaptureBugMutation(ctx context.Context, bugID string) (*BugSnapshot, error) {
	if !s.Available() || !s.inTransaction {
		return nil, fmt.Errorf("%w: bug mutation requires a transaction", ErrNotConfigured)
	}
	if err := lockBug(ctx, s.db, bugID); err != nil {
		return nil, err
	}
	return readBugSnapshot(ctx, s.db, bugID, s.now())
}

// A linked work item's assignee/deletion changes the Bug's canonical handler
// set. Acquire the same source lock before the caller reads or writes that item.
func (s *Service) CaptureBugWorkItemMutation(ctx context.Context, workItemID string) (*BugSnapshot, error) {
	if !s.Available() || !s.inTransaction {
		return nil, fmt.Errorf("%w: bug mutation requires a transaction", ErrNotConfigured)
	}
	var bugID string
	if err := s.db.WithContext(ctx).Raw(`SELECT bug_id::text FROM bug_work_items WHERE work_item_id::text=?`, workItemID).Scan(&bugID).Error; err != nil {
		return nil, err
	}
	if bugID == "" {
		return nil, nil
	}
	return s.CaptureBugMutation(ctx, bugID)
}

func bugChangedFields(before, after *BugSnapshot) []string {
	if before == nil {
		return []string{"status", "severity", "discoveryPhase", "assigneeUserIds", "workspaceId", "createdAt"}
	}
	a, b := before.Context, after.Context
	fields := []string{}
	for _, pair := range []struct{ name, old, new string }{
		{"status", a.Status, b.Status}, {"severity", a.Severity, b.Severity}, {"discoveryPhase", a.DiscoveryPhase, b.DiscoveryPhase},
		{"workspaceId", a.WorkspaceID, b.WorkspaceID}, {"requirementId", a.RequirementID, b.RequirementID}, {"projectId", a.ProjectID, b.ProjectID},
		{"primaryBusinessId", before.PrimaryBusinessID, after.PrimaryBusinessID},
	} {
		if pair.old != pair.new {
			fields = append(fields, pair.name)
		}
	}
	if !slices.Equal(a.AssigneeUserIDs, b.AssigneeUserIDs) {
		fields = append(fields, "assigneeUserIds")
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		fields = append(fields, "createdAt")
	}
	if (a.DeletedAt == nil) != (b.DeletedAt == nil) || (a.DeletedAt != nil && b.DeletedAt != nil && !a.DeletedAt.Equal(*b.DeletedAt)) {
		fields = append(fields, "deletedAt")
	}
	return fields
}

func (s *Service) CompleteBugMutation(ctx context.Context, before *BugSnapshot, bugID string, occurredAt time.Time) error {
	if !s.Available() || !s.inTransaction {
		return fmt.Errorf("%w: bug mutation requires a transaction", ErrNotConfigured)
	}
	after, err := readBugSnapshot(ctx, s.db, bugID, s.now())
	if err != nil {
		return err
	}
	fields := bugChangedFields(before, after)
	if len(fields) == 0 {
		return nil
	}
	if occurredAt.IsZero() {
		occurredAt = after.UpdatedAt
		if occurredAt.IsZero() {
			occurredAt = s.now()
		}
	}
	suspended := after.Context.LastSuspendedAt
	if after.Context.Status == "suspended" && (before == nil || before.Context.Status != "suspended") {
		suspended = &occurredAt
		fields = append(fields, "lastSuspendedAt")
	}
	revision := after.Context.ProgressRevision
	if before != nil {
		revision++
	}
	if err := s.db.WithContext(ctx).Exec(`UPDATE bugs SET progress_revision=?,last_suspended_at=? WHERE id=?::uuid`, revision, suspended, bugID).Error; err != nil {
		return err
	}
	state := bugv1.StateUpdating
	cause := bugv1.CauseFieldChanged
	if before == nil {
		cause = bugv1.CauseCreated
	}
	if after.Context.DeletedAt != nil {
		cause = bugv1.CauseDeleted
	}
	if after.Context.Status == "closed" || after.Context.DeletedAt != nil {
		state = bugv1.StateRemoved
	}
	if err := s.db.WithContext(ctx).Exec(`UPDATE bug_progress_current SET calculation_state=?,action_required=FALSE,next_evaluation_at=NULL,abee_projection_status='CANCELLED',updated_at=NOW() WHERE bug_id=?::uuid`, state, bugID).Error; err != nil {
		return err
	}
	// Attempted intents need receipt reconciliation before they can be cancelled.
	if err := s.db.WithContext(ctx).Exec(`UPDATE bug_progress_abee_outbox SET state='CANCELLED',locked_by=NULL,locked_until=NULL,updated_at=NOW() WHERE bug_id=?::uuid AND attempts=0 AND state IN ('PENDING','RUNNING','FAILED_RETRYABLE')`, bugID).Error; err != nil {
		return err
	}
	oldIDs := []string{}
	if before != nil {
		oldIDs = before.Context.AssigneeUserIDs
	}
	event := bugv1.Event{EventID: uuid.NewString(), EventType: bugv1.EventTypeTriggered, SchemaVersion: bugv1.SchemaVersion,
		WorkspaceID: after.Context.WorkspaceID, BugID: bugID, WorkItemType: "bug", ProgressRevision: revision, ChangedFields: fields,
		OldAssigneeUserIDs: bugv1.CanonicalIDs(oldIDs), NewAssigneeUserIDs: after.Context.AssigneeUserIDs, OccurredAt: occurredAt, TriggerCause: cause}
	if err := event.Validate(); err != nil {
		return err
	}
	raw, _ := json.Marshal(event)
	// Durable before commit, even when Kafka is unavailable. No in-memory-only
	// dispatch and no network call on this business mutation path.
	return s.db.WithContext(ctx).Exec(`INSERT INTO bug_progress_trigger_outbox(id,bug_id,workspace_id,event_payload,traceparent)
		VALUES (?::uuid,?::uuid,?::uuid,?::jsonb,?)`, event.EventID, bugID, event.WorkspaceID, string(raw), traceparentFromContext(ctx)).Error
}
