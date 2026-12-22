package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type requirementRowLockProbe struct {
	model.RequirementsModel
	row   *model.Requirements
	calls int
}

func (p *requirementRowLockProbe) FindOneForUpdate(context.Context, string) (*model.Requirements, error) {
	p.calls++
	return p.row, nil
}

func TestRequirementRowLockRetainedWithoutAcceptanceSourceLock(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	probe := &requirementRowLockProbe{row: &model.Requirements{Id: uuid.NewString()}}
	service := &svc.ServiceContext{DefaultDB: db}
	service.RequirementsModel = probe
	row, err := findRequirementForUpdate(context.Background(), service, probe.row.Id)
	if err != nil || row != probe.row || probe.calls != 1 {
		t.Fatalf("original model row lock changed: row=%v calls=%d err=%v", row, probe.calls, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptanceTimerAndTestBenchShareWeeklyIntakeConfig(t *testing.T) {
	module := config.ProductAcceptanceReviewConf{SpaceIDs: []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}, InitialWeekStart: "2026-11-02", Schedule: "17:00"}
	source := productacceptance.SourceOptions{ReadBusinessFromNewTable: true, AssetSources: []productacceptance.AssetSource{}}
	var snapshots []map[string]any
	for _, actor := range []string{"", uuid.NewString()} {
		body, err := acceptanceBatchConfig(module, source, actor)
		if err != nil {
			t.Fatal(err)
		}
		var snapshot map[string]any
		if err := json.Unmarshal(body, &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot["WeeklyPool"] != true || snapshot["RevalidateSources"] != false || snapshot["ReadBusinessFromNewTable"] != true {
			t.Fatalf("intake mode drift: %s", body)
		}
		spaces, ok := snapshot["SpaceIDs"].([]any)
		if !ok || len(spaces) != 1 || spaces[0] != "82bc37e3-5f27-43aa-9b42-834bc46c3501" {
			t.Fatal("space scope missing from shared batch snapshot", string(body))
		}
		if actor != "" && snapshot["TestInitiatedBy"] != actor {
			t.Fatal("test audit actor lost")
		}
		delete(snapshot, "TestInitiatedBy")
		snapshots = append(snapshots, snapshot)
	}
	left, _ := json.Marshal(snapshots[0])
	right, _ := json.Marshal(snapshots[1])
	if string(left) != string(right) {
		t.Fatalf("timer/test intake differs: %s / %s", left, right)
	}
}

func TestAcceptanceOrdinaryWorkItemCreationDoesNotAcquireSourceLock(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectExec(`insert into .*work_items`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	err = insertWorkItemWithCreatedWebhookEvent(context.Background(), &svc.ServiceContext{DefaultDB: db}, &model.WorkItems{
		Id: uuid.NewString(), RequirementId: uuid.NewString(), WorkItemType: "requirement", Title: "普通需求任务", Status: "pending",
	}, workItemWebhookContext{EventType: "work_item.created"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptanceTestBenchReadinessDoesNotCaptureCandidates(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := newMissionDeleteService(t, db, uuid.NewString(), map[string]interface{}{"is_system_admin": false})
	service.svcCtx.DefaultDB = db
	service.svcCtx.Config.ProductAcceptanceReview.TestBenchEnabled = true
	service.svcCtx.Config.ProductAcceptanceReview.InitialWeekStart = "2026-11-02"
	service.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.test"
	if _, err := service.AcceptanceTestBenchAction(AcceptanceTestBenchAction{Action: "refresh"}); err == nil {
		t.Fatal("unconfigured spaces must not enable a full-space scan")
	}
	service.svcCtx.Config.ProductAcceptanceReview.SpaceIDs = []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}
	out, err := service.AcceptanceTestBenchAction(AcceptanceTestBenchAction{Action: "refresh"})
	if err != nil || out.State != "refreshed" {
		t.Fatalf("readiness: %+v %v", out, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptanceMemberMutationDoesNotAcquireSourceLock(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	callbacks := []func(*LifecycleAPILogic){}
	l.afterCommit = &callbacks
	mock.ExpectExec(`UPDATE requirement_participants`).WillReturnResult(sqlmock.NewResult(0, 1))
	err = l.withRequirementMemberMutation(uuid.NewString(), func(tx *LifecycleAPILogic) error {
		return tx.svcCtx.DefaultDB.Exec(`UPDATE requirement_participants SET is_primary=false`).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptanceBusinessScopeFlowsToManualAndFrozenBatch(t *testing.T) {
	root, child := uuid.NewString(), uuid.NewString()
	module, err := (config.ProductAcceptanceReviewConf{
		TemplateKeys:         []string{"new_prd", "new_prd_2"},
		ExcludedBusinesses:   config.BusinessScopeConf{Level1IDs: []string{root}},
		SkipLeaderBusinesses: config.BusinessScopeConf{Level2IDs: []string{child}},
	}).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	conf := &config.Config{}
	source := acceptanceSourceOptions(conf, module)
	if !source.ExcludedBusinesses.Matches(child, []string{child, root}) || !source.SkipLeaderBusinesses.Matches(child, []string{child, root}) {
		t.Fatal("manual source lost business scope")
	}
	body, err := acceptanceBatchConfig(module, source, "")
	if err != nil {
		t.Fatal(err)
	}
	var frozen productacceptance.SourceOptions
	if err := json.Unmarshal(body, &frozen); err != nil {
		t.Fatal(err)
	}
	if len(frozen.TemplateKeys) != 2 || frozen.TemplateKeys[0] != "new_prd" {
		t.Fatal("frozen batch lost template keys", frozen.TemplateKeys)
	}
	module.TemplateKeys[0] = "changed"
	if source.TemplateKeys[0] != "new_prd" || frozen.TemplateKeys[0] != "new_prd" {
		t.Fatal("template key configuration aliased")
	}
	module.ExcludedBusinesses.Level1IDs[0] = uuid.NewString()
	module.SkipLeaderBusinesses.Level2IDs[0] = uuid.NewString()
	if !source.ExcludedBusinesses.Matches(child, []string{child, root}) || !frozen.ExcludedBusinesses.Matches(child, []string{child, root}) || !frozen.SkipLeaderBusinesses.Matches(child, []string{child, root}) {
		t.Fatal("scope missing or live edits mutated frozen configuration")
	}
	next := acceptanceSourceOptions(conf, module)
	if next.ExcludedBusinesses.Matches(child, []string{child, root}) || next.SkipLeaderBusinesses.Matches(child, []string{child, root}) {
		t.Fatal("new source ignored updated rules")
	}
}
