package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func testAlertAggregation(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	pmo, admin, pd, group, req := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE'),(?,'ACTIVE')`, []any{pmo, admin, pd}},
		{`INSERT INTO role_assignments(user_group_id,role_type) VALUES (?,'SYSTEM_ADMIN')`, []any{group}},
		{`INSERT INTO user_group_members(user_group_id,user_id) VALUES (?,?)`, []any{group, admin}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	seed := func(revision int, execution, reason string) {
		if revision > 1 {
			if err := db.Exec(`UPDATE product_acceptance_candidate_revisions SET valid_until=clock_timestamp() WHERE requirement_id=? AND valid_until IS NULL`, req).Error; err != nil {
				t.Fatal(err)
			}
		}
		facts, _ := json.Marshal(map[string]any{"requirementId": req, "requirementNo": "REQ-ALERT", "title": "private source", "spaceId": uuid.NewString(), "executionPdId": execution})
		if err := db.Exec(`INSERT INTO product_acceptance_candidate_revisions(requirement_id,revision,facts,valid_from) VALUES (?,?,?::jsonb,clock_timestamp())`, req, revision, string(facts)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO product_acceptance_candidates(requirement_id,revision,state,execution_pd_id,isolation_reason) VALUES (?,?,'quarantined',?,?) ON CONFLICT(requirement_id) DO UPDATE SET revision=excluded.revision,state=excluded.state,execution_pd_id=excluded.execution_pd_id,isolation_reason=excluded.isolation_reason`, req, revision, execution, reason).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO requirements(id,title,requirement_no) VALUES (?,'alert source','REQ-ALERT')`, req).Error; err != nil {
		t.Fatal(err)
	}
	var originalUpdated time.Time
	var originalEvents, originalMissions int64
	if err := db.Table("requirements").Select("updated_at").Where("id=?", req).Scan(&originalUpdated).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("acceptance_test_events").Count(&originalEvents).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("missions").Count(&originalMissions).Error; err != nil {
		t.Fatal(err)
	}
	seed(1, pd, "report_evidence_missing")
	scope := AlertScope{Environment: "alert-" + uuid.NewString(), PolicyKey: "weekly-v1", PMOUserID: pmo}
	first, err := store.RefreshAlerts(ctx, scope)
	if err != nil || first.Queued < 1 {
		t.Fatalf("first alert %+v %v", first, err)
	}
	var state AlertState
	if err := db.Where("environment=? AND policy_key=? AND recipient_id=?", scope.Environment, scope.PolicyKey, pmo).Take(&state).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(state.Payload), req) {
		t.Fatal("private alert omitted its source")
	}
	version := state.Version
	again, err := store.RefreshAlerts(ctx, scope)
	if err != nil || again.Queued != 0 {
		t.Fatalf("duplicate error notified %+v %v", again, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_candidates SET updated_at=clock_timestamp() WHERE requirement_id=?`, req).Error; err != nil {
		t.Fatal(err)
	}
	again, err = store.RefreshAlerts(ctx, scope)
	if err != nil || again.Queued != 0 {
		t.Fatalf("retry timestamp notified %+v %v", again, err)
	}
	var same AlertState
	if err := db.Where("environment=? AND recipient_id=?", scope.Environment, pmo).Take(&same).Error; err != nil || same.Version != version {
		t.Fatalf("unchanged version %+v %v", same, err)
	}
	seed(2, pd, "business_missing")
	changed, err := store.RefreshAlerts(ctx, scope)
	if err != nil || changed.Queued != 1 {
		t.Fatalf("meaningful change %+v %v", changed, err)
	}
	var before int64
	if err := db.Table("product_acceptance_alert_deliveries").Where("environment=? AND recipient_id=?", scope.Environment, pmo).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	// The PMO becoming execution PD is a visibility loss, never a public or
	// private "resolved" update to that same person; route to a real admin.
	seed(3, pmo, "business_missing")
	hidden, err := store.RefreshAlerts(ctx, scope)
	if err != nil || hidden.Queued != 1 {
		t.Fatalf("admin handoff %+v %v", hidden, err)
	}
	var after int64
	if err := db.Table("product_acceptance_alert_deliveries").Where("environment=? AND recipient_id=?", scope.Environment, pmo).Count(&after).Error; err != nil || after != before {
		t.Fatalf("self-blind transition notified PMO: %d %d %v", before, after, err)
	}
	state = AlertState{}
	if err := db.Where("environment=? AND recipient_id=?", scope.Environment, pmo).Take(&state).Error; err != nil || strings.Contains(string(state.Payload), req) {
		t.Fatalf("self source retained in payload %s %v", state.Payload, err)
	}
	var delegated AlertState
	if err := db.Where("environment=? AND recipient_id=?", scope.Environment, admin).Take(&delegated).Error; err != nil || !strings.Contains(string(delegated.Payload), req) {
		t.Fatalf("no authorized fallback %s %v", delegated.Payload, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_candidates SET state='eligible',isolation_reason=NULL WHERE requirement_id=?`, req).Error; err != nil {
		t.Fatal(err)
	}
	repaired, err := store.RefreshAlerts(ctx, scope)
	if err != nil || repaired.Queued != 1 {
		t.Fatalf("real repair %+v %v", repaired, err)
	}
	// A real current system role is required, not a display name or legacy role.
	if err := db.Exec(`UPDATE role_assignments SET deleted_at=clock_timestamp() WHERE user_group_id=?`, group).Error; err != nil {
		t.Fatal(err)
	}
	seed(4, pmo, "report_evidence_missing")
	unrouted, err := store.RefreshAlerts(ctx, scope)
	if err != nil || unrouted.Unrouted < 1 {
		t.Fatalf("hidden work not retained for authorized repair %+v %v", unrouted, err)
	}
	var deliveryCount int64
	if err := db.Table("product_acceptance_alert_deliveries").Where("environment=?", scope.Environment).Count(&deliveryCount).Error; err != nil {
		t.Fatal(err)
	}
	injected := errors.New("rollback dependency fault")
	if err := db.Transaction(func(check *gorm.DB) error {
		if err := check.Exec(`ALTER TABLE role_assignments RENAME TO alert_test_unavailable_roles`).Error; err != nil {
			return err
		}
		if _, err := NewStore(check).RefreshAlerts(ctx, scope); err == nil {
			t.Fatal("missing authorization source became an empty result")
		}
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("dependency rollback: %v", err)
	}
	var preserved int64
	if err := db.Table("product_acceptance_alert_deliveries").Where("environment=?", scope.Environment).Count(&preserved).Error; err != nil || preserved != deliveryCount {
		t.Fatalf("failed scan changed durable alerts: %d %v", preserved, err)
	}
	var updated time.Time
	var events, missions int64
	if err := db.Table("requirements").Select("updated_at").Where("id=?", req).Scan(&updated).Error; err != nil || !updated.Equal(originalUpdated) {
		t.Fatalf("alert touched public requirement: %v", err)
	}
	if err := db.Table("acceptance_test_events").Count(&events).Error; err != nil || events != originalEvents {
		t.Fatalf("alert added activity: %d %v", events, err)
	}
	if err := db.Table("missions").Count(&missions).Error; err != nil || missions != originalMissions {
		t.Fatalf("alert created public task: %d %v", missions, err)
	}

}

type testAlertSender func(context.Context, AlertNotice) (string, error)

func (f testAlertSender) Send(ctx context.Context, n AlertNotice) (string, error) { return f(ctx, n) }

func testAlertDelivery(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	pmo := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, pmo).Error; err != nil {
		t.Fatal(err)
	}
	scope := AlertScope{Environment: "alert-send-" + uuid.NewString(), PolicyKey: "weekly-v1", PMOUserID: pmo}
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	if _, _, err := store.RecordMissedSchedule(ctx, MissedScheduleInput{Environment: scope.Environment, PolicyKey: scope.PolicyKey, ScheduledAt: at, DetectedAt: at.Add(time.Minute), ReasonCode: "timer_late"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshAlerts(ctx, scope); err != nil {
		t.Fatal(err)
	}
	current := func() (AlertScope, error) { return scope, nil }
	sent := map[string]string{}
	calls := 0
	sender := testAlertSender(func(ctx context.Context, n AlertNotice) (string, error) {
		calls++
		var state string
		if err := db.Table("product_acceptance_alert_deliveries").Select("state").Where("id=?", n.ID).Scan(&state).Error; err != nil || state != "sending" {
			t.Fatalf("send not outside committed claim %s %v", state, err)
		}
		if msg := sent[n.ID]; msg != "" {
			return msg, nil
		}
		sent[n.ID] = "alert-message"
		return "", errors.New("response lost after acceptance")
	})
	called := false
	if err := store.Transaction(ctx, func(tx *Store) error {
		_, err := tx.ProcessAlertDelivery(ctx, "tx", current, testAlertSender(func(context.Context, AlertNotice) (string, error) { called = true; return "bad", nil }))
		return err
	}); !errors.Is(err, ErrInvalidState) || called {
		t.Fatalf("network transaction guard %v", err)
	}
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || err == nil {
		t.Fatalf("lost response hidden %v %v", handled, err)
	}
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); handled || err != nil {
		t.Fatalf("backoff ignored %v %v", handled, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_alert_deliveries SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE environment=? AND state='error'`, scope.Environment).Error; err != nil {
		t.Fatal(err)
	}
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || err != nil {
		t.Fatalf("retry failed %v %v", handled, err)
	}
	if calls != 2 || len(sent) != 1 {
		t.Fatalf("provider UUID changed calls=%d messages=%d", calls, len(sent))
	}
	// A change of the designated PMO revokes unsent events before network I/O.
	var missed MissedSchedule
	if err := db.Where("environment=?", scope.Environment).Take(&missed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveMissedSchedule(ctx, ManagementActor{UserID: pmo, CanManage: true}, ResolveMissedScheduleInput{ID: missed.ID, Environment: scope.Environment, PolicyKey: scope.PolicyKey, Reason: "manual handling", IdempotencyKey: "alert-repair", ExpectedVersion: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshAlerts(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope.PMOUserID = uuid.NewString()
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || err != nil || calls != 2 {
		t.Fatalf("revoked recipient sent %v %v calls=%d", handled, err, calls)
	}
	scope.PMOUserID = pmo
	own := uuid.NewString()
	if err := db.Exec(`INSERT INTO product_acceptance_candidates(requirement_id,revision,state,execution_pd_id,isolation_reason) VALUES (?,1,'quarantined',?,'business_missing')`, own, pmo).Error; err != nil {
		t.Fatal(err)
	}
	privateIssue := AlertIssue{Kind: "candidate", ID: own, RequirementID: own, ExecutionPDID: pmo, Stage: "eligibility", State: "quarantined", ReasonCode: "business_missing", Reason: "business_missing", EntryPath: "/project-space/tasks"}
	enqueue := func(version int64, payload []byte) string {
		id := uuid.NewString()
		if err := db.Exec(`INSERT INTO product_acceptance_alert_deliveries(id,environment,policy_key,recipient_id,version,payload) VALUES (?,?,?,?,?,?::jsonb)`, id, scope.Environment, scope.PolicyKey, pmo, version, string(payload)).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	activeRaw, _ := json.Marshal(alertDelta{Changed: []AlertIssue{privateIssue}, Resolved: []AlertIssue{}})
	enqueue(100, activeRaw)
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || err != nil || calls != 2 {
		t.Fatalf("late self-review alert leaked %v %v calls=%d", handled, err, calls)
	}
	if err := db.Exec(`UPDATE product_acceptance_candidates SET state='eligible',isolation_reason=NULL WHERE requirement_id=?`, own).Error; err != nil {
		t.Fatal(err)
	}
	resolvedRaw, _ := json.Marshal(alertDelta{Changed: []AlertIssue{}, Resolved: []AlertIssue{privateIssue}})
	enqueue(101, resolvedRaw)
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || err != nil || calls != 2 {
		t.Fatalf("hidden resolution leaked %v %v calls=%d", handled, err, calls)
	}
	corrupt := enqueue(102, []byte(`{}`))
	if handled, err := store.ProcessAlertDelivery(ctx, "sender", current, sender); !handled || !errors.Is(err, ErrInvalidState) || calls != 2 {
		t.Fatalf("corrupt alert silently discarded %v %v calls=%d", handled, err, calls)
	}
	var corruptState string
	if err := db.Table("product_acceptance_alert_deliveries").Select("state").Where("id=?", corrupt).Scan(&corruptState).Error; err != nil || corruptState != "error" {
		t.Fatalf("corrupt event not retained: %s %v", corruptState, err)
	}
	leaseID := enqueue(103, activeRaw)
	a, err := store.ClaimAlertDelivery(ctx, scope, "lease-a", time.Minute)
	if err != nil || a == nil || a.ID != leaseID {
		t.Fatalf("claim %+v %v", a, err)
	}
	if other, err := store.ClaimAlertDelivery(ctx, scope, "lease-b", time.Minute); err != nil || other != nil {
		t.Fatalf("double claim %+v %v", other, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_alert_deliveries SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, leaseID).Error; err != nil {
		t.Fatal(err)
	}
	b, err := store.ClaimAlertDelivery(ctx, scope, "lease-b", time.Minute)
	if err != nil || b == nil || b.LeaseToken <= a.LeaseToken {
		t.Fatalf("takeover %+v %v", b, err)
	}
	if err := store.FinishAlertDelivery(ctx, *a, "sent", "stale-message", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale ack accepted: %v", err)
	}
	if err := store.FinishAlertDelivery(ctx, *b, "sent", "lease-message", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_alert_deliveries SET payload='{}' WHERE id=?`, leaseID).Error; err == nil {
		t.Fatal("committed alert payload was mutable")
	}

}

func testAlertSources(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	pmo, pd := uuid.NewString(), uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, pmo, pd).Error; err != nil {
		t.Fatal(err)
	}
	scope := AlertScope{Environment: "alert-source-" + uuid.NewString(), PolicyKey: "weekly-v1", PMOUserID: pmo}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: scope.Environment, PolicyKey: scope.PolicyKey, InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: []byte(`{}`), Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	req, selection := uuid.NewString(), uuid.NewString()
	facts, _ := json.Marshal(FrozenFacts{RequirementID: req, ExecutionPDID: pd})
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO product_acceptance_claims(requirement_id,source,run_id) VALUES (?,'automatic',?)`, []any{req, run.ID}},
		{`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,state,diagnostic) VALUES (?,?,?,1,'owner','random',?::jsonb,'{}','error','{"stage":"generation","message":"connection failed"}')`, []any{selection, run.ID, req, string(facts)}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.RefreshAlerts(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_selections SET diagnostic='{"stage":"generation","message":"connection failed retry #20"}',updated_at=clock_timestamp() WHERE id=?`, selection).Error; err != nil {
		t.Fatal(err)
	}
	same, err := store.RefreshAlerts(ctx, scope)
	if err != nil || same.Queued != 0 {
		t.Fatalf("free-form retry detail generated new notification %+v %v", same, err)
	}
	var state AlertState
	if err := db.Where("environment=? AND recipient_id=?", scope.Environment, pmo).Take(&state).Error; err != nil || !strings.Contains(string(state.Payload), "retry #20") || !strings.Contains(string(state.Payload), run.ID) {
		t.Fatalf("latest private context missing %s %v", state.Payload, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_selections SET state='assigned',assignment_state='assigned',diagnostic=NULL WHERE id=?`, selection).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := store.activeAlertIssues(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == selection {
			t.Fatal("normally queued work was treated as an anomaly")
		}
	}
	// Use an actually published prepared role to verify current-recipient and
	// canceled-task filtering of task-notification failures.
	var published struct{ MissionID, ReviewerID, Environment, PolicyKey, Status string }
	if err := db.Raw(`SELECT ar.mission_id,ar.reviewer_id,r.environment,r.policy_key,m.status FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id JOIN product_acceptance_selections se ON se.id=ar.selection_id JOIN product_acceptance_runs r ON r.id=se.run_id WHERE m.title LIKE '%REQ-PREPARED%' AND ar.role='owner' LIMIT 1`).Scan(&published).Error; err != nil || published.MissionID == "" {
		t.Fatalf("prepared fixture %+v %v", published, err)
	}
	delivery := uuid.NewString()
	if err := db.Exec(`INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,state,last_error) VALUES (?,?,?,?,'{}','error','provider unavailable')`, delivery, published.MissionID, published.ReviewerID, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	publishedScope := AlertScope{Environment: published.Environment, PolicyKey: published.PolicyKey, PMOUserID: pmo}
	contains := func() bool {
		items, err := store.activeAlertIssues(ctx, publishedScope)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.ID == delivery {
				return true
			}
		}
		return false
	}
	if !contains() {
		t.Fatal("current failed notification missing")
	}
	defer func() {
		if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, published.ReviewerID, published.MissionID).Error; err != nil {
			t.Error(err)
		}
	}()
	defer func() {
		if err := db.Exec(`UPDATE missions SET status=? WHERE id=?`, published.Status, published.MissionID).Error; err != nil {
			t.Error(err)
		}
	}()
	if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, pmo, published.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	if contains() {
		t.Fatal("superseded assignee's notification failure still alerts")
	}
	if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, published.ReviewerID, published.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE missions SET status='canceled' WHERE id=?`, published.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	if contains() {
		t.Fatal("canceled task notification failure still alerts")
	}
}
