package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCandidateBootstrapPaginationAndExclusionsPostgres(t *testing.T) {
	testCandidateBootstrapPagination(t, false)
}

func TestCandidateCompletesDuringBootstrapPostgres(t *testing.T) {
	testCandidateBootstrapPagination(t, true)
}

func testCandidateBootstrapPagination(t *testing.T, completeDuringScan bool) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance accounting fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_accounting_") {
		t.Fatal("dedicated accounting fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := context.Background()
	store := NewStore(tx)
	cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-time.Minute)
	store.now = func() time.Time { return observed }
	opts := SourceOptions{Schedule: "17:00"}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	pd, business, project, space, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, pd)
	exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, pd)
	exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, role)
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, space)
	exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, space)
	exec(`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, space, business)
	identity := func(i int) string { return fmt.Sprintf("a1000000-0000-4000-8000-%012d", i) }
	expected := []string{}
	pendingTask := ""
	for i := 1; i <= 207; i++ {
		id, task := identity(i), uuid.NewString()
		status, grade, completed := "completed", "L2", cutoff.Add(-time.Hour)
		if i <= 201 {
			expected = append(expected, id)
		}
		if i == 203 {
			status = "in_progress"
			pendingTask = task
		}
		if i == 205 {
			completed = cutoff.Add(time.Minute)
		}
		if i == 206 {
			completed = cutoff.AddDate(0, 0, -8)
		}
		if i == 207 {
			grade = "L1"
		}
		exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,?, 'pagination source',?,?,?)`, id, fmt.Sprintf("REQ-PAGE-%d", i), project, business, grade)
		exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'OWNER')`, uuid.NewString(), id, pd, role)
		var completion any = completed
		if status != "completed" {
			completion = nil
		}
		exec(`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task',?,?)`, task, id, pd, status, completion)
		if status == "completed" {
			exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{}',1,1,?,'{}',?,?)`, uuid.NewString(), task, id, completed.Add(-time.Minute), pd, completed.Add(-time.Minute))
		}
		if i == 202 {
			exec(`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status) VALUES (?,?,?,'PD验收','task','pending')`, uuid.NewString(), id, pd)
		}
	}
	// Formal prior participation is an input fact; bootstrap must not recreate it.
	if err := store.Transaction(ctx, func(bound *Store) error {
		_, _, err := bound.Claim(ctx, Claim{RequirementID: identity(204), Source: "manual", State: "committed"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// A late candidate may already exist when the Friday batch freezes.
	if facts, err := store.RefreshRequirement(ctx, identity(205), cutoff.Add(2*time.Minute), opts); err != nil || facts.State != "eligible" {
		t.Fatal("late source fixture", facts, err)
	}
	nowCalls, completedDuringScan := 0, false
	bootstrap := func() {
		t.Helper()
		progress, err := store.BootstrapCandidates(ctx, BootstrapInput{InitialWeekStart: "2027-11-01", Source: opts, Now: func() time.Time {
			nowCalls++
			if completeDuringScan && !completedDuringScan && nowCalls == 201 {
				// Initial observation + 199 refreshes have run. Mutate the source
				// before the last refresh of page one and before page two is read.
				completed := cutoff.Add(time.Minute)
				exec(`UPDATE work_items SET status='completed',completed_at=? WHERE id=?`, completed, pendingTask)
				exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{}',1,1,?,'{}',?,?)`, uuid.NewString(), pendingTask, identity(203), cutoff, pd, cutoff)
				facts, err := store.RefreshRequirement(ctx, identity(203), cutoff.Add(2*time.Minute), opts)
				if err != nil || facts.State != "eligible" || facts.EligibleFromRunDate != "2027-11-12" {
					t.Fatal("mid-scan completion eligibility", facts, err)
				}
				completedDuringScan = true
			}
			return observed
		}})
		if err != nil || progress.Refreshed != 204 {
			t.Fatal("pagination did not visit expected sources", progress, err)
		}
	}
	bootstrap()
	for id, want := range map[string]string{identity(202): "paused", identity(207): "excluded"} {
		facts, err := store.previousCandidate(ctx, id)
		if err != nil || facts == nil || facts.State != want {
			t.Fatal("wrong excluded source state", id, facts, err)
		}
	}
	if completeDuringScan && !completedDuringScan {
		t.Fatal("scan never reached page-boundary mutation")
	}
	for _, i := range []int{203, 204, 206} {
		if i == 203 && completeDuringScan {
			continue
		}
		facts, err := store.previousCandidate(ctx, identity(i))
		if err != nil || facts != nil {
			t.Fatal("out-of-scope source captured", i, facts, err)
		}
	}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "pagination", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 53})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "page-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	observed = cutoff.Add(2 * time.Minute)
	for i := 0; i < 2; i++ {
		if n, err := store.FreezeRun(ctx, run.ID, "page-worker", lease.FencingToken); err != nil || n != 201 {
			t.Fatal("cross-page effective count", n, err)
		}
	}
	var actual []string
	if err := tx.Table("product_acceptance_run_candidates").Where("run_id=?", run.ID).Order("requirement_id").Pluck("requirement_id", &actual).Error; err != nil || !reflect.DeepEqual(expected, actual) {
		t.Fatal("page boundary lost or duplicated a source", len(actual), err)
	}
	if err := store.SampleRun(ctx, run.ID, "page-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var decisions []struct {
		Role        Role
		Mode        string
		GroupCounts json.RawMessage
	}
	if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Find(&decisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 402 {
		t.Fatal("two role decisions per valid source", len(decisions))
	}
	counts, selected := map[Role]int{}, map[Role]int{}
	for _, d := range decisions {
		var g Group
		if err := json.Unmarshal(d.GroupCounts, &g); err != nil {
			t.Fatal(err)
		}
		requested := 40
		if d.Role == Owner {
			requested = 60
		}
		if g.Population != 201 || g.DistinctPDs != 1 || g.Requested != requested || g.Capacity != 1 || g.Actual != 1 || g.PDShortfall != requested-1 {
			t.Fatal("cross-page denominator accounting", g)
		}
		counts[d.Role]++
		if d.Mode == "random" {
			selected[d.Role]++
		}
	}
	if counts[Owner] != 201 || counts[Leader] != 201 || selected[Owner] != 1 || selected[Leader] != 1 {
		t.Fatal("wrong role population", counts, selected)
	}
	var n int64
	if err := tx.Table("product_acceptance_claims").Where("run_id=? AND state='committed'", run.ID).Count(&n).Error; err != nil || n != 201 {
		t.Fatal("formal participation count", n, err)
	}
	if err := tx.Table("product_acceptance_claims").Where("requirement_id IN ?", []string{identity(202), identity(203), identity(205), identity(206), identity(207)}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("excluded source consumed participation", n, err)
	}
	// Replay at the original bootstrap observation does not add history/decisions.
	var before, after int64
	if err := tx.Table("product_acceptance_candidate_revisions").Where("requirement_id IN ?", expected).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	observed = cutoff.Add(-time.Minute)
	bootstrap()
	if err := tx.Table("product_acceptance_candidate_revisions").Where("requirement_id IN ?", expected).Count(&after).Error; err != nil || before != after {
		t.Fatal("bootstrap replay changed formal source history", before, after, err)
	}
	if completeDuringScan {
		observed = cutoff.AddDate(0, 0, 7).Add(time.Minute)
		next, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "pagination", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff.AddDate(0, 0, 7), ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 71})
		if err != nil {
			t.Fatal(err)
		}
		lease, err := store.AcquireRunLease(ctx, next.ID, "page-worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := store.FreezeRun(ctx, next.ID, "page-worker", lease.FencingToken); err != nil || n != 2 {
			t.Fatal("new completions not deferred to next batch", n, err)
		}
		var nextIDs []string
		if err := tx.Table("product_acceptance_run_candidates").Where("run_id=?", next.ID).Order("requirement_id").Pluck("requirement_id", &nextIDs).Error; err != nil || !reflect.DeepEqual(nextIDs, []string{identity(203), identity(205)}) {
			t.Fatal("next batch source identities", nextIDs, err)
		}
		if err := store.SampleRun(ctx, next.ID, "page-worker", lease.FencingToken); err != nil {
			t.Fatal(err)
		}
		if err := tx.Table("product_acceptance_selections").Where("run_id=?", next.ID).Count(&n).Error; err != nil || n != 4 {
			t.Fatal("next batch role decisions", n, err)
		}
	}

}
