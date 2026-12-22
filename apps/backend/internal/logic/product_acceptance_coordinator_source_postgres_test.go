package logic

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Seed completed source facts, not candidates or selections. The production
// coordinator must qualify/snapshot, freeze, sample, assign and create the two
// Missions with actual Activity/notification intents. No delivery worker runs.
func TestAcceptanceCoordinatorCreatesReviewsFromPDSourcePostgres(t *testing.T) {
	testAcceptanceCoordinatorSource(t, "")
}

func TestAcceptanceCoordinatorRecoversPartialBatchAfterDaysPostgres(t *testing.T) {
	testAcceptanceCoordinatorSource(t, "generation")
}

func TestAcceptanceCoordinatorPreparedFailureDoesNotCatchUpPostgres(t *testing.T) {
	testAcceptanceCoordinatorSource(t, "establishment")
}

func testAcceptanceCoordinatorSource(t *testing.T, mode string) {
	interrupted := mode == "generation"
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_COORDINATOR_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated coordinator fixture")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_coordinator_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated coordinator fixture required", err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`)
	exec(`CREATE TABLE IF NOT EXISTS artifacts_owner_bindings(id uuid PRIMARY KEY,artifact_id uuid,owner_type text,owner_id uuid,created_at timestamptz,deleted_at timestamptz)`)
	exec(`CREATE TABLE IF NOT EXISTS task_owner_bindings(id uuid PRIMARY KEY,task_id uuid,owner_type text,owner_id uuid,created_at timestamptz,deleted_at timestamptz)`)
	var pmo, owner, leader, pdRole string
	for key, target := range map[string]*string{"pmo-key": &pmo, "owner-a": &owner, "leader-key": &leader} {
		if err := db.Raw(`SELECT id FROM users WHERE user_key=?`, key).Scan(target).Error; err != nil || *target == "" {
			t.Fatal("reviewer fixture missing", key, err)
		}
	}
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' AND status='ACTIVE' AND deleted_at IS NULL LIMIT 1`).Scan(&pdRole).Error; err != nil || pdRole == "" {
		t.Fatal("PD role missing", err)
	}
	business, space, project, pd := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, space)
	exec(`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, space, business)
	exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, space)
	exec(`INSERT INTO users(id,user_key,username,status) VALUES (?,?,?,'ACTIVE')`, pd, pd, "execution PD")
	exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, pd)
	exec(`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, owner, business, space)
	exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, owner, business)
	scheduled := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	completed := scheduled.Add(-24 * time.Hour)
	submitted := completed.Add(-time.Minute)
	type source struct{ id, state string }
	sources := []source{{uuid.NewString(), "participated"}, {uuid.NewString(), "paused"}, {uuid.NewString(), "excluded"}}
	for _, source := range sources {
		grade := "L4"
		if source.state == "excluded" {
			grade = "L1"
		}
		exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity,updated_at) VALUES (?,'REQ-COORD-SOURCE','timer source',?,?,?,?)`, source.id, project, business, grade, submitted)
		exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, uuid.NewString(), source.id, pd, pdRole)
		for taskIndex := 0; taskIndex < 2; taskIndex++ {
			task, node, report := uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, node)
			status := "completed"
			var finished any = completed
			if source.state == "paused" && taskIndex == 1 {
				status = "in_progress"
				finished = nil
			}
			exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','task',?,?)`, task, source.id, node, pd, status, finished)
			exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"resultHtml":"<p>ok</p>"}',1,1,?,'{"resultHtml":"<p>ok</p>"}',?,?)`, report, task, source.id, submitted, pd, submitted)
		}
	}
	publicRows := func() string {
		var snapshot string
		ids := []string{sources[0].id, sources[1].id, sources[2].id}
		if err := db.Raw(`SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM requirements r WHERE r.id IN ?`, ids).Scan(&snapshot).Error; err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	before := publicRows()
	environment := "source-coordinator-" + uuid.NewString()
	cfg := config.Config{}
	cfg.Mode = environment
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	cfg.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: true, InitialWeekStart: "2027-11-01", Schedule: "17:00", PMOUserID: pmo, LeaderBusinesses: map[string][]string{"leader-key": {business}}}
	var initialMissions int64
	if err := db.Table("missions").Count(&initialMissions).Error; err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	now := func() time.Time { return scheduled.Add(-4 * time.Second).Add(time.Since(started)) }
	startCoordinator := func() func() {
		// A restarted coordinator receives a fresh runtime context as well as a
		// fresh controller/store; only configuration and database survive.
		runtimeCfg := cfg
		service := &svc.ServiceContext{DefaultDB: db, Config: runtimeCfg, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
		service.SetLiveConfig(&runtimeCfg)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); runProductAcceptanceWorkerWithClock(ctx, service, now) }()
		return func() {
			cancel()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("coordinator did not stop")
			}
		}
	}
	if mode == "establishment" {
		exec(`CREATE OR REPLACE FUNCTION acceptance_coordinator_fail_freeze() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
            IF NEW.requirement_id='` + sources[0].id + `'::uuid THEN RAISE EXCEPTION 'owned prepared batch freeze failure'; END IF; RETURN NEW; END $$`)
		exec(`CREATE TRIGGER acceptance_coordinator_fail_freeze BEFORE INSERT ON product_acceptance_run_candidates FOR EACH ROW EXECUTE FUNCTION acceptance_coordinator_fail_freeze()`)
		defer exec(`DROP FUNCTION IF EXISTS acceptance_coordinator_fail_freeze() CASCADE`)
	}
	if interrupted {
		exec(`CREATE OR REPLACE FUNCTION acceptance_coordinator_fail_second() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
          IF NEW.event_payload->>'objectType'='mission' AND EXISTS(SELECT 1 FROM mission_acceptance_records ar WHERE ar.mission_id::text=NEW.event_payload->>'objectId' AND ar.requirement_id='` + sources[0].id + `'::uuid)
          AND (SELECT count(*) FROM mission_acceptance_records WHERE requirement_id='` + sources[0].id + `'::uuid)>1 THEN
            RAISE EXCEPTION 'owned coordinator second creation failure';
          END IF; RETURN NEW; END $$`)
		exec(`CREATE TRIGGER acceptance_coordinator_fail_second BEFORE INSERT ON activity_outbox FOR EACH ROW EXECUTE FUNCTION acceptance_coordinator_fail_second()`)
		defer exec(`DROP TRIGGER IF EXISTS acceptance_coordinator_fail_second ON activity_outbox`)
		defer exec(`DROP FUNCTION IF EXISTS acceptance_coordinator_fail_second() CASCADE`)
	}
	stop := startCoordinator()
	defer func() { stop() }()
	wait := func(label string, condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		for !condition() {
			if time.Now().After(deadline) {
				t.Fatal(label)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if mode == "establishment" {
		wait("failed preparation did not record manual-only missed occurrence", func() bool {
			var count int64
			if err := db.Table("product_acceptance_missed_schedules").Where("environment=? AND state='pending' AND reason_code='establishment_failed' AND scheduled_at=?", environment, scheduled).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			return count == 1
		})
		stop()
		stop = func() {}
		assertAbsent := func() {
			t.Helper()
			for _, table := range []string{"product_acceptance_runs", "product_acceptance_policies"} {
				var n int64
				if err := db.Table(table).Where("environment=?", environment).Count(&n).Error; err != nil || n != 0 {
					t.Fatal("uncommitted preparation survived", table, n, err)
				}
			}
			for _, table := range []string{"product_acceptance_claims", "mission_acceptance_records"} {
				var n int64
				if err := db.Table(table).Where("requirement_id=?", sources[0].id).Count(&n).Error; err != nil || n != 0 {
					t.Fatal("uncommitted preparation leaked public or reserved data", table, n, err)
				}
			}
			var n int64
			if err := db.Table("missions").Count(&n).Error; err != nil || n != initialMissions {
				t.Fatal("uncommitted preparation created Mission", n, initialMissions, err)
			}
			var observation productacceptance.ScheduleObservation
			if err := db.Where("environment=? AND state='missed'", environment).Take(&observation).Error; err != nil {
				t.Fatal(err)
			}
			if observation.RunID != nil || observation.MissedScheduleID == nil {
				t.Fatal("failed preparation linked an established run", observation)
			}
		}
		assertAbsent()
		exec(`DROP TRIGGER acceptance_coordinator_fail_freeze ON product_acceptance_run_candidates`)
		restartAt := time.Now()
		now = func() time.Time { return scheduled.Add(3 * 24 * time.Hour).Add(time.Since(restartAt)) }
		stop = startCoordinator()
		wait("restart after uncommitted preparation did not arm next week", func() bool {
			var count int64
			if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='armed' AND scheduled_at=?", environment, scheduled.AddDate(0, 0, 7)).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			return count >= 2
		})
		time.Sleep(2200 * time.Millisecond)
		assertAbsent()
		var diagnoses int64
		if err := db.Table("product_acceptance_missed_schedules").Where("environment=?", environment).Count(&diagnoses).Error; err != nil || diagnoses != 1 {
			t.Fatal("restart duplicated missed occurrence", diagnoses, err)
		}
		if publicRows() != before {
			t.Fatal("failed preparation or recovery mutated source attributes")
		}
		return
	}
	var runID string
	nextScheduled := scheduled.AddDate(0, 0, 7)
	if interrupted {
		wait("second task failure did not leave a recoverable partial batch", func() bool {
			var row struct{ ID string }
			if err := db.Table("product_acceptance_runs").Select("id").Where("environment=? AND state='completed_with_errors'", environment).Take(&row).Error; err != nil {
				if err == gorm.ErrRecordNotFound {
					return false
				}
				t.Fatal(err)
			}
			runID = row.ID
			return runID != ""
		})
		stop()
		stop = func() {}
		var committed struct{ MissionID string }
		if err := db.Table("mission_acceptance_records").Select("mission_id").Where("requirement_id=?", sources[0].id).Take(&committed).Error; err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Table("mission_acceptance_records").Where("requirement_id=?", sources[0].id).Count(&count).Error; err != nil || count != 1 {
			t.Fatal("not exactly one committed task", count, err)
		}
		frozen := func() string {
			var body string
			if err := db.Raw(`SELECT jsonb_build_object('run',jsonb_build_object('id',r.id,'scheduled',r.scheduled_at,'cutoff',r.cutoff_at,'config',r.config_snapshot,'fingerprint',r.config_fingerprint,'random',r.random_state,'algorithm',r.algorithm_version,'roster',r.reviewer_roster),
              'candidates',(SELECT jsonb_agg(to_jsonb(c) ORDER BY c.requirement_id) FROM product_acceptance_run_candidates c WHERE c.run_id=r.id),
              'decisions',(SELECT jsonb_agg(jsonb_build_object('id',s.id,'requirement',s.requirement_id,'role',s.role,'mode',s.mode,'facts',s.frozen_facts,'groups',s.group_counts,'reviewer',s.reviewer_id,'assignment',s.assignment_snapshot,'assigned',s.assigned_at) ORDER BY s.id) FROM product_acceptance_selections s WHERE s.run_id=r.id),
              'committedMission',(SELECT to_jsonb(m) FROM missions m WHERE m.id=?),
              'committedRecord',(SELECT to_jsonb(ar) FROM mission_acceptance_records ar WHERE ar.mission_id=?),
              'committedDelivery',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM product_acceptance_deliveries d WHERE d.mission_id=?))::text FROM product_acceptance_runs r WHERE r.id=?`, committed.MissionID, committed.MissionID, committed.MissionID, runID).Scan(&body).Error; err != nil {
				t.Fatal(err)
			}
			return body
		}
		beforeRecovery := frozen()
		exec(`DROP TRIGGER acceptance_coordinator_fail_second ON activity_outbox`)
		// Model elapsed downtime for the coordinator clock; lease takeover is
		// explicitly made due in SQL here. Natural expiry is tested separately.
		exec(`UPDATE product_acceptance_runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, runID)
		lateCompleted := scheduled.Add(24 * time.Hour)
		exec(`UPDATE work_items SET status='completed',completed_at=? WHERE requirement_id=? AND status='in_progress'`, lateCompleted, sources[1].id)
		sources[1].state = "eligible"
		cfg.ProductAcceptanceReview.Schedule = "19:00"
		cfg.ProductAcceptanceReview.LeaderBusinesses = map[string][]string{"owner-a": {business}}
		restartAt := time.Now()
		now = func() time.Time { return scheduled.Add(3 * 24 * time.Hour).Add(time.Since(restartAt)) }
		nextScheduled = nextScheduled.Add(2 * time.Hour)
		stop = startCoordinator()
		wait("later completed source did not enter candidate pool", func() bool {
			var state string
			if err := db.Table("product_acceptance_candidates").Select("state").Where("requirement_id=?", sources[1].id).Scan(&state).Error; err != nil {
				t.Fatal(err)
			}
			return state == "eligible"
		})
		wait("existing partial batch did not recover", func() bool {
			var state string
			if err := db.Table("product_acceptance_runs").Select("state").Where("id=?", runID).Scan(&state).Error; err != nil {
				t.Fatal(err)
			}
			return state == "completed"
		})
		if frozen() != beforeRecovery {
			t.Fatal("downtime/config change rewrote frozen batch, decisions, reviewers or committed task")
		}
		var runs int64
		if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&runs).Error; err != nil || runs != 1 {
			t.Fatal("recovery established another batch", runs, err)
		}
	}
	wait("nonempty timer pipeline did not complete", func() bool {
		var row struct{ ID string }
		if err := db.Table("product_acceptance_runs").Select("id").Where("environment=? AND state='completed'", environment).Limit(1).Find(&row).Error; err != nil {
			t.Fatal(err)
		}
		runID = row.ID
		return runID != ""
	})
	for _, source := range sources {
		var state string
		if err := db.Table("product_acceptance_candidates").Select("state").Where("requirement_id=?", source.id).Scan(&state).Error; err != nil || state != source.state {
			t.Fatalf("candidate=%s state=%s want=%s err=%v", source.id, state, source.state, err)
		}
	}
	var records []productacceptance.Record
	if err := db.Where("requirement_id=?", sources[0].id).Order("role").Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("role task count=%d", len(records))
	}
	for _, record := range records {
		want := owner
		if record.Role == productacceptance.Leader {
			want = leader
		}
		if record.ReviewerID != want || record.ExecutionPDID != pd || record.AssignmentState != "assigned" || record.Result != nil || record.ResultVersion != 0 {
			t.Fatalf("wrong initial review: %+v", record)
		}
		var snapshots []string
		if err := json.Unmarshal(record.SnapshotIDs, &snapshots); err != nil || len(snapshots) != 2 {
			t.Fatalf("all PD report snapshots missing: %s err=%v", record.SnapshotIDs, err)
		}
		mission, err := model.NewMissionModel(db).FindOne(context.Background(), record.MissionID)
		if err != nil {
			t.Fatal(err)
		}
		link, err := url.Parse(mission.Description)
		if err != nil || link.Host != "codrive.test" || !strings.Contains(link.Path, sources[0].id) || mission.TaskType != "acceptance" || mission.Status != "pending" || mission.Priority != "P2" || mission.CreatedBy.Valid {
			t.Fatalf("wrong system Mission: %+v err=%v", mission, err)
		}
		if !mission.PlannedStartAt.Valid || !mission.PlannedEndAt.Valid || mission.CreatedAt.Before(started) {
			t.Fatal("actual creation schedule missing")
		}
		zone, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			t.Fatal(err)
		}
		start, due := mission.PlannedStartAt.Time.In(zone), mission.PlannedEndAt.Time.In(zone)
		var mode string
		if err := db.Table("product_acceptance_selections").Where("id=?", record.SelectionID).Pluck("mode", &mode).Error; err != nil {
			t.Fatal(err)
		}
		wantWorkdays := 5
		if mode == "mandatory" {
			wantWorkdays = 3
		}
		workdays := 0
		for day := start.AddDate(0, 0, 1); day.Before(due); day = day.AddDate(0, 0, 1) {
			if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
				workdays++
			}
		}
		if start.Format("2006-01-02") != mission.CreatedAt.In(zone).Format("2006-01-02") || start.Hour() != 0 || start.Minute() != 0 || start.Second() != 0 || due.Hour() != 0 || due.Minute() != 0 || due.Second() != 0 || workdays != wantWorkdays {
			t.Fatalf("wrong %s schedule: start=%v due=%v workdays=%d want=%d", mode, start, due, workdays, wantWorkdays)
		}
		estimate, err := strconv.ParseFloat(mission.EstimateDays.String, 64)
		if err != nil || estimate != 1.5 {
			t.Fatal("default estimate missing", mission.EstimateDays, err)
		}
		var member string
		if err := db.Raw(`SELECT user_id FROM mission_members WHERE mission_id=? AND member_type='OWNER' AND deleted_at IS NULL`, record.MissionID).Scan(&member).Error; err != nil || member != want {
			t.Fatal("wrong Mission owner", member, err)
		}
		// The two PD snapshots remain a separate restricted report surface.
		// Read the actual Mission document service as its current reviewer;
		// neither manual bindings nor Agent execution bindings are auto-created.
		docCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, want)
		docService := &svc.ServiceContext{DefaultDB: db, Config: cfg}
		docService.MissionsModel = model.NewMissionModel(db)
		docService.TaskArtifactsModel = model.NewTaskArtifactsModel(sqladapter.ModelConn(gosql.NewSqlConnFromDB(raw)))
		docService.ArtifactOwnerBindingModel = model.NewArtifactOwnerBindingModel(db)
		docService.TaskOwnerBindingModel = model.NewTaskOwnerBindingModel(db)
		documents, err := NewMissionArtifactService(docCtx, docService).List(record.MissionID, types.ListMissionArtifactsQuery{})
		if err != nil || len(documents.Artifacts) != 0 {
			t.Fatal("new review task inherited PD report documents", documents, err)
		}
	}
	var candidates, selections, claims, deliveries, sourceEvents, taskEvents, genericEvents, badClaims, badReviews int64
	for _, q := range []struct {
		sql    string
		args   []any
		target *int64
	}{
		{`SELECT count(*) FROM product_acceptance_run_candidates WHERE run_id=?`, []any{runID}, &candidates},
		{`SELECT count(*) FROM product_acceptance_selections WHERE run_id=? AND state='created' AND mode='mandatory'`, []any{runID}, &selections},
		{`SELECT count(*) FROM product_acceptance_claims WHERE run_id=? AND state='committed'`, []any{runID}, &claims},
		{`SELECT count(*) FROM product_acceptance_claims WHERE requirement_id IN (?,?)`, []any{sources[1].id, sources[2].id}, &badClaims},
		{`SELECT count(*) FROM mission_acceptance_records WHERE requirement_id IN (?,?)`, []any{sources[1].id, sources[2].id}, &badReviews},
		{`SELECT count(*) FROM product_acceptance_deliveries d JOIN mission_acceptance_records ar ON ar.mission_id=d.mission_id WHERE ar.requirement_id=? AND d.state='pending' AND d.recipient_id=ar.reviewer_id AND d.payload->>'missionId'=d.mission_id::text AND d.payload->>'requirementId'=ar.requirement_id::text`, []any{sources[0].id}, &deliveries},
		{`SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectType'='requirement' AND event_payload->>'objectId'=? AND event_payload->>'eventType'='product_acceptance.task_created' AND event_payload#>>'{actor,type}'='system' AND event_payload#>>'{detail,detailTarget,missionId}' IN (SELECT mission_id::text FROM mission_acceptance_records WHERE requirement_id=?) AND event_payload#>>'{detail,detailTarget,missionNo}'<>''`, []any{sources[0].id, sources[0].id}, &sourceEvents},
		{`SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectType'='mission' AND event_payload->>'objectId' IN (SELECT mission_id::text FROM mission_acceptance_records WHERE requirement_id=?)`, []any{sources[0].id}, &taskEvents},
		{`SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectType'='mission' AND event_payload->>'objectId' IN (SELECT mission_id::text FROM mission_acceptance_records WHERE requirement_id=?) AND event_payload->>'eventType'<>'product_acceptance.task_created'`, []any{sources[0].id}, &genericEvents},
	} {
		if err := db.Raw(q.sql, q.args...).Scan(q.target).Error; err != nil {
			t.Fatal(err)
		}
	}
	if candidates != 1 || selections != 2 || claims != 1 || badClaims != 0 || badReviews != 0 || deliveries != 2 || sourceEvents != 2 || taskEvents != 2 || genericEvents != 0 {
		t.Fatalf("pipeline counts candidates=%d selections=%d claims=%d bad=%d/%d deliveries=%d source=%d task=%d generic=%d", candidates, selections, claims, badClaims, badReviews, deliveries, sourceEvents, taskEvents, genericEvents)
	}
	if publicRows() != before {
		t.Fatal("automatic review mutated source requirement attributes")
	}
	stop()
	stop = func() {}
	// Compare immutable recovery facts, not just counts. Observation/lease
	// timestamps are deliberately outside this contract.
	frozenState := func() string {
		t.Helper()
		parts := []string{}
		for _, q := range []struct{ sql, id string }{
			{`SELECT jsonb_build_object('id',id,'environment',environment,'policy',policy_key,'week',week_start,'initial',initial_week_start,'scheduled',scheduled_at,'cutoff',cutoff_at,'config',config_snapshot,'fingerprint',config_fingerprint,'algorithm',algorithm_version,'random',random_state,'roster',reviewer_roster)::text FROM product_acceptance_runs WHERE id=?`, runID},
			{`SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY requirement_id),'[]'::jsonb)::text FROM product_acceptance_run_candidates c WHERE run_id=?`, runID},
			{`SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY requirement_id),'[]'::jsonb)::text FROM product_acceptance_claims c WHERE run_id=?`, runID},
			{`SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY role,requirement_id),'[]'::jsonb)::text FROM product_acceptance_selections s WHERE run_id=?`, runID},
			{`SELECT COALESCE(jsonb_agg(jsonb_build_object('record',to_jsonb(ar),'mission',to_jsonb(m)) ORDER BY ar.role),'[]'::jsonb)::text FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE ar.requirement_id=?`, sources[0].id},
			{`SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY s.id),'[]'::jsonb)::text FROM product_acceptance_snapshots s WHERE s.id IN (SELECT jsonb_array_elements_text(ar.snapshot_ids)::uuid FROM mission_acceptance_records ar WHERE ar.requirement_id=?)`, sources[0].id},
			{`SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY revision),'[]'::jsonb)::text FROM product_acceptance_candidate_revisions c WHERE requirement_id=?`, sources[0].id},
			{`SELECT to_jsonb(c)::text FROM product_acceptance_candidates c WHERE requirement_id=?`, sources[0].id},
		} {
			var body string
			if err := db.Raw(q.sql, q.id).Scan(&body).Error; err != nil {
				t.Fatal(err)
			}
			parts = append(parts, body)
		}
		return strings.Join(parts, "\n")
	}
	frozenBeforeRestart := frozenState()
	exec(`UPDATE requirements SET info_review_complexity='L2',updated_at=clock_timestamp() WHERE id=?`, sources[0].id)
	changedPublicRows := publicRows()
	var currentGrade string
	if err := db.Table("requirements").Select("info_review_complexity").Where("id=?", sources[0].id).Scan(&currentGrade).Error; err != nil || currentGrade != "L2" {
		t.Fatal("source grade mutation not applied", currentGrade, err)
	}
	var previousNextWeekObservations int64
	if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, nextScheduled).Count(&previousNextWeekObservations).Error; err != nil {
		t.Fatal(err)
	}
	restartedStop := startCoordinator()
	defer restartedStop()
	wait("restart did not arm the next week", func() bool {
		var count int64
		if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, nextScheduled).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		// Wait for both startup and bootstrap-ready observations, rather than
		// canceling the restarted coordinator while its initial scan is running.
		return count >= previousNextWeekObservations+2
	})
	var after int64
	if err := db.Table("mission_acceptance_records").Where("requirement_id=?", sources[0].id).Count(&after).Error; err != nil || after != 2 {
		t.Fatalf("restart duplicated reviews: %d %v", after, err)
	}
	if err := db.Table("missions").Count(&after).Error; err != nil || after != initialMissions+2 {
		t.Fatalf("restart left duplicate/orphan Missions: %d -> %d err=%v", initialMissions, after, err)
	}
	if err := db.Table("product_acceptance_deliveries").Where("mission_id IN (SELECT mission_id FROM mission_acceptance_records WHERE requirement_id=?)", sources[0].id).Count(&after).Error; err != nil || after != 2 {
		t.Fatalf("restart duplicated notification intents: %d err=%v", after, err)
	}
	if err := db.Table("activity_outbox").Where("event_payload->>'objectType'='requirement' AND event_payload->>'objectId'=?", sources[0].id).Count(&after).Error; err != nil || after != 2 {
		t.Fatalf("restart duplicated source activities: %d err=%v", after, err)
	}
	if frozenState() != frozenBeforeRestart {
		t.Fatal("restart or post-draw grade change rewrote frozen candidate/config/random/roster/decisions/tasks/reports")
	}
	if publicRows() != changedPublicRows {
		t.Fatal("restarted coordinator overwrote the explicit source grade change")
	}

}
