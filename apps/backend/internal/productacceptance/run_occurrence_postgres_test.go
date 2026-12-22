package productacceptance

import (
	"context"
	"encoding/json"
	"sort"
	"sync"

	"gateai_aicp/apps/backend/internal/model"
	"gorm.io/gorm"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSameWeekRunOccurrencesPostgres(t *testing.T) {
	tx := productionFlowDB(t)
	role, owner := uuid.NewString(), uuid.NewString()
	compactExec(t, tx, "INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", role)
	compactExec(t, tx, "INSERT INTO users(id,status) VALUES (?,'ACTIVE')", owner)
	compactExec(t, tx, "INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())", uuid.NewString(), owner, role)
	compactExec(t, tx, "INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')", owner)
	notices := 0
	store := NewStore(tx).WithTaskCreated(func(*model.Mission, []model.MissionMember) { notices++ })
	ctx := context.Background()
	monday := time.Date(2026, 11, 16, 20, 0, 0, 0, shanghai())
	friday := monday.AddDate(0, 0, 4)
	observed := monday
	store.now = func() time.Time { return observed }
	seed := func(completed time.Time) string {
		t.Helper()
		observed = completed.Add(time.Hour)
		req, _ := seedManagementCandidate(t, tx, store)
		compactExec(t, tx, "UPDATE requirements SET info_review_complexity='L4' WHERE id=?", req)
		compactExec(t, tx, "INSERT INTO resource_pool_businesses(user_id,business_id,space_id) SELECT ?,r.lead_business_id,p.space_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?", owner, req)
		compactExec(t, tx, "INSERT INTO resource_pool_business_owners(user_id,business_id) SELECT ?,lead_business_id FROM requirements WHERE id=?", owner, req)
		return req
	}
	process := func(run Run, worker string) {
		t.Helper()
		if err := store.SampleRun(ctx, run.ID, worker, run.FencingToken); err != nil {
			t.Fatal(err)
		}
		progress, err := store.ResumeRun(ctx, ResumeRunInput{RunID: run.ID, Owner: worker, FencingToken: run.FencingToken, Now: store.now, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}, func(db *gorm.DB, e Event) error {
			return db.Exec("INSERT INTO acceptance_test_events(id) VALUES (?)", e.ID).Error
		})
		if err != nil || progress.State != "completed" {
			t.Fatal("batch generation", progress, err)
		}
	}
	firstRequirement := seed(monday.Add(-time.Hour))
	observed = monday.Add(time.Minute)
	input := EstablishRunInput{Environment: "prod", PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ScheduledAt: monday, ConfigSnapshot: withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"0 20 * * 1","WeeklyPool":true}`)), Seed: 7}
	first, created, err := store.EstablishPreparedRun(ctx, input, "monday", time.Minute, nil)
	if err != nil || !created {
		t.Fatal(first, created, err)
	}
	process(first, "monday")
	if notices != 1 {
		t.Fatal("Monday must generate one Owner task", notices)
	}
	// Completions after Monday, during the week, and exactly at Friday's cutoff.
	want := []string{seed(monday.Add(time.Hour)), seed(monday.AddDate(0, 0, 2)), seed(friday)}
	futureRequirement := seed(friday.Add(time.Microsecond))
	observed = friday.Add(time.Minute)
	input.ScheduledAt = friday
	input.ConfigSnapshot = withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"0 20 * * 5","WeeklyPool":true}`))
	second, created, err := store.EstablishPreparedRun(ctx, input, "friday", time.Minute, nil)
	if err != nil || !created || second.ID == first.ID || !second.WeekStart.Equal(first.WeekStart) {
		t.Fatal("same-week new occurrence must create its own batch", second, created, err)
	}
	var pool []RunCandidate
	if err := tx.Where("run_id=?", second.ID).Find(&pool).Error; err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range pool {
		if row.RequirementID == futureRequirement {
			t.Fatal("after-Friday completion entered the pool")
		}
		got = append(got, row.RequirementID)
	}
	sort.Strings(got)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatal("wrong Friday pool", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatal("Friday redrew Monday or missed a fresh completion", got, want)
		}
	}
	process(second, "friday")
	if notices != 4 {
		t.Fatal("Friday must create only three new tasks", notices)
	}
	// The same instant in another timezone must not redraw, overwrite, or notify.
	replay := input
	replay.ScheduledAt = friday.UTC()
	replay.Seed = 99
	replay.ConfigSnapshot = withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"0 20 * * 5","WeeklyPool":true,"Enabled":false}`))
	again, created, err := store.EstablishPreparedRun(ctx, replay, "replica", time.Minute, nil)
	if err != nil || created || again.ID != second.ID || string(again.ConfigSnapshot) != string(second.ConfigSnapshot) || string(again.RandomState) != string(second.RandomState) || notices != 4 {
		t.Fatal("same occurrence changed original batch or duplicated tasks", again, created, err)
	}
	for _, req := range append(want, firstRequirement) {
		var tasks, claims int64
		if err := tx.Table("mission_acceptance_records").Where("requirement_id=? AND role='owner'", req).Count(&tasks).Error; err != nil || tasks != 1 {
			t.Fatal("requirement must have exactly one generated Owner task", req, tasks, err)
		}
		if err := tx.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", req).Count(&claims).Error; err != nil || claims != 1 {
			t.Fatal("participation claim lost", req, claims, err)
		}
	}
}

func TestRunOccurrenceMigrationPostgres(t *testing.T) {
	tx := productionBaseDB(t, true)
	ctx := context.Background()
	id := uuid.NewString()
	compactExec(t, tx, "INSERT INTO product_acceptance_runs(id,environment,policy_key,week_start,scheduled_at,cutoff_at,config_snapshot,algorithm_version,random_state,initial_week_start) VALUES ('"+id+"','prod','weekly-v1','2026-11-16','2026-11-16 20:00+08','2026-11-16 20:00+08','{}','existing','{\"seed\":7}','2026-11-02')")
	read := func() string {
		t.Helper()
		var body string
		if err := tx.Raw("SELECT row_to_json(r)::text FROM product_acceptance_runs r WHERE id=?", id).Scan(&body).Error; err != nil {
			t.Fatal(err)
		}
		return body
	}
	before := read()
	migration := compactSQL(t, "../../sql/migrations/20261120_product_acceptance_run_occurrence.sql")
	compactExec(t, tx, migration)
	compactExec(t, tx, migration)
	if after := read(); after != before {
		t.Fatal("migration changed the existing batch", before, after)
	}
	input := EstablishRunInput{Environment: "prod", PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 20, 20, 0, 0, 0, shanghai()), ConfigSnapshot: json.RawMessage(`{"Schedule":"0 20 * * 5"}`), Seed: 9}
	run, created, err := NewStore(tx).EstablishRun(ctx, input)
	if err != nil || !created || run.ID == id {
		t.Fatal("upgraded schema rejected a later same-week occurrence", run, created, err)
	}
	again, created, err := NewStore(tx).EstablishRun(ctx, input)
	if err != nil || created || again.ID != run.ID {
		t.Fatal("upgraded schema lost occurrence uniqueness", again, created, err)
	}
}

func TestConcurrentRunOccurrencePostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	ctx := context.Background()
	input := EstablishRunInput{Environment: "occurrence-" + uuid.NewString(), PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 20, 20, 0, 0, 0, shanghai()), ConfigSnapshot: json.RawMessage(`{"Schedule":"0 20 * * 5"}`), Seed: 9}
	t.Cleanup(func() {
		if err := db.Where("environment=?", input.Environment).Delete(&Run{}).Error; err != nil {
			t.Error(err)
		}
	})
	type result struct {
		run     Run
		created bool
		err     error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < cap(results); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run, created, err := NewStore(db).EstablishRun(ctx, input)
			results <- result{run, created, err}
		}()
	}
	wg.Wait()
	close(results)
	winners, id := 0, ""
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if id != "" && id != r.run.ID {
			t.Fatal("replicas established different batches", id, r.run.ID)
		}
		id = r.run.ID
		if r.created {
			winners++
		}
	}
	if winners != 1 {
		t.Fatal("expected exactly one batch creator", winners)
	}
}
