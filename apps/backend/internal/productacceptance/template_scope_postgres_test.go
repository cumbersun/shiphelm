package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTemplateKeyPoolPostgres(t *testing.T) {
	db := productionFlowDB(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE requirements ADD COLUMN IF NOT EXISTS template_id uuid")
	exec("CREATE TEMP TABLE requirement_templates(id uuid PRIMARY KEY,template_key text) ON COMMIT DROP")
	exec("INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')", uuid.NewString())
	store := NewStore(db)
	cutoff := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return cutoff.Add(time.Minute) }
	req, _ := seedManagementCandidate(t, db, store)
	template := uuid.NewString()
	exec("INSERT INTO requirement_templates VALUES (?,'new_prd')", template)
	exec("UPDATE requirements SET template_id=?,template_name_snapshot='新产品需求' WHERE id=?", template, req)
	keys := []string{"new_prd", "new_prd_2"}
	ctx := context.Background()
	var space string
	for _, key := range []string{"new_prd", "new_prd_2", "quick_opt_0825", ""} {
		exec("UPDATE requirement_templates SET template_key=? WHERE id=?", key, template)
		facts, err := store.RefreshRequirement(ctx, req, store.now(), SourceOptions{TemplateKeys: keys})
		if err != nil {
			t.Fatal(err)
		}
		if key == "new_prd" || key == "new_prd_2" {
			if facts == nil || facts.State != "eligible" {
				t.Fatalf("configured template %s not eligible: %+v", key, facts)
			}
			space = facts.SpaceID
		} else if facts != nil {
			t.Fatalf("unconfigured template admitted: %+v", facts)
		}
	}
	exec("UPDATE requirement_templates SET template_key='new_prd' WHERE id=?", template)
	exec("UPDATE requirements SET template_name_snapshot='随意修改展示名' WHERE id=?", req)
	facts, err := store.RefreshRequirement(ctx, req, store.now(), SourceOptions{TemplateKeys: keys})
	if err != nil || facts == nil || facts.State != "eligible" {
		t.Fatal("display name changed qualification", facts, err)
	}
	facts, err = store.RefreshRequirement(ctx, req, store.now(), SourceOptions{TemplateKeys: []string{}})
	if err != nil || facts != nil {
		t.Fatal("empty list must exclude", facts, err)
	}
	config, _ := json.Marshal(SourceOptions{TemplateKeys: keys, SpaceIDs: []string{space}, Schedule: "17:00"})
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + uuid.NewString(), InitialWeekStart: "2026-11-16", ScheduledAt: cutoff, ConfigSnapshot: config, Seed: 37})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "key-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	count, err := store.FreezeRun(ctx, run.ID, "key-worker", lease.FencingToken)
	if err != nil || count != 1 {
		t.Fatal("configured requirement did not enter frozen pool", count, err)
	}
	var frozen int64
	if err := db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, req).Count(&frozen).Error; err != nil || frozen != 1 {
		t.Fatal(frozen, err)
	}
}
