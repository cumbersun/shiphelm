package productacceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// The helper runs the production lease/resume path in an independent OS
// process. Only the event sink is replaced; all transactions and fences are real.
func TestAcceptanceRecoveryProcessHelper(t *testing.T) {
	mode := os.Getenv("ACCEPTANCE_PROCESS_MODE")
	if mode == "" {
		t.Skip("subprocess-only helper")
	}
	db := ownerAssignmentFixtureDB(t)
	store := NewStore(db)
	ctx := context.Background()
	runID, owner := os.Getenv("ACCEPTANCE_PROCESS_RUN"), uuid.NewString()
	if mode == "recover" {
		gate := os.Getenv("ACCEPTANCE_PROCESS_GATE")
		if err := os.WriteFile(filepath.Join(gate, owner), nil, 0600); err != nil {
			t.Fatal(err)
		}
		until := time.Now().Add(8 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(gate, "go")); err == nil {
				break
			}
			if time.Now().After(until) {
				t.Fatal("parent never released recovery contenders")
			}
			time.Sleep(time.Millisecond)
		}
	}
	lease, err := store.AcquireRunLease(ctx, runID, owner, 10*time.Second)
	if errors.Is(err, ErrLeaseLost) && mode == "recover" {
		return // Another independent process owns or has completed the run.
	}
	if err != nil {
		t.Fatal(err)
	}
	input := ResumeRunInput{RunID: runID, Owner: owner, FencingToken: lease.FencingToken, Now: time.Now,
		RequirementURL: func(f FrozenFacts) (string, error) {
			return "https://codrive.test/requirements/" + f.RequirementID, nil
		}}
	events := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		if err := tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error; err != nil {
			return err
		}
		events++
		if mode == "crash" || (mode == "crash-partial" && events == 2) {
			body, err := json.Marshal(lease)
			if err != nil {
				return err
			}
			// Signal only after Mission/member/link/event writes have occurred
			// inside the still-uncommitted creation transaction.
			if err := os.WriteFile(os.Getenv("ACCEPTANCE_PROCESS_READY"), body, 0600); err != nil {
				return err
			}
			select {} // Parent kills this process; PostgreSQL must roll back.
		}
		return nil
	}
	progress, err := store.ResumeRun(ctx, input, enqueue)
	if err != nil || progress.State != "completed" || progress.Created != 1 {
		t.Fatalf("resume: %+v %v", progress, err)
	}
	// Completed replay uses the same live lease but cannot create anything.
	progress, err = store.ResumeRun(ctx, input, enqueue)
	if err != nil || progress.State != "completed" || progress.Created != 0 {
		t.Fatalf("completed replay: %+v %v", progress, err)
	}
}

func TestAcceptanceCrashAndCompetingProcessesPostgres(t *testing.T) {
	t.Run("uncommitted creation", func(t *testing.T) { testAcceptanceCrashRecovery(t, false) })
	t.Run("committed first task", func(t *testing.T) { testAcceptanceCrashRecovery(t, true) })
}

func testAcceptanceCrashRecovery(t *testing.T, partial bool) {
	db := ownerAssignmentFixtureDB(t)
	ctx := context.Background()
	store := NewStore(db)
	req, selection, reviewer, pd, business, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	earlierReq := ""
	if partial {
		ids := []string{req, uuid.NewString()}
		sort.Strings(ids)
		earlierReq, req = ids[0], ids[1]
	}
	if err := db.Exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business).Error; err != nil {
		t.Fatal(err)
	}
	seedCreationScope(t, db, space, business)
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, reviewer).Error; err != nil {
		t.Fatal(err)
	}
	run, created, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "process-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: json.RawMessage(`{"Enabled":true,"Schedule":"17:00"}`), Seed: 9723})
	if err != nil || !created {
		t.Fatalf("establish: %+v %v", run, err)
	}
	facts, _ := json.Marshal(FrozenFacts{RequirementID: req, RequirementNo: "REQ-PROCESS", Title: "process recovery", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
	roster, _ := json.Marshal(ReviewerRoster{Leaders: map[string]string{business: reviewer}})
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE product_acceptance_runs SET state='sampled',candidate_snapshot_complete=true,reviewer_roster=?::jsonb WHERE id=?`, []any{string(roster), run.ID}},
		{`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, []any{req, run.ID}},
		{`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,?,1,'leader','random',?::jsonb,'{}')`, []any{selection, run.ID, req, string(facts)}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Resume orders by requirement ID. In the partial scenario the first
	// complete task must commit before the second creation reaches its crash.
	firstReq, firstSelection := "", ""
	if partial {
		firstReq = earlierReq
		firstSelection = uuid.NewString()
		firstFacts, err := json.Marshal(FrozenFacts{RequirementID: firstReq, RequirementNo: "REQ-COMMITTED", Title: "committed before crash", SpaceID: space, BusinessID: business, ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'committed')`, firstReq, run.ID).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,?,1,'leader','random',?::jsonb,'{}')`, firstSelection, run.ID, firstReq, string(firstFacts)).Error; err != nil {
			t.Fatal(err)
		}
	}
	var eventsBefore int64
	if err := db.Table("acceptance_test_events").Count(&eventsBefore).Error; err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ready := filepath.Join(dir, "uncommitted.json")
	gate := filepath.Join(dir, "contenders")
	if err := os.Mkdir(gate, 0700); err != nil {
		t.Fatal(err)
	}
	start := func(mode string) (*exec.Cmd, *bytes.Buffer) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestAcceptanceRecoveryProcessHelper$", "-test.v", "-test.timeout=25s")
		cmd.Env = append(os.Environ(), "ACCEPTANCE_PROCESS_MODE="+mode, "ACCEPTANCE_PROCESS_RUN="+run.ID, "ACCEPTANCE_PROCESS_READY="+ready, "ACCEPTANCE_PROCESS_GATE="+gate)
		output := new(bytes.Buffer)
		cmd.Stdout, cmd.Stderr = output, output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd, output
	}
	crashMode := "crash"
	if partial {
		crashMode = "crash-partial"
	}
	crashed, crashOutput := start(crashMode)
	deadline := time.Now().Add(15 * time.Second)
	var oldLease Run
	for {
		body, err := os.ReadFile(ready)
		if err == nil && json.Unmarshal(body, &oldLease) == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = crashed.Process.Kill()
			_ = crashed.Wait()
			t.Fatalf("creation transaction never reached crash point: %s", crashOutput)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := crashed.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := crashed.Wait(); err == nil {
		t.Fatal("crash process exited successfully instead of being killed")
	}
	var frozenBefore struct {
		ReviewerID, AssignmentState string
		AssignmentSnapshot          json.RawMessage
		AssignedAt                  time.Time
	}
	if err := db.Table("product_acceptance_selections").Where("id=?", selection).Take(&frozenBefore).Error; err != nil || frozenBefore.ReviewerID != reviewer {
		t.Fatalf("assignment was not durably frozen before creation: %+v %v", frozenBefore, err)
	}
	var count int64
	if err := db.Table("mission_acceptance_records").Where("selection_id=?", selection).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("killed transaction leaked task: %d %v", count, err)
	}
	committed := int64(0)
	if partial {
		committed = 1
	}
	if err := db.Table("acceptance_test_events").Count(&count).Error; err != nil || count != eventsBefore+committed {
		t.Fatalf("killed transaction leaked event: %d %v", count, err)
	}
	readCommittedTask := func() json.RawMessage {
		t.Helper()
		var body json.RawMessage
		query := `SELECT jsonb_build_object('mission',to_jsonb(m),'acceptance',to_jsonb(ar),
		 'members',(SELECT jsonb_agg(to_jsonb(mm) ORDER BY mm.id) FROM mission_members mm WHERE mm.mission_id=m.id),
		 'business',(SELECT jsonb_agg(to_jsonb(mb) ORDER BY mb.business_id) FROM mission_business mb WHERE mb.mission_id=m.id),
		 'deliveries',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM ` + taskDeliveryRows + ` d WHERE d.mission_id=m.id))
		 FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE ar.selection_id=?`
		if err := db.Raw(query, firstSelection).Row().Scan(&body); err != nil {
			t.Fatal("committed task missing", err)
		}
		return body
	}
	var committedBefore json.RawMessage
	if partial {
		committedBefore = readCommittedTask()
	}
	link := "https://codrive.test/requirements/" + req
	if err := db.Table("missions").Where("description=?", link).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("killed transaction leaked unlinked Mission: %d %v", count, err)
	}
	// Wait for the actual persisted lease deadline, without rewriting lease data.
	deadline = time.Now().Add(12 * time.Second)
	for {
		var expired bool
		if err := db.Raw(`SELECT lease_until<=clock_timestamp() FROM product_acceptance_runs WHERE id=?`, run.ID).Scan(&expired).Error; err != nil {
			t.Fatal(err)
		}
		if expired {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("crashed process lease never expired")
		}
		time.Sleep(20 * time.Millisecond)
	}
	first, firstOutput := start("recover")
	second, secondOutput := start("recover")
	deadline = time.Now().Add(5 * time.Second)
	for {
		entries, err := os.ReadDir(gate)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("both recovery processes did not reach the acquisition barrier")
		}
		time.Sleep(time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(gate, "go"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("first recovery: %v\n%s", err, firstOutput)
	}
	if err := second.Wait(); err != nil {
		t.Fatalf("second recovery: %v\n%s", err, secondOutput)
	}
	var recovered Run
	if err := db.Where("id=?", run.ID).Take(&recovered).Error; err != nil {
		t.Fatal(err)
	}
	sameJSON := func(a, b json.RawMessage) bool {
		var left, right any
		return json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil && reflect.DeepEqual(left, right)
	}
	if recovered.State != "completed" || recovered.FencingToken != oldLease.FencingToken+1 || recovered.LeaseOwner == nil || *recovered.LeaseOwner == *oldLease.LeaseOwner || !sameJSON(recovered.ConfigSnapshot, oldLease.ConfigSnapshot) || !sameJSON(recovered.RandomState, oldLease.RandomState) || !recovered.CutoffAt.Equal(oldLease.CutoffAt) || !sameJSON(recovered.ReviewerRoster, oldLease.ReviewerRoster) {
		t.Fatalf("recovery changed frozen batch or failed single takeover: %+v", recovered)
	}
	var frozenAfter struct {
		ReviewerID, AssignmentState string
		AssignmentSnapshot          json.RawMessage
		AssignedAt                  time.Time
	}
	if err := db.Table("product_acceptance_selections").Where("id=?", selection).Take(&frozenAfter).Error; err != nil || frozenAfter.ReviewerID != frozenBefore.ReviewerID || frozenAfter.AssignmentState != frozenBefore.AssignmentState || !bytes.Equal(frozenAfter.AssignmentSnapshot, frozenBefore.AssignmentSnapshot) || !frozenAfter.AssignedAt.Equal(frozenBefore.AssignedAt) {
		t.Fatalf("recovery reassigned reviewer: %+v %v", frozenAfter, err)
	}
	for _, query := range []string{
		`SELECT count(*) FROM mission_acceptance_records WHERE selection_id=?`,
		`SELECT count(*) FROM mission_members WHERE mission_id=(SELECT mission_id FROM product_acceptance_selections WHERE id=?) AND member_type='OWNER'`,
	} {
		if err := db.Raw(query, selection).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("recovery duplicated or lost durable row: %d %v; %s", count, err, query)
		}
	}
	if err := db.Table("acceptance_test_events").Count(&count).Error; err != nil || count != eventsBefore+committed+1 {
		t.Fatalf("recovery duplicated events: %d %v", count, err)
	}
	if err := db.Table("missions").Where("description=?", link).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("recovery duplicated Mission: %d %v", count, err)
	}
	if err := store.RenewRunLease(ctx, run.ID, *oldLease.LeaseOwner, oldLease.FencingToken, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("old process fence remained usable: %v", err)
	}
	persistedState := func() string {
		t.Helper()
		var parts []string
		for _, table := range []string{"product_acceptance_runs", "product_acceptance_run_candidates", "product_acceptance_claims", "product_acceptance_selections", "missions", "mission_members", "mission_business", "mission_acceptance_records", "acceptance_test_events"} {
			var body string
			if err := db.Raw("SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM " + table + " t").Scan(&body).Error; err != nil {
				t.Fatal(err)
			}
			parts = append(parts, body)
		}
		return strings.Join(parts, "\n")
	}
	beforeStaleWrites := persistedState()
	oldOwner, oldFence := *oldLease.LeaseOwner, oldLease.FencingToken
	staleSink := func(*gorm.DB, Event) error { t.Fatal("lost worker emitted event"); return nil }
	for _, attempt := range []struct {
		name  string
		write func() error
	}{
		{"freeze", func() error { _, err := store.FreezeRun(ctx, run.ID, oldOwner, oldFence); return err }},
		{"roster", func() error { _, err := store.SnapshotRunRoster(ctx, run.ID, oldOwner, oldFence); return err }},
		{"sample", func() error { return store.SampleRun(ctx, run.ID, oldOwner, oldFence) }},
		{"assign", func() error {
			_, err := store.AssignSelection(ctx, selection, ReviewerRoster{}, oldOwner, oldFence, time.Now())
			return err
		}},
		{"create", func() error {
			_, err := store.CreateReview(ctx, CreateReviewInput{SelectionID: selection, RunOwner: oldOwner, FencingToken: oldFence, RequirementURL: link, CreatedAt: time.Now()}, staleSink)
			return err
		}},
		{"resume", func() error {
			_, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: oldOwner, FencingToken: oldFence, Now: time.Now, RequirementURL: func(FrozenFacts) (string, error) { return link, nil }}, staleSink)
			return err
		}},
	} {
		if err := attempt.write(); !errors.Is(err, ErrLeaseLost) {
			t.Fatalf("lost worker %s was not fenced: %v", attempt.name, err)
		}
		if persistedState() != beforeStaleWrites {
			t.Fatalf("lost worker %s changed persisted state", attempt.name)
		}
	}
	t.Log("old fence rejected by freeze, roster, sample, assign, create and resume; ten full table projections unchanged")
	if partial {
		if !bytes.Equal(committedBefore, readCommittedTask()) {
			t.Fatal("recovery rewrote already committed task, dates, membership, result or delivery intent")
		}
		if err := db.Table("missions").Where("description=?", "https://codrive.test/requirements/"+firstReq).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("recovery duplicated first committed Mission: %d %v", count, err)
		}
		if err := db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Count(&count).Error; err != nil || count != 2 {
			t.Fatalf("recovery changed original selection set: %d %v", count, err)
		}
		t.Log("first committed task and its complete record remained unchanged; only the interrupted second task was created")
	}
	t.Log("killed uncommitted creation rolled back; two OS processes recovered one task, event, member and delivery intent; frozen inputs and reviewer unchanged")
}
