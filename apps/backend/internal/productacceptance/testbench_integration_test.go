package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
	"time"
)

// Uses the existing marked disposable database fixture, never an application DB.
func TestTestBenchPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := context.Background()
	store := NewStore(tx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := tx.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE business ADD COLUMN IF NOT EXISTS name text`)
	business, space, pd, reviewer, pmo := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO business(id,name,status) VALUES (?,'testbench business','ACTIVE')`, business)
	for _, id := range []string{pd, reviewer, pmo} {
		exec(`INSERT INTO users(id,status,username,user_key) VALUES (?,'ACTIVE',?,?)`, id, id, id)
	}
	seedCreationScope(t, tx, space, business)
	cutoff := time.Date(2027, 1, 8, 9, 0, 0, 0, time.UTC)
	ids := map[string]bool{}
	for i := 0; i < 55; i++ {
		id := uuid.NewString()
		ids[id] = true
		facts := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: id, RequirementNo: "REQ-BENCH", Title: "testbench candidate", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: 3, State: "eligible", PDCompletedAt: cutoff.Add(-time.Hour), EligibleFromRunDate: "2027-01-08"}
		if err := store.Transaction(ctx, func(bound *Store) error { return bound.persistCandidate(ctx, facts, cutoff.Add(-time.Hour)) }); err != nil {
			t.Fatal(err)
		}
	}
	actor := ManagementActor{UserID: pmo, CanManage: true}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := store.TestBenchPage(ctx, actor, "test", "candidates", "", cursor, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range page.Entries {
			if seen[row.ID] {
				t.Fatal("duplicate page row")
			}
			seen[row.ID] = true
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" {
			t.Fatal("missing cursor")
		}
		cursor = page.NextCursor
	}
	for id := range ids {
		if !seen[id] {
			t.Fatal("candidate missing", id)
		}
	}
	// A test console manager can inspect their own unpublished candidates.
	visible, err := store.TestBenchPage(ctx, ManagementActor{UserID: pd, CanManage: true}, "test", "candidates", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ownVisible := false
	for _, row := range visible.Entries {
		if ids[row.ID] {
			ownVisible = true
		}
	}
	if !ownVisible {
		t.Fatal("test console hid the manager's own candidates")
	}
	// The same identity remains blind at the formal management boundary.
	var ownID string
	for id := range ids {
		ownID = id
		break
	}
	if err := store.denyUnpublishedSelf(ctx, ManagementActor{UserID: pd, CanManage: true}, ownID, pd, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("formal self visibility changed: %v", err)
	}
	exec(`UPDATE product_acceptance_candidates SET state='quarantined',isolation_reason='report_evidence_missing' WHERE requirement_id=?`, ownID)
	formalOwn, err := store.Diagnostics(ctx, ManagementActor{UserID: pd, CanManage: true}, DiagnosticsQuery{RequirementID: ownID, PageSize: 20})
	if err != nil || len(formalOwn.Entries) != 0 {
		t.Fatalf("formal diagnostics exposed own record: %+v %v", formalOwn, err)
	}
	formalOther, err := store.Diagnostics(ctx, actor, DiagnosticsQuery{RequirementID: ownID, PageSize: 20})
	if err != nil || len(formalOther.Entries) == 0 {
		t.Fatalf("formal diagnostic fixture not observable: %+v %v", formalOther, err)
	}
	exec(`UPDATE product_acceptance_candidates SET state='eligible',isolation_reason='' WHERE requirement_id=?`, ownID)
	for _, environment := range []string{"dev", "test", "prod", "pre", "custom"} {
		page, err := store.TestBenchPage(ctx, actor, environment, "candidates", "", "", "")
		if err != nil || len(page.Entries) == 0 {
			t.Fatalf("manager blocked by environment %s: %v", environment, err)
		}
	}
	if _, err := store.TestBenchPage(ctx, actor, "", "candidates", "", "", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing batch scope: %v", err)
	}
	if _, err = store.TestBenchPage(ctx, ManagementActor{UserID: pmo}, "test", "candidates", "", "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary user read pool", err)
	}
	if _, err = store.TestBenchPage(ctx, actor, "test", "candidates", "", "bad-cursor", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("bad cursor accepted", err)
	}
	cfg, _ := json.Marshal(map[string]any{"PMOUserID": pmo, "LeaderBusinesses": map[string][]string{reviewer: {business}}, "Schedule": "17:00"})
	input := EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + uuid.NewString(), InitialWeekStart: "2027-01-04", ScheduledAt: cutoff, ConfigSnapshot: cfg, Seed: 42}
	run, created, err := store.EstablishPreparedRun(ctx, input, "owner-a", time.Minute, nil)
	if err != nil || !created {
		t.Fatalf("establish %v %v", created, err)
	}
	if !run.CandidateSnapshotComplete {
		t.Fatal("candidate snapshot incomplete")
	}
	input.Seed = 999
	same, newly, err := store.EstablishPreparedRun(ctx, input, "owner-b", time.Minute, nil)
	if err != nil || newly || same.ID != run.ID || string(same.RandomState) != string(run.RandomState) {
		t.Fatal("repeat changed batch", err)
	}
	if _, err = store.TestBenchRun(ctx, run.ID, "prod"); err == nil {
		t.Fatal("cross-environment batch accessible")
	}
	if err = store.ReleaseTestBenchLease(ctx, run, "wrong-owner"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.AcquireRunLease(ctx, run.ID, "owner-b", time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("wrong owner released lease", err)
	}
	if err = store.ReleaseTestBenchLease(ctx, run, "owner-a"); err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "owner-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SampleRun(ctx, run.ID, "owner-b", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	page, err := store.TestBenchPage(ctx, actor, "test", "selections", run.ID, "", "")
	if err != nil || len(page.Entries) == 0 {
		t.Fatal("sample invisible", err)
	}
	if len(page.Entries[0].GroupCounts) == 0 {
		t.Fatal("missing group counts")
	}
	for _, kind := range []string{"selections", "tasks"} {
		own, err := store.TestBenchPage(ctx, ManagementActor{UserID: pd, CanManage: true}, "test", kind, run.ID, "", "")
		if err != nil || len(own.Entries) == 0 {
			t.Fatalf("test console hid own unpublished %s: %+v %v", kind, own, err)
		}
		for _, row := range own.Entries {
			if row.MissionID != "" {
				t.Fatal("fixture already published before visibility assertion")
			}
		}
	}
	before := string(page.Entries[0].GroupCounts)
	if err = store.SampleRun(ctx, run.ID, "owner-b", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	again, err := store.TestBenchPage(ctx, actor, "test", "selections", run.ID, "", "")
	if err != nil || again.Entries[0].ID != page.Entries[0].ID || string(again.Entries[0].GroupCounts) != before {
		t.Fatal("sample changed on retry", err)
	}
	progress, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: "owner-b", FencingToken: lease.FencingToken, Now: time.Now, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}, func(bound *gorm.DB, e Event) error {
		return bound.Exec(`INSERT INTO acceptance_test_events VALUES (?)`, e.ID).Error
	})
	if err != nil || progress.State != "completed" || progress.Created < 55 {
		t.Fatalf("generation %+v %v", progress, err)
	}
	var deliveries int64
	tx.Table("product_acceptance_deliveries d").Joins("JOIN product_acceptance_selections s ON s.mission_id=d.mission_id").Where("s.run_id=?", run.ID).Count(&deliveries)
	if deliveries != int64(progress.Created) {
		t.Fatalf("testbench tasks must each queue a notification: deliveries=%d created=%d", deliveries, progress.Created)
	}
	tasks, err := store.TestBenchPage(ctx, actor, "test", "tasks", run.ID, "", "")
	if err != nil || len(tasks.Entries) == 0 || tasks.Entries[0].MissionID == "" || tasks.Entries[0].MissionNo == "" {
		t.Fatalf("task view %+v %v", tasks, err)
	}
	// Formal policy remains inaccessible from this console and keeps delivery intents.
	formalInput := input
	formalInput.PolicyKey = "formal-" + uuid.NewString()
	formal, _, err := store.EstablishRun(ctx, formalInput)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.TestBenchRun(ctx, formal.ID, "test"); err == nil {
		t.Fatal("formal policy exposed")
	}
	formalLease, err := store.AcquireRunLease(ctx, formal.ID, "formal", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE product_acceptance_runs SET state='sampled' WHERE id=?`, formal.ID)
	req, sel := uuid.NewString(), uuid.NewString()
	facts, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-FORMAL", Title: "formal", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, req, formal.ID)
	exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,state,frozen_facts,group_counts,reviewer_id,assignment_state) VALUES (?,?,?,1,'leader','random','selected',?::jsonb,'{}',?,'assigned')`, sel, formal.ID, req, string(facts), reviewer)
	createdMission, err := store.CreateReview(ctx, CreateReviewInput{SelectionID: sel, RunOwner: "formal", FencingToken: formalLease.FencingToken, RequirementURL: "https://codrive.test/board/" + req}, func(bound *gorm.DB, e Event) error {
		return bound.Exec(`INSERT INTO acceptance_test_events VALUES (?)`, e.ID).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Table("product_acceptance_deliveries").Where("mission_id=?", createdMission.ID).Count(&deliveries).Error; err != nil || deliveries != 1 {
		t.Fatalf("formal delivery changed: %d %v", deliveries, err)
	}

	missionID := tasks.Entries[0].MissionID
	exec(`INSERT INTO mission_acceptance_result_history(mission_id,idempotency_key,request_fingerprint,actor_id,new_result,result_version,event_id)
 VALUES (?,'test-result','test',?,'passed',1,?)`, missionID, pmo, uuid.NewString())
	exec(`INSERT INTO product_acceptance_assignment_overrides(selection_id,version,reviewer_id,actor_id,reason)
 VALUES (?,1,?,?,'test override')`, tasks.Entries[0].ID, reviewer, pmo)
	// Even with cleanup requested, the database rejects a formal batch delete.
	err = tx.Transaction(func(nested *gorm.DB) error {
		if err := nested.Exec(`SELECT set_config('codrive.acceptance_testbench_delete_run',?,true)`, formal.ID).Error; err != nil {
			return err
		}
		return nested.Exec(`DELETE FROM product_acceptance_runs WHERE id=?`, formal.ID).Error
	})
	if err == nil {
		t.Fatal("formal audit guard bypassed")
	}

	second := input
	second.PolicyKey += "-second"
	secondRun, _, err := store.EstablishPreparedRun(ctx, second, "owner-second", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ReleaseTestBenchLease(ctx, secondRun, "owner-second"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClearTestBenchRuns(ctx, actor, "test"); !errors.Is(err, ErrConflict) {
		t.Fatalf("active lease must block deletion: %v", err)
	}
	if _, err := store.TestBenchRun(ctx, secondRun.ID, "test"); err != nil {
		t.Fatalf("busy clear partially deleted another batch: %v", err)
	}
	if err := store.ReleaseTestBenchLease(ctx, lease, "owner-b"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClearTestBenchRuns(ctx, ManagementActor{UserID: pmo}, "test"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ordinary user could delete batch: %v", err)
	}
	if _, err := store.ClearTestBenchRuns(ctx, actor, "prod"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("production deletion accepted: %v", err)
	}
	if count, err := store.ClearTestBenchRuns(ctx, actor, "test"); err != nil || count != 2 {
		t.Fatalf("clear should delete both test batches: %d %v", count, err)
	}
	if count, err := store.ClearTestBenchRuns(ctx, actor, "test"); err != nil || count != 0 {
		t.Fatalf("empty clear retry failed: %d %v", count, err)
	}
	if err := tx.Where("id=?", formal.ID).Take(&Run{}).Error; err != nil {
		t.Fatalf("formal batch removed: %v", err)
	}
	var active int64
	if err := tx.Table("missions").Where("id=? AND deleted_at IS NULL", missionID).Count(&active).Error; err != nil || active != 0 {
		t.Fatalf("temporary task still active: %d %v", active, err)
	}
	if err := tx.Table("mission_acceptance_result_history").Where("mission_id=?", missionID).Count(&active).Error; err != nil || active != 0 {
		t.Fatalf("test result history still present: %d %v", active, err)
	}
	if err := tx.Table("product_acceptance_deliveries").Where("mission_id=?", createdMission.ID).Count(&deliveries).Error; err != nil || deliveries != 1 {
		t.Fatalf("formal delivery modified by cleanup: %d %v", deliveries, err)
	}
	page, err = store.TestBenchPage(ctx, actor, "test", "candidates", "", "", "eligible")
	if err != nil || len(page.Entries) == 0 {
		t.Fatalf("eligible projection not restored: %v", err)
	}
	replacement, created, err := store.EstablishPreparedRun(ctx, input, "owner-c", time.Minute, nil)
	if err != nil || !created || replacement.ID == run.ID {
		t.Fatalf("same scenario cannot be recreated: %+v %v", replacement, err)
	}
	if count, err := store.runCandidateCount(ctx, replacement.ID); err != nil || count < 55 {
		t.Fatalf("original requirements not reusable: %d %v", count, err)
	}

}
