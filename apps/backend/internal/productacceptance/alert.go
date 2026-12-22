package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"math"
	"sort"
	"strings"
	"time"
)

type AlertScope struct{ Environment, PolicyKey, PMOUserID, AlertRecipientUserKey string }
type AlertIssue struct {
	Kind              string `json:"kind"`
	ID                string `json:"id"`
	RunID             string `json:"runId,omitempty"`
	RequirementID     string `json:"requirementId,omitempty"`
	ExecutionPDID     string `json:"executionPdId,omitempty"`
	SelectionID       string `json:"selectionId,omitempty"`
	MissionID         string `json:"missionId,omitempty"`
	Published         bool   `json:"published"`
	Stage             string `json:"stage"`
	State             string `json:"state"`
	ReasonCode        string `json:"reasonCode"`
	Reason            string `json:"reason"`
	Role              string `json:"role,omitempty"`
	AssignmentVersion int64  `json:"assignmentVersion"`
	EntryPath         string `json:"entryPath"`
}

func (i AlertIssue) key() string { return i.Kind + ":" + i.ID }
func (i AlertIssue) status() string {
	// Retry timestamps and free-form provider/database diagnostics do not create
	// a fresh alarm. Their latest detail is still saved in the private state.
	raw, _ := json.Marshal([]any{i.Kind, i.ID, i.Stage, i.State, i.ReasonCode, i.Role, i.AssignmentVersion})
	return string(raw)
}

type AlertState struct {
	Environment string `gorm:"primaryKey"`
	PolicyKey   string `gorm:"primaryKey"`
	RecipientID string `gorm:"primaryKey"`
	Fingerprint string
	Version     int64
	Payload     json.RawMessage `gorm:"type:jsonb"`
	UpdatedAt   time.Time
}

type AlertRefreshResult struct{ Queued, Unrouted int }
type alertDelta struct {
	Changed  []AlertIssue `json:"changed"`
	Resolved []AlertIssue `json:"resolved"`
}

func validAlertScope(s AlertScope) error {
	if strings.TrimSpace(s.Environment) == "" || strings.TrimSpace(s.PolicyKey) == "" {
		return ErrInvalidInput
	}
	return nil
}
func (s *Store) alertRecipients(ctx context.Context, scope AlertScope) ([]string, map[string]bool, error) {
	if scope.AlertRecipientUserKey != "" {
		var recipients []string
		if err := s.db.WithContext(ctx).Raw(`SELECT id::text FROM users WHERE user_key=? AND deleted_at IS NULL AND upper(status)='ACTIVE' ORDER BY id`, scope.AlertRecipientUserKey).Scan(&recipients).Error; err != nil {
			return nil, nil, err
		}
		if len(recipients) != 1 {
			return nil, nil, fmt.Errorf("acceptance alert recipient %q must resolve to one active user, found %d", scope.AlertRecipientUserKey, len(recipients))
		}
		return recipients, map[string]bool{recipients[0]: true}, nil
	}
	admins := []string{}
	err := s.db.WithContext(ctx).Raw(`SELECT DISTINCT u.id::text FROM users u JOIN user_group_members ugm ON ugm.user_id=u.id AND ugm.deleted_at IS NULL JOIN role_assignments ra ON ra.user_group_id=ugm.user_group_id AND ra.deleted_at IS NULL AND ra.role_type='SYSTEM_ADMIN' WHERE u.deleted_at IS NULL AND upper(u.status)='ACTIVE' ORDER BY u.id::text`).Scan(&admins).Error
	if err != nil {
		return nil, nil, err
	}
	allowed := map[string]bool{}
	for _, id := range admins {
		allowed[id] = true
	}
	var pmos []string
	if err := s.db.WithContext(ctx).Raw(`SELECT DISTINCT rp.user_id ` + activePMOParticipants).Scan(&pmos).Error; err != nil {
		return nil, nil, err
	}
	for _, id := range pmos {
		allowed[id] = true
	}
	return admins, allowed, nil
}
func (s *Store) activeAlertIssues(ctx context.Context, scope AlertScope) ([]AlertIssue, error) {
	// Only actionable errors and PMO assignments enter the digest. Normally
	// queued, unpublished work is not itself an exception.
	query := `SELECT 'candidate' AS kind,c.requirement_id::text AS id,c.run_id::text AS run_id,c.requirement_id::text AS requirement_id,COALESCE(c.facts->>'executionPdId','') AS execution_pd_id,'' AS selection_id,'' AS mission_id,FALSE AS published,'eligibility' AS stage,c.facts->>'state' AS state,COALESCE(c.facts->>'reason','qualification_invalid') AS reason_code,COALESCE(c.facts->>'reason','') AS reason,'' AS role,0::bigint AS assignment_version FROM ` + latestBatchEvaluations("WHERE r.environment=? AND r.policy_key=?") + ` c WHERE c.facts->>'state'='quarantined' AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id=c.requirement_id AND cl.state='committed')

 UNION ALL SELECT 'selection',se.id::text,COALESCE(se.run_id::text,''),se.requirement_id::text,COALESCE(se.frozen_facts->>'executionPdId',''),se.id::text,COALESCE(m.id::text,''),m.id IS NOT NULL,CASE WHEN se.diagnostic IS NOT NULL THEN COALESCE(se.diagnostic->>'stage','generation') ELSE 'assignment' END,se.state,CASE WHEN se.diagnostic IS NOT NULL THEN 'generation_failed' ELSE COALESCE(se.assignment_reason,'manual_assignment') END,COALESCE(se.diagnostic->>'message',se.assignment_reason,''),se.role,se.override_version FROM product_acceptance_selections se LEFT JOIN product_acceptance_runs r ON r.id=se.run_id LEFT JOIN missions m ON m.id=se.mission_id AND m.deleted_at IS NULL LEFT JOIN mission_acceptance_records ar ON ar.mission_id=m.id WHERE se.mode<>'not_selected' AND NOT COALESCE(se.role='leader' AND se.assignment_reason IN ('leader_mapping_missing','leader_same_as_owner') AND se.state='selected' AND NOT se.reservation_active,FALSE) AND (se.run_id IS NULL OR (r.environment=? AND r.policy_key=?)) AND (m.id IS NULL OR m.status NOT IN ('canceled','completed')) AND (se.diagnostic IS NOT NULL OR (m.id IS NULL AND se.assignment_state='pending_pmo') OR ar.assignment_state='pending_pmo')
 UNION ALL SELECT 'delivery',d.id::text,COALESCE(se.run_id::text,''),ar.requirement_id::text,COALESCE(se.frozen_facts->>'executionPdId',''),se.id::text,m.id::text,TRUE,'notification',d.state,'notification_failed',COALESCE(d.last_error,''),ar.role,0::bigint FROM ` + taskDeliveryRows + ` d JOIN mission_acceptance_records ar ON ar.mission_id=d.mission_id JOIN missions m ON m.id=d.mission_id AND m.deleted_at IS NULL JOIN product_acceptance_selections se ON se.id=ar.selection_id LEFT JOIN product_acceptance_runs r ON r.id=se.run_id WHERE d.state='error' AND d.recipient_id=ar.reviewer_id AND m.status NOT IN ('canceled','completed') AND (se.run_id IS NULL OR (r.environment=? AND r.policy_key=?))`
	rows := []AlertIssue{}
	if err := s.db.WithContext(ctx).Raw(query, scope.Environment, scope.PolicyKey, scope.Environment, scope.PolicyKey, scope.Environment, scope.PolicyKey).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].EntryPath = "/project-space/tasks"
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].key() < rows[j].key() })
	return rows, nil
}
func (s *Store) alertVisible(ctx context.Context, recipient string, issue AlertIssue) (bool, error) {
	pmo := false
	var err error
	if issue.RequirementID != "" {
		pmo, err = s.IsRequirementPMO(ctx, recipient, issue.RequirementID)
		if err != nil {
			return false, err
		}
	}
	if !pmo {
		var admin bool
		err := s.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM users u JOIN user_group_members ugm ON ugm.user_id=u.id AND ugm.deleted_at IS NULL JOIN role_assignments ra ON ra.user_group_id=ugm.user_group_id AND ra.deleted_at IS NULL AND ra.role_type='SYSTEM_ADMIN' WHERE u.id::text=? AND u.deleted_at IS NULL AND upper(u.status)='ACTIVE')`, recipient).Scan(&admin).Error
		if err != nil || !admin {
			return false, err
		}
	}
	if issue.RequirementID == "" {
		return true, nil
	}
	if issue.Kind == "source_change" || issue.Kind == "identity_change" {
		var visible bool
		// A collection failure can precede the first candidate revision. Preserve
		// retained PD relations here as well as on the private management page.
		err := s.db.WithContext(ctx).Raw(`WITH target AS (SELECT ?::uuid AS requirement_id) SELECT `+reconciliationVisibility("target.requirement_id", "NULLIF(c.facts->>'executionPdId','')")+` FROM target LEFT JOIN `+latestBatchEvaluations("")+` c ON c.requirement_id=target.requirement_id`, issue.RequirementID, recipient, recipient, recipient, recipient).Scan(&visible).Error
		return visible, err
	}
	err = s.denyUnpublishedSelf(ctx, ManagementActor{UserID: recipient, CanManage: true}, issue.RequirementID, issue.ExecutionPDID, issue.Published)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}
func (s *Store) resolvedAlertVisible(ctx context.Context, recipient string, issue AlertIssue) (bool, error) {
	if issue.Kind == "candidate" {
		var row struct{ ExecutionPDID string }
		result := s.db.WithContext(ctx).Raw(`SELECT COALESCE(c.facts->>'executionPdId','') AS execution_pd_id FROM `+latestBatchEvaluations("")+` c WHERE requirement_id=?`, issue.RequirementID).Scan(&row)
		if result.Error != nil {
			return false, result.Error
		}
		if result.RowsAffected > 0 {
			issue.ExecutionPDID = row.ExecutionPDID
		}
		issue.Published = false
	} else if issue.SelectionID != "" {
		var row struct {
			MissionID, ExecutionPDID string
			Published                bool
		}
		err := s.db.WithContext(ctx).Raw(`SELECT COALESCE(m.id::text,'') AS mission_id,COALESCE(se.frozen_facts->>'executionPdId','') AS execution_pd_id,m.id IS NOT NULL AS published FROM product_acceptance_selections se LEFT JOIN missions m ON m.id=se.mission_id AND m.deleted_at IS NULL WHERE se.id=?`, issue.SelectionID).Scan(&row).Error
		if err != nil {
			return false, err
		}
		issue.MissionID = row.MissionID
		issue.Published = row.Published
		issue.ExecutionPDID = row.ExecutionPDID
	}
	return s.alertVisible(ctx, recipient, issue)
}
func (s *Store) routeAlertIssues(ctx context.Context, scope AlertScope, issues []AlertIssue) (map[string][]AlertIssue, map[string]bool, int, error) {
	admins, allowed, err := s.alertRecipients(ctx, scope)
	if err != nil {
		return nil, nil, 0, err
	}
	grouped := map[string][]AlertIssue{}
	if scope.AlertRecipientUserKey != "" {
		// This recipient receives only the generic operational notice. Nacos
		// notification routing does not grant private management/read access.
		for _, id := range admins {
			grouped[id] = append([]AlertIssue{}, issues...)
		}
		return grouped, allowed, 0, nil
	}
	unrouted := 0
	for _, issue := range issues {
		var pmos []string
		if issue.RequirementID != "" {
			pmos, err = s.RequirementPMOIDs(ctx, issue.RequirementID)
			if err != nil {
				return nil, nil, 0, err
			}
		}
		routed := false
		for _, id := range pmos {
			visible, err := s.alertVisible(ctx, id, issue)
			if err != nil {
				return nil, nil, 0, err
			}
			if visible {
				grouped[id] = append(grouped[id], issue)
				routed = true
			}
		}
		if !routed {
			for _, id := range admins {
				visible, err := s.alertVisible(ctx, id, issue)
				if err != nil {
					return nil, nil, 0, err
				}
				if visible {
					grouped[id] = append(grouped[id], issue)
					routed = true
					break
				}
			}
		}
		if !routed {
			unrouted++
		}
	}
	return grouped, allowed, unrouted, nil
}

// The caller has already checked current recipient eligibility via routing.
// Configured operators receive generic recovery notices without source details.
func (s *Store) resolvedDigestVisible(ctx context.Context, scope AlertScope, recipient string, issue AlertIssue) (bool, error) {
	if scope.AlertRecipientUserKey != "" {
		return true, nil
	}
	return s.resolvedAlertVisible(ctx, recipient, issue)
}
func (s *Store) RefreshAlerts(ctx context.Context, scope AlertScope) (AlertRefreshResult, error) {
	out := AlertRefreshResult{}
	if err := validAlertScope(scope); err != nil {
		return out, err
	}
	err := s.Transaction(ctx, func(tx *Store) error {
		if err := tx.db.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "product_acceptance/alerts/"+scope.Environment+"/"+scope.PolicyKey).Error; err != nil {
			return err
		}
		issues, err := tx.activeAlertIssues(ctx, scope)
		if err != nil {
			return err
		}
		grouped, allowed, unrouted, err := tx.routeAlertIssues(ctx, scope, issues)
		if err != nil {
			return err
		}
		out.Unrouted = unrouted
		current := map[string]AlertIssue{}
		for _, issue := range issues {
			current[issue.key()] = issue
		}
		states := []AlertState{}
		if err := tx.db.WithContext(ctx).Table(alertStateRows+" AS states").Where("environment=? AND policy_key=?", scope.Environment, scope.PolicyKey).Find(&states).Error; err != nil {
			return err
		}
		previous := map[string]AlertState{}
		for _, state := range states {
			previous[state.RecipientID] = state
			if _, ok := grouped[state.RecipientID]; !ok {
				grouped[state.RecipientID] = []AlertIssue{}
			}
		}
		recipients := []string{}
		for id := range grouped {
			recipients = append(recipients, id)
		}
		sort.Strings(recipients)
		for _, recipient := range recipients {
			next := grouped[recipient]
			if next == nil {
				next = []AlertIssue{}
			}
			old, existed := previous[recipient]
			status := []string{}
			for _, issue := range next {
				status = append(status, issue.status())
			}
			hash, err := fingerprint(status)
			if err != nil {
				return err
			}
			payload, err := json.Marshal(next)
			if err != nil {
				return err
			}
			privateDB := tx.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
			if existed && hash == old.Fingerprint {
				if string(payload) != string(old.Payload) {
					if err := privateDB.Exec(`UPDATE product_acceptance_action_receipts SET response=response || jsonb_build_object('payload',?::jsonb,'updated_at',?::timestamptz) WHERE receipt_scope='notification' AND response->>'kind'='alert_state' AND response->>'environment'=? AND response->>'policy_key'=? AND response->>'recipient_id'=?`, string(payload), tx.now().UTC(), scope.Environment, scope.PolicyKey, recipient).Error; err != nil {
						return err
					}
				}
				continue
			}
			if !existed && len(next) == 0 {
				continue
			}
			before := []AlertIssue{}
			if existed && json.Unmarshal(old.Payload, &before) != nil {
				return ErrInvalidState
			}
			oldItems := map[string]AlertIssue{}
			for _, issue := range before {
				oldItems[issue.key()] = issue
			}
			nextItems := map[string]bool{}
			delta := alertDelta{Changed: []AlertIssue{}, Resolved: []AlertIssue{}}
			for _, issue := range next {
				nextItems[issue.key()] = true
				if prior, ok := oldItems[issue.key()]; !ok || prior.status() != issue.status() {
					delta.Changed = append(delta.Changed, issue)
				}
			}
			if allowed[recipient] {
				for _, issue := range before {
					if !nextItems[issue.key()] {
						if _, active := current[issue.key()]; active {
							continue
						}
						visible, err := tx.resolvedDigestVisible(ctx, scope, recipient, issue)
						if err != nil {
							return err
						}
						if visible {
							delta.Resolved = append(delta.Resolved, issue)
						}
					}
				}
			}
			if old.Version == math.MaxInt64 {
				return ErrConflict
			}
			state := AlertState{Environment: scope.Environment, PolicyKey: scope.PolicyKey, RecipientID: recipient, Version: old.Version + 1, Fingerprint: hash, Payload: payload, UpdatedAt: tx.now().UTC()}
			if err := tx.saveAlertState(ctx, state); err != nil {
				return err
			}

			if !allowed[recipient] {
				if err := tx.skipAlertNotifications(ctx, scope, recipient); err != nil {
					return err
				}
				continue
			}
			if len(delta.Changed) == 0 && len(delta.Resolved) == 0 {
				continue
			}
			raw, err := json.Marshal(delta)
			if err != nil {
				return err
			}
			if err := tx.skipAlertNotifications(ctx, scope, recipient); err != nil {
				return err
			}
			delivery := AlertDelivery{ID: uuid.NewString(), Environment: scope.Environment, PolicyKey: scope.PolicyKey, RecipientID: recipient, Version: state.Version, Payload: raw, State: "pending", NextAttemptAt: tx.now().UTC()}
			if err := tx.enqueueNotification(ctx, delivery.ID, "alert", map[string]any{"environment": delivery.Environment, "policy_key": delivery.PolicyKey, "recipient_id": delivery.RecipientID, "version": delivery.Version, "payload": delivery.Payload}, tx.now().UTC()); err != nil {
				return err
			}
			out.Queued++
		}
		return nil
	})
	return out, err
}

type AlertDelivery struct {
	ID                                  string `gorm:"primaryKey"`
	Environment, PolicyKey, RecipientID string
	Version                             int64
	Payload                             json.RawMessage `gorm:"type:jsonb"`
	State                               string
	AttemptCount                        int
	NextAttemptAt                       time.Time
	LeaseOwner                          *string
	LeaseToken                          int64
	LeaseUntil                          *time.Time
	MessageID                           *string
}

// Notices contain only operational codes, not source IDs or raw diagnostics.
type AlertNotice struct {
	ID, RecipientID        string
	Environment            string
	ScheduledAt            time.Time
	HasActive, HasResolved bool
	Details                []AlertNoticeDetail
}

type AlertNoticeDetail struct {
	Stage, ReasonCode string
	Resolved          bool
}

// Error text is safe for operational logs; the wrapped cause remains available
// to callers without printing source payloads or provider diagnostics.
type AlertProcessError struct {
	DeliveryID, Stage string
	Err               error
}

func (e *AlertProcessError) Error() string {
	return "acceptance alert delivery " + e.DeliveryID + " failed at " + e.Stage
}
func (e *AlertProcessError) Unwrap() error { return e.Err }

type AlertSender interface {
	Send(context.Context, AlertNotice) (string, error)
}

func (s *Store) ClaimAlertDelivery(ctx context.Context, scope AlertScope, owner string, ttl time.Duration) (*AlertDelivery, error) {
	if validAlertScope(scope) != nil || strings.TrimSpace(owner) == "" || ttl < time.Millisecond {
		return nil, ErrInvalidInput
	}
	var row AlertDelivery
	result := s.claimNotification(ctx, "alert", scope, owner, ttl, &row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}
func (s *Store) FinishAlertDelivery(ctx context.Context, d AlertDelivery, state, message, diagnostic string) error {
	if d.LeaseOwner == nil || (state != "sent" && state != "error" && state != "skipped") || (state == "sent" && strings.TrimSpace(message) == "") {
		return ErrInvalidInput
	}
	return s.finishNotification(ctx, "alert", d.ID, *d.LeaseOwner, d.LeaseToken, d.AttemptCount, state, message, diagnostic)
}
func (s *Store) ProcessAlertDelivery(ctx context.Context, owner string, current func() (AlertScope, error), sender AlertSender) (bool, error) {
	if s.inTx {
		return false, ErrInvalidState
	}
	if current == nil || sender == nil {
		return false, ErrInvalidInput
	}
	scope, err := current()
	if err != nil {
		return false, err
	}
	delivery, err := s.ClaimAlertDelivery(ctx, scope, owner, 2*time.Minute)
	if err != nil || delivery == nil {
		return false, err
	}
	d := *delivery
	stage := "configuration"
	fail := func(err error) (bool, error) {
		return true, &AlertProcessError{DeliveryID: d.ID, Stage: stage, Err: errors.Join(err, s.FinishAlertDelivery(ctx, d, "error", "", stage))}
	}
	fresh, err := current()
	if err != nil {
		return fail(err)
	}
	if fresh.Environment != scope.Environment || fresh.PolicyKey != scope.PolicyKey {
		return true, s.FinishAlertDelivery(ctx, d, "skipped", "", "scope changed")
	}
	stage = "source"
	issues, err := s.activeAlertIssues(ctx, fresh)
	if err != nil {
		return fail(err)
	}
	stage = "authorization"
	grouped, allowed, _, err := s.routeAlertIssues(ctx, fresh, issues)
	if err != nil {
		return fail(err)
	}
	if !allowed[d.RecipientID] {
		return true, s.FinishAlertDelivery(ctx, d, "skipped", "", "recipient authorization changed")
	}
	stage = "supersession"
	var newer int64
	if err := s.db.WithContext(ctx).Table(alertDeliveryRows+" AS alert_delivery").Where("environment=? AND policy_key=? AND recipient_id=? AND version>? AND state IN ('pending','sending','sent')", d.Environment, d.PolicyKey, d.RecipientID, d.Version).Count(&newer).Error; err != nil {
		return fail(err)
	}
	if newer > 0 {
		return true, s.FinishAlertDelivery(ctx, d, "skipped", "", "newer digest exists")
	}
	stage = "payload"
	var delta alertDelta
	if json.Unmarshal(d.Payload, &delta) != nil || delta.Changed == nil || delta.Resolved == nil || (len(delta.Changed) == 0 && len(delta.Resolved) == 0) {
		return fail(ErrInvalidState)
	}
	active := map[string]AlertIssue{}
	for _, issue := range grouped[d.RecipientID] {
		active[issue.key()] = issue
	}
	all := map[string]bool{}
	for _, issue := range issues {
		all[issue.key()] = true
	}
	notice := AlertNotice{ID: d.ID, RecipientID: d.RecipientID, Environment: fresh.Environment}
	for _, issue := range delta.Changed {
		if live, ok := active[issue.key()]; ok && live.status() == issue.status() {
			notice.HasActive = true
			appendAlertNoticeDetail(&notice, live, false)
		}
	}
	stage = "visibility"
	for _, issue := range delta.Resolved {
		if !all[issue.key()] {
			visible, err := s.resolvedDigestVisible(ctx, fresh, d.RecipientID, issue)
			if err != nil {
				return fail(err)
			}
			if visible {
				notice.HasResolved = true
				appendAlertNoticeDetail(&notice, issue, true)
			}
		}
	}
	if !notice.HasActive && !notice.HasResolved {
		return true, s.FinishAlertDelivery(ctx, d, "skipped", "", "digest resolved, reassigned or no longer visible")
	}
	stage = "send"
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	message, sendErr := sender.Send(sendCtx, notice)
	cancel()
	if sendErr == nil && strings.TrimSpace(message) == "" {
		sendErr = errors.New("alert provider returned no message identity")
	}
	if sendErr != nil {
		return fail(sendErr)
	}
	return true, s.FinishAlertDelivery(ctx, d, "sent", message, "")
}
