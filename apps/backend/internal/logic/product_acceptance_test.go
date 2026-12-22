package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
)

func TestAcceptanceEventUsesRequirementAndMissionTarget(t *testing.T) {
	passed, failed := productacceptance.Passed, productacceptance.Failed
	for _, kind := range []string{"product_acceptance.task_created", "product_acceptance.result_confirmed", "product_acceptance.result_changed", "product_acceptance.task_completed"} {
		event := productacceptance.Event{ID: "event", Type: kind, RequirementID: "req", MissionID: "mission", ActorID: "reviewer", ReviewerID: "reviewer", ReviewerName: "Alice", OldResult: &passed, NewResult: &failed}
		command, err := buildProductAcceptanceEvent(event, "123", "review")
		if err != nil {
			t.Fatal(err)
		}
		if command.ObjectType != "requirement" || command.ObjectID != "req" || command.Detail.DetailTarget["objectType"] != "mission" || command.Detail.DetailTarget["objectId"] != "mission" {
			t.Fatalf("wrong subject/navigation %+v", command)
		}
		enriched := enrichActivityEventDetail(context.Background(), nil, command.ObjectType, command.EventType, command.Detail)
		summary := renderActivitySummaryFromDetail(command.ObjectType, command.EventType, enriched)
		if kind == "product_acceptance.task_created" && !strings.Contains(summary, "经办人 Alice") {
			t.Fatalf("assignee missing: %q", summary)
		}
		visibleSummary, _, visible := applyActivityEventViewerFilter(command.ObjectType, command.EventType, summary, command.Detail)
		if !visible || !strings.Contains(visibleSummary, "MIS-0123") {
			t.Fatalf("viewer filter lost acceptance event %q", visibleSummary)
		}
		if !strings.Contains(summary, "MIS-0123") {
			t.Fatalf("task link label missing %q", summary)
		}
	}
	if _, err := buildProductAcceptanceEvent(productacceptance.Event{Type: "product_acceptance.task_reopened"}, "1", ""); err == nil {
		t.Fatal("reopen leaked into requirement timeline")
	}
}
func TestAcceptanceMissionProjection(t *testing.T) {
	data := toMissionData(&model.Mission{ID: "mission", TaskType: "acceptance"}, nil, nil, nil)
	if data.TaskType != "acceptance" {
		t.Fatalf("missing explicit type/version %+v", data)
	}
	normal := toMissionData(&model.Mission{}, nil, nil, nil)
	if normal.TaskType != "normal" {
		t.Fatal("legacy task default missing")
	}
}

func TestAcceptanceLegacyActionsStillValidateVersionsAndPayload(t *testing.T) {
	db := newMissionDeleteDB(t)
	id := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	row := &model.Mission{ID: id, TaskType: "acceptance", Status: "pending", Title: "review"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	service := newMissionDeleteService(t, db, "reviewer", map[string]interface{}{"is_system_admin": true})
	service.svcCtx.DefaultDB = db
	completed := "completed"
	one, zero := int64(1), int64(0)
	priority := "P1"
	for _, req := range []*types.PatchMissionRequest{
		{Status: &completed, AcceptanceAction: "start", ExpectedMissionVersion: &one, ExpectedResultVersion: &zero, IdempotencyKey: "contradiction"},
		{AcceptanceAction: "complete", ExpectedMissionVersion: &one, IdempotencyKey: "missing-result-version"},
		{AcceptanceAction: "complete", ExpectedMissionVersion: &one, ExpectedResultVersion: &zero},
		{AcceptanceAction: "complete", Priority: &priority, ExpectedMissionVersion: &one, ExpectedResultVersion: &zero, IdempotencyKey: "mixed-metadata-action"},
		{AcceptanceAction: "complete", ClearEstimate: true, ExpectedMissionVersion: &one, ExpectedResultVersion: &zero, IdempotencyKey: "mixed-null-estimate-action"},
	} {
		if _, err := service.Patch(id, req); !errors.Is(err, ErrMissionInvalidInput) {
			t.Fatalf("bypass rejected incorrectly %v", err)
		}
	}
	got, err := service.svcCtx.MissionsModel.FindOne(context.Background(), id)
	if err != nil || got.Status != "pending" {
		t.Fatalf("protected task mutated %+v %v", got, err)
	}
}

func TestAcceptanceManagementUsesDesignatedIdentity(t *testing.T) {
	pmo := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	for _, tt := range []struct {
		id    string
		admin bool
		want  bool
	}{{pmo, false, false}, {"PMO", false, false}, {"someone", false, false}, {"admin", true, true}} {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tt.id)
		if tt.admin {
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
		}
		s := NewMissionService(ctx, &svc.ServiceContext{Config: config.Config{ProductAcceptanceReview: config.ProductAcceptanceReviewConf{PMOUserID: pmo}}})
		if s.canManageAcceptance() != tt.want {
			t.Fatalf("management permission for %s", tt.id)
		}
	}
}

func TestAcceptanceRequirementAndMissionActivitiesStaySeparate(t *testing.T) {
	event := productacceptance.Event{ID: "operation", Type: "product_acceptance.task_created", RequirementID: "req", MissionID: "mission"}
	commands, err := buildAcceptanceActivityCommands(context.Background(), nil, event, "123", "review")
	if err != nil || len(commands) != 2 || commands[0].ObjectType != "requirement" || commands[1].ObjectType != "mission" || commands[0].DedupeKey == commands[1].DedupeKey {
		t.Fatalf("creation events %+v %v", commands, err)
	}
	event.Type = "product_acceptance.mission_changed"
	event.ActorID = "reviewer"
	event.MissionChange = &productacceptance.MissionMutation{Before: &model.Mission{ID: "mission", Status: "completed"}, After: &model.Mission{ID: "mission", Status: "pending"}, Reason: "correct result"}
	commands, err = buildAcceptanceActivityCommands(context.Background(), nil, event, "123", "review")
	if err != nil || len(commands) != 1 || commands[0].ObjectType != "mission" || commands[0].Reason != "correct result" {
		t.Fatalf("reopen leaked to source %+v %v", commands, err)
	}
}

func TestAcceptanceMissionCanceledStatusDisplay(t *testing.T) {
	snapshot := activityTaskStatusSnapshot("canceled", "canceled")
	if snapshot.Display != "已取消" {
		t.Fatalf("raw cancellation status %q", snapshot.Display)
	}
}
