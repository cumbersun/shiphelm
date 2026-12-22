package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestSpaceLifecycleWebhookErrorsDoNotBlockMainFlow(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		webhookRepo := &fakeWebhookRepo{createEventErr: errors.New("webhook outbox write failed")}
		spaceRepo := newSpaceWebhookAsyncRepo()
		logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
			SpaceRepo:   spaceRepo,
			WebhookRepo: webhookRepo,
		})

		resp, err := logic.CreateSpace(&types.CreateLifecycleSpaceRequest{
			Name:        "支付空间",
			Description: "支付业务线专用空间",
			Status:      "ACTIVE",
		})
		if err != nil {
			t.Fatalf("CreateSpace should not return webhook error: %v", err)
		}
		if resp == nil || resp.ID != "space-created" {
			t.Fatalf("unexpected create response: %#v", resp)
		}
		waitForWebhookCreateEventCall(t, webhookRepo)
	})

	t.Run("patch", func(t *testing.T) {
		webhookRepo := &fakeWebhookRepo{createEventErr: errors.New("webhook outbox write failed")}
		spaceRepo := newSpaceWebhookAsyncRepo()
		spaceRepo.seed(repo.SpaceRecord{
			ID:          "space-1",
			Name:        "支付空间",
			Description: "支付业务线专用空间",
			Status:      "ACTIVE",
			CreatedBy:   "u-1",
			UpdatedBy:   "u-1",
			CreatedAt:   time.Unix(1775000000, 0).UTC(),
			UpdatedAt:   time.Unix(1775000000, 0).UTC(),
		})
		logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
			SpaceRepo:   spaceRepo,
			WebhookRepo: webhookRepo,
		})
		name := "支付核心空间"

		resp, err := logic.PatchSpace("space-1", &types.PatchLifecycleSpaceRequest{Name: &name})
		if err != nil {
			t.Fatalf("PatchSpace should not return webhook error: %v", err)
		}
		if resp == nil || resp.Name != name {
			t.Fatalf("unexpected patch response: %#v", resp)
		}
		waitForWebhookCreateEventCall(t, webhookRepo)
	})

	t.Run("delete", func(t *testing.T) {
		webhookRepo := &fakeWebhookRepo{createEventErr: errors.New("webhook outbox write failed")}
		spaceRepo := newSpaceWebhookAsyncRepo()
		spaceRepo.seed(repo.SpaceRecord{
			ID:          "space-1",
			Name:        "支付空间",
			Description: "支付业务线专用空间",
			Status:      "ACTIVE",
			CreatedBy:   "u-1",
			UpdatedBy:   "u-1",
			CreatedAt:   time.Unix(1775000000, 0).UTC(),
			UpdatedAt:   time.Unix(1775000000, 0).UTC(),
		})
		logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
			SpaceRepo:   spaceRepo,
			WebhookRepo: webhookRepo,
		})

		resp, err := logic.DeleteSpace("space-1")
		if err != nil {
			t.Fatalf("DeleteSpace should not return webhook error: %v", err)
		}
		if resp["id"] != "space-1" {
			t.Fatalf("unexpected delete response: %#v", resp)
		}
		waitForWebhookCreateEventCall(t, webhookRepo)
	})
}

func TestSpaceNexusSubscriptionSyncErrorsDoNotBlockMainFlow(t *testing.T) {
	enabled := true
	webhookRepo := &fakeWebhookRepo{syncConfiguredErr: errors.New("sync configured subscription failed")}
	spaceRepo := newSpaceWebhookAsyncRepo()
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{Webhook: config.WebhookConf{Nexus: config.NexusWebhookConf{
			Enabled: &enabled,
			URL:     "https://nexus.example",
			Auth: config.NexusWebhookAuthConf{
				APIKey:        "ak_test",
				Authorization: "Bearer nexus-token",
			},
		}}},
		SpaceRepo:   spaceRepo,
		WebhookRepo: webhookRepo,
	})

	resp, err := logic.CreateSpace(&types.CreateLifecycleSpaceRequest{
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
	})
	if err != nil {
		t.Fatalf("CreateSpace should not return subscription sync error: %v", err)
	}
	if resp == nil || resp.ID != "space-created" {
		t.Fatalf("unexpected create response: %#v", resp)
	}
	waitForWebhookCreateEventCall(t, webhookRepo)
}

func TestWorkItemLifecycleWebhookSnapshotErrorsDoNotBlockMainFlow(t *testing.T) {
	called := make(chan struct{})
	release := make(chan struct{})
	requirements := &blockingRequirementsModel{called: called, release: release}
	defer close(release)
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		},
		WebhookRepo: &fakeWebhookRepo{},
	})
	done := make(chan error, 1)
	go func() {
		done <- service.publishNodeStatusWebhookFromWorkItem(&model.RequirementNodes{
			Id:            "node-1",
			RequirementId: "req-1",
			Status:        string(types.LifecycleCardStatusDone),
		}, string(types.LifecycleCardStatusActive))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("webhook snapshot failure should not block work item flow: %v", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("work item flow blocked on webhook snapshot lookup")
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("expected async webhook snapshot lookup to be attempted")
	}
}

func waitForWebhookCreateEventCall(t *testing.T, webhookRepo *fakeWebhookRepo) {
	t.Helper()
	deadline := time.After(time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		webhookRepo.mu.Lock()
		calls := webhookRepo.createEventCalls
		webhookRepo.mu.Unlock()
		if calls > 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("expected async webhook event creation to be attempted")
		case <-ticker.C:
		}
	}
}

type blockingRequirementsModel struct {
	model.RequirementsModel
	called  chan struct{}
	release chan struct{}
}

func (m *blockingRequirementsModel) FindOne(context.Context, string) (*model.Requirements, error) {
	close(m.called)
	<-m.release
	return nil, errors.New("snapshot lookup failed")
}

type spaceWebhookAsyncRepo struct {
	spaces map[string]repo.SpaceRecord
}

func newSpaceWebhookAsyncRepo() *spaceWebhookAsyncRepo {
	return &spaceWebhookAsyncRepo{spaces: map[string]repo.SpaceRecord{}}
}

func (r *spaceWebhookAsyncRepo) seed(space repo.SpaceRecord) {
	r.spaces[space.ID] = space
}

func (r *spaceWebhookAsyncRepo) List(context.Context, repo.SpaceListFilter) ([]repo.SpaceRecord, int64, error) {
	items := make([]repo.SpaceRecord, 0, len(r.spaces))
	for _, item := range r.spaces {
		items = append(items, item)
	}
	return items, int64(len(items)), nil
}

func (r *spaceWebhookAsyncRepo) Create(_ context.Context, input repo.CreateSpaceInput) (repo.SpaceRecord, error) {
	now := time.Now().UTC()
	space := repo.SpaceRecord{
		ID:          "space-created",
		Name:        input.Name,
		Description: input.Description,
		Status:      input.Status,
		CreatedBy:   input.CreatedBy,
		UpdatedBy:   input.UpdatedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	r.spaces[space.ID] = space
	return space, nil
}

func (r *spaceWebhookAsyncRepo) Get(_ context.Context, id string) (repo.SpaceRecord, error) {
	space, ok := r.spaces[id]
	if !ok {
		return repo.SpaceRecord{}, repo.ErrSpaceNotFound
	}
	return space, nil
}

func (r *spaceWebhookAsyncRepo) ListBusinesses(context.Context, string) ([]repo.SpaceBusinessRecord, error) {
	return nil, nil
}

func (r *spaceWebhookAsyncRepo) Update(_ context.Context, input repo.UpdateSpaceInput) (repo.SpaceRecord, error) {
	space, ok := r.spaces[input.ID]
	if !ok {
		return repo.SpaceRecord{}, repo.ErrSpaceNotFound
	}
	space.Name = input.Name
	space.Description = input.Description
	space.Status = input.Status
	space.UpdatedBy = input.UpdatedBy
	space.UpdatedAt = time.Now().UTC()
	r.spaces[input.ID] = space
	return space, nil
}

func (r *spaceWebhookAsyncRepo) Delete(_ context.Context, id, _ string) error {
	if _, ok := r.spaces[id]; !ok {
		return repo.ErrSpaceNotFound
	}
	delete(r.spaces, id)
	return nil
}
