package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestHydrateAcceptanceMissionNavigationUsesCurrentSpace(t *testing.T) {
	db := newMissionDeleteDB(t)
	for _, row := range []*model.Mission{{ID: "active-review", SpaceID: "actual-space", Title: "review", TaskType: "acceptance"}, {ID: "deleted-review", SpaceID: "deleted-space", Title: "review", TaskType: "acceptance", DeletedAt: sql.NullTime{Valid: true, Time: time.Now()}}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &ActivityLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
	events := []activityEventDocument{}
	for _, id := range []string{"active-review", "deleted-review", "missing-review"} {
		events = append(events, activityEventDocument{ObjectType: "requirement", ObjectID: "source", EventType: "product_acceptance.task_created", DetailTarget: map[string]any{"targetType": "relation", "objectType": "mission", "objectId": id, "missionNo": "MIS-0001", "spaceId": "stale-space"}, Detail: &ActivityEventDetailInput{}})
	}
	service.hydrateActivityDetailTargetSpaces(events)
	if events[0].DetailTarget["spaceId"] != "actual-space" {
		t.Fatal("review task lacks current-space navigation", events[0].DetailTarget)
	}
	if events[0].Detail.DetailTarget["spaceId"] != "actual-space" {
		t.Fatal("nested target diverged")
	}
	for _, event := range events[1:] {
		if event.DetailTarget["deleted"] != true || event.DetailTarget["spaceId"] != "" {
			t.Fatal("deleted/missing review remained navigable", event.DetailTarget)
		}
	}
	// Dependency unavailable must not reuse a frozen/stale navigation target.
	service.svcCtx.DefaultDB = nil
	service.hydrateActivityDetailTargetSpaces(events[:1])
	if _, exists := events[0].DetailTarget["spaceId"]; exists {
		t.Fatal("unverified stored space was trusted", events[0].DetailTarget)
	}
}

func TestResolveActivityObjectContext(t *testing.T) {
	logic := &ActivityLogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: &activityNotifyRequirementsModel{spaceByReq: map[string]string{
				"req-1": "space-1",
			}},
			WorkItemsModel: &activityNotifyWorkItemsModel{item: &model.WorkItems{Id: "wi-1", RequirementId: "req-1"}},
			BugsModel:      &activityNotifyBugsModel{bug: &model.Bugs{Id: "bug-1", RequirementId: sql.NullString{String: "req-1", Valid: true}}},
		}},
	}

	cases := []struct {
		name       string
		objectType string
		objectID   string
		wantReq    string
		wantSpace  string
	}{
		{"requirement", string(types.ActivityObjectTypeRequirement), "req-1", "req-1", "space-1"},
		{"task work item", string(types.ActivityObjectTypeTask), "wi-1", "req-1", "space-1"},
		{"bug", string(types.ActivityObjectTypeBug), "bug-1", "req-1", "space-1"},
		{"project unsupported", string(types.ActivityObjectTypeProject), "proj-1", "", ""},
		{"empty object id", string(types.ActivityObjectTypeBug), "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, space := logic.resolveActivityObjectContext(tc.objectType, tc.objectID)
			if req != tc.wantReq || space != tc.wantSpace {
				t.Fatalf("resolveActivityObjectContext(%q,%q) = (%q,%q), want (%q,%q)", tc.objectType, tc.objectID, req, space, tc.wantReq, tc.wantSpace)
			}
		})
	}
}

func TestResolveActivityObjectContextNilServiceContext(t *testing.T) {
	logic := &ActivityLogic{ctx: context.Background()}
	req, space := logic.resolveActivityObjectContext(string(types.ActivityObjectTypeRequirement), "req-1")
	if req != "" || space != "" {
		t.Fatalf("nil svcCtx should yield empty, got (%q,%q)", req, space)
	}
}

func TestHydrateActivityDetailTargetSpaces(t *testing.T) {
	logic := &ActivityLogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: &activityNotifyRequirementsModel{spaceByReq: map[string]string{
				"req-1": "space-1",
				"req-2": "space-2",
			}},
			WorkItemsModel: &activityNotifyWorkItemsModel{item: &model.WorkItems{Id: "wi-1", RequirementId: "req-2"}},
		}},
	}

	events := []activityEventDocument{
		{ObjectType: "bug", ObjectID: "bug-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "requirement", "objectId": "req-1"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "task", "objectId": "wi-1"}},
		{ObjectType: "requirement", ObjectID: "req-2", DetailTarget: map[string]any{"targetType": "node", "objectType": "node", "objectId": "node-1"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "artifact", "objectId": "artifact-1"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"}},
	}

	logic.hydrateActivityDetailTargetSpaces(events)

	if got := events[0].DetailTarget["spaceId"]; got != "space-1" {
		t.Fatalf("relation requirement spaceId = %v, want space-1", got)
	}
	if got := events[1].DetailTarget["spaceId"]; got != "space-2" {
		t.Fatalf("relation task spaceId = %v, want space-2", got)
	}
	if got := events[2].DetailTarget["spaceId"]; got != "space-2" {
		t.Fatalf("node spaceId = %v, want space-2", got)
	}
	if _, ok := events[3].DetailTarget["spaceId"]; ok {
		t.Fatalf("artifact target should not get spaceId: %#v", events[3].DetailTarget)
	}
	if _, ok := events[4].DetailTarget["spaceId"]; ok {
		t.Fatalf("field target should not get spaceId: %#v", events[4].DetailTarget)
	}
}

func TestHydrateActivityDetailTargetSpacesNilServiceContext(t *testing.T) {
	logic := &ActivityLogic{ctx: context.Background()}
	events := []activityEventDocument{
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "requirement", "objectId": "req-1"}},
	}
	logic.hydrateActivityDetailTargetSpaces(events)
	if _, ok := events[0].DetailTarget["spaceId"]; ok {
		t.Fatalf("nil svcCtx should not hydrate spaceId: %#v", events[0].DetailTarget)
	}
}

func TestHydrateActivityDetailTargetSpacesBatchesLookups(t *testing.T) {
	requirements := &activityNotifyRequirementsModel{spaceByReq: map[string]string{
		"req-1": "space-1",
		"req-2": "space-2",
	}}
	workItems := &activityNotifyWorkItemsModel{item: &model.WorkItems{Id: "wi-1", RequirementId: "req-1"}}
	logic := &ActivityLogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
			WorkItemsModel:    workItems,
		}},
	}

	events := []activityEventDocument{
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "requirement", "objectId": "req-1"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "requirement", "objectId": "req-2"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "relation", "objectType": "task", "objectId": "wi-1"}},
		{ObjectType: "requirement", ObjectID: "req-2", DetailTarget: map[string]any{"targetType": "node", "objectType": "node", "objectId": "node-1"}},
	}

	logic.hydrateActivityDetailTargetSpaces(events)

	if requirements.spaceBatchCalls != 1 {
		t.Fatalf("requirement space lookups should be batched into one call, got %d", requirements.spaceBatchCalls)
	}
	if workItems.findByIDsCalls != 1 {
		t.Fatalf("work item lookups should be batched into one call, got %d", workItems.findByIDsCalls)
	}
	if got := events[0].DetailTarget["spaceId"]; got != "space-1" {
		t.Fatalf("event[0] spaceId = %v, want space-1", got)
	}
	if got := events[1].DetailTarget["spaceId"]; got != "space-2" {
		t.Fatalf("event[1] spaceId = %v, want space-2", got)
	}
	if got := events[2].DetailTarget["spaceId"]; got != "space-1" {
		t.Fatalf("event[2] task spaceId = %v, want space-1", got)
	}
	if got := events[3].DetailTarget["spaceId"]; got != "space-2" {
		t.Fatalf("event[3] node spaceId = %v, want space-2", got)
	}
}

func TestHydrateActivityDetailTargetSpacesSkipsUnsupportedTargets(t *testing.T) {
	logic := &ActivityLogic{
		ctx:    context.Background(),
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &activityNotifyRequirementsModel{spaceByReq: map[string]string{}}}},
	}
	events := []activityEventDocument{
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "artifact", "objectId": "artifact-1"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "members", "roleKey": "dev"}},
		{ObjectType: "requirement", ObjectID: "req-1", DetailTarget: map[string]any{"targetType": "risk", "riskId": "risk-1"}},
	}
	logic.hydrateActivityDetailTargetSpaces(events)
	for i, event := range events {
		if _, ok := event.DetailTarget["spaceId"]; ok {
			t.Fatalf("event[%d] unsupported target should not get spaceId: %#v", i, event.DetailTarget)
		}
	}
}
