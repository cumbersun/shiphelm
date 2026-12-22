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

func testSourceRevalidation(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return cutoff.Add(time.Minute) }
	completed := cutoff.Add(-24 * time.Hour)
	submitted := completed.Add(-time.Minute)
	business, project := uuid.NewString(), uuid.NewString()
	if err := db.Exec(`INSERT INTO business(id) VALUES (?)`, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	var role string
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' LIMIT 1`).Scan(&role).Error; err != nil {
		t.Fatal(err)
	}
	ids, pds := []string{}, []string{}
	for i := 0; i < 3; i++ {
		req, pd, task := uuid.NewString(), uuid.NewString(), uuid.NewString()
		if i == 2 {
			business = uuid.NewString()
			if err := db.Exec(`INSERT INTO business(id) VALUES (?)`, business).Error; err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, req)
		pds = append(pds, pd)
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{pd}},
			{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
			{`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-REVALIDATE','source',?,?,'L3')`, []any{req, project, business}},
			{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, []any{uuid.NewString(), req, pd, role}},
			{`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, []any{task, req, pd, completed}},
			{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"ok":true}',1,1,?,'{"ok":true}',?,?)`, []any{uuid.NewString(), task, req, submitted, pd, submitted}},
		} {
			if err := db.Exec(q.sql, q.args...).Error; err != nil {
				t.Fatal(err)
			}
		}
		seedRequirementScope(t, db, req)
		facts, err := store.RefreshRequirement(ctx, req, completed.Add(time.Minute), SourceOptions{Schedule: "17:00"})
		if err != nil || facts.State != "eligible" {
			t.Fatalf("valid source %+v %v", facts, err)
		}
	}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "revalidate-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 123})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "revalidate-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FreezeRun(ctx, run.ID, "revalidate-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	// Personnel synchronization changed without a work-item mutation hook.
	if err := db.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, pds[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "revalidate-worker", lease.FencingToken); !errors.Is(err, ErrStaleCandidate) {
		t.Fatalf("invalid PD remained in sampled denominator: %v", err)
	}
	invalidBusiness, err := store.previousCandidate(ctx, ids[2])
	if err != nil || invalidBusiness.State != "quarantined" || invalidBusiness.Reason != "business_missing" {
		t.Fatalf("inactive business still qualified %+v %v", invalidBusiness, err)
	}
	var invalidClaims int64
	if err := db.Table("product_acceptance_claims").Where("requirement_id=?", ids[0]).Count(&invalidClaims).Error; err != nil {
		t.Fatal(err)
	}
	if invalidClaims != 0 {
		t.Fatal("invalid source consumed participation")
	}
	if _, err := store.FreezeRun(ctx, run.ID, "revalidate-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "revalidate-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var selected int64
	if err := db.Table("product_acceptance_selections").Where("run_id=? AND requirement_id=?", run.ID, ids[1]).Count(&selected).Error; err != nil {
		t.Fatal(err)
	}
	if selected != 2 {
		t.Fatalf("healthy candidate blocked: %d", selected)
	}
	facts, err := store.previousCandidate(ctx, ids[0])
	if err != nil || facts.State != "quarantined" || facts.Reason != "primary_pd_invalid" {
		t.Fatalf("invalid source not isolated %+v %v", facts, err)
	}
}
