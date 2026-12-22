package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestReviewScopeSourcePostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_SCOPE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec("INSERT INTO roles(id,role_key,status) VALUES ('e0000000-0000-4000-8000-000000000001','PD','ACTIVE') ON CONFLICT DO NOTHING").Error; err != nil {
		t.Fatal(err)
	}
	store := NewStore(tx)
	req, _ := seedManagementCandidate(t, tx, store)
	for _, template := range []string{"快速优化", "技术需求", ""} {
		if err := tx.Exec("UPDATE requirements SET template_name_snapshot=? WHERE id=?", template, req).Error; err != nil {
			t.Fatal(err)
		}
		facts, err := store.RefreshRequirement(context.Background(), req, store.now(), SourceOptions{})
		if err != nil || facts != nil {
			t.Fatalf("excluded template %q: %+v %v", template, facts, err)
		}
	}
	if err := tx.Exec("UPDATE requirements SET template_name_snapshot='常规需求' WHERE id=?", req).Error; err != nil {
		t.Fatal(err)
	}

	facts, err := store.RefreshRequirement(context.Background(), req, store.now(), SourceOptions{})
	if err != nil || facts == nil || facts.LeaderReviewExcluded {
		t.Fatalf("empty configuration: %+v %v", facts, err)
	}
	child := facts.BusinessID
	root := uuid.NewString()
	if err := tx.Exec("INSERT INTO business(id,name) VALUES (?,'任意一级名称')", root).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("UPDATE business SET name='WS/API',parent_id=? WHERE id=?", root, child).Error; err != nil {
		t.Fatal(err)
	}
	missing, err := store.RefreshRequirement(context.Background(), req, store.now(), SourceOptions{ReadBusinessFromNewTable: true})
	if err != nil || missing == nil || missing.State == "eligible" {
		t.Fatalf("missing lead should remain ineligible without a SQL error: %+v %v", missing, err)
	}
	if err := tx.Exec("INSERT INTO requirement_business_line(requirement_id,business_id,business_type) VALUES (?,?,'LEAD')", req, child).Error; err != nil {
		t.Fatal(err)
	}
	for _, typed := range []bool{false, true} {
		for _, tc := range []struct {
			name                     string
			excluded, skip           BusinessScope
			admitted, leaderExcluded bool
		}{
			{"no name-based rules", BusinessScope{}, BusinessScope{}, true, false},
			{"excluded parent", BusinessScope{Level1IDs: []string{root}}, BusinessScope{}, false, false},
			{"excluded exact child", BusinessScope{Level2IDs: []string{child}}, BusinessScope{}, false, false},
			{"unrelated child", BusinessScope{Level2IDs: []string{uuid.NewString()}}, BusinessScope{}, true, false},
			{"skip parent", BusinessScope{}, BusinessScope{Level1IDs: []string{root}}, true, true},
			{"skip exact child", BusinessScope{}, BusinessScope{Level2IDs: []string{child}}, true, true},
			{"skip unrelated child", BusinessScope{}, BusinessScope{Level2IDs: []string{uuid.NewString()}}, true, false},
			{"pool exclusion takes priority", BusinessScope{Level1IDs: []string{root}}, BusinessScope{Level2IDs: []string{child}}, false, false},
		} {
			got, err := store.RefreshRequirement(context.Background(), req, store.now(), SourceOptions{ReadBusinessFromNewTable: typed, ExcludedBusinesses: tc.excluded, SkipLeaderBusinesses: tc.skip})
			if err != nil || (got != nil) != tc.admitted || (got != nil && got.LeaderReviewExcluded != tc.leaderExcluded) {
				t.Fatalf("%s typed=%v: %+v %v", tc.name, typed, got, err)
			}
		}
	}
	options := SourceOptions{SkipLeaderBusinesses: BusinessScope{Level1IDs: []string{root}}}
	facts, err = store.RefreshRequirement(context.Background(), req, store.now(), options)
	if err != nil || facts == nil || !facts.LeaderReviewExcluded {
		t.Fatalf("configured child: %+v %v", facts, err)
	}
	_, err = store.CreateManualReview(context.Background(), ManagementActor{UserID: uuid.NewString(), CanManage: true}, ManualReviewInput{RequirementID: req, Role: Leader, ReviewerID: uuid.NewString(), Reason: "manual test", IdempotencyKey: uuid.NewString()}, options, "https://example.test", nil)
	if !errors.Is(err, ErrInvalidState) {
		t.Fatalf("manual Leader exemption ignored: %v", err)
	}
	// Freeze and sample the real source facts: Owner remains, no Leader selection exists.
	ctx := context.Background()
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "scope", PolicyKey: uuid.NewString(), InitialWeekStart: "2026-11-16", ScheduledAt: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC), ConfigSnapshot: json.RawMessage(`{}`), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(facts)
	hash, _ := qualificationHash(*facts)
	if err := tx.Create(&RunCandidate{RunID: run.ID, RequirementID: req, Facts: body, QualificationHash: hash}).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state) VALUES (?,'automatic',?,'reserved')", req, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("UPDATE product_acceptance_runs SET candidate_snapshot_complete=true WHERE id=?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var roles []Role
	if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Pluck("role", &roles).Error; err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 || roles[0] != Owner {
		t.Fatalf("subsite role selections: %v", roles)
	}
	// Renaming a configured business does not alter ID-based exclusion.
	if err := tx.Exec("UPDATE business SET name='改名后' WHERE id=?", root).Error; err != nil {
		t.Fatal(err)
	}
	for _, typed := range []bool{false, true} {
		facts, err = store.RefreshRequirement(ctx, req, store.now(), SourceOptions{ReadBusinessFromNewTable: typed, ExcludedBusinesses: BusinessScope{Level1IDs: []string{root}}})
		if err != nil || facts != nil {
			t.Fatalf("renamed configured root included: %+v %v", facts, err)
		}
	}
}
