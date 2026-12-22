package productacceptance

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testSourceChanges(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	req, pd, task, project, business, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	at := time.Date(2040, 1, 5, 9, 0, 0, 0, time.UTC) // Thursday, before the scheduled Friday.
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{pd}},
		{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
		{`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, []any{role}},
		{`INSERT INTO projects(id,space_id) VALUES (?,?)`, []any{project, uuid.NewString()}},
		{`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, []any{business}},
		{`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-SOURCE-QUEUE','source',?,?,'L3')`, []any{req, project, business}},
		{`INSERT INTO requirement_business_line(requirement_id,business_id,business_type) VALUES (?,?,'LEAD')`, []any{req, business}},
		{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'OWNER')`, []any{uuid.NewString(), req, pd, role}},
		{`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, []any{task, req, pd, at.Add(-time.Hour)}},
		{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by) VALUES (?,?,?,'test','{}',1,1,?,'{}',?)`, []any{uuid.NewString(), task, req, at.Add(-2 * time.Hour), pd}},
	} {
		exec(t, q.sql, q.args...)
	}
	seedRequirementScope(t, db, req)
	opts := SourceOptions{Schedule: "17:00", ReadBusinessFromNewTable: true}
	if facts, err := store.RefreshRequirement(ctx, req, at, opts); err != nil || facts.State != "eligible" {
		t.Fatal(facts, err)
	}
	job := func(t *testing.T) SourceChange {
		t.Helper()
		var change SourceChange
		if err := db.Table("product_acceptance_source_changes").Where("requirement_id=?", req).Take(&change).Error; err != nil {
			t.Fatal(err)
		}
		return change
	}
	reconcile := func(t *testing.T, at time.Time) {
		t.Helper()
		if err := store.ReconcileSourceChange(ctx, job(t), opts, at); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("project changes and rollback", func(t *testing.T) {
		old := job(t)
		tx := db.Begin()
		defer tx.Rollback()
		if err := tx.Exec(`UPDATE projects SET space_id=? WHERE id=?`, uuid.NewString(), project).Error; err != nil {
			t.Fatal(err)
		}
		var changed SourceChange
		if err := tx.Table("product_acceptance_source_changes").Where("requirement_id=?", req).Take(&changed).Error; err != nil || changed.Revision <= old.Revision {
			t.Fatal("project change not captured", changed, err)
		}
		tx.Rollback()
		if job(t).Revision != old.Revision {
			t.Fatal("rolled back source change escaped")
		}
		newSpace := uuid.NewString()
		seedCreationScope(t, db, newSpace, business)
		exec(t, `UPDATE projects SET space_id=? WHERE id=?`, newSpace, project)
		reconcile(t, at.Add(time.Minute))
		facts, err := store.previousCandidate(ctx, req)
		var space string
		db.Table("projects").Select("space_id").Where("id=?", project).Scan(&space)
		if err != nil || facts.SpaceID != space {
			t.Fatal("workspace not refreshed", facts, err)
		}
	})
	t.Run("business isolation repair and stale receipt", func(t *testing.T) {
		exec(t, `UPDATE business SET status='INACTIVE' WHERE id=?`, business)
		old := job(t)
		reconcile(t, at.Add(2*time.Minute))
		facts, err := store.previousCandidate(ctx, req)
		if err != nil || facts.State != "quarantined" {
			t.Fatal("business not isolated", facts, err)
		}
		exec(t, `UPDATE business SET status='ACTIVE' WHERE id=?`, business)
		if ok, err := store.AcknowledgeSourceChange(ctx, old); err != nil || ok {
			t.Fatal("stale receipt consumed repair", ok, err)
		}
		reconcile(t, at.AddDate(0, 0, 2))
		facts, err = store.previousCandidate(ctx, req)
		if err != nil || facts.State != "eligible" || facts.EligibleFromRunDate != "2040-01-13" {
			t.Fatal("repair backfilled current Friday", facts, err)
		}
	})
	t.Run("typed mapping delete and restore", func(t *testing.T) {
		old := job(t)
		exec(t, `UPDATE requirement_business_line SET deleted_at=clock_timestamp() WHERE requirement_id=?`, req)
		if job(t).Revision <= old.Revision {
			t.Fatal("mapping deletion not queued")
		}
		reconcile(t, at.AddDate(0, 0, 3))
		facts, err := store.previousCandidate(ctx, req)
		if err != nil || facts.State != "quarantined" {
			t.Fatal("mapping deletion missed", facts, err)
		}
		exec(t, `UPDATE requirement_business_line SET deleted_at=NULL WHERE requirement_id=?`, req)
		reconcile(t, at.AddDate(0, 0, 4))
		facts, err = store.previousCandidate(ctx, req)
		if err != nil || facts.State != "eligible" {
			t.Fatal("mapping restore missed", facts, err)
		}
	})
	t.Run("retry and durable acknowledgement", func(t *testing.T) {
		change := job(t)
		exec(t, `UPDATE product_acceptance_source_changes SET completed_revision=revision WHERE requirement_id<>?`, req)
		if err := store.RetrySourceChange(ctx, change, "private failure"); err != nil {
			t.Fatal(err)
		}
		if job(t).Attempts != 1 || job(t).LastError == nil {
			t.Fatal("failure not durable")
		}
		pending, err := store.PendingSourceChanges(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range pending {
			if row.RequirementID == req {
				t.Fatal("retry backoff ignored")
			}
		}
		if ok, err := store.AcknowledgeSourceChange(ctx, change); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if job(t).CompletedRevision != change.Revision {
			t.Fatal("ack missing")
		}
		exec(t, `UPDATE requirements SET title='renamed' WHERE id=?`, req)
		newer := job(t)
		if newer.Revision <= change.Revision || newer.Attempts != 0 {
			t.Fatal("new change not due")
		}
		if err := store.RetrySourceChange(ctx, change, "stale failure"); err != nil || job(t).Attempts != 0 {
			t.Fatal("old failure postponed new source", err)
		}
		pending, err = store.PendingSourceChanges(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range pending {
			found = found || row.RequirementID == req
		}
		if !found {
			t.Fatal("new source mutation not immediately due")
		}
	})
	t.Run("unrelated fields do not enqueue", func(t *testing.T) {
		old := job(t)
		exec(t, `UPDATE requirements SET updated_at=clock_timestamp() WHERE id=?`, req)
		exec(t, `UPDATE business SET status=status WHERE id=?`, business)
		if job(t).Revision != old.Revision {
			t.Fatal("unrelated bookkeeping enqueued qualification")
		}
	})
	t.Run("business fanout follows authoritative typed mapping", func(t *testing.T) {
		other := uuid.NewString()
		exec(t, `INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, other)
		seedRequirementScope(t, db, req, other)
		exec(t, `UPDATE requirement_business_line SET business_id=? WHERE requirement_id=? AND business_type='LEAD'`, other, req)
		reconcile(t, at.AddDate(0, 0, 4).Add(time.Hour))
		facts, err := store.previousCandidate(ctx, req)
		if err != nil || facts.BusinessID != other {
			t.Fatal("typed lead change missed", facts, err)
		}
		before := job(t)
		exec(t, `UPDATE business SET status='INACTIVE' WHERE id=?`, other)
		if job(t).Revision <= before.Revision {
			t.Fatal("typed-only business source was not queued")
		}
		reconcile(t, at.AddDate(0, 0, 4).Add(2*time.Hour))
		facts, err = store.previousCandidate(ctx, req)
		if err != nil || facts.State != "quarantined" {
			t.Fatal("typed-only business remained eligible", facts, err)
		}
		exec(t, `UPDATE business SET status='ACTIVE' WHERE id=?`, other)
		reconcile(t, at.AddDate(0, 0, 4).Add(3*time.Hour))
	})
	t.Run("parallel source refresh is idempotent", func(t *testing.T) {
		before, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		newSpace := uuid.NewString()
		seedCreationScope(t, db, newSpace, before.BusinessID)
		exec(t, `UPDATE projects SET space_id=? WHERE id=?`, newSpace, project)
		change := job(t)
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results <- store.ReconcileSourceChange(ctx, change, opts, at.AddDate(0, 0, 5))
			}()
		}
		wg.Wait()
		close(results)
		for err := range results {
			if err != nil {
				t.Fatal(err)
			}
		}
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.Revision != before.Revision+1 {
			t.Fatal("duplicate source revision", before, after, err)
		}
	})
	t.Run("deleted source isolation is idempotent", func(t *testing.T) {
		exec(t, `DELETE FROM requirements WHERE id=?`, req)
		reconcile(t, at.AddDate(0, 0, 6))
		before, err := store.previousCandidate(ctx, req)
		if err != nil || before.State != "paused" || before.Reason != "requirement_deleted" {
			t.Fatal("deleted source not isolated", before, err)
		}
		reconcile(t, at.AddDate(0, 0, 6).Add(time.Minute))
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.Revision != before.Revision {
			t.Fatal("deleted source churned", after, err)
		}
		exec(t, `INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-SOURCE-QUEUE','restored',?,?,'L3')`, req, project, business)
		reconcile(t, at.AddDate(0, 0, 7))
	})
	t.Run("space changes queue atomically and repair qualification", func(t *testing.T) {
		facts, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		before := job(t)
		tx := db.Begin()
		defer tx.Rollback()
		if err := tx.Exec(`UPDATE spaces SET status='INACTIVE' WHERE id=?`, facts.SpaceID).Error; err != nil {
			t.Fatal(err)
		}
		var inside SourceChange
		if err := tx.Table("product_acceptance_source_changes").Where("requirement_id=?", req).Take(&inside).Error; err != nil || inside.Revision <= before.Revision {
			t.Fatal("space invalidation not queued", inside, err)
		}
		tx.Rollback()
		if job(t).Revision != before.Revision {
			t.Fatal("rolled back space event escaped")
		}
		exec(t, `UPDATE spaces SET status='INACTIVE' WHERE id=?`, facts.SpaceID)
		reconcile(t, at.AddDate(0, 0, 7).Add(time.Hour))
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.State != "quarantined" || after.Reason != "workspace_missing" {
			t.Fatal("inactive space remained eligible", after, err)
		}
		exec(t, `UPDATE spaces SET status='ACTIVE' WHERE id=?`, facts.SpaceID)
		reconcile(t, at.AddDate(0, 0, 7).Add(2*time.Hour))
		after, err = store.previousCandidate(ctx, req)
		if err != nil || after.State != "eligible" {
			t.Fatal("space repair missed", after, err)
		}
	})
	t.Run("space binding delete and restore queues", func(t *testing.T) {
		facts, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		before := job(t)
		exec(t, `UPDATE space_business SET deleted_at=clock_timestamp() WHERE space_id=? AND business_id=?`, facts.SpaceID, facts.BusinessID)
		if job(t).Revision <= before.Revision {
			t.Fatal("binding invalidation not queued")
		}
		reconcile(t, at.AddDate(0, 0, 7).Add(3*time.Hour))
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.State != "quarantined" || after.Reason != "business_workspace_mismatch" {
			t.Fatal("unbound source remained eligible", after, err)
		}
		exec(t, `UPDATE space_business SET deleted_at=NULL WHERE space_id=? AND business_id=?`, facts.SpaceID, facts.BusinessID)
		reconcile(t, at.AddDate(0, 0, 7).Add(4*time.Hour))
		after, err = store.previousCandidate(ctx, req)
		if err != nil || after.State != "eligible" {
			t.Fatal("binding repair missed", after, err)
		}
	})
	t.Run("formal claim freezes source", func(t *testing.T) {
		before, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Transaction(ctx, func(tx *Store) error {
			_, _, err := tx.Claim(ctx, Claim{RequirementID: req, Source: "manual", State: "committed"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		exec(t, `UPDATE projects SET deleted_at=clock_timestamp() WHERE id=?`, project)
		reconcile(t, at.AddDate(0, 0, 8))
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.Revision != before.Revision {
			t.Fatal("formal facts changed", after, err)
		}
	})
	t.Run("missing storage is an error", func(t *testing.T) {
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`ALTER TABLE product_acceptance_source_changes RENAME TO acceptance_hidden_source_changes`).Error; err != nil {
				return err
			}
			if _, err := NewStore(tx).PendingSourceChanges(ctx, 1); err == nil {
				t.Error("missing source storage treated as empty")
			}
			return errors.New("rollback fixture")
		})
		if err == nil {
			t.Fatal("fixture committed")
		}
	})
}
