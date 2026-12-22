package productacceptance

import (
	"database/sql"
	_ "github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

// Use an empty disposable PostgreSQL database. This test creates its base
// fixture only; it never drops existing schemas or touches application data.
func TestMigrationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_TEST_DSN")
	if dsn == "" {
		t.Skip("PRODUCT_ACCEPTANCE_TEST_DSN requires a disposable empty PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE public.missions (id uuid PRIMARY KEY, deleted_at timestamptz, started_at timestamptz, completed_at timestamptz, updated_at timestamptz, updated_by uuid, status text NOT NULL DEFAULT 'pending', CONSTRAINT chk_missions_status CHECK(status IN ('pending','in_progress','completed'))); INSERT INTO public.missions(id) VALUES ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')`); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("../../sql/migrations/20261102_product_acceptance_review.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatalf("migration application %d: %v", i+1, err)
		}
	}
	var kind string
	var version int
	if err = db.QueryRow(`SELECT task_type,mission_version FROM public.missions LIMIT 1`).Scan(&kind, &version); err != nil || kind != "normal" || version != 1 {
		t.Fatalf("legacy default %s %d %v", kind, version, err)
	}
	if _, err = db.Exec(`UPDATE public.missions SET status='canceled'`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE public.missions SET task_type='invalid'`); err == nil {
		t.Fatal("invalid type accepted")
	}
	_, err = db.Exec(`INSERT INTO product_acceptance_runs(id,environment,policy_key,week_start,scheduled_at,cutoff_at,config_snapshot,algorithm_version,random_state) VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','test','v1','2026-11-02',now(),now(),'{}','pd-grade-matching-v1','{}')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO product_acceptance_runs(environment,policy_key,week_start,scheduled_at,cutoff_at,config_snapshot,algorithm_version,random_state) SELECT environment,policy_key,week_start,scheduled_at,cutoff_at,config_snapshot,algorithm_version,random_state FROM product_acceptance_runs`)
	if err == nil {
		t.Fatal("duplicate weekly batch accepted")
	}
	_, err = db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id) VALUES ('cccccccc-cccc-4ccc-8ccc-cccccccccccc','automatic','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES ('cccccccc-cccc-4ccc-8ccc-cccccccccccc','manual')`)
	if err == nil {
		t.Fatal("manual arrangement bypassed global participation claim")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("schedule_observation_recovery", func(t *testing.T) { testScheduleObservationRecovery(t, gdb) })
	t.Run("missed_schedule_handling", func(t *testing.T) { testMissedScheduleHandling(t, gdb) })
	t.Run("missed_schedule_concurrency", func(t *testing.T) { testMissedScheduleConcurrency(t, gdb) })
	t.Run("claims_and_rollback", func(t *testing.T) { testClaimsAndRollback(t, gdb) })
	if err := gdb.Exec(`CREATE TABLE acceptance_test_events(id uuid PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("result_transactions", func(t *testing.T) { testResultTransactions(t, gdb) })
	if err := gdb.Exec(`ALTER TABLE missions ADD COLUMN IF NOT EXISTS started_at timestamptz, ADD COLUMN IF NOT EXISTS completed_at timestamptz, ADD COLUMN IF NOT EXISTS updated_at timestamptz, ADD COLUMN IF NOT EXISTS updated_by uuid; CREATE TABLE mission_members(id uuid PRIMARY KEY, mission_id uuid, user_id uuid, member_type text, joined_at timestamptz, sort_order integer, created_by uuid, updated_by uuid, created_at timestamptz, updated_at timestamptz, deleted_at timestamptz, CONSTRAINT uk_mission_member_unique UNIQUE(mission_id,user_id,member_type))`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`CREATE TABLE users(id uuid PRIMARY KEY,status text,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("action_transactions", func(t *testing.T) { testActionTransactions(t, gdb) })
	if err := gdb.Exec(`ALTER TABLE missions ADD COLUMN space_id uuid, ADD COLUMN mission_no text, ADD COLUMN title text, ADD COLUMN description text, ADD COLUMN priority text, ADD COLUMN iteration_id uuid, ADD COLUMN estimate_days numeric, ADD COLUMN planned_start_at timestamptz, ADD COLUMN planned_end_at timestamptz, ADD COLUMN extra jsonb, ADD COLUMN created_by uuid, ADD COLUMN created_at timestamptz, ADD COLUMN IF NOT EXISTS deleted_at timestamptz; CREATE SEQUENCE mission_no_seq; CREATE TABLE mission_business(mission_id uuid,business_id uuid,business_type text,created_at timestamptz,updated_at timestamptz,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	if !t.Run("candidate_capture", func(t *testing.T) { testCandidateCaptureAndReopen(t, gdb) }) {
		return
	}
	if err := gdb.Exec(`ALTER TABLE users ADD COLUMN user_key text, ADD COLUMN username text; CREATE TABLE user_roles(id uuid PRIMARY KEY,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz); CREATE TABLE resource_pool_businesses(user_id uuid,business_id uuid,space_id uuid); CREATE TABLE resource_pool_business_owners(user_id uuid,business_id uuid,PRIMARY KEY(user_id,business_id))`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(string(body)).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("atomic_creation", func(t *testing.T) { testMissionCreationAtomicity(t, gdb) })
	t.Run("locked_owner_qualification", func(t *testing.T) { testLockedOwnerQualification(t, gdb) })
	t.Run("immutable_evidence", func(t *testing.T) { testImmutableEvidence(t, gdb) })
	t.Run("run_identity_fencing", func(t *testing.T) { testRunIdentityAndFencing(t, gdb) })
	t.Run("recovery_cursor", func(t *testing.T) { testRecoverableRunCursor(t, gdb) })
	t.Run("batch_freeze_sampling", func(t *testing.T) { testBatchFreezeAndSampling(t, gdb) })
	t.Run("reviewer_resolution_reservations", func(t *testing.T) { testReviewerResolutionAndReservations(t, gdb) })
	t.Run("business_hierarchy_roster", func(t *testing.T) { testBusinessHierarchyRoster(t, gdb) })
	t.Run("bootstrap_candidates", func(t *testing.T) { testBootstrapCandidates(t, gdb) })
	t.Run("source_revalidation", func(t *testing.T) { testSourceRevalidation(t, gdb) })
	t.Run("delivery_persistence", func(t *testing.T) { testDeliveryPersistence(t, gdb) })
	t.Run("delivery_management", func(t *testing.T) { testDeliveryManagement(t, gdb) })
	t.Run("snapshot_authorization", func(t *testing.T) { testSnapshotReadAuthorization(t, gdb) })
	t.Run("snapshot_asset_freeze", func(t *testing.T) { testSnapshotAssetFreeze(t, gdb) })
	t.Run("management_manual_blind", func(t *testing.T) { testManagementManualAndBlindFilter(t, gdb) })
	t.Run("metadata_mutations", func(t *testing.T) { testMetadataMutations(t, gdb) })
	t.Run("management_override", func(t *testing.T) { testManagementOverride(t, gdb) })
	if err := gdb.Exec(`CREATE TABLE role_assignments(user_group_id uuid,role_type text,deleted_at timestamptz); CREATE TABLE user_group_members(user_group_id uuid,user_id uuid,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("alert_aggregation", func(t *testing.T) { testAlertAggregation(t, gdb) })
	t.Run("alert_delivery", func(t *testing.T) { testAlertDelivery(t, gdb) })
	t.Run("alert_sources", func(t *testing.T) { testAlertSources(t, gdb) })
	t.Run("identity_invalidations", func(t *testing.T) { testIdentityInvalidations(t, gdb) })
	t.Run("identity_batch_boundary", func(t *testing.T) { testIdentityBatchBoundary(t, gdb) })
	t.Run("source_changes", func(t *testing.T) { testSourceChanges(t, gdb) })
	t.Run("creation_scope", func(t *testing.T) { testCreationScope(t, gdb) })
	t.Run("owner_space", func(t *testing.T) { testOwnerSpace(t, gdb) })
	t.Run("candidate_space", func(t *testing.T) { testCandidateSpace(t, gdb) })

}
