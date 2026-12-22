package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The release's expression indexes are installed before data is inserted. This
// also exercises fresh/stale planner statistics, as on a newly enabled console.
// All data lives in a marked disposable database and is rolled back.
func TestWeeklyPoolLargeDatasetPostgres(t *testing.T) {
	for _, statistics := range []string{"fresh", "analyzed"} {
		t.Run(statistics, func(t *testing.T) { testWeeklyPoolLargeDataset(t, statistics == "analyzed") })
	}
}

func testWeeklyPoolLargeDataset(t *testing.T, analyze bool) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) { t.Helper(); compactExec(t, tx, q, args...) }
	cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	store := NewStore(tx)
	store.now = func() time.Time { return cutoff }
	seed, pd := seedManagementCandidate(t, tx, store)
	var space string
	if err := tx.Raw(`SELECT p.space_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, seed).Scan(&space).Error; err != nil {
		t.Fatal(err)
	}
	// 12,000 requirements, 120,000 unrelated tasks/nodes, plus 401 PD tasks.
	// Qualified rows are sparse and include both sides of a 200-row boundary.
	exec(`INSERT INTO requirements(id,requirement_no,title,requirement_type,project_id,lead_business_id,info_review_complexity,created_by)
 SELECT ('a0000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,'REQ-SCALE-'||i,'scale','PRODUCT',r.project_id,r.lead_business_id,'L3',r.created_by
 FROM generate_series(1,12000) i CROSS JOIN requirements r WHERE r.id=?`, seed)
	exec(`INSERT INTO requirement_nodes(id,title)
 SELECT ('20000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,'研发' FROM generate_series(1,120000) i`)
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,title,work_item_type,status,completed_at)
 SELECT ('30000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,
 'a0000000-0000-4000-8000-'||lpad(((i-1)/10+1)::text,12,'0'),
 '20000000-0000-4000-8000-'||lpad(i::text,12,'0'),'研发任务','task','completed',? FROM generate_series(1,120000) i`, cutoff)
	exec(`CREATE TEMP TABLE scale_targets(id uuid PRIMARY KEY) ON COMMIT DROP;
 INSERT INTO scale_targets SELECT ('a0000000-0000-4000-8000-'||lpad(
 (CASE WHEN i=1 THEN 200 WHEN i=2 THEN 201 WHEN i=401 THEN 12000 ELSE 800+(i-2)*28 END)::text,12,'0'))::uuid
 FROM generate_series(1,401) i`)
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type)
 SELECT gen_random_uuid(),s.id,p.user_id,p.role_id,true,'PARTICIPANT' FROM scale_targets s
 CROSS JOIN requirement_participants p WHERE p.requirement_id=?`, seed)
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at)
 SELECT s.id,upper(s.id::text),upper(w.requirement_node_id),w.assignee_user_id,'PD验收','task','completed',w.completed_at
 FROM scale_targets s CROSS JOIN work_items w WHERE w.requirement_id=? AND w.title='PD验收'`, seed)
	exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by)
 SELECT gen_random_uuid(),s.id,s.id,'test','{"resultHtml":"<p>ok</p>"}',1,1,?,'{"resultHtml":"<p>ok</p>"}',? FROM scale_targets s`, cutoff.Add(-2*time.Hour), pd)
	// Exclude the seed from the product scope so the expected set is exact.
	exec(`UPDATE requirements SET requirement_type='QUICK_OPT' WHERE id=?`, seed)
	if analyze {
		exec(`ANALYZE requirements; ANALYZE work_items; ANALYZE requirement_nodes`)
	}
	sourceDigest := func() string {
		t.Helper()
		var digest string
		if err := tx.Raw(`SELECT md5(string_agg(digest,'' ORDER BY name)) FROM (
 SELECT 'requirements' AS name,md5(string_agg(md5(row_to_json(r)::text),'' ORDER BY id)) AS digest FROM requirements r
 UNION ALL SELECT 'tasks',md5(string_agg(md5(row_to_json(w)::text),'' ORDER BY id)) FROM work_items w
 UNION ALL SELECT 'reports',md5(string_agg(md5(row_to_json(a)::text),'' ORDER BY id)) FROM work_item_acceptance_reports a
 UNION ALL SELECT 'missions',COALESCE(md5(string_agg(md5(row_to_json(m)::text),'' ORDER BY id)),'') FROM missions m
 ) original`).Scan(&digest).Error; err != nil {
			t.Fatal(err)
		}
		return digest
	}
	before := sourceDigest()
	cfg, _ := json.Marshal(SourceOptions{SpaceIDs: []string{space}, Schedule: "17:00"})
	run, _, err := store.EstablishRun(context.Background(), EstablishRunInput{Environment: "pre", PolicyKey: TestBenchPolicyPrefix + "scale", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: cfg, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(context.Background(), run.ID, "scale-worker", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// A single page may not monopolize the database for the gateway's 60s.
	exec(`SET LOCAL statement_timeout='5s'`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started := time.Now()
	n, err := store.FreezeRun(ctx, run.ID, "scale-worker", lease.FencingToken)
	if err != nil || n != 401 {
		t.Fatalf("large pool: got %d, want 401, elapsed %s: %v", n, time.Since(started), err)
	}
	t.Logf("12,000 requirements / 120,000 background tasks + 401 PD tasks: froze %d in %s", n, time.Since(started))
	var mismatch int64
	if err := tx.Raw(`SELECT count(*) FROM (
 (SELECT id FROM scale_targets EXCEPT SELECT requirement_id FROM product_acceptance_run_candidates WHERE run_id=?)
 UNION ALL (SELECT requirement_id FROM product_acceptance_run_candidates WHERE run_id=? EXCEPT SELECT id FROM scale_targets)
 ) difference`, run.ID, run.ID).Scan(&mismatch).Error; err != nil || mismatch != 0 {
		t.Fatal("missing or extra requirements", mismatch, err)
	}
	// The persisted pool is immutable; a retry returns it without reclaiming.
	if n, err = store.FreezeRun(ctx, run.ID, "scale-worker", lease.FencingToken); err != nil || n != 401 {
		t.Fatal("frozen retry", n, err)
	}
	// A different scenario/week still cannot consume the same requirements.
	next := run
	next.ID = uuid.NewString()
	next.PolicyKey = TestBenchPolicyPrefix + "scale-other"
	next.CutoffAt = cutoff.AddDate(0, 0, 7)
	next.ScheduledAt = next.CutoffAt
	// Exercise a hash-join plan while scanning the empty remainder: the
	// planner must not rescan all 120,001 nodes once per requirement.
	exec(`SET LOCAL enable_nestloop=off; SET LOCAL jit=off`)
	started = time.Now()
	if err := store.Transaction(ctx, func(bound *Store) error {
		count, err := bound.freezeWeeklyRequirements(ctx, next)
		if err == nil && count != 0 {
			return fmt.Errorf("participated requirements entered another pool: %d", count)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("hash-join empty remainder: %s", time.Since(started))
	if after := sourceDigest(); before != after {
		t.Fatal("scan changed ordinary requirements, tasks, reports or missions")
	}
}
