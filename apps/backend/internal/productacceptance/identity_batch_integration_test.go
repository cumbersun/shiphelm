package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testIdentityBatchBoundary(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	cutoff := time.Date(2031, 1, 3, 9, 0, 0, 0, time.UTC)
	opts := SourceOptions{Schedule: "17:00"}
	makeSource := func(t *testing.T) (string, string) {
		t.Helper()
		req, pd, task, project, business, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{pd}},
			{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
			{`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, []any{role}},
			{`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, []any{business}},
			{`INSERT INTO projects(id,space_id) VALUES (?,?)`, []any{project, uuid.NewString()}},
			{`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-BOUNDARY','original label',?,?,'L3')`, []any{req, project, business}},
			{`INSERT INTO requirement_business_line(requirement_id,business_id,business_type) VALUES (?,?,'LEAD')`, []any{req, business}},
			{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'OWNER')`, []any{uuid.NewString(), req, pd, role}},
			{`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, []any{task, req, pd, cutoff.Add(-24 * time.Hour)}},
			{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by) VALUES (?,?,?,'test','{}',1,1,?,'{}',?)`, []any{uuid.NewString(), task, req, cutoff.Add(-25 * time.Hour), pd}},
		} {
			if err := db.Exec(q.sql, q.args...).Error; err != nil {
				t.Fatal(err)
			}
		}
		seedRequirementScope(t, db, req)
		if facts, err := NewStore(db).RefreshRequirement(ctx, req, cutoff.Add(-time.Hour), opts); err != nil || facts.State != "eligible" {
			t.Fatal("boundary fixture", facts, err)
		}
		return req, pd
	}
	newRun := func(t *testing.T, store *Store, at time.Time, readTyped ...bool) (Run, int64) {
		t.Helper()
		config, err := json.Marshal(map[string]any{"Schedule": "17:00", "RevalidateSources": true, "ReadBusinessFromNewTable": len(readTyped) > 0 && readTyped[0]})
		if err != nil {
			t.Fatal(err)
		}
		run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "identity-boundary-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: cutoff.AddDate(0, 0, -4).In(shanghai()).Format("2006-01-02"), ScheduledAt: at, ConfigSnapshot: config, Seed: 123})
		if err != nil {
			t.Fatal(err)
		}
		lease, err := store.AcquireRunLease(ctx, run.ID, "boundary-worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return run, lease.FencingToken
	}
	t.Run("repair after cutoff cannot return to frozen pool", func(t *testing.T) {
		req, pd := makeSource(t)
		store := NewStore(db)
		store.now = func() time.Time { return cutoff.Add(time.Minute) }
		run, fence := newRun(t, store, cutoff)
		if _, err := store.FreezeRun(ctx, run.ID, "boundary-worker", fence); err != nil {
			t.Fatal(err)
		}
		for i, state := range []string{"INACTIVE", "ACTIVE"} {
			if err := db.Exec(`UPDATE resource_pool_profiles SET employment_status=? WHERE user_id=?`, state, pd).Error; err != nil {
				t.Fatal(err)
			}
			var change IdentityChange
			if err := db.Table("product_acceptance_identity_changes").Where("user_id=?", pd).Take(&change).Error; err != nil {
				t.Fatal(err)
			}
			if err := store.ReconcileIdentityChange(ctx, change, opts, func() time.Time { return cutoff.Add(time.Duration(i+2) * time.Minute) }); err != nil {
				t.Fatal(err)
			}
		}
		store.now = func() time.Time { return cutoff.Add(4 * time.Minute) }
		if err := store.SampleRun(ctx, run.ID, "boundary-worker", fence); !errors.Is(err, ErrStaleCandidate) {
			t.Fatal("repaired candidate remained in frozen denominator", err)
		}
		var claims int64
		db.Table("product_acceptance_claims").Where("requirement_id=?", req).Count(&claims)
		if claims != 0 {
			t.Fatal("stale computation kept participation")
		}
		for _, table := range []string{"product_acceptance_selections", "product_acceptance_run_candidates"} {
			var n int64
			if err := db.Table(table).Where("run_id=?", run.ID).Count(&n).Error; err != nil || n != 0 {
				t.Fatal("stale computation retained private decisions", table, n, err)
			}
		}
		var retained Run
		if err := db.First(&retained, "id=?", run.ID).Error; err != nil || string(retained.RandomState) != string(run.RandomState) || retained.CandidateSnapshotComplete {
			t.Fatal("stale computation changed seed or retained snapshot", retained, err)
		}
		if _, err := store.FreezeRun(ctx, run.ID, "boundary-worker", fence); err != nil {
			t.Fatal(err)
		}
		var count int64
		db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, req).Count(&count)
		if count != 0 {
			t.Fatal("after-cutoff repair reentered original batch")
		}
		store.now = func() time.Time { return cutoff.AddDate(0, 0, 7).Add(time.Minute) }
		next, nextFence := newRun(t, store, cutoff.AddDate(0, 0, 7))
		if _, err := store.FreezeRun(ctx, next.ID, "boundary-worker", nextFence); err != nil {
			t.Fatal(err)
		}
		db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", next.ID, req).Count(&count)
		if count != 1 {
			t.Fatal("repair did not enter later batch")
		}
	})
	for _, before := range []bool{true, false} {
		t.Run(fmt.Sprintf("repair before first freeze beforeCutoff=%t", before), func(t *testing.T) {
			req, pd := makeSource(t)
			store := NewStore(db)
			store.now = func() time.Time { return cutoff.Add(4 * time.Minute) }
			observed := cutoff.Add(-30 * time.Minute)
			if !before {
				observed = cutoff.Add(time.Minute)
			}
			for i, state := range []string{"INACTIVE", "ACTIVE"} {
				if err := db.Exec(`UPDATE resource_pool_profiles SET employment_status=? WHERE user_id=?`, state, pd).Error; err != nil {
					t.Fatal(err)
				}
				if _, err := store.RefreshRequirement(ctx, req, observed.Add(time.Duration(i)*time.Minute), opts); err != nil {
					t.Fatal(err)
				}
			}
			run, fence := newRun(t, store, cutoff)
			if _, err := store.FreezeRun(ctx, run.ID, "boundary-worker", fence); err != nil {
				t.Fatal(err)
			}
			var count int64
			if err := db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, req).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			want := int64(0)
			if before {
				want = 1
			}
			if count != want {
				t.Fatal("repair eligibility crossed cutoff", before, count)
			}
		})
	}
	t.Run("label change preserves eligibility date", func(t *testing.T) {
		req, _ := makeSource(t)
		store := NewStore(db)
		before, err := store.previousCandidate(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE requirements SET title='renamed label' WHERE id=?`, req).Error; err != nil {
			t.Fatal(err)
		}
		after, err := store.RefreshRequirement(ctx, req, cutoff.Add(time.Minute), opts)
		if err != nil || after.EligibleFromRunDate != before.EligibleFromRunDate {
			t.Fatal("label edit postponed eligible source", before, after, err)
		}
	})
	t.Run("same-space project replacement protects current provenance", func(t *testing.T) {
		req, _ := makeSource(t)
		store := NewStore(db)
		store.now = func() time.Time { return cutoff.Add(time.Minute) }
		run, fence := newRun(t, store, cutoff)
		if _, err := store.FreezeRun(ctx, run.ID, "boundary-worker", fence); err != nil {
			t.Fatal(err)
		}
		testProjectSwapDuringSampling(t, db, store, run, fence, req, cutoff.Add(30*time.Second))
	})
	for _, kind := range []string{"profile", "account", "role", "task role", "business", "project space", "typed lead business", "scope space", "scope binding", "requirement grade"} {
		t.Run(kind+" mutation cannot pass final source validation", func(t *testing.T) {
			req, pd := makeSource(t)
			if kind == "task role" {
				other, role, task := uuid.NewString(), uuid.NewString(), uuid.NewString()
				for _, q := range []struct {
					sql  string
					args []any
				}{
					{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{other}},
					{`INSERT INTO roles(id,role_key,status) VALUES (?,'PD','ACTIVE')`, []any{role}},
					{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,false,'PARTICIPANT')`, []any{uuid.NewString(), req, other, role}},
					{`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, []any{task, req, other, cutoff.Add(-24 * time.Hour)}},
					{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by) VALUES (?,?,?,'test','{}',1,1,?,'{}',?)`, []any{uuid.NewString(), task, req, cutoff.Add(-25 * time.Hour), other}},
				} {
					if err := db.Exec(q.sql, q.args...).Error; err != nil {
						t.Fatal(err)
					}
				}
				if _, err := NewStore(db).RefreshRequirement(ctx, req, cutoff.Add(-time.Hour), opts); err != nil {
					t.Fatal(err)
				}
			}
			store := NewStore(db)
			store.now = func() time.Time { return cutoff.Add(time.Minute) }
			run, fence := newRun(t, store, cutoff, kind == "typed lead business")
			if _, err := store.FreezeRun(ctx, run.ID, "boundary-worker", fence); err != nil {
				t.Fatal(err)
			}
			key := "acceptance-boundary/" + uuid.NewString()
			held := db.Begin()
			if held.Error != nil {
				t.Fatal(held.Error)
			}
			defer held.Rollback()
			var holder int
			if err := held.Raw(`SELECT pg_backend_pid()`).Scan(&holder).Error; err != nil {
				t.Fatal(err)
			}
			if err := held.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, key).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_sampling_pause() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.run_id='%s'::uuid THEN PERFORM pg_advisory_xact_lock(hashtextextended('%s',0)); END IF; RETURN NEW; END $$`, run.ID, key)).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`CREATE TRIGGER acceptance_test_sampling_pause BEFORE INSERT ON product_acceptance_selections FOR EACH ROW EXECUTE FUNCTION acceptance_test_sampling_pause()`).Error; err != nil {
				t.Fatal(err)
			}
			defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_sampling_pause ON product_acceptance_selections`)
			work, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sampled := make(chan error, 1)
			go func() { sampled <- store.SampleRun(work, run.ID, "boundary-worker", fence); close(sampled) }()
			defer func() { held.Rollback(); cancel(); <-sampled }()
			poll := time.NewTicker(5 * time.Millisecond)
			defer poll.Stop()
			var sampler int
			for sampler == 0 {
				if err := db.Raw(`SELECT pid FROM pg_stat_activity WHERE ?=ANY(pg_blocking_pids(pid)) LIMIT 1`, holder).Scan(&sampler).Error; err != nil {
					t.Fatal(err)
				}
				if sampler == 0 {
					select {
					case <-work.Done():
						t.Fatal("sampling did not reach barrier")
					case <-poll.C:
					}
				}
			}
			type writeResult struct {
				err       error
				sawCommit bool
			}
			written := make(chan writeResult, 1)
			writerPID := make(chan int, 1)
			go func() {
				tx := db.WithContext(work).Begin()
				defer tx.Rollback()
				if tx.Error != nil {
					written <- writeResult{err: tx.Error}
					return
				}
				var pid int
				if err := tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
					written <- writeResult{err: err}
					return
				}
				writerPID <- pid
				var err error
				switch kind {
				case "profile":
					err = tx.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, pd).Error
				case "account":
					err = tx.Exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, pd).Error
				case "role":
					err = tx.Exec(`UPDATE roles SET status='INACTIVE' WHERE id=(SELECT role_id FROM requirement_participants WHERE requirement_id=? AND is_primary LIMIT 1)`, req).Error
				case "task role":
					err = tx.Exec(`UPDATE roles SET status='INACTIVE' WHERE id=(SELECT role_id FROM requirement_participants WHERE requirement_id=? AND NOT is_primary LIMIT 1)`, req).Error
				case "business":
					err = tx.Exec(`UPDATE business SET status='INACTIVE' WHERE id=(SELECT lead_business_id FROM requirements WHERE id=?)`, req).Error
				case "project space":
					err = tx.Exec(`UPDATE projects SET space_id=? WHERE id=(SELECT project_id FROM requirements WHERE id=?)`, uuid.NewString(), req).Error
				case "typed lead business":
					err = tx.Exec(`UPDATE requirement_business_line SET deleted_at=clock_timestamp() WHERE requirement_id=? AND business_type='LEAD'`, req).Error
				case "scope space":
					err = tx.Exec(`UPDATE spaces SET status='INACTIVE' WHERE id=(SELECT p.space_id FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?)`, req).Error
				case "scope binding":
					err = tx.Exec(`UPDATE space_business SET deleted_at=clock_timestamp() WHERE (space_id,business_id)=(SELECT p.space_id,r.lead_business_id FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?)`, req).Error
				case "requirement grade":
					err = tx.Exec(`UPDATE requirements SET info_review_complexity='L4' WHERE id=?`, req).Error
				}
				var committed int64
				if err == nil {
					err = tx.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", req).Count(&committed).Error
				}
				if err == nil {
					err = tx.Commit().Error
				}
				written <- writeResult{err: err, sawCommit: committed == 1}
			}()
			var writer int
			select {
			case writer = <-writerPID:
			case result := <-written:
				t.Fatal("writer failed to start", result.err)
			case <-work.Done():
				t.Fatal("writer start timed out")
			}
			blocked := false
			for !blocked {
				select {
				case result := <-written:
					if result.err != nil {
						t.Fatal(result.err)
					}
					held.Rollback()
					if err := <-sampled; !errors.Is(err, ErrStaleCandidate) {
						t.Fatal("personnel mutation and stale sampling both committed", err)
					}
					return
				default:
				}
				if err := db.Raw(`SELECT ?=ANY(pg_blocking_pids(?))`, sampler, writer).Scan(&blocked).Error; err != nil {
					t.Fatal(err)
				}
				if !blocked {
					select {
					case <-work.Done():
						t.Fatal("writer neither blocked nor completed")
					case <-poll.C:
					}
				}
			}
			held.Rollback()
			if err := <-sampled; err != nil {
				t.Fatal("protected sampling failed", err)
			}
			select {
			case result := <-written:
				if result.err != nil || !result.sawCommit {
					t.Fatal("writer passed sampling commit boundary", result)
				}
			case <-work.Done():
				t.Fatal("writer did not resume after sampling")
			}
		})
	}

}
