package productacceptance

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testIdentityInvalidations(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	req, user, role, node, task, project, business := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(t, `INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, user)
	exec(t, `INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, user)
	exec(t, `INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, role)
	exec(t, `INSERT INTO projects(id,space_id) VALUES (?,?)`, project, uuid.NewString())
	exec(t, `INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(t, `INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-IDENTITY','identity',?,?,'L2')`, req, project, business)
	exec(t, `INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'OWNER')`, uuid.NewString(), req, user, role)
	exec(t, `INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, node)
	exec(t, `INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','requirement','completed','2026-11-05T10:00:00Z')`, task, req, node, user)
	exec(t, `INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by) VALUES (?,?,?,'test','{}',1,1,'2026-11-05T09:00:00Z','{}',?)`, uuid.NewString(), task, req, user)
	observed := time.Date(2026, 11, 5, 11, 0, 0, 0, time.UTC)
	opts := SourceOptions{Schedule: "17:00"}
	seedRequirementScope(t, db, req)
	if facts, err := store.RefreshRequirement(ctx, req, observed, opts); err != nil || facts.State != "eligible" {
		t.Fatal("identity fixture", facts, err)
	}
	job := func(t *testing.T) IdentityChange {
		t.Helper()
		var row IdentityChange
		if err := db.Table("product_acceptance_identity_changes").Where("user_id=?", user).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	t.Run("profile mutation queues atomically", func(t *testing.T) {
		before := job(t)
		tx := db.Begin()
		if err := tx.Exec(`UPDATE resource_pool_profiles SET employment_status='INACTIVE' WHERE user_id=?`, user).Error; err != nil {
			t.Fatal(err)
		}
		var revision int64
		if err := tx.Table("product_acceptance_identity_changes").Select("revision").Where("user_id=?", user).Scan(&revision).Error; err != nil || revision <= before.Revision {
			t.Fatal("change not captured", revision, err)
		}
		tx.Rollback()
		if job(t).Revision != before.Revision {
			t.Fatal("rolled-back identity event committed")
		}
	})
	t.Run("deactivate repair and stale acknowledgement", func(t *testing.T) {
		exec(t, `UPDATE resource_pool_profiles SET employment_status='INACTIVE' WHERE user_id=?`, user)
		inactive := job(t)
		if err := store.ReconcileIdentityChange(ctx, inactive, opts, func() time.Time { return observed.Add(time.Hour) }); err != nil {
			t.Fatal(err)
		}
		facts, err := store.previousCandidate(ctx, req)
		if err != nil || facts.State != "quarantined" {
			t.Fatal("inactive source remained eligible", facts, err)
		}
		exec(t, `UPDATE resource_pool_profiles SET employment_status='ACTIVE' WHERE user_id=?`, user)
		active := job(t)
		if active.Revision <= inactive.Revision {
			t.Fatal("identity revision reused")
		}
		if ok, err := store.AcknowledgeIdentityChange(ctx, inactive); err != nil || ok {
			t.Fatal("old acknowledgement consumed repair", ok, err)
		}
		if err := store.ReconcileIdentityChange(ctx, active, opts, func() time.Time { return observed.Add(2 * time.Hour) }); err != nil {
			t.Fatal(err)
		}
		facts, err = store.previousCandidate(ctx, req)
		if err != nil || facts.State != "eligible" {
			t.Fatal("repaired source not refreshed", facts, err)
		}
		if ok, err := store.AcknowledgeIdentityChange(ctx, active); err != nil || !ok {
			t.Fatal("repair acknowledgement", ok, err)
		}
		if job(t).CompletedRevision != active.Revision {
			t.Fatal("acknowledgement not persisted")
		}
	})
	t.Run("retry preserves new version and completed rows", func(t *testing.T) {
		exec(t, `UPDATE product_acceptance_identity_changes SET completed_revision=revision WHERE user_id<>?`, user)
		exec(t, `UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, user)
		old := job(t)
		if err := store.RetryIdentityChange(ctx, old, "private dependency failure"); err != nil {
			t.Fatal(err)
		}
		if current := job(t); current.Attempts != 1 || current.LastError == nil {
			t.Fatal("retry not persisted", current)
		}
		pending, err := store.PendingIdentityChanges(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range pending {
			if row.UserID == user {
				t.Fatal("backoff ignored")
			}
		}
		exec(t, `UPDATE resource_pool_profiles SET in_sync_scope=true WHERE user_id=?`, user)
		current := job(t)
		if current.Revision <= old.Revision || current.Attempts != 0 || current.LastError != nil {
			t.Fatal("new mutation did not reset retry", current)
		}
		if err := store.RetryIdentityChange(ctx, old, "obsolete failure"); err != nil {
			t.Fatal(err)
		}
		if job(t).Attempts != 0 {
			t.Fatal("old retry postponed newer change")
		}
		pending, err = store.PendingIdentityChanges(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range pending {
			found = found || row.UserID == user
		}
		if !found {
			t.Fatal("new mutation not due")
		}
	})
	t.Run("parallel reconciliation is idempotent", func(t *testing.T) {
		exec(t, `UPDATE resource_pool_profiles SET employment_status='INACTIVE' WHERE user_id=?`, user)
		change := job(t)
		before, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		errors := make(chan error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := store.ReconcileIdentityChange(ctx, change, opts, func() time.Time { return observed.Add(3 * time.Hour) })
				if err == nil {
					_, err = store.AcknowledgeIdentityChange(ctx, change)
				}
				errors <- err
			}()
		}
		wg.Wait()
		close(errors)
		for err := range errors {
			if err != nil {
				t.Fatal(err)
			}
		}
		after, err := store.previousCandidate(ctx, req)
		if err != nil || after.Revision != before.Revision+1 || after.State != "quarantined" {
			t.Fatal("parallel duplicate revision", before, after, err)
		}
		exec(t, `UPDATE resource_pool_profiles SET employment_status='ACTIVE' WHERE user_id=?`, user)
		if err := store.ReconcileIdentityChange(ctx, job(t), opts, func() time.Time { return observed.Add(4 * time.Hour) }); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unrelated user field does not enqueue", func(t *testing.T) {
		before := job(t)
		exec(t, `UPDATE users SET username='display only' WHERE id=?`, user)
		if job(t).Revision != before.Revision {
			t.Fatal("name update enqueued eligibility work")
		}
	})
	t.Run("global role assignment queues", func(t *testing.T) {
		before := job(t)
		exec(t, `INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, uuid.NewString(), user, role)
		if job(t).Revision <= before.Revision {
			t.Fatal("role assignment missed")
		}
	})
	t.Run("role changes and soft deletion enqueue", func(t *testing.T) {
		before := job(t)
		exec(t, `UPDATE roles SET status='INACTIVE' WHERE id=?`, role)
		if job(t).Revision <= before.Revision {
			t.Fatal("participant role change missed")
		}
		exec(t, `UPDATE roles SET status='ACTIVE' WHERE id=?`, role)
		before = job(t)
		exec(t, `UPDATE users SET deleted_at=now() WHERE id=?`, user)
		if job(t).Revision <= before.Revision {
			t.Fatal("account deletion missed")
		}
		exec(t, `UPDATE users SET deleted_at=NULL WHERE id=?`, user)
	})
	t.Run("hard deleted source isolation is idempotent", func(t *testing.T) {
		ghost, ghostTask := uuid.NewString(), uuid.NewString()
		exec(t, `INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) SELECT ?,'REQ-DELETED',title,project_id,lead_business_id,info_review_complexity FROM requirements WHERE id=?`, ghost, req)
		exec(t, `INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'OWNER')`, uuid.NewString(), ghost, user, role)
		exec(t, `INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) SELECT ?,?,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at FROM work_items WHERE id=?`, ghostTask, ghost, task)
		exec(t, `INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by) SELECT ?,?,?,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by FROM work_item_acceptance_reports WHERE work_item_id=?`, uuid.NewString(), ghostTask, ghost, task)
		if facts, err := store.RefreshRequirement(ctx, ghost, observed.Add(5*time.Hour), opts); err != nil || facts.State != "eligible" {
			t.Fatal("deleted fixture invalid", facts, err)
		}
		exec(t, `DELETE FROM requirements WHERE id=?`, ghost)
		change := job(t)
		refresh := func() {
			t.Helper()
			if err := store.ReconcileIdentityChange(ctx, change, opts, func() time.Time { return observed.Add(6 * time.Hour) }); err != nil {
				t.Fatal(err)
			}
		}
		refresh()
		before, err := store.previousCandidate(ctx, ghost)
		if err != nil || before.State != "paused" || before.Reason != "requirement_deleted" {
			t.Fatal("deleted source not isolated", before, err)
		}
		refresh()
		after, err := store.previousCandidate(ctx, ghost)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatal("duplicate deleted isolation changed revision", before, after, err)
		}
	})
	t.Run("frozen facts survive identity changes", func(t *testing.T) {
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
		exec(t, `UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, user)
		if err := store.ReconcileIdentityChange(ctx, job(t), opts, func() time.Time { return observed.Add(5 * time.Hour) }); err != nil {
			t.Fatal(err)
		}
		after, err := store.previousCandidate(ctx, req)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatal("identity repair changed committed facts", err)
		}
	})

	t.Run("missing invalidation storage is an error", func(t *testing.T) {
		tx := db.Begin()
		defer tx.Rollback()
		if err := tx.Exec(`ALTER TABLE product_acceptance_identity_changes RENAME TO acceptance_test_hidden_identity`).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := NewStore(tx).PendingIdentityChanges(ctx, 1); err == nil {
			t.Fatal("missing storage became empty queue")
		}
		tx.Rollback()
	})

}
