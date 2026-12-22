package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackAcceptanceCreatorHandsOffToAssignee(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		row := workflowRow(kind, "pending_acceptance", "acceptance")
		row.SpaceID, row.CreatedBy = "space", "creator"
		store := &feedbackNodePermissionStore{people: []repo.FeedbackParticipantRecord{{UserID: "handler", RoleCode: feedbackEvaluationRole(kind)}}}
		service := &svc.ServiceContext{FeedbackRepo: store}
		for _, actor := range []string{"creator", "handler", "other"} {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
			err := authorizeFeedbackNodeAction(ctx, service, row, "accept")
			if (err == nil) != (actor == "creator") {
				t.Errorf("%s actor=%s allowed=%v err=%v", kind, actor, err == nil, err)
			}
		}
	}
}

// Uses the disposable local acceptance catalog; never runs on a shared database.
func TestFeedbackAcceptancePostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_ACCEPTANCE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable req8929_acceptance_tests catalog")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != "req8929_acceptance_tests" {
		t.Fatal("refusing non-test database", database, err)
	}
	// This account is intentionally outside the local resource pool.
	if err := db.Exec("INSERT INTO users(id,username,status) VALUES('00000000-0000-0000-0000-000000000099','Kina-TS-RDJ','active') ON CONFLICT(id) DO UPDATE SET username=EXCLUDED.username,status='active',deleted_at=NULL").Error; err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	const creator = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	const assignee = "10000000-0000-0000-0000-000000000005"
	ctxFor := func(actor string) context.Context {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
		return context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
	}
	for _, kind := range []string{"suggestion", "issue"} {
		t.Run(kind, func(t *testing.T) {
			input := FeedbackCreateRequest{SpaceID: space, FeedbackType: kind, Title: "REQ8929 create without acceptor", Description: "<p>required only on handoff</p>", BusinessID: "20000000-0000-0000-0000-000000000003", Attributes: types.FeedbackAttributes{Site: []string{"主站CEX"}, ClientTypes: []string{"FE"}, TagIDs: []string{"其他"}}}
			created, err := CreateFeedback(ctxFor(creator), service, uuid.NewString(), uuid.NewString(), input)
			if err != nil {
				t.Fatal("creation must allow missing PD/QC", err)
			}
			encoded, _ := json.Marshal(created.Detail)
			var initial struct {
				ID             string `json:"id"`
				Version        int64  `json:"version"`
				Stage          string `json:"stage"`
				AllowedActions []struct {
					Code string `json:"code"`
				} `json:"allowedActions"`
				CurrentAssignees []struct {
					UserID string `json:"userId"`
				} `json:"currentAssignees"`
			}
			if err := json.Unmarshal(encoded, &initial); err != nil {
				t.Fatal(err)
			}
			var initialPeople struct {
				Participants []struct {
					UserID   string `json:"userId"`
					RoleCode string `json:"roleCode"`
				} `json:"participants"`
			}
			if err := json.Unmarshal(encoded, &initialPeople); err != nil {
				t.Fatal(err)
			}
			reviewers := []string{}
			for _, p := range initialPeople.Participants {
				if p.RoleCode == "TSCheck" {
					reviewers = append(reviewers, p.UserID)
				}
			}
			if len(reviewers) != 1 || reviewers[0] != "00000000-0000-0000-0000-000000000099" {
				t.Fatalf("creation must persist Kina only: %s", encoded)
			}
			if initial.Stage != "pending_acceptance" || len(initial.AllowedActions) != 1 || initial.AllowedActions[0].Code != "accept" {
				t.Fatalf("creator needs handoff action: %s", encoded)
			}
			if len(initial.CurrentAssignees) != 1 || initial.CurrentAssignees[0].UserID != creator {
				t.Fatalf("pending handler must be creator: %s", encoded)
			}
			assertListedHandler := func(userID string) {
				t.Helper()
				var name, listed string
				if err := db.Raw("SELECT username FROM users WHERE id=?", userID).Scan(&name).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Raw("SELECT "+queryfeedback.CurrentAssigneesExpression+" FROM feedback_tickets f WHERE f.id=?", initial.ID).Scan(&listed).Error; err != nil || listed != name {
					t.Fatalf("list handler=%q want=%q err=%v", listed, name, err)
				}
			}
			assertListedHandler(creator)
			version := initial.Version
			if _, err := ExecuteFeedbackAction(ctxFor(assignee), service, initial.ID, uuid.NewString(), uuid.NewString(), FeedbackActionRequest{Action: "accept", ExpectedVersion: &version}); !errors.Is(err, ErrFeedbackActionDenied) {
				t.Fatal("non-creator handoff allowed", err)
			}
			_, err = ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, uuid.NewString(), uuid.NewString(), FeedbackActionRequest{Action: "accept", ExpectedVersion: &version})
			var fieldError *FeedbackFieldValidationError
			if err == nil || !errors.As(err, &fieldError) || fieldError.Fields["acceptorUserIds"] == "" {
				t.Fatalf("missing acceptor must be a field error: %v", err)
			}
			row, _ := service.FeedbackRepo.FindOne(context.Background(), initial.ID)
			if row.Stage != "pending_acceptance" || row.Version != version {
				t.Fatal("failed handoff changed state", row)
			}
			for _, ids := range [][]string{{}, {uuid.NewString()}, {assignee, assignee}} {
				encoded, _ := json.Marshal(map[string]any{"action": "accept", "expectedVersion": version, "fields": map[string]any{"acceptorUserIds": ids}})
				var invalid FeedbackActionRequest
				json.Unmarshal(encoded, &invalid)
				_, err := ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, uuid.NewString(), uuid.NewString(), invalid)
				if err == nil || !errors.As(err, &fieldError) || fieldError.Fields["acceptorUserIds"] == "" {
					t.Fatal("invalid candidate must fail inline", err)
				}
				row, _ := service.FeedbackRepo.FindOne(context.Background(), initial.ID)
				people, _ := service.FeedbackRepo.Participants(context.Background(), initial.ID)
				if row.Stage != "pending_acceptance" || row.Version != version {
					t.Fatal("failed assignment changed version/stage", row)
				}
				for _, p := range people {
					if p.RoleCode == feedbackEvaluationRole(kind) {
						t.Fatal("failed handoff persisted assignee", people)
					}
				}
			}
			requestJSON, _ := json.Marshal(map[string]any{"action": "accept", "expectedVersion": version, "fields": map[string]any{"acceptorUserIds": []string{assignee}}})
			var action FeedbackActionRequest
			if err := json.Unmarshal(requestJSON, &action); err != nil {
				t.Fatal(err)
			}
			key, fingerprint := uuid.NewString(), uuid.NewString()
			result, err := ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, key, fingerprint, action)
			if err != nil {
				t.Fatal("creator handoff with selected acceptor", err)
			}
			row, _ = service.FeedbackRepo.FindOne(context.Background(), initial.ID)
			people, _ := service.FeedbackRepo.Participants(context.Background(), initial.ID)
			found := false
			for _, p := range people {
				if p.RoleCode == feedbackEvaluationRole(kind) && p.UserID == assignee {
					found = true
				}
			}
			if !found || row.Stage != "processing" || row.Version != version+1 {
				t.Fatal("assignment and transition must commit together", row, people)
			}
			assertListedHandler(assignee)
			replayed, err := ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, key, fingerprint, action)
			if err != nil || replayed.OperationID != result.OperationID {
				t.Fatal("handoff replay", replayed, err)
			}
			_, err = ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, uuid.NewString(), uuid.NewString(), FeedbackActionRequest{Action: "submit_processing", ExpectedVersion: &row.Version})
			if !errors.Is(err, ErrFeedbackActionDenied) {
				t.Fatal("creator must not acquire next node duty", err)
			}
			input.BusinessID = "20000000-0000-0000-0000-000000000002"
			input.Attributes.BusinessModuleID = "30000000-0000-0000-0000-000000000001"
			defaults, err := CreateFeedback(ctxFor(creator), service, uuid.NewString(), uuid.NewString(), input)
			if err != nil {
				t.Fatal("create with resource defaults", err)
			}
			encoded, _ = json.Marshal(defaults.Detail)
			json.Unmarshal(encoded, &initial)
			version = initial.Version
			empty := []string{}
			_, err = ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, uuid.NewString(), uuid.NewString(), FeedbackActionRequest{Action: "accept", ExpectedVersion: &version, Fields: FeedbackActionFields{AcceptorUserIDs: &empty}})
			if !errors.As(err, &fieldError) {
				t.Fatal("explicitly cleared default must be required", err)
			}
			if _, err := ExecuteFeedbackAction(ctxFor(creator), service, initial.ID, uuid.NewString(), uuid.NewString(), FeedbackActionRequest{Action: "accept", ExpectedVersion: &version}); err != nil {
				t.Fatal("legacy omitted field must retain valid defaults", err)
			}
		})
	}
	t.Run("unavailable fixed reviewer rolls back creation", func(t *testing.T) {
		const kina = "00000000-0000-0000-0000-000000000099"
		if err := db.Exec("UPDATE users SET status='inactive' WHERE id=?", kina).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("UPDATE users SET status='active' WHERE id=?", kina) })
		title := "REQ8929 rollback missing Kina " + uuid.NewString()
		input := FeedbackCreateRequest{SpaceID: space, FeedbackType: "issue", Title: title, Description: "<p>default reviewer required</p>", BusinessID: "20000000-0000-0000-0000-000000000003", Attributes: types.FeedbackAttributes{Site: []string{"主站CEX"}, ClientTypes: []string{"FE"}, TagIDs: []string{"其他"}}}
		_, err := CreateFeedback(ctxFor(creator), service, uuid.NewString(), uuid.NewString(), input)
		var fieldError *FeedbackFieldValidationError
		if !errors.As(err, &fieldError) || fieldError.Fields["participants"] != "默认 TS Check 人员 Kina-TS-RDJ 不可用，请联系管理员" {
			t.Fatal(err)
		}
		var count int64
		if err := db.Table("feedback_tickets").Where("title=?", title).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("failed default must roll back ticket", count, err)
		}
	})

}
