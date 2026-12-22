package logic

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestProductionAcceptanceHistoryAndActivityPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_PRODUCTION_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable production-schema fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_production_") {
		t.Fatal("disposable fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"../productacceptance/testdata/minimal_platform.sql", "../../sql/releases/REQ-5263-preproduction/01_schema.sql", "../../sql/migrations/20261118_acceptance_review_exemption.sql"} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		exec(regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(body), ""))
	}
	mission, actor, req, selection := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status,username) VALUES (?,'ACTIVE','reviewer')`, actor)
	exec(`INSERT INTO missions(id,space_id,mission_no,title,status,task_type) VALUES (?,?,'PROD-TEST','production review','pending','acceptance')`, mission, uuid.NewString())
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, req)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?)`, selection, req, mission)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, selection, req, actor, uuid.NewString())
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	outbox := &acceptanceOrderingOutbox{ActivityOutboxRepository: repo.NewActivityOutboxRepository(tx)}
	serviceContext := &svc.ServiceContext{DefaultDB: tx, ActivityOutboxRepo: outbox}
	serviceContext.MissionsModel = model.NewMissionModel(tx)
	service := NewMissionService(ctx, serviceContext)
	input := productacceptance.ResultInput{MissionID: mission, ActorID: actor, Result: productacceptance.NotRequired, Explanation: "无需复验", ExpectedVersion: 0, IdempotencyKey: "production-result"}
	store := productacceptance.NewStore(tx)
	if _, err := store.SaveResult(ctx, input, service.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	commands := len(outbox.commands)
	if commands == 0 {
		t.Fatal("missing activity intents")
	}
	if _, err := store.SaveResult(ctx, input, service.acceptanceEventWriter); err != nil || len(outbox.commands) != commands {
		t.Fatal("replay duplicated activity", err)
	}
	input.ExpectedVersion = 1
	input.IdempotencyKey = "production-correction"
	input.Explanation = "更正说明"
	if _, err := store.SaveResult(ctx, input, service.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	history, err := service.AcceptanceHistory(mission)
	if err != nil || len(history) != 2 || history[0].Explanation != "更正说明" || history[1].Explanation != "无需复验" {
		t.Fatal("Web history", history, err)
	}
	if outbox.commands[len(outbox.commands)-1].SourceSequence <= outbox.commands[0].SourceSequence {
		t.Fatal("activity sequence did not advance")
	}
	acceptance, err := service.Acceptance(mission)
	if err != nil || acceptance.Explanation != "更正说明" {
		t.Fatal("Web current result", acceptance, err)
	}
}
