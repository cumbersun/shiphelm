package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testClaimsAndRollback(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	store := NewStore(db)
	requirement := uuid.NewString()
	failure := errors.New("outbox failed")
	err := store.Transaction(ctx, func(tx *Store) error {
		_, won, err := tx.Claim(ctx, Claim{RequirementID: requirement, Source: "manual", State: "committed"})
		if err != nil {
			return err
		}
		if !won {
			t.Fatal("fresh claim not acquired")
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("product_acceptance_claims").Where("requirement_id=?", requirement).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("transaction leaked claim: %d %v", count, err)
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := store.Transaction(ctx, func(tx *Store) error {
				got, won, err := tx.Claim(ctx, Claim{RequirementID: requirement, Source: "manual", State: "committed"})
				if err != nil {
					return err
				}
				if got.RequirementID != requirement {
					return errors.New("wrong claim identity")
				}
				if won {
					winners.Add(1)
				}
				return nil
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if winners.Load() != 1 {
		t.Fatalf("concurrent winners %d", winners.Load())
	}
}

func testResultTransactions(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	store := NewStore(db)
	mission, requirement, selection, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO missions(id,status,task_type) VALUES (?,'pending','acceptance')`, []any{mission}},
		{`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, []any{requirement}},
		{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, []any{selection, requirement, reviewer, mission}},
		{`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,'dddddddd-dddd-4ddd-8ddd-dddddddddddd','assigned','[]')`, []any{mission, selection, requirement, reviewer}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	input := ResultInput{MissionID: mission, ActorID: reviewer, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "result-1"}

	failure := errors.New("event persistence failed")
	if _, err := store.SaveResult(ctx, input, func(*gorm.DB, Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var count int64
	db.Table("mission_acceptance_result_history").Where("mission_id=?", mission).Count(&count)
	if count != 0 {
		t.Fatal("history escaped rollback")
	}
	events := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		events++
		if (e.Type != "product_acceptance.result_confirmed" && e.Type != "product_acceptance.task_completed") || e.RequirementID != requirement || e.MissionID != mission {
			t.Fatalf("wrong source event %+v", e)
		}
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	got, err := store.SaveResult(ctx, input, enqueue)
	if err != nil || got.ResultVersion != 1 || !got.Changed {
		t.Fatalf("save: %+v %v", got, err)
	}
	retry, err := store.SaveResult(ctx, input, enqueue)
	if err != nil || retry != got || events != 2 {
		t.Fatalf("retry duplicated mutation %+v %v events=%d", retry, err, events)
	}
	input.Result = Failed
	if _, err := store.SaveResult(ctx, input, enqueue); !errors.Is(err, ErrConflict) {
		t.Fatalf("idempotency collision: %v", err)
	}
	// Ordinary task status can reopen the task before amending its result.
	if err := db.Exec(`UPDATE missions SET status='in_progress' WHERE id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	input.IdempotencyKey = "result-2"
	if _, err := store.SaveResult(ctx, input, enqueue); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v", err)
	}
	input.ExpectedVersion = 1
	input.Result = Passed
	noop, err := store.SaveResult(ctx, input, enqueue)
	if err != nil || noop.Changed || noop.ResultVersion != 1 || events != 3 {
		t.Fatalf("same-value generated history %+v %v", noop, err)
	}
	if err := db.Exec(`UPDATE missions SET status='in_progress' WHERE id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	var wins, conflicts, changedEvents atomic.Int32
	results := make(chan error, 2)
	for i, result := range []Result{Failed, ConditionalPassed} {
		go func(i int, result Result) {
			_, err := store.SaveResult(ctx, ResultInput{MissionID: mission, ActorID: reviewer, Result: result, ExpectedVersion: 1, IdempotencyKey: fmt.Sprintf("concurrent-%d", i)}, func(tx *gorm.DB, e Event) error {
				if e.Type == "product_acceptance.task_completed" {
					return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
				}
				if e.Type != "product_acceptance.result_changed" || e.OldResult == nil || *e.OldResult != Passed {
					return errors.New("incorrect result change event")
				}
				changedEvents.Add(1)
				return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
			})
			if err == nil {
				wins.Add(1)
			} else if errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalidState) {
				conflicts.Add(1)
			}
			results <- err
		}(i, result)
	}
	for i := 0; i < 2; i++ {
		err := <-results
		if err != nil && !errors.Is(err, ErrConflict) && !errors.Is(err, ErrInvalidState) {
			t.Fatal(err)
		}
	}
	if wins.Load() != 1 || conflicts.Load() != 1 || changedEvents.Load() != 1 {
		t.Fatalf("concurrent result overwrite: wins=%d conflicts=%d events=%d", wins.Load(), conflicts.Load(), changedEvents.Load())
	}
	input.ActorID = uuid.NewString()
	input.IdempotencyKey = "forbidden"
	if _, err := store.SaveResult(ctx, input, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unauthorized: %v", err)
	}
	if err := db.Exec(`UPDATE missions SET status='completed' WHERE id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	input.ActorID = reviewer
	input.IdempotencyKey = "completed"
	input.Result = Failed
	if _, err := store.SaveResult(ctx, input, enqueue); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("completed task changed result: %v", err)
	}
	var status string
	db.Raw(`SELECT status FROM missions WHERE id=?`, mission).Scan(&status)
	if status != "completed" {
		t.Fatal("result operation changed status")
	}
}

func testActionTransactions(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	mission, requirement, selection, reviewer, pd := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO missions(id,status,task_type) VALUES (?,'pending','acceptance')`, []any{mission}},
		{`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, []any{requirement}},
		{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, []any{selection, requirement, reviewer, mission}},
		{`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, []any{mission, selection, requirement, reviewer, pd}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	events := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		if e.Type == "product_acceptance.mission_changed" {
			return nil
		}
		events++
		if e.Type != "product_acceptance.task_completed" {
			t.Fatalf("unexpected public event %s", e.Type)
		}
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	in := ActionInput{MissionID: mission, ActorID: reviewer, Action: Complete, ExpectedResultVersion: 0, IdempotencyKey: "complete-1"}
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("missing result: %v", err)
	}
	in.ConfirmMissingResult = true
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("legacy confirmation bypassed missing result: %v", err)
	}
	if err := db.Exec(`UPDATE mission_acceptance_records SET result='passed' WHERE mission_id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	got, err := store.ApplyAction(ctx, in, enqueue)
	if err != nil || got.Status != "completed" || events != 1 {
		t.Fatalf("complete %+v %v", got, err)
	}
	repeat, err := store.ApplyAction(ctx, in, enqueue)
	if err != nil || repeat != got || events != 1 {
		t.Fatalf("completion replay %+v %v", repeat, err)
	}
	in.Action = Reopen
	in.IdempotencyKey = "reopen-1"
	in.ExpectedMissionVersion = 2
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reviewer reopened task %v", err)
	}
	in.CanManage = true
	in.Reason = "correct review result"
	got, err = store.ApplyAction(ctx, in, enqueue)
	if err != nil || got.Status != "pending" || events != 1 {
		t.Fatalf("reopen %+v %v", got, err)
	}
	in.Action = Complete
	in.IdempotencyKey = "complete-2"
	in.ExpectedMissionVersion = 3
	got, err = store.ApplyAction(ctx, in, enqueue)
	if err != nil || events != 2 {
		t.Fatalf("second true completion %+v %v", got, err)
	}
	in.Action = Cancel
	in.Reason = "cancel duplicate review"
	in.IdempotencyKey = "cancel"
	in.ExpectedMissionVersion = 4
	got, err = store.ApplyAction(ctx, in, enqueue)
	if err != nil || got.Status != "canceled" || events != 2 {
		t.Fatalf("cancel %+v %v", got, err)
	}
	in.Action = Restore
	in.IdempotencyKey = "restore"
	in.ExpectedMissionVersion = 5
	got, err = store.ApplyAction(ctx, in, enqueue)
	if err != nil || got.Status != "pending" {
		t.Fatalf("restore %+v %v", got, err)
	}
	in.Action = AssignReviewer
	in.IdempotencyKey = "self"
	in.ExpectedMissionVersion = 6
	in.NewReviewerID = pd
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("assigned executing PD: %v", err)
	}
	if err := db.Exec(`UPDATE mission_acceptance_records SET assignment_state='pending_pmo' WHERE mission_id=?`, mission).Error; err != nil {
		t.Fatal(err)
	}
	in.Action = Complete
	in.IdempotencyKey = "pmo-complete"
	in.NewReviewerID = ""
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("pending PMO completed: %v", err)
	}
	in.Action = AssignReviewer
	in.IdempotencyKey = "same-placeholder"
	in.NewReviewerID = reviewer
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApplyAction(ctx, in, enqueue); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("PMO placeholder became actual reviewer without transfer: %v", err)
	}
	in.Action = AssignReviewer
	in.IdempotencyKey = "assign"
	in.NewReviewerID = uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, in.NewReviewerID).Error; err != nil {
		t.Fatal(err)
	}
	got, err = store.ApplyAction(ctx, in, enqueue)
	if err != nil || got.AssignmentState != "assigned" || got.ReviewerID != in.NewReviewerID {
		t.Fatalf("assign %+v %v", got, err)
	}
	var owners int64
	db.Table("mission_members").Where("mission_id=? AND user_id=? AND member_type='OWNER' AND deleted_at IS NULL", mission, in.NewReviewerID).Count(&owners)
	if owners != 1 {
		t.Fatalf("actual Mission owner not reassigned: %d", owners)
	}
}

func testMissionCreationAtomicity(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	req, sel, reviewer, pd := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-123", Title: "review source", SpaceID: uuid.NewString(), BusinessID: uuid.NewString(), ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}
	seedCreationScope(t, db, facts.SpaceID, facts.BusinessID)
	body, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','reserved')`, req).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active) VALUES (?,'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',?,1,'owner','random',?::jsonb,'{}',?,'assigned',true)`, sel, req, string(body), reviewer).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	if err := db.Exec(`UPDATE product_acceptance_runs SET state='generating' WHERE id='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'`).Error; err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "creator", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	input := CreateReviewInput{SelectionID: sel, RequirementURL: "https://codrive.example/requirements/" + req, CreatedAt: at, RunOwner: "creator", FencingToken: lease.FencingToken}
	stale := input
	stale.FencingToken--
	if _, err := store.CreateReview(ctx, stale, func(*gorm.DB, Event) error { return nil }); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale creator wrote: %v", err)
	}

	if _, err := store.CreateReview(ctx, input, func(*gorm.DB, Event) error { return nil }); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("uncommitted sample revealed: %v", err)
	}
	if err := db.Exec(`UPDATE product_acceptance_claims SET state='committed' WHERE requirement_id=?`, req).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'INACTIVE')`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateReview(ctx, input, func(*gorm.DB, Event) error { return nil }); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("inactive locked reviewer was published: %v", err)
	}
	if err := db.Exec(`UPDATE users SET status='ACTIVE' WHERE id=?`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO business(id) VALUES (?)`, []any{facts.BusinessID}},
		{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{reviewer}},
		{`INSERT INTO user_roles(id,user_id,role_id,created_at) SELECT ?,?,id,now() FROM roles WHERE role_key='PD' LIMIT 1`, []any{uuid.NewString(), reviewer}},
		{`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, []any{reviewer, facts.BusinessID, facts.SpaceID}},
		{`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, []any{reviewer, facts.BusinessID}},
	} {
		if err := db.Exec(statement.sql, statement.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	_, err = store.CreateReview(ctx, input, func(tx *gorm.DB, _ Event) error {
		return tx.Exec(`UPDATE product_acceptance_runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, lease.ID).Error
	})
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("lease expiring during creation still committed: %v", err)
	}
	failure := errors.New("outbox unavailable")
	if _, err := store.CreateReview(ctx, input, func(*gorm.DB, Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	// Qualification changes before commit roll back the Mission, its event and
	// delivery together. This writer models the dependency transaction boundary.
	var rolledBackEvent string
	if _, err := store.CreateReview(ctx, input, func(tx *gorm.DB, event Event) error {
		rolledBackEvent = event.ID
		if err := tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, reviewer).Error
	}); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("Owner qualification lost before commit still published: %v", err)
	}
	var restoredSync bool
	if err := db.Raw(`SELECT in_sync_scope FROM resource_pool_profiles WHERE user_id=?`, reviewer).Scan(&restoredSync).Error; err != nil || !restoredSync {
		t.Fatalf("creation failure did not roll back dependent writes: %v", err)
	}
	var leakedEvent int64
	if err := db.Table("acceptance_test_events").Where("id=?", rolledBackEvent).Count(&leakedEvent).Error; err != nil || leakedEvent != 0 {
		t.Fatalf("qualification failure leaked event: count=%d error=%v", leakedEvent, err)
	}
	// A second connection commits a personnel change while creation is paused
	// at its transaction-bound outbox. The final validation must see it.
	concurrentContext, cancelConcurrent := context.WithTimeout(ctx, 10*time.Second)
	defer cancelConcurrent()
	writerReached := make(chan struct{})
	resumeWriter := make(chan struct{})
	var releaseOnce sync.Once
	releaseWriter := func() { releaseOnce.Do(func() { close(resumeWriter) }) }
	defer releaseWriter()
	creationFinished := make(chan error, 1)
	var concurrentEvent string
	go func() {
		_, err := store.CreateReview(concurrentContext, input, func(tx *gorm.DB, event Event) error {
			concurrentEvent = event.ID
			if err := tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error; err != nil {
				return err
			}
			close(writerReached)
			select {
			case <-resumeWriter:
				return nil
			case <-concurrentContext.Done():
				return concurrentContext.Err()
			}
		})
		creationFinished <- err
	}()
	select {
	case <-writerReached:
	case err := <-creationFinished:
		t.Fatalf("creation ended before concurrency boundary: %v", err)
	case <-concurrentContext.Done():
		t.Fatal("creation never reached concurrency boundary")
	}
	if err := db.WithContext(concurrentContext).Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	releaseWriter()
	if err := <-creationFinished; !errors.Is(err, ErrInvalidState) {
		t.Fatalf("concurrently invalidated Owner was published: %v", err)
	}
	if err := db.Table("acceptance_test_events").Where("id=?", concurrentEvent).Count(&leakedEvent).Error; err != nil || leakedEvent != 0 {
		t.Fatalf("concurrent qualification failure leaked event: count=%d error=%v", leakedEvent, err)
	}
	if err := db.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=true WHERE user_id=?`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	var leaked int64
	db.Table("missions").Where("title=?", "【产品验收复核】REQ-123 review source").Count(&leaked)
	if leaked != 0 {
		t.Fatal("failed outbox left an orphan Mission")
	}
	var count int64
	db.Table("mission_acceptance_records").Where("selection_id=?", sel).Count(&count)
	if count != 0 {
		t.Fatal("failed creation leaked association")
	}
	events := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		events++
		if e.Type != "product_acceptance.task_created" || e.RequirementID != req {
			t.Fatalf("wrong creation event %+v", e)
		}
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	got, err := store.CreateReview(ctx, input, enqueue)
	if err != nil {
		t.Fatal(err)
	}
	if got.TaskType != "acceptance" || got.Status != "pending" || got.Priority != "P2" || got.EstimateDays.String != "1.5" || got.CreatedBy.Valid || got.Description != input.RequirementURL {
		t.Fatalf("incorrect review defaults %+v", got)
	}
	if !strings.Contains(got.Title, "REQ-123") || !got.PlannedStartAt.Valid || !got.PlannedEndAt.Valid {
		t.Fatal("missing source or schedule")
	}
	if err := db.Exec(`DELETE FROM resource_pool_business_owners WHERE user_id=? AND business_id=?`, reviewer, facts.BusinessID).Error; err != nil {
		t.Fatal(err)
	}
	input.CreatedAt = at.AddDate(0, 0, 10)
	retry, err := store.CreateReview(ctx, input, enqueue)
	if err != nil || retry.ID != got.ID || !retry.PlannedEndAt.Time.Equal(got.PlannedEndAt.Time) || events != 1 {
		t.Fatalf("retry reset/recreated task %+v %v", retry, err)
	}
	var deliveries int64
	db.Table("product_acceptance_deliveries").Where("mission_id=?", got.ID).Count(&deliveries)
	if deliveries != 1 {
		t.Fatal("missing transactional notification intent")
	}
	var active bool
	db.Raw(`SELECT reservation_active FROM product_acceptance_selections WHERE id=?`, sel).Scan(&active)
	if active {
		t.Fatal("reservation double-counted after Mission creation")
	}
}

func testImmutableEvidence(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, statement := range []string{
		`UPDATE product_acceptance_runs SET random_state='{"seed":999}' WHERE id='bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'`,
		`UPDATE product_acceptance_selections SET frozen_facts='{"tampered":true}' WHERE id=(SELECT id FROM product_acceptance_selections LIMIT 1)`,
		`UPDATE product_acceptance_snapshots SET content='{}' WHERE id=(SELECT id FROM product_acceptance_snapshots LIMIT 1)`,
		`DELETE FROM product_acceptance_snapshots WHERE id=(SELECT id FROM product_acceptance_snapshots LIMIT 1)`,
		`UPDATE mission_acceptance_result_history SET new_result='failed' WHERE id=(SELECT id FROM mission_acceptance_result_history LIMIT 1)`,
		`DELETE FROM product_acceptance_action_receipts WHERE mission_id=(SELECT mission_id FROM product_acceptance_action_receipts LIMIT 1)`,
		`UPDATE product_acceptance_candidate_revisions SET facts='{}' WHERE (requirement_id,revision)=(SELECT requirement_id,revision FROM product_acceptance_candidate_revisions LIMIT 1)`,
		`DELETE FROM product_acceptance_claims WHERE state='committed'`,
	} {
		if err := db.Exec(statement).Error; err == nil {
			t.Fatalf("immutable evidence mutation accepted: %s", statement)
		}
	}
}
