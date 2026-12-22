package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

type ordinaryAcceptanceOutbox struct {
	repo.ActivityOutboxRepository
	commands []CreateActivityEventCommand
	failure  error
}

func (o *ordinaryAcceptanceOutbox) CreateInTx(_ context.Context, _ *gorm.DB, in repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	var command CreateActivityEventCommand
	if err := json.Unmarshal(in.EventPayload, &command); err != nil {
		return repo.ActivityOutboxRecord{}, err
	}
	o.commands = append(o.commands, command)
	return repo.ActivityOutboxRecord{}, o.failure
}
func TestAcceptanceUsesOrdinaryTaskEditing(t *testing.T) {
	db := newMissionDeleteDB(t)
	if err := db.AutoMigrate(&model.MissionBusiness{}, &model.MissionMember{}, &productacceptance.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE users(id text,user_key text,username text,avatar_url text,department text,deleted_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX mission_members_identity ON mission_members(mission_id,user_id,member_type)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX mission_business_identity ON mission_business(mission_id,business_id)`).Error; err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-1111-1111-111111111111"
	reviewer := "22222222-2222-2222-2222-222222222222"
	if err := db.Create(&model.Mission{ID: id, SpaceID: "space", TaskType: "acceptance", MissionNo: "MIS-TEST", Title: "before", Priority: "P2", Status: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&productacceptance.Record{MissionID: id, RequirementID: "source", ReviewerID: reviewer, AssignmentState: "assigned", Role: productacceptance.Owner}).Error; err != nil {
		t.Fatal(err)
	}
	service := newMissionDeleteService(t, db, "admin", map[string]interface{}{"is_system_admin": true})
	service.svcCtx.DefaultDB = db
	outbox := &ordinaryAcceptanceOutbox{}
	service.svcCtx.ActivityOutboxRepo = outbox
	// Member updates must update the result authority without changing the draw.
	newReviewer := "33333333-3333-3333-3333-333333333333"
	if err := db.Exec(`INSERT INTO users(id,username) VALUES (?,?)`, newReviewer, "新经办人").Error; err != nil {
		t.Fatal(err)
	}
	members := []types.MissionMemberInput{{UserID: newReviewer, MemberType: "OWNER"}}
	var patch types.PatchMissionRequest
	if err := json.Unmarshal([]byte(`{"plannedStartAt":"2026-11-05T16:00:00Z","plannedEndAt":"2026-11-13T16:00:00Z","estimateDays":null}`), &patch); err != nil {
		t.Fatal(err)
	}
	business := "44444444-4444-4444-4444-444444444444"
	service.svcCtx.BusinessRepo = &businessRepositoryBusinessRepo{rows: map[string]repo.BusinessRecord{business: {ID: business}}}
	patch.Businesses = &[]types.MissionBusinessInput{{BusinessID: business, BusinessType: "LEAD"}}
	patch.Members = &members
	pending := "pending"
	patch.Status = &pending // Full-form saves include an unchanged status.
	if _, err := service.Patch(id, &patch); err != nil {
		t.Fatal(err)
	}
	var assigned productacceptance.Record
	db.First(&assigned, "mission_id=?", id)
	edited, err := service.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if edited.AssigneeUserID != newReviewer || len(edited.Businesses) != 1 || edited.Businesses[0].BusinessID != business || edited.EstimateDays != nil || edited.PlannedStartAt == nil || edited.PlannedEndAt == nil {
		t.Fatalf("ordinary fields not saved: %+v", edited)
	}
	if assigned.ReviewerID != newReviewer || assigned.AssignmentState != "assigned" {
		t.Fatalf("assignee not synchronized: %+v", assigned)
	}
	version := int64(1)
	if _, err := service.Patch(id, &types.PatchMissionRequest{ExpectedMissionVersion: &version}); err != nil {
		t.Fatalf("legacy task version must be ignored: %v", err)
	}
	result := productacceptance.Passed
	if err := db.Model(&productacceptance.Record{}).Where("mission_id=?", id).Update("result", result).Error; err != nil {
		t.Fatal(err)
	}
	title, description, status := "普通编辑标题", "普通编辑描述", "completed"
	got, err := service.Patch(id, &types.PatchMissionRequest{Title: &title, Description: &description, Status: &status})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != title || got.Description != description || got.Status != status {
		t.Fatalf("unexpected task: %+v", got)
	}
	var record productacceptance.Record
	db.First(&record, "mission_id=?", id)
	if record.Result == nil || *record.Result != result {
		t.Fatal("completion must preserve the result")
	}
	completions := 0
	for _, cmd := range outbox.commands {
		if cmd.ObjectType == "requirement" && cmd.EventType == "product_acceptance.task_completed" {
			completions++
		}
	}
	if completions != 1 {
		t.Fatalf("source completions=%d", completions)
	}
	if _, err = service.Patch(id, &types.PatchMissionRequest{Status: &status}); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, cmd := range outbox.commands {
		if cmd.ObjectType == "requirement" && cmd.EventType == "product_acceptance.task_completed" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("same status duplicated completion")
	}
	outbox.failure = errors.New("outbox unavailable")
	changed := "must roll back"
	if _, err = service.Patch(id, &types.PatchMissionRequest{Title: &changed, Status: func() *string { v := "in_progress"; return &v }()}); err == nil {
		t.Fatal("expected rollback")
	}
	var mission model.Mission
	db.First(&mission, "id=?", id)
	if mission.Title != title {
		t.Fatal("partial edit persisted")
	}
	outbox.failure = nil
	inProgress := "in_progress"
	reopened, err := service.Patch(id, &types.PatchMissionRequest{Status: &inProgress})
	if err != nil || reopened.Status != inProgress || reopened.CompletedAt != nil {
		t.Fatalf("completed review could not change status: %+v %v", reopened, err)
	}
	if err = service.Delete(id); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&record, "mission_id=?", id).Error; err != nil {
		t.Fatal("deletion removed selection identity", err)
	}
	_, err = productacceptance.NewStore(db).SaveResult(context.Background(), productacceptance.ResultInput{MissionID: id, ActorID: newReviewer, Result: productacceptance.Passed, ExpectedVersion: 0, IdempotencyKey: "after-delete"}, service.acceptanceEventWriter)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted task still entered result mutation: %v", err)
	}
}

func TestAcceptanceResultEditableAfterCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, status, actor, assignment string
		canResult, canComplete          bool
	}{
		{"completed reviewer", "completed", "reviewer", "assigned", true, false},
		{"pending reviewer", "pending", "reviewer", "assigned", true, true},
		{"completed observer", "completed", "other", "assigned", false, false},
		{"completed unassigned", "completed", "reviewer", "pending_pmo", false, false},
		{"canceled reviewer", "canceled", "reviewer", "assigned", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := newMissionDeleteService(t, nil, tc.actor, nil)
			data := service.acceptanceData(&model.Mission{Status: tc.status}, productacceptance.Record{ReviewerID: "reviewer", AssignmentState: tc.assignment})
			if data.CanSubmitAcceptance != tc.canResult || data.CanComplete != tc.canComplete {
				t.Fatalf("unexpected permissions: %+v", data)
			}
		})
	}
}

func TestAcceptanceStatusChangeWithoutResult(t *testing.T) {
	for _, status := range []string{"in_progress", "completed"} {
		t.Run(status, func(t *testing.T) {
			db := newMissionDeleteDB(t)
			if err := db.AutoMigrate(&model.MissionBusiness{}, &model.MissionMember{}, &productacceptance.Record{}); err != nil {
				t.Fatal(err)
			}
			id := "11111111-1111-1111-1111-111111111111"
			if err := db.Create(&model.Mission{ID: id, SpaceID: "space", TaskType: "acceptance", Title: "before", Priority: "P2", Status: "pending"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&productacceptance.Record{MissionID: id, RequirementID: "source", ReviewerID: "reviewer", AssignmentState: "assigned"}).Error; err != nil {
				t.Fatal(err)
			}
			service := newMissionDeleteService(t, db, "admin", map[string]interface{}{"is_system_admin": true})
			service.svcCtx.DefaultDB = db
			outbox := &ordinaryAcceptanceOutbox{}
			service.svcCtx.ActivityOutboxRepo = outbox
			if err := db.Exec(`CREATE TABLE users(id text,user_key text,username text,avatar_url text,department text,deleted_at datetime)`).Error; err != nil {
				t.Fatal(err)
			}
			title := "updated title"
			_, err := service.Patch(id, &types.PatchMissionRequest{Status: &status, Title: &title, ConfirmMissingResult: true})
			if status == "completed" && !errors.Is(err, productacceptance.ErrInvalidState) {
				t.Fatalf("unselected result allowed completion: %v", err)
			}
			if status == "in_progress" && err != nil {
				t.Fatalf("unselected result blocked processing: %v", err)
			}
			var row model.Mission
			if err := db.First(&row, "id=?", id).Error; err != nil {
				t.Fatal(err)
			}
			if status == "in_progress" {
				if row.Status != "in_progress" || row.Title != title || !row.StartedAt.Valid || row.CompletedAt.Valid || len(outbox.commands) == 0 {
					t.Fatalf("processing transition not persisted: %+v, events=%d", row, len(outbox.commands))
				}
				return
			}
			if row.Status != "pending" || row.Title != "before" || row.CompletedAt.Valid || row.StartedAt.Valid || len(outbox.commands) != 0 {
				t.Fatalf("rejected change had side effects: %+v, events=%d", row, len(outbox.commands))
			}
		})
	}
}

func TestAcceptanceDomainActionsRejectMissingResult(t *testing.T) {
	for _, action := range []productacceptance.Action{productacceptance.Complete} {
		t.Run(string(action), func(t *testing.T) {
			db := newMissionDeleteDB(t)
			if err := db.AutoMigrate(&productacceptance.Record{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`CREATE TABLE product_acceptance_action_receipts(receipt_scope text,scope_id text,mission_id text,idempotency_key text,request_fingerprint text,actor_id text,response blob)`).Error; err != nil {
				t.Fatal(err)
			}
			id := "11111111-1111-1111-1111-111111111111"
			if err := db.Create(&model.Mission{ID: id, TaskType: "acceptance", Status: "pending"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&productacceptance.Record{MissionID: id, ReviewerID: "reviewer", AssignmentState: "assigned"}).Error; err != nil {
				t.Fatal(err)
			}
			_, err := productacceptance.NewStore(db).ApplyAction(context.Background(), productacceptance.ActionInput{MissionID: id, ActorID: "reviewer", Action: action, CanManage: true, Reason: "reason", ExpectedResultVersion: 0, IdempotencyKey: "action", ConfirmMissingResult: true}, func(*gorm.DB, productacceptance.Event) error { t.Fatal("rejected action emitted event"); return nil })
			if !errors.Is(err, productacceptance.ErrInvalidState) {
				t.Fatalf("unselected result allowed action %s: %v", action, err)
			}
			var row model.Mission
			if err := db.First(&row, "id=?", id).Error; err != nil {
				t.Fatal(err)
			}
			if row.Status != "pending" || row.CompletedAt.Valid || row.StartedAt.Valid {
				t.Fatalf("rejected action changed task: %+v", row)
			}
		})
	}
}
