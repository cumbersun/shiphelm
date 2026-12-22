package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
)

type resourcePoolSyncDirectoryStub struct {
	users []LarkSnapshotUser
}

func (d resourcePoolSyncDirectoryStub) FindUsersByDepartment(context.Context, string) ([]LarkSnapshotUser, error) {
	return d.users, nil
}

func TestResourcePoolSyncCollectDoesNotCopyLocalRolesToProfile(t *testing.T) {
	userID := uuid.New()
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{
			UserID:   "lark-user-1",
			TenantID: "tenant-1",
			Role:     "DEV",
		}}},
		resolve: func(context.Context, LarkSnapshotUser) (uuid.UUID, error) {
			return userID, nil
		},
		resolveRoleCodes: func(context.Context, uuid.UUID) ([]string, error) {
			return []string{"PDO"}, nil
		},
		roots: []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("collect returned %d entries, want 1", len(entries))
	}
	if entries[0].IsOwner {
		t.Fatal("PDO role unexpectedly set the Owner marker")
	}
}

func TestResourcePoolSyncCollectDoesNotCopyConflictingLocalRolesToProfile(t *testing.T) {
	userID := uuid.New()
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{UserID: "lark-user-1", TenantID: "tenant-1"}}},
		resolve:   func(context.Context, LarkSnapshotUser) (uuid.UUID, error) { return userID, nil },
		resolveRoleCodes: func(context.Context, uuid.UUID) ([]string, error) {
			return []string{"FE", "BE"}, nil
		},
		roots: []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("collect returned %d entries, want 1", len(entries))
	}
	if entries[0].IsOwner {
		t.Fatal("FE/BE roles unexpectedly set the Owner marker")
	}
}

func TestResourcePoolSyncCollectMigratesOwnerRoleMarker(t *testing.T) {
	userID := uuid.New()
	service := &resourcePoolSyncService{
		directory:        resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{UserID: "lark-user-owner", TenantID: "tenant-1"}}},
		resolve:          func(context.Context, LarkSnapshotUser) (uuid.UUID, error) { return userID, nil },
		resolveRoleCodes: func(context.Context, uuid.UUID) ([]string, error) { return []string{"OWNER"}, nil },
		roots:            []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("collect returned %d entries, want 1", len(entries))
	}
	if !entries[0].IsOwner {
		t.Fatal("OWNER legacy role did not set the Owner marker in the sync snapshot")
	}
}

func TestResourcePoolSyncCollectDoesNotUseLarkRoleAsLocalAssignment(t *testing.T) {
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{
			UserID:   "lark-user-1",
			TenantID: "tenant-1",
			Role:     "DEV",
		}}},
		resolve: func(context.Context, LarkSnapshotUser) (uuid.UUID, error) {
			return uuid.New(), nil
		},
		resolveRoleCodes: func(context.Context, uuid.UUID) ([]string, error) {
			return nil, nil
		},
		roots: []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("collect returned %d entries, want 1", len(entries))
	}
	if entries[0].IsOwner {
		t.Fatal("Lark DEV role unexpectedly set the Owner marker without local assignment")
	}
}

func TestResourcePoolSyncCollectFailsWhenLocalRoleLookupFails(t *testing.T) {
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{
			UserID:   "lark-user-1",
			TenantID: "tenant-1",
			Role:     "DEV",
		}}},
		resolve: func(context.Context, LarkSnapshotUser) (uuid.UUID, error) {
			return uuid.New(), nil
		},
		resolveRoleCodes: func(context.Context, uuid.UUID) ([]string, error) {
			return nil, errors.New("role store unavailable")
		},
		roots: []string{"root-department"},
	}

	if _, _, err := service.collect(context.Background()); err == nil {
		t.Fatal("collect succeeded when local role lookup failed")
	}
}

func TestResourcePoolSyncCollectSkipsInactiveLarkUsers(t *testing.T) {
	activeID := uuid.New()
	resolved := make([]string, 0, 2)
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{
			{UserID: "active-user", TenantID: "tenant-1", EmploymentStatus: "active"},
			{UserID: "departed-user", TenantID: "tenant-1", EmploymentStatus: "terminated"},
		}},
		resolve: func(_ context.Context, user LarkSnapshotUser) (uuid.UUID, error) {
			resolved = append(resolved, user.UserID)
			return activeID, nil
		},
		roots: []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 || entries[0].UserID != activeID {
		t.Fatalf("entries = %+v, want only active user %s", entries, activeID)
	}
	if len(resolved) != 1 || resolved[0] != "active-user" {
		t.Fatalf("resolved users = %v, want only active-user", resolved)
	}
}

func TestResourcePoolSyncCollectAcceptsAllInactiveSnapshot(t *testing.T) {
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{
			{UserID: "departed-user", TenantID: "tenant-1", EmploymentStatus: "inactive"},
		}},
		resolve: func(context.Context, LarkSnapshotUser) (uuid.UUID, error) {
			t.Fatal("inactive user should not be resolved")
			return uuid.Nil, nil
		},
		roots: []string{"root-department"},
	}

	entries, digest, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error for an all-inactive snapshot: %v", err)
	}
	if len(entries) != 0 || digest == "" {
		t.Fatalf("collect returned entries=%+v digest=%q, want empty entries and a stable digest", entries, digest)
	}
}

func TestResourcePoolSyncCollectKeepsOpenIDBesideUserID(t *testing.T) {
	userID := uuid.New()
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{
			UserID: "Miquel-codrive-FE-RDJ",
			OpenID: "ou_86251557e262a63e02d8561fc1121a88",
		}}},
		resolve: func(context.Context, LarkSnapshotUser) (uuid.UUID, error) { return userID, nil },
		roots:   []string{"root-department"},
	}

	entries, _, err := service.collect(context.Background())
	if err != nil {
		t.Fatalf("collect returned error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("collect returned %d entries, want 1", len(entries))
	}
	if entries[0].LarkUserID != "Miquel-codrive-FE-RDJ" {
		t.Fatalf("LarkUserID = %q", entries[0].LarkUserID)
	}
	if entries[0].LarkOpenID != "ou_86251557e262a63e02d8561fc1121a88" {
		t.Fatalf("LarkOpenID = %q, directory open_id was discarded", entries[0].LarkOpenID)
	}
}

func TestResourcePoolSyncCollectRejectsTrulyEmptySnapshot(t *testing.T) {
	service := &resourcePoolSyncService{
		directory: resourcePoolSyncDirectoryStub{},
		roots:     []string{"root-department"},
	}
	if _, _, err := service.collect(context.Background()); err == nil {
		t.Fatal("collect succeeded for an empty Lark directory; this could deactivate every profile")
	}
}

type resourcePoolSyncSnapshotStoreCapture struct {
	excludedBusinessBindingSpaceIDs []string
}

func (s *resourcePoolSyncSnapshotStoreCapture) ApplySnapshot(_ context.Context, _ uuid.UUID, _ []repo.ResourcePoolSnapshotEntry, excludedBusinessBindingSpaceIDs ...string) (int, int, error) {
	s.excludedBusinessBindingSpaceIDs = append([]string(nil), excludedBusinessBindingSpaceIDs...)
	return 1, 0, nil
}

type resourcePoolSyncRunRepositoryStub struct{}

func (resourcePoolSyncRunRepositoryStub) Get(context.Context, uuid.UUID) (repo.ResourcePoolSyncRun, error) {
	return repo.ResourcePoolSyncRun{}, nil
}

func (resourcePoolSyncRunRepositoryStub) Create(context.Context, *repo.ResourcePoolSyncRun) error {
	return nil
}

func (resourcePoolSyncRunRepositoryStub) Update(context.Context, *repo.ResourcePoolSyncRun) error {
	return nil
}

func (resourcePoolSyncRunRepositoryStub) FindActive(context.Context) (*repo.ResourcePoolSyncRun, error) {
	return nil, nil
}

func (resourcePoolSyncRunRepositoryStub) FindLatestSuccessful(context.Context) (*repo.ResourcePoolSyncRun, error) {
	return nil, nil
}

func TestResourcePoolSyncPassesExcludedBindingSpacesToSnapshotStore(t *testing.T) {
	excludedSpaceID := uuid.New().String()
	snapshotStore := &resourcePoolSyncSnapshotStoreCapture{}
	service := NewResourcePoolSyncService(
		resourcePoolSyncRunRepositoryStub{},
		snapshotStore,
		resourcePoolSyncDirectoryStub{users: []LarkSnapshotUser{{
			UserID: "lark-user-1", TenantID: "tenant-1", EmploymentStatus: "ACTIVE",
		}}},
		func(context.Context, LarkSnapshotUser) (uuid.UUID, error) { return uuid.New(), nil },
		ResourcePoolSyncServiceConfig{
			RootDepartmentIDs:               []string{"root-department"},
			ExcludedBusinessBindingSpaceIDs: []string{excludedSpaceID},
		},
	).(*resourcePoolSyncService)

	run := &repo.ResourcePoolSyncRun{ID: uuid.New(), Status: "running"}
	service.execute(context.Background(), run)

	if run.Status != "succeeded" {
		t.Fatalf("sync status = %q, want succeeded", run.Status)
	}
	if len(snapshotStore.excludedBusinessBindingSpaceIDs) != 1 || snapshotStore.excludedBusinessBindingSpaceIDs[0] != excludedSpaceID {
		t.Fatalf("excluded business binding spaces = %v, want [%s]", snapshotStore.excludedBusinessBindingSpaceIDs, excludedSpaceID)
	}
}
