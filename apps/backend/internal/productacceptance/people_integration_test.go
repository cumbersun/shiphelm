package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"reflect"
	"testing"
	"time"
)

func testReviewerResolutionAndReservations(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	root, child, other, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{{`INSERT INTO business(id) VALUES (?)`, []any{root}}, {`INSERT INTO business(id,parent_id) VALUES (?,?)`, []any{child, root}}, {`INSERT INTO business(id) VALUES (?)`, []any{other}}} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, business := range []string{root, child, other} {
		seedCreationScope(t, db, space, business)
	}
	pd, leader, pmo, ownerA, ownerB := uuid.NewString(), uuid.NewString(), uuid.NewString(), "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	var pdRole string
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' LIMIT 1`).Scan(&pdRole).Error; err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ id, key string }{{pd, "execution"}, {leader, "leader-key"}, {pmo, "pmo-key"}, {ownerA, "owner-a"}, {ownerB, "owner-b"}} {
		if err := db.Exec(`INSERT INTO users(id,status,user_key,username) VALUES (?,'ACTIVE',?,?)`, u.id, u.key, u.key).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, u.id).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{ownerA, ownerB, pd} {
		if err := db.Exec(`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, uuid.NewString(), u, pdRole).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, u, child, space).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, u, child).Error; err != nil {
			t.Fatal(err)
		}
	}
	roster, err := store.ResolveRoster(ctx, map[string][]string{"leader-key": {root}}, pmo, []string{child})
	if err != nil {
		t.Fatal(err)
	}
	if roster.Leaders[child] != leader || len(roster.Owners[child]) != 3 || roster.PMOUserID != pmo {
		t.Fatalf("roster %+v", roster)
	}
	if len(roster.BusinessPaths[child]) != 2 || roster.BusinessPaths[child][0] != child || roster.BusinessPaths[child][1] != root || len(roster.OwnerIdentities[child]) != 3 || roster.OwnerIdentities[child][0].RoleBindingID == "" {
		t.Fatalf("personnel evidence missing %+v", roster)
	}
	// Parent Owners do not join a child line that already has Owner configuration.
	if err := db.Exec(`DELETE FROM resource_pool_business_owners WHERE user_id=?`, ownerB).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, ownerB, root).Error; err != nil {
		t.Fatal(err)
	}
	exact, err := store.ResolveRoster(ctx, map[string][]string{"leader-key": {root}}, pmo, []string{child})
	if err != nil || len(exact.Owners[child]) != 2 {
		t.Fatalf("inherited parent Owner %+v %v", exact, err)
	}
	if err := db.Exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, ownerB, child).Error; err != nil {
		t.Fatal(err)
	}
	// Latest effective active role wins; a historical PD role is insufficient.
	dev := uuid.NewString()
	if err := db.Exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'DEV','ACTIVE')`, dev).Error; err != nil {
		t.Fatal(err)
	}
	roleOverride := uuid.NewString()
	if err := db.Exec(`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now()+interval '1 hour')`, roleOverride, ownerB, dev).Error; err != nil {
		t.Fatal(err)
	}
	exact, err = store.ResolveRoster(ctx, map[string][]string{"leader-key": {root}}, pmo, []string{child})
	if err != nil || len(exact.Owners[child]) != 2 {
		t.Fatalf("historical PD accepted %+v %v", exact, err)
	}
	if err := db.Exec(`UPDATE user_roles SET deleted_at=now() WHERE id=?`, roleOverride).Error; err != nil {
		t.Fatal(err)
	}
	selections := []string{}
	for i := 0; i < 4; i++ {
		req, selection := uuid.NewString(), uuid.NewString()
		selections = append(selections, selection)
		f := FrozenFacts{RequirementID: req, RequirementNo: "REQ-ALLOC", Title: "allocation", SpaceID: space, BusinessID: child, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}
		body, _ := json.Marshal(f)
		if err := db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, req).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual',?::jsonb,'{}')`, selection, req, string(body)).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.AssignSelection(ctx, selections[0], roster, "", 0, time.Now().UTC())
	if err != nil || first.ReviewerID != ownerA {
		t.Fatalf("first assignment %+v %v", first, err)
	}
	// An outbox failure rolls back the actual Owner task, but preserves the
	// prior allocation and its load reservation for the next decision.
	var lockedBefore struct {
		ReviewerID         string
		AssignedAt         time.Time
		AssignmentSnapshot json.RawMessage
		ReservationActive  bool
	}
	if err := db.Table("product_acceptance_selections").Where("id=?", selections[0]).Take(&lockedBefore).Error; err != nil {
		t.Fatal(err)
	}
	var missionsBefore int64
	if err := db.Table("missions").Count(&missionsBefore).Error; err != nil {
		t.Fatal(err)
	}
	creation := CreateReviewInput{SelectionID: selections[0], RequirementURL: "https://codrive.test/requirements/allocated-owner", CreatedAt: time.Now().UTC()}
	outboxUnavailable := fmt.Errorf("owner creation outbox unavailable")
	if _, err := store.CreateReview(ctx, creation, func(*gorm.DB, Event) error { return outboxUnavailable }); !errors.Is(err, outboxUnavailable) {
		t.Fatal("creation did not expose dependency error", err)
	}
	var lockedAfter struct {
		ReviewerID         string
		AssignedAt         time.Time
		AssignmentSnapshot json.RawMessage
		ReservationActive  bool
	}
	if err := db.Table("product_acceptance_selections").Where("id=?", selections[0]).Take(&lockedAfter).Error; err != nil {
		t.Fatal(err)
	}
	var missionsAfter int64
	if err := db.Table("missions").Count(&missionsAfter).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(lockedBefore, lockedAfter) || !lockedAfter.ReservationActive || missionsBefore != missionsAfter {
		t.Fatal("failed creation changed reservation or leaked Mission", lockedBefore, lockedAfter, missionsBefore, missionsAfter)
	}
	second, err := store.AssignSelection(ctx, selections[1], roster, "", 0, time.Now().UTC())
	if err != nil || second.ReviewerID != ownerB {
		t.Fatalf("reservation not counted %+v %v", second, err)
	}
	retry, err := store.AssignSelection(ctx, selections[0], ReviewerRoster{}, "", 0, time.Now().UTC())
	if err != nil || retry != first {
		t.Fatalf("locked assignment reselected %+v %v", retry, err)
	}

	// Keep the recovered task local to this assertion so later delivery
	// fixtures retain their independently seeded global queue counts.
	recoveryTx := db.Begin()
	if recoveryTx.Error != nil {
		t.Fatal(recoveryTx.Error)
	}
	defer recoveryTx.Rollback()
	recoveryStore := NewStore(recoveryTx)
	createdEvents := 0
	writer := func(tx *gorm.DB, event Event) error {
		createdEvents++
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
	}
	created, err := recoveryStore.CreateReview(ctx, creation, writer)
	if err != nil {
		t.Fatal("Owner creation recovery", err)
	}
	repeated, err := recoveryStore.CreateReview(ctx, creation, writer)
	if err != nil || repeated.ID != created.ID || createdEvents != 1 {
		t.Fatal("Owner creation recovery duplicated", repeated, err, createdEvents)
	}
	var published struct {
		ReviewerID         string
		ReservationActive  bool
		MissionID          *string
		AssignmentSnapshot json.RawMessage
		AssignedAt         time.Time
	}
	if err := recoveryTx.Table("product_acceptance_selections").Where("id=?", selections[0]).Take(&published).Error; err != nil {
		t.Fatal(err)
	}
	if published.ReviewerID != lockedBefore.ReviewerID || published.ReservationActive || published.MissionID == nil || *published.MissionID != created.ID || !published.AssignedAt.Equal(lockedBefore.AssignedAt) || string(published.AssignmentSnapshot) != string(lockedBefore.AssignmentSnapshot) {
		t.Fatal("recovery changed frozen allocation", published)
	}

	if err := recoveryTx.Rollback().Error; err != nil {
		t.Fatal(err)
	}

	type assignmentAttempt struct {
		decision Assignment
		err      error
	}
	attempts := make(chan assignmentAttempt, 2)
	for _, id := range selections[2:] {
		go func(id string) {
			decision, err := store.AssignSelection(ctx, id, roster, "", 0, time.Now().UTC())
			attempts <- assignmentAttempt{decision, err}
		}(id)
	}
	counts := map[string]int{}
	for i := 0; i < 2; i++ {
		attempt := <-attempts
		if attempt.err != nil {
			t.Fatal(attempt.err)
		}
		counts[attempt.decision.ReviewerID]++
	}
	if counts[ownerA] != 1 || counts[ownerB] != 1 {
		t.Fatalf("concurrent allocation read stale loads %+v", counts)
	}
	testFrozenRunRoster(t, db, store, root, child, pd, leader, pmo, space)
	testPreparedRunPipeline(t, db, store, root, child, pd, pmo, space)
	invalid, err := store.ResolveRoster(ctx, map[string][]string{"missing-key": {root}}, pmo, []string{child, other})
	if err != nil || invalid.Errors[child] == "" || invalid.Leaders[child] != "" {
		t.Fatalf("missing leader silently ignored %+v %v", invalid, err)
	}
	if err := db.Exec(`UPDATE business SET parent_id=? WHERE id=?`, child, root).Error; err != nil {
		t.Fatal(err)
	}
	invalid, err = store.ResolveRoster(ctx, map[string][]string{"leader-key": {root}}, pmo, []string{child})
	if err != nil || invalid.Errors[child] == "" {
		t.Fatalf("cyclic root silently accepted %+v %v", invalid, err)
	}
}

func testFrozenRunRoster(t *testing.T, db *gorm.DB, store *Store, root, business, pd, leader, pmo, space string) {
	ctx := context.Background()
	raw, _ := json.Marshal(map[string]any{"LeaderBusinesses": map[string][]string{"leader-key": {root}}, "PMOUserID": pmo})
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "roster-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: raw, Seed: 123})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "roster-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	req, sel := uuid.NewString(), uuid.NewString()
	facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-RECOVER", Title: "recover", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}
	seedCreationScope(t, db, facts.SpaceID, facts.BusinessID)
	body, _ := json.Marshal(facts)
	if err := db.Exec(`INSERT INTO product_acceptance_run_candidates(run_id,requirement_id,revision,facts,qualification_hash) VALUES (?,?,1,?::jsonb,'fixture')`, run.ID, req, string(body)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_runs SET candidate_snapshot_complete=true WHERE id=?`, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	roster, err := store.SnapshotRunRoster(ctx, run.ID, "roster-worker", lease.FencingToken)
	if err != nil || roster.Leaders[business] != leader {
		t.Fatalf("snapshot %+v %v", roster, err)
	}
	if err := db.Exec(`UPDATE users SET user_key='changed-after-batch' WHERE id=?`, leader).Error; err != nil {
		t.Fatal(err)
	}
	retry, err := store.SnapshotRunRoster(ctx, run.ID, "roster-worker", lease.FencingToken)
	if err != nil || retry.Leaders[business] != leader {
		t.Fatalf("roster changed on recovery %+v %v", retry, err)
	}
	if err := db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, req, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,?,1,'leader','mandatory',?::jsonb,'{}')`, sel, run.ID, req, string(body)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_runs SET state='sampled' WHERE id=?`, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	assigned, err := store.AssignSelection(ctx, sel, ReviewerRoster{Leaders: map[string]string{business: pmo}}, "roster-worker", lease.FencingToken, time.Now().UTC())
	if err != nil || assigned.ReviewerID != leader {
		t.Fatalf("live roster overrode stored mapping %+v %v", assigned, err)
	}
	var evidence struct {
		AssignmentSnapshot json.RawMessage
		AssignedAt         *time.Time
	}
	if err := db.Table("product_acceptance_selections").Select("assignment_snapshot,assigned_at").Where("id=?", sel).Take(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	if evidence.AssignedAt == nil || !json.Valid(evidence.AssignmentSnapshot) {
		t.Fatal("assignment has no durable evidence")
	}
	if err := db.Exec(`UPDATE product_acceptance_runs SET reviewer_roster='{}'::jsonb WHERE id=?`, run.ID).Error; err == nil {
		t.Fatal("batch roster is mutable")
	}
	if err := db.Exec(`UPDATE product_acceptance_selections SET assigned_at=assigned_at+interval '1 second' WHERE id=?`, sel).Error; err == nil {
		t.Fatal("assignment timestamp is mutable")
	}
	if err := db.Exec(`UPDATE product_acceptance_selections SET assignment_snapshot='{}'::jsonb WHERE id=?`, sel).Error; err == nil {
		t.Fatal("assignment evidence is mutable")
	}
	testResumeGeneration(t, db, store, run.ID, sel, lease.FencingToken)
	if err := db.Exec(`UPDATE users SET user_key='leader-key' WHERE id=?`, leader).Error; err != nil {
		t.Fatal(err)
	}
}

func testResumeGeneration(t *testing.T, db *gorm.DB, store *Store, run, selection string, fence int64) {
	ctx := context.Background()
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	input := ResumeRunInput{RunID: run, Owner: "roster-worker", FencingToken: fence, Now: func() time.Time { return at }, RequirementURL: func(FrozenFacts) (string, error) { return "https://codrive.test/requirements/source", nil }}
	failing := func(*gorm.DB, Event) error { return fmt.Errorf("fake outbox unavailable") }
	report, err := store.ResumeRun(ctx, input, failing)
	if err == nil || report.Failed != 1 || report.State != "completed_with_errors" {
		t.Fatalf("generation failure %+v %v", report, err)
	}
	var row struct {
		MissionID         *string
		ReservationActive bool
		Diagnostic        json.RawMessage
	}
	if err := db.Table("product_acceptance_selections").Where("id=?", selection).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.MissionID != nil || !row.ReservationActive || len(row.Diagnostic) == 0 {
		t.Fatalf("failed creation leaked or released assignment %+v", row)
	}
	events := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		events++
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	report, err = store.ResumeRun(ctx, input, enqueue)
	if err != nil || report.Created != 1 || report.State != "completed" || events != 1 {
		t.Fatalf("recovery %+v %v events %d", report, err, events)
	}
	report, err = store.ResumeRun(ctx, input, enqueue)
	if err != nil || report.Created != 0 || report.State != "completed" || events != 1 {
		t.Fatalf("completed replay %+v %v events %d", report, err, events)
	}
	var deliveries int64
	if err := db.Table("product_acceptance_deliveries").Where("mission_id=(SELECT mission_id FROM product_acceptance_selections WHERE id=?)", selection).Count(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	if deliveries != 1 {
		t.Fatalf("delivery intents %d", deliveries)
	}
}

func testPreparedRunPipeline(t *testing.T, db *gorm.DB, store *Store, root, business, pd, pmo, space string) {
	ctx := context.Background()
	cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	req := uuid.NewString()
	facts := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: req, RequirementNo: "REQ-PREPARED", Title: "prepared", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: 4, State: "eligible", PDCompletedAt: cutoff.Add(-time.Hour), EligibleFromRunDate: "2026-11-06"}
	seedCreationScope(t, db, facts.SpaceID, facts.BusinessID)
	if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, facts, cutoff.Add(-time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"LeaderBusinesses": map[string][]string{"leader-key": {root}}, "PMOUserID": pmo})
	input := EstablishRunInput{Environment: "prepared-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: raw, Seed: 999}
	run, created, err := store.EstablishPreparedRun(ctx, input, "prepared-worker", time.Minute, nil)
	if err != nil || !created || !run.CandidateSnapshotComplete || len(run.ReviewerRoster) == 0 {
		t.Fatalf("batch not fully prepared %+v %v", run, err)
	}
	input.ConfigSnapshot = json.RawMessage(`{"LeaderBusinesses":{}}`)
	input.Seed = 12
	same, created, err := store.EstablishPreparedRun(ctx, input, "other-worker", time.Minute, nil)
	if err != nil || created || same.ID != run.ID || same.ConfigFingerprint != run.ConfigFingerprint || same.FencingToken != run.FencingToken {
		t.Fatalf("recovery changed prepared batch %+v %v", same, err)
	}
	enqueue := func(tx *gorm.DB, e Event) error {
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	progress, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: "prepared-worker", FencingToken: run.FencingToken, Now: func() time.Time { return cutoff }, RequirementURL: func(f FrozenFacts) (string, error) {
		return "https://codrive.test/requirements/" + f.RequirementID, nil
	}}, enqueue)
	if err != nil || progress.State != "completed" || progress.Created != 2 {
		t.Fatalf("prepared pipeline %+v %v", progress, err)
	}
	guardFailure := errors.New("configuration changed during preparation")
	guarded := input
	guarded.Environment = "guarded-tests"
	if _, _, err := store.EstablishPreparedRun(ctx, guarded, "guard-worker", time.Minute, func() error { return guardFailure }); !errors.Is(err, guardFailure) {
		t.Fatalf("stale config committed: %v", err)
	}
	var leaked int64
	if err := db.Table("product_acceptance_runs").Where("environment='guarded-tests'").Count(&leaked).Error; err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Fatal("guard rejection left an established batch")
	}
	var missions, records, claims int64
	if err := db.Table("mission_acceptance_records").Where("requirement_id=?", req).Count(&records).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("missions").Where("id IN (SELECT mission_id FROM mission_acceptance_records WHERE requirement_id=?)", req).Count(&missions).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", req).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if missions != 2 || records != 2 || claims != 1 {
		t.Fatalf("role publication incomplete missions=%d records=%d claims=%d", missions, records, claims)
	}
}
