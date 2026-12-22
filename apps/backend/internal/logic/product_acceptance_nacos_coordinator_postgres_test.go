package logic

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Hold a real outbox dependency after its SQL insert, while the enclosing
// Mission transaction is still uncommitted. No domain/config logic is mocked.
type acceptanceHeldCreationOutbox struct {
	repo.ActivityOutboxRepository
	held    atomic.Bool
	ready   chan struct{}
	release <-chan struct{}
}

func (r *acceptanceHeldCreationOutbox) CreateInTx(ctx context.Context, tx *gorm.DB, input repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	row, err := r.ActivityOutboxRepository.CreateInTx(ctx, tx, input)
	if err != nil {
		return row, err
	}
	var command struct {
		EventType string `json:"eventType"`
	}
	if err := json.Unmarshal(input.EventPayload, &command); err != nil {
		return row, err
	}
	if command.EventType == "product_acceptance.task_created" && r.held.CompareAndSwap(false, true) {
		close(r.ready)
		select {
		case <-r.release:
		case <-ctx.Done():
			return row, ctx.Err()
		}
	}
	return row, nil
}

// Run alone: the upstream Nacos listener feeds two independent runtime
// contexts/coordinators. Only the clock origin is shifted; SDK, reload polling,
// timer, SQL qualification, sampling and task creation are production paths.
func TestAcceptanceRealNacosReachesTwoCoordinatorsPostgres(t *testing.T) {
	testAcceptanceNacosCoordinators(t, false)
}

func TestAcceptanceRealNacosAcrossProcessesPostgres(t *testing.T) {
	testAcceptanceNacosCoordinators(t, true)
}

func testAcceptanceNacosCoordinators(t *testing.T, separateProcesses bool) {
	address := os.Getenv("PRODUCT_ACCEPTANCE_NACOS_TEST_ADDR")
	if address == "" {
		t.Skip("requires owned loopback Nacos and coordinator database")
	}
	host, rawPort, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("owned loopback Nacos required", err)
	}
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("invalid Nacos fixture port", err)
	}
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_COORDINATOR_TEST_DSN")
	if dsn == "" {
		t.Fatal("coordinator fixture DSN required")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_coordinator_nacos_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated Nacos coordinator fixture required", err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`)
	var pmo, owner, roleID string
	for key, dest := range map[string]*string{"pmo-key": &pmo, "owner-a": &owner} {
		if err := db.Raw(`SELECT id FROM users WHERE user_key=?`, key).Scan(dest).Error; err != nil || *dest == "" {
			t.Fatal("missing reviewer fixture", key, err)
		}
	}
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' AND status='ACTIVE' AND deleted_at IS NULL LIMIT 1`).Scan(&roleID).Error; err != nil || roleID == "" {
		t.Fatal("PD role missing", err)
	}
	business, space, project, pd, requirement, task, node := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	leader, leaderKey := uuid.NewString(), "nacos-leader-"+uuid.NewString()
	scheduled := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	completed := scheduled.Add(-24 * time.Hour)
	submitted := completed.Add(-time.Minute)
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, space)
	exec(`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, space, business)
	exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, space)
	exec(`INSERT INTO users(id,user_key,username,status) VALUES (?,?,?,'ACTIVE'),(?,?,?,'ACTIVE')`, pd, pd, "execution PD", leader, leaderKey, "new Leader")
	exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, pd)
	exec(`INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, owner, business, space)
	exec(`INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, owner, business)
	exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity,updated_at) VALUES (?,'REQ-NACOS-COORD','watched source',?,?,'L4',?)`, requirement, project, business, submitted)
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, uuid.NewString(), requirement, pd, roleID)
	exec(`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, node)
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','task','completed',?)`, task, requirement, node, pd, completed)
	exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{}',1,1,?,'{}',?,?)`, uuid.NewString(), task, requirement, submitted, pd, submitted)
	requirements := []string{requirement, uuid.NewString()}
	secondTask, secondNode := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity,updated_at) VALUES (?,'REQ-NACOS-COORD-2','later unassigned role',?,?,'L4',?)`, requirements[1], project, business, submitted)
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, uuid.NewString(), requirements[1], pd, roleID)
	exec(`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, secondNode)
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','task','completed',?)`, secondTask, requirements[1], secondNode, pd, completed)
	exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{}',1,1,?,'{}',?,?)`, uuid.NewString(), secondTask, requirements[1], submitted, pd, submitted)
	temporary := t.TempDir()
	clientConfig := constant.ClientConfig{TimeoutMs: 5000, NotLoadCacheAtStart: true, LogDir: temporary + "/publisher/log", CacheDir: temporary + "/publisher/cache", LogLevel: "error"}
	publisher, err := clients.NewConfigClient(vo.NacosClientParam{ClientConfig: &clientConfig, ServerConfigs: []constant.ServerConfig{*constant.NewServerConfig(host, port)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(publisher.CloseClient)
	dataID, group := "codex-nacos-coordinator-"+uuid.NewString()+".yaml", "CODEX_PRODUCT_ACCEPTANCE_TEST"
	publish := func(module config.ProductAcceptanceReviewConf) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"Name": "acceptance-nacos-coordinator", "Host": "127.0.0.1", "Port": 65530, "Inner": map[string]any{"Name": "inner", "Port": 65531}, "LarkNotify": map[string]any{"BoardBaseURL": "https://codrive.test"}, "ProductAcceptanceReview": module})
		if err != nil {
			t.Fatal(err)
		}
		ok, err := publisher.PublishConfig(vo.ConfigParam{DataId: dataID, Group: group, Content: string(body), Type: "yaml"})
		if err != nil || !ok {
			t.Fatal("publish failed", ok, err)
		}
	}
	module := config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00", InitialWeekStart: "2027-11-01", PMOUserID: pmo, LeaderBusinesses: map[string][]string{"leader-key": {business}}}
	publish(module)
	t.Cleanup(func() {
		if ok, err := publisher.DeleteConfig(vo.ConfigParam{DataId: dataID, Group: group}); err != nil || !ok {
			t.Errorf("config cleanup: %v %v", ok, err)
		}
	})
	source, startup, err := config.OpenNacosConfig(config.NacosConfig{IP: host, Port: port, Configs: map[string]config.NacosConfigItem{"default": {DataID: dataID, Group: group, Format: "yaml", TimeoutMs: 5000, NotLoadCacheAtStart: true, LogDir: temporary + "/watcher/log", CacheDir: temporary + "/watcher/cache", LogLevel: "error"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	environment := "nacos-coordinator-" + uuid.NewString()
	var processGroup *acceptanceNacosProcessGroup
	releaseCreation := make(chan struct{})
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			close(releaseCreation)
			if processGroup != nil {
				processGroup.release()
			}
		})
	}
	defer release()
	heldOutbox := &acceptanceHeldCreationOutbox{ActivityOutboxRepository: repo.NewActivityOutboxRepository(db), ready: make(chan struct{}), release: releaseCreation}
	var services [2]*svc.ServiceContext
	for i := range services {
		services[i] = &svc.ServiceContext{DefaultDB: db, Config: *startup, ActivityOutboxRepo: heldOutbox}
		services[i].MissionsModel = model.NewMissionModel(db)
		services[i].Config.Mode = environment
		services[i].SetLiveConfig(startup)
	}
	source.StartHotReload(func(next *config.Config) {
		for _, service := range services {
			service.SetLiveConfig(next)
		}
	})
	wait := func(label string, condition func() bool) {
		t.Helper()
		until := time.Now().Add(30 * time.Second)
		for !condition() {
			if time.Now().After(until) {
				t.Fatal(label)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if separateProcesses {
		processGroup = newAcceptanceNacosProcessGroup(t, address, dsn, dataID, group, environment)
	}
	workersHaveConfig := func() bool { return processGroup == nil || processGroup.matches(module) }
	var calls [2]atomic.Int64
	start := func(origin time.Time) func() {
		if processGroup != nil {
			return processGroup.start(origin)
		}
		started := time.Now()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{}, 2)
		for i, service := range services {
			go func(i int, s *svc.ServiceContext) {
				defer func() { done <- struct{}{} }()
				runProductAcceptanceWorkerWithClock(ctx, s, func() time.Time { calls[i].Add(1); return origin.Add(time.Since(started)) })
			}(i, service)
		}
		return func() {
			cancel()
			for range services {
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Error("coordinator did not stop")
				}
			}
		}
	}
	var missionsBefore int64
	if err := db.Table("missions").Count(&missionsBefore).Error; err != nil {
		t.Fatal(err)
	}
	oldStarted := time.Now()
	stop := start(scheduled.Add(-20 * time.Second))
	defer func() { stop() }()
	wait("two coordinators did not arm original plan", func() bool {
		var count int64
		if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, scheduled).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if processGroup != nil {
			return count >= 2 && processGroup.ready()
		}
		return count >= 2 && calls[0].Load() >= 2 && calls[1].Load() >= 2
	})
	module.Schedule = "18:00"
	module.LeaderBusinesses = map[string][]string{leaderKey: {business}}
	publish(module)
	wait("watcher did not reach both consumers", func() bool {
		return workersHaveConfig() && services[0].ConfPtr().ProductAcceptanceReview.Schedule == "18:00" && services[1].ConfPtr().ProductAcceptanceReview.Schedule == "18:00"
	})
	wait("old occurrence was not cancelled", func() bool {
		var oldArmed, newArmed int64
		if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, scheduled).Count(&oldArmed).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, scheduled.Add(time.Hour)).Count(&newArmed).Error; err != nil {
			t.Fatal(err)
		}
		return oldArmed == 0 && newArmed > 0
	})
	if until := time.Until(oldStarted.Add(21 * time.Second)); until > 0 {
		timer := time.NewTimer(until)
		<-timer.C
		timer.Stop()
	}
	var earlyRuns, earlyMissions int64
	if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&earlyRuns).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("missions").Count(&earlyMissions).Error; err != nil {
		t.Fatal(err)
	}
	if earlyRuns != 0 || earlyMissions != missionsBefore {
		t.Fatal("old timer published after reload", earlyRuns, earlyMissions, missionsBefore)
	}
	stop()
	// Restart only owned coordinator objects with a new clock origin near the
	// replacement hour. This is not an application/deployment restart.
	leadTime := 4 * time.Second
	if separateProcesses {
		leadTime = 10 * time.Second
	}
	stop = start(scheduled.Add(time.Hour).Add(-leadTime))
	if processGroup != nil {
		wait("both replacement child coordinators did not become ready", processGroup.ready)
		wait("first child creation never reached outbox hold", processGroup.held)
	} else {
		select {
		case <-heldOutbox.ready:
		case <-time.After(15 * time.Second):
			t.Fatal("first actual creation never reached outbox hold")
		}
	}
	var generating productacceptance.Run
	if err := db.Where("environment=?", environment).Take(&generating).Error; err != nil || generating.State != "generating" {
		t.Fatal("batch not established before held creation", generating.State, err)
	}
	inputState := func() string {
		t.Helper()
		var body string
		if err := db.Raw(`SELECT jsonb_build_array(scheduled_at,cutoff_at,config_snapshot,random_state,reviewer_roster)::text FROM product_acceptance_runs WHERE id=?`, generating.ID).Row().Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	beforeMidflight := inputState()
	var unassignedLeaders int64
	if err := db.Table("product_acceptance_selections").Where("run_id=? AND role='leader' AND reviewer_id IS NULL", generating.ID).Count(&unassignedLeaders).Error; err != nil || unassignedLeaders != 1 {
		t.Fatal("no unassigned Leader left to test frozen roster", unassignedLeaders, err)
	}

	var uncommittedMissions int64
	if err := db.Table("missions").Count(&uncommittedMissions).Error; err != nil || uncommittedMissions != missionsBefore {
		t.Fatal("held first task already committed", uncommittedMissions, err)
	}
	module.Enabled = false
	module.Schedule = "19:00"
	module.LeaderBusinesses = map[string][]string{"leader-key": {business}}
	publish(module)
	wait("midflight disable/map/time did not reach both consumers", func() bool {
		return workersHaveConfig() && !services[0].ConfPtr().ProductAcceptanceReview.Enabled && !services[1].ConfPtr().ProductAcceptanceReview.Enabled && services[0].ConfPtr().ProductAcceptanceReview.Schedule == "19:00" && services[1].ConfPtr().ProductAcceptanceReview.Schedule == "19:00"
	})
	if inputState() != beforeMidflight {
		t.Fatal("real reload changed generating batch inputs")
	}
	release()
	var run productacceptance.Run
	wait("replacement plan did not create the shared batch", func() bool {
		result := db.Where("environment=? AND state='completed'", environment).Limit(1).Find(&run)
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		return result.RowsAffected == 1
	})
	if run.ID != generating.ID || inputState() != beforeMidflight {
		t.Fatal("midflight config replaced established batch")
	}
	if !run.ScheduledAt.Equal(scheduled.Add(time.Hour)) {
		t.Fatal("old schedule used", run.ScheduledAt)
	}
	var frozen config.ProductAcceptanceReviewConf
	if err := json.Unmarshal(run.ConfigSnapshot, &frozen); err != nil || frozen.Schedule != "18:00" || len(frozen.LeaderBusinesses[leaderKey]) != 1 {
		t.Fatal("batch has stale Nacos module", frozen, err)
	}
	var assigned []struct{ Role, ReviewerID string }
	if err := db.Table("mission_acceptance_records ar").Select("ar.role,ar.reviewer_id").Joins("JOIN product_acceptance_selections s ON s.id=ar.selection_id").Where("s.run_id=?", run.ID).Find(&assigned).Error; err != nil || len(assigned) != 4 {
		t.Fatal("dual role tasks missing", assigned, err)
	}
	for _, row := range assigned {
		if (row.Role == "owner" && row.ReviewerID != owner) || (row.Role == "leader" && row.ReviewerID != leader) {
			t.Fatal("stale or wrong reviewer", row)
		}
	}
	frozenState := func() string {
		t.Helper()
		var body string
		if err := db.Raw(`SELECT jsonb_build_object('run',(SELECT jsonb_build_array(scheduled_at,cutoff_at,config_snapshot,random_state,reviewer_roster) FROM product_acceptance_runs WHERE id=?),'selections',(SELECT jsonb_agg(to_jsonb(s) ORDER BY s.id) FROM product_acceptance_selections s WHERE run_id=?),'reviews',(SELECT jsonb_agg(to_jsonb(r) ORDER BY mission_id) FROM mission_acceptance_records r WHERE requirement_id IN ?),'missions',(SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id) FROM missions m JOIN mission_acceptance_records r ON r.mission_id=m.id WHERE r.requirement_id IN ?))::text`, run.ID, run.ID, requirements, requirements).Row().Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	beforeDisable := frozenState()
	module.Enabled = false
	module.Schedule = "20:00"
	module.LeaderBusinesses = map[string][]string{leaderKey: {business}}
	publish(module)
	wait("disable did not reach both consumers", func() bool {
		return workersHaveConfig() && !services[0].ConfPtr().ProductAcceptanceReview.Enabled && !services[1].ConfPtr().ProductAcceptanceReview.Enabled && services[0].ConfPtr().ProductAcceptanceReview.Schedule == "20:00" && services[1].ConfPtr().ProductAcceptanceReview.Schedule == "20:00"
	})
	wait("disabled plan stayed armed", func() bool {
		var n int64
		if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='armed' AND scheduled_at>?", environment, run.ScheduledAt.Add(time.Minute)).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n == 0
	})
	var runCount, missionCount int64
	if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&runCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("missions").Count(&missionCount).Error; err != nil {
		t.Fatal(err)
	}
	if runCount != 1 || missionCount-missionsBefore != 4 || frozenState() != beforeDisable {
		t.Fatal("reload duplicated or changed established batch", runCount, missionCount-missionsBefore)
	}
	// Generation is disabled in the actual watched context, but the current
	// reviewer must still pass normal read authorization and save a result.
	var leaderMission string
	if err := db.Table("mission_acceptance_records").Select("mission_id").Where("requirement_id=? AND role='leader'", requirement).Row().Scan(&leaderMission); err != nil {
		t.Fatal(err)
	}
	reviewerContext := context.WithValue(context.Background(), ctxkey.UserIDKey, leader)
	reviewerService := NewMissionService(reviewerContext, services[0])
	zero := int64(0)
	result, err := reviewerService.SaveAcceptanceResult(leaderMission, types.SaveMissionAcceptanceResultRequest{Result: "passed", ExpectedVersion: &zero, IdempotencyKey: "review-after-watched-disable"})
	if err != nil || result == nil || !result.Changed || result.ResultVersion != 1 {
		t.Fatal("disable blocked existing reviewer operation", result, err)
	}
	var saved struct {
		Status, Result string
		ResultVersion  int64
	}
	if err := db.Raw(`SELECT m.status,r.result,r.result_version FROM missions m JOIN mission_acceptance_records r ON r.mission_id=m.id WHERE m.id=?`, leaderMission).Scan(&saved).Error; err != nil || saved.Status != "pending" || saved.Result != "passed" || saved.ResultVersion != 1 {
		t.Fatal("disabled-generation task result state", saved, err)
	}

}
