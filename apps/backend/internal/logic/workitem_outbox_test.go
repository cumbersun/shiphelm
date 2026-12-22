package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type createdEventWorkItemsModel struct {
	model.WorkItemsModel
	inserts int
}

func (m *createdEventWorkItemsModel) Insert(_ context.Context, _ *model.WorkItems) (sql.Result, error) {
	m.inserts++
	return nil, nil
}

type createdEventBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

func (m *createdEventBugsModel) FindOne(_ context.Context, _ string) (*model.Bugs, error) {
	return m.bug, nil
}

type createdEventSpaceQuery struct {
	repo.SpaceIDQueryRepo
	spaceID string
}

func (m *createdEventSpaceQuery) GetSpaceIDByBusinessID(_ context.Context, _ string) (string, error) {
	return m.spaceID, nil
}

func TestInsertBugWorkItemWithCreatedWebhookEventWritesOutboxOnce(t *testing.T) {
	fakeWebhook := &fakeWebhookRepo{}
	workItems := &createdEventWorkItemsModel{}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			WorkItemsModel: workItems,
			BugsModel:      &createdEventBugsModel{bug: &model.Bugs{Id: "bug-atomic"}},
		},
		WebhookRepo: fakeWebhook,
	}
	workItem := &model.WorkItems{Id: "work-item-atomic", WorkItemType: "bug"}

	if err := insertWorkItemWithCreatedWebhookEvent(context.Background(), svcCtx, workItem, workItemWebhookContext{
		EventType: "work_item.created",
		BugID:     "bug-atomic",
	}); err != nil {
		t.Fatalf("insert work item with created event: %v", err)
	}
	if workItems.inserts != 1 {
		t.Fatalf("work item inserts=%d, want 1", workItems.inserts)
	}
	if len(fakeWebhook.events) != 1 || fakeWebhook.events[0].EventType != "work_item.created" {
		t.Fatalf("unexpected outbox events: %#v", fakeWebhook.events)
	}
	if fakeWebhook.events[0].ObjectType != "work_item" || fakeWebhook.events[0].ObjectID != workItem.Id {
		t.Fatalf("unexpected outbox object: %#v", fakeWebhook.events[0])
	}
}

func TestBugCreateEmitsBugAndWorkItemCreatedEventsOnce(t *testing.T) {
	fakeWebhook := &fakeWebhookRepo{}
	workItems := &createdEventWorkItemsModel{}
	bug := &model.Bugs{Id: "bug-created", PrimaryBusinessId: "business-1"}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			WorkItemsModel: workItems,
			BugsModel:      &createdEventBugsModel{bug: bug},
		},
		WebhookRepo:      fakeWebhook,
		SpaceIDQueryRepo: &createdEventSpaceQuery{spaceID: "space-1"},
	}
	workItem := &model.WorkItems{Id: "work-item-created", WorkItemType: "bug"}

	if err := insertWorkItemWithCreatedWebhookEvent(context.Background(), svcCtx, workItem, workItemWebhookContext{
		EventType: "work_item.created",
		BugID:     bug.Id,
	}); err != nil {
		t.Fatalf("insert bug work item with created event: %v", err)
	}
	if err := publishBugWebhookEvent(context.Background(), svcCtx, bug, "bug.created"); err != nil {
		t.Fatalf("publish bug created event: %v", err)
	}

	eventCounts := map[string]int{}
	for _, event := range fakeWebhook.events {
		eventCounts[event.EventType]++
	}
	if eventCounts["bug.created"] != 1 || eventCounts["work_item.created"] != 1 || len(fakeWebhook.events) != 2 {
		t.Fatalf("unexpected events: counts=%#v events=%#v", eventCounts, fakeWebhook.events)
	}
}

func TestInsertWorkItemWithCreatedWebhookEventPropagatesOutboxFailure(t *testing.T) {
	fakeWebhook := &fakeWebhookRepo{createEventErr: errors.New("outbox unavailable")}
	workItems := &createdEventWorkItemsModel{}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{WorkItemsModel: workItems},
		WebhookRepo: fakeWebhook,
	}

	err := insertWorkItemWithCreatedWebhookEvent(context.Background(), svcCtx, &model.WorkItems{
		Id: "work-item-no-silent-success", WorkItemType: "requirement",
	}, workItemWebhookContext{EventType: "work_item.created"})
	if err == nil {
		t.Fatal("expected outbox failure to be returned")
	}
	if !errors.Is(err, fakeWebhook.createEventErr) {
		t.Fatalf("error=%v does not contain outbox failure", err)
	}
	if workItems.inserts != 1 {
		t.Fatalf("work item inserts=%d, want 1 before transaction rollback", workItems.inserts)
	}
}

var _ repo.WebhookRepository = (*fakeWebhookRepo)(nil)
