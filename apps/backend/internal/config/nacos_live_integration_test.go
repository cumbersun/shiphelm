package config_test

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Run alone against an owned loopback Nacos instance. The upstream
// watcher follows the same configuration path as production.
func TestProductAcceptanceRealNacosWatch(t *testing.T) {
	address := os.Getenv("PRODUCT_ACCEPTANCE_NACOS_TEST_ADDR")
	if address == "" {
		t.Skip("requires an owned local Nacos test instance")
	}
	host, rawPort, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("only an owned loopback Nacos fixture is allowed", err)
	}
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("invalid test port", err)
	}
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_NACOS_TEST_DSN")
	if dsn == "" {
		t.Fatal("real watch test requires its dedicated PostgreSQL fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	var database string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&database, &marker); err != nil || !marker || !strings.HasPrefix(database, "product_acceptance_nacos_") {
		t.Fatal("dedicated Nacos database required", database, err)
	}
	temporary := t.TempDir()
	clientConfig := constant.ClientConfig{TimeoutMs: 5000, NotLoadCacheAtStart: true, LogDir: temporary + "/publisher/log", CacheDir: temporary + "/publisher/cache", LogLevel: "error"}
	publisher, err := clients.NewConfigClient(vo.NacosClientParam{ClientConfig: &clientConfig, ServerConfigs: []constant.ServerConfig{*constant.NewServerConfig(host, port)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(publisher.CloseClient)
	dataID := "codex-acceptance-test-" + uuid.NewString() + ".yaml"
	group := "CODEX_PRODUCT_ACCEPTANCE_TEST"
	publish := func(module config.ProductAcceptanceReviewConf) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"Name": "acceptance-real-nacos-test", "Host": "127.0.0.1", "Port": 65530, "Inner": map[string]any{"Name": "inner", "Port": 65531}, "ProductAcceptanceReview": module})
		if err != nil {
			t.Fatal(err)
		}
		// JSON is a YAML subset: use the same YAML reader as application bootstrap.
		ok, err := publisher.PublishConfig(vo.ConfigParam{DataId: dataID, Group: group, Content: string(body), Type: "yaml"})
		if err != nil || !ok {
			t.Fatal("Nacos publish failed", ok, err)
		}
	}
	first := config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00", InitialWeekStart: "2026-11-02", PMOUserID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", LeaderBusinesses: map[string][]string{"leader-old": {"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}}
	publish(first)
	t.Cleanup(func() {
		if ok, err := publisher.DeleteConfig(vo.ConfigParam{DataId: dataID, Group: group}); err != nil || !ok {
			t.Errorf("test config cleanup failed: %v %v", ok, err)
		}
	})
	// Nacos acknowledges the publish before the server's query cache sees it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		current, err := publisher.GetConfig(vo.ConfigParam{DataId: dataID, Group: group})
		if err == nil && current != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("initial fixture did not become readable: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	source, startup, err := config.OpenNacosConfig(config.NacosConfig{IP: host, Port: port, Configs: map[string]config.NacosConfigItem{"default": {DataID: dataID, Group: group, Format: "yaml", TimeoutMs: 5000, NotLoadCacheAtStart: true, LogDir: temporary + "/watcher/log", CacheDir: temporary + "/watcher/cache", LogLevel: "error"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	frozen, err := startup.ProductAcceptanceReview.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{Config: *startup}
	applied := make(chan config.ProductAcceptanceReviewConf, 8)
	source.StartHotReload(func(next *config.Config) {
		service.SetLiveConfig(next)
		applied <- service.ConfPtr().ProductAcceptanceReview
	})
	rejected := func(label string) {
		t.Helper()
		select {
		case bad := <-applied:
			t.Fatalf("%s unexpectedly reached live consumers: %+v", label, bad)
		case <-time.After(2500 * time.Millisecond):
		}
	}
	waitSource := func(label string, check func(config.ProductAcceptanceReviewConf) bool) {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			current, err := source.Read()
			if err == nil && check(current.ProductAcceptanceReview) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		current, err := source.Read()
		var module config.ProductAcceptanceReviewConf
		if current != nil {
			module = current.ProductAcceptanceReview
		}
		t.Fatalf("SDK watcher did not observe %s: module=%+v error=%v", label, module, err)
	}
	expect := func(label string, want config.ProductAcceptanceReviewConf) {
		t.Helper()
		select {
		case got := <-applied:
			expected, _ := want.Snapshot()
			actual, err := got.Snapshot()
			a, _ := json.Marshal(actual)
			b, _ := json.Marshal(expected)
			if err != nil || string(a) != string(b) {
				t.Fatalf("%s: applied=%s expected=%s error=%v", label, a, b, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no validated configuration published", label)
		}
	}
	expect("initial", first)
	ctx := context.Background()
	scope := "nacos-test-" + uuid.NewString()
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	firstJSON, _ := json.Marshal(frozen)
	oldRun, created, err := productacceptance.NewStore(db).EstablishRun(ctx, productacceptance.EstablishRunInput{Environment: scope, PolicyKey: "weekly-v1", InitialWeekStart: first.InitialWeekStart, ScheduledAt: scheduled, ConfigSnapshot: firstJSON, Seed: 123})
	if err != nil || !created {
		t.Fatal("initial watched config did not persist", oldRun, err)
	}
	missionID := uuid.NewString()
	if err := db.Exec(`INSERT INTO missions(id,space_id,mission_no,title,status,task_type,planned_start_at,planned_end_at,created_at,updated_at)VALUES(?,?,'NACOS-1','existing review','pending','acceptance',?,?,?,?)`, missionID, uuid.NewString(), scheduled, scheduled.AddDate(0, 0, 7), scheduled, scheduled).Error; err != nil {
		t.Fatal(err)
	}
	oldReviewer, selectionID, requirementID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	fixtures := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO product_acceptance_claims(requirement_id,source,run_id,state)VALUES(?,'automatic',?,'committed')`, []any{requirementID, oldRun.ID}},
		{`INSERT INTO product_acceptance_selections(id,run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id,state)VALUES(?,?,?,1,'leader','random','{}','{}',?,'assigned',?,'created')`, []any{selectionID, oldRun.ID, requirementID, oldReviewer, missionID}},
		{`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids,result,result_version,created_at,updated_at)VALUES(?,?,?,'leader',?,?,'assigned','[]','passed',1,?,?)`, []any{missionID, selectionID, requirementID, oldReviewer, uuid.NewString(), scheduled, scheduled}},
		{`INSERT INTO mission_members(id,mission_id,user_id,member_type,created_at,updated_at)VALUES(?,?,?,'OWNER',?,?)`, []any{uuid.NewString(), missionID, oldReviewer, scheduled, scheduled}},
	}
	for _, fixture := range fixtures {
		if err := db.Exec(fixture.sql, fixture.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	second := config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "18:00", InitialWeekStart: first.InitialWeekStart, PMOUserID: first.PMOUserID, LeaderBusinesses: map[string][]string{"leader-new": {"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}}}
	publish(second)
	waitSource("leader replacement", func(module config.ProductAcceptanceReviewConf) bool {
		return module.Schedule == "18:00" && len(module.LeaderBusinesses) == 1 && len(module.LeaderBusinesses["leader-new"]) == 1
	})
	expect("leader replacement", second)
	secondFrozen, err := service.ConfPtr().ProductAcceptanceReview.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, _ := json.Marshal(secondFrozen)
	store := productacceptance.NewStore(db) // A new consumer has no in-memory run state.
	input := productacceptance.EstablishRunInput{Environment: scope, PolicyKey: "weekly-v1", InitialWeekStart: first.InitialWeekStart, ScheduledAt: scheduled, ConfigSnapshot: secondJSON, Seed: 999}
	resumed, created, err := store.EstablishRun(ctx, input)
	if err != nil || created || resumed.ID != oldRun.ID || string(resumed.ConfigSnapshot) != string(oldRun.ConfigSnapshot) || string(resumed.RandomState) != string(oldRun.RandomState) || !resumed.CutoffAt.Equal(oldRun.CutoffAt) {
		t.Fatal("changed Nacos time/map replaced the same scheduled run", resumed, err)
	}
	input.ScheduledAt = scheduled.AddDate(0, 0, 7).Add(time.Hour)
	nextRun, created, err := store.EstablishRun(ctx, input)
	if err != nil || !created || nextRun.ID == oldRun.ID {
		t.Fatal("future run did not use new watched config", nextRun, err)
	}
	var persisted config.ProductAcceptanceReviewConf
	if err := json.Unmarshal(nextRun.ConfigSnapshot, &persisted); err != nil || persisted.Schedule != "18:00" || len(persisted.LeaderBusinesses) != 1 || len(persisted.LeaderBusinesses["leader-new"]) != 1 {
		t.Fatal("future persisted map is stale", persisted, err)
	}
	invalid := second
	invalid.Schedule = "24:00"
	publish(invalid)
	waitSource("invalid time", func(module config.ProductAcceptanceReviewConf) bool { return module.Schedule == "24:00" })
	rejected("invalid schedule")
	conflict := config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "18:01", LeaderBusinesses: map[string][]string{"one": {"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}, "two": {"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}}}
	publish(conflict)
	waitSource("conflicting leader", func(module config.ProductAcceptanceReviewConf) bool { return module.Schedule == "18:01" })
	rejected("conflicting leader map")
	repaired := config.ProductAcceptanceReviewConf{Enabled: false, Schedule: "19:00", LeaderBusinesses: map[string][]string{}}
	publish(repaired)
	waitSource("disable and empty leader map", func(module config.ProductAcceptanceReviewConf) bool {
		return module.Schedule == "19:00" && !module.Enabled && len(module.LeaderBusinesses) == 0
	})
	expect("repaired disabled config", repaired)
	if frozen.Schedule != "17:00" || len(frozen.LeaderBusinesses) != 1 || len(frozen.LeaderBusinesses["leader-old"]) != 1 {
		t.Fatal("replacement mutated a previously frozen module config", frozen)
	}
	rejected("unchanged source")
	final := repaired
	final.Schedule = "20:00"
	publish(final)
	waitSource("next valid revision", func(module config.ProductAcceptanceReviewConf) bool { return module.Schedule == "20:00" })
	expect("next valid revision", final)
	select {
	case extra := <-applied:
		t.Fatal("invalid or duplicate source reached consumers", extra)
	default:
	}
	var after productacceptance.Run
	if err := db.Where("id=?", oldRun.ID).Take(&after).Error; err != nil || string(after.ConfigSnapshot) != string(oldRun.ConfigSnapshot) || !after.ScheduledAt.Equal(scheduled) || !after.UpdatedAt.Equal(oldRun.UpdatedAt) {
		t.Fatal("subsequent reload rewrote frozen run", after, err)
	}
	var count int64
	if err := db.Model(&productacceptance.Run{}).Where("environment=?", scope).Count(&count).Error; err != nil || count != 2 {
		t.Fatal("config publish created extra runs", count, err)
	}
	var mission struct {
		Status string

		PlannedStartAt, PlannedEndAt, UpdatedAt time.Time
	}
	if err := db.Table("missions").Select("status,planned_start_at,planned_end_at,updated_at").Where("id=?", missionID).Scan(&mission).Error; err != nil || mission.Status != "pending" || !mission.PlannedStartAt.Equal(scheduled) || !mission.PlannedEndAt.Equal(scheduled.AddDate(0, 0, 7)) || !mission.UpdatedAt.Equal(scheduled) {
		t.Fatal("live reload mutated an existing task", mission, err)
	}
	var record struct {
		ReviewerID, Result string
		ResultVersion      int64
		UpdatedAt          time.Time
	}
	if err := db.Table("mission_acceptance_records").Select("reviewer_id,result,result_version,updated_at").Where("mission_id=?", missionID).Scan(&record).Error; err != nil || record.ReviewerID != oldReviewer || record.Result != "passed" || record.ResultVersion != 1 || !record.UpdatedAt.Equal(scheduled) {
		t.Fatal("reload reassigned existing review or changed its result", record, err)
	}
	var owners []string
	if err := db.Table("mission_members").Where("mission_id=? AND member_type='OWNER' AND deleted_at IS NULL", missionID).Pluck("user_id", &owners).Error; err != nil || len(owners) != 1 || owners[0] != oldReviewer {
		t.Fatal("reload replaced the existing task owner", owners, err)
	}
}
