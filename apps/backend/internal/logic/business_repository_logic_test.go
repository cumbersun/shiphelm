package logic

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type businessRepositoryBusinessRepo struct {
	repo.BusinessRepository
	rows map[string]repo.BusinessRecord
}

func (r *businessRepositoryBusinessRepo) Get(_ context.Context, id string) (repo.BusinessRecord, error) {
	row, ok := r.rows[id]
	if !ok {
		return repo.BusinessRecord{}, repo.ErrBusinessNotFound
	}
	return row, nil
}

func (r *businessRepositoryBusinessRepo) ListChildrenByParentIDs(_ context.Context, parentIDs []string, status string) ([]repo.BusinessRecord, error) {
	parents := make(map[string]struct{}, len(parentIDs))
	for _, parentID := range parentIDs {
		parents[parentID] = struct{}{}
	}
	result := make([]repo.BusinessRecord, 0)
	for _, row := range r.rows {
		if _, ok := parents[row.ParentID]; !ok {
			continue
		}
		if status != "" && row.Status != status {
			continue
		}
		result = append(result, row)
	}
	return result, nil
}

type memoryBusinessRepositoryBindingRepo struct {
	repo.BusinessRepositoryBindingRepository
	rows []repo.BusinessRepositoryRecord
}

type emptyBusinessModuleRepo struct {
	repo.BusinessModuleRepository
}

func (emptyBusinessModuleRepo) ListByBusinessIDs(context.Context, []string) ([]repo.BusinessModule, error) {
	return []repo.BusinessModule{}, nil
}

func (r *memoryBusinessRepositoryBindingRepo) ListByBusinessIDs(_ context.Context, ids []string) ([]repo.BusinessRepositoryRecord, error) {
	allowed := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		allowed[id] = struct{}{}
	}
	result := make([]repo.BusinessRepositoryRecord, 0)
	for _, row := range r.rows {
		if _, ok := allowed[row.BusinessID]; ok {
			result = append(result, row)
		}
	}
	return result, nil
}

func (r *memoryBusinessRepositoryBindingRepo) CreateMany(_ context.Context, inputs []repo.CreateBusinessRepositoryInput) (int, error) {
	for i, input := range inputs {
		now := time.Unix(1786590000+int64(i), 0).UTC()
		r.rows = append(r.rows, repo.BusinessRepositoryRecord{
			ID: "repository-new-" + input.RepoName, BusinessID: input.BusinessID, RepoName: input.RepoName,
			RepoURL: input.RepoURL, DevTags: input.DevTags, CreatedBy: input.CreatedBy, CreatedAt: now, UpdatedAt: now,
		})
	}
	return len(inputs), nil
}

func (r *memoryBusinessRepositoryBindingRepo) SoftDelete(_ context.Context, businessID, repositoryID string) error {
	for i, row := range r.rows {
		if row.BusinessID == businessID && row.ID == repositoryID {
			r.rows = append(r.rows[:i], r.rows[i+1:]...)
			return nil
		}
	}
	return repo.ErrBusinessRepositoryBindingNotFound
}

func newBusinessRepositoryLogic() (*LifecycleAPILogic, *memoryBusinessRepositoryBindingRepo) {
	bindingRepo := &memoryBusinessRepositoryBindingRepo{rows: []repo.BusinessRepositoryRecord{
		{ID: "repository-existing", BusinessID: "child-1", RepoName: "existing", RepoURL: "https://gitlab.example.com/group/existing.git", DevTags: []string{"frontend"}},
	}}
	service := &svc.ServiceContext{
		BusinessModuleRepo: &emptyBusinessModuleRepo{},
		BusinessRepo: &businessRepositoryBusinessRepo{rows: map[string]repo.BusinessRecord{
			"parent-1": {ID: "parent-1", SpaceID: "space-1", Name: "一级业务线"},
			"child-1":  {ID: "child-1", SpaceID: "space-1", ParentID: "parent-1", Name: "二级业务线", Status: "ACTIVE", CreatedBy: "owner-1"},
		}},
		BusinessRepositoryBindingRepo: bindingRepo,
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"parent-1", "child-1"},
		"owner_authorized_business_ids": []string{"parent-1", "child-1"},
	})
	return NewLifecycleAPILogic(ctx, service), bindingRepo
}

func TestAddBusinessRepositories_NormalizesAndCounts(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	result, err := logic.AddBusinessRepositories("child-1", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{
			" https://gitlab.example.com/group/repo-a.git ",
			"https://gitlab.example.com/group/repo-a.git",
			"https://gitlab.example.com/group/existing.git",
			"not-a-url",
		},
		DevTags: []string{"frontend", "backend"},
	})
	if err != nil {
		t.Fatalf("AddBusinessRepositories() error = %v", err)
	}
	if result.AddedCount != 1 || result.DuplicateCount != 2 || result.InvalidCount != 1 {
		t.Fatalf("unexpected counts: %#v", result)
	}
	if len(result.Repositories) != 2 || result.Repositories[0].RepoName == "" {
		t.Fatalf("unexpected repositories: %#v", result.Repositories)
	}
}

func TestAddBusinessRepositories_RejectsParentBusinessWithChildren(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	_, err := logic.AddBusinessRepositories("parent-1", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{"https://gitlab.example.com/group/repo.git"},
		DevTags:  []string{"app"},
	})
	if err == nil || err.Error() != "repositories can only be linked to a parent business without children" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAddBusinessRepositories_ParentChildStatuses(t *testing.T) {
	for _, tt := range []struct {
		name        string
		statuses    []string
		wantAllowed bool
	}{
		{name: "all inactive", statuses: []string{"INACTIVE", "INACTIVE"}, wantAllowed: true},
		{name: "mixed active and inactive", statuses: []string{"INACTIVE", "ACTIVE"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logic, bindings := newBusinessRepositoryLogic()
			businesses := logic.svcCtx.BusinessRepo.(*businessRepositoryBusinessRepo)
			for i, status := range tt.statuses {
				id := fmt.Sprintf("child-%d", i+1)
				businesses.rows[id] = repo.BusinessRecord{ID: id, ParentID: "parent-1", SpaceID: "space-1", Status: status}
			}
			before := len(bindings.rows)
			result, err := logic.AddBusinessRepositories("parent-1", &types.AddBusinessRepositoriesRequest{
				RepoURLs: []string{"https://gitlab.example.com/group/parent-repo.git"},
				DevTags:  []string{"FE", "BE"},
			})
			if !tt.wantAllowed {
				if err == nil || len(bindings.rows) != before {
					t.Fatalf("active child must block binding: result=%#v, err=%v, rows=%#v", result, err, bindings.rows)
				}
				return
			}
			if err != nil {
				t.Fatalf("inactive children must allow parent binding: %v", err)
			}
			if result.AddedCount != 1 || len(result.Repositories) != 1 || result.Repositories[0].RepoName != "parent-repo" {
				t.Fatalf("unexpected response: %#v", result)
			}
			if len(bindings.rows) != before+1 || bindings.rows[before].BusinessID != "parent-1" || !reflect.DeepEqual(bindings.rows[before].DevTags, []string{"FE", "BE"}) {
				t.Fatalf("unexpected persisted binding: %#v", bindings.rows)
			}
		})
	}
}

func TestAddBusinessRepositories_AllowsParentWithoutChildren(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.svcCtx.BusinessRepo.(*businessRepositoryBusinessRepo).rows["parent-2"] = repo.BusinessRecord{
		ID: "parent-2", SpaceID: "space-1", Name: "无子级业务线",
	}
	logic.ctx = context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	result, err := logic.AddBusinessRepositories("parent-2", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{"https://gitlab.example.com/group/parent-repo.git"},
		DevTags:  []string{"backend"},
	})
	if err != nil {
		t.Fatalf("AddBusinessRepositories() error = %v", err)
	}
	if result.AddedCount != 1 || len(result.Repositories) != 1 || result.Repositories[0].RepoName != "parent-repo" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestDeleteBusinessRepository_ReturnsLatestList(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	result, err := logic.DeleteBusinessRepository("child-1", "repository-existing")
	if err != nil {
		t.Fatalf("DeleteBusinessRepository() error = %v", err)
	}
	if len(result.Repositories) != 0 {
		t.Fatalf("repositories = %#v, want empty", result.Repositories)
	}
}

func TestBusinessRepositories_RejectsViewer(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "viewer-1")
	_, err := logic.AddBusinessRepositories("child-1", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{"https://gitlab.example.com/group/repo.git"},
		DevTags:  []string{"frontend"},
	})
	if err != ErrPermBusinessRepository {
		t.Fatalf("AddBusinessRepositories() error = %v, want permission error", err)
	}
	_, err = logic.DeleteBusinessRepository("child-1", "repository-existing")
	if err != ErrPermBusinessRepository {
		t.Fatalf("DeleteBusinessRepository() error = %v, want permission error", err)
	}
}

func TestBusinessRepositories_RejectsOwnerWithoutBusinessAuthorization(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.ctx = context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"owner_authorized_business_ids": []string{"parent-1"},
	})

	_, err := logic.AddBusinessRepositories("child-1", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{"https://gitlab.example.com/group/repo.git"},
		DevTags:  []string{"frontend"},
	})
	if err != ErrPermBusinessRepository {
		t.Fatalf("AddBusinessRepositories() error = %v, want permission error", err)
	}
}

func TestBusinessRepositories_MixedRoleUsesTargetSpaceScope(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.ctx = context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"is_space_admin":                true,
		"managed_space_ids":             []string{"other-space"},
		"authorized_business_ids":       []string{"parent-1", "child-1"},
		"owner_authorized_business_ids": []string{"parent-1"},
	})

	_, err := logic.AddBusinessRepositories("child-1", &types.AddBusinessRepositoriesRequest{
		RepoURLs: []string{"https://gitlab.example.com/group/repo.git"},
		DevTags:  []string{"FE"},
	})
	if err != ErrPermBusinessRepository {
		t.Fatalf("mixed-role AddBusinessRepositories() error = %v, want target-space permission error", err)
	}
}

func TestCanManageBusinessRepositories_Admins(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.ctx = context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":    true,
		"managed_space_ids": []string{"space-1"},
	})
	if !logic.canManageBusinessRepositories(repo.BusinessRecord{SpaceID: "space-1"}) {
		t.Fatal("space admin should be allowed")
	}
	if logic.canManageBusinessRepositories(repo.BusinessRecord{SpaceID: "space-2"}) {
		t.Fatal("space admin must not manage repositories outside managed spaces")
	}
	logic.ctx = context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	if !logic.canManageBusinessRepositories(repo.BusinessRecord{}) {
		t.Fatal("system admin should be allowed")
	}
}

func TestNormalizeBusinessRepositoryURL(t *testing.T) {
	repoURL, name, ok := normalizeBusinessRepositoryURL(" https://gitlab.example.com/group/copy-trade.git?ref=main#readme ")
	if !ok || repoURL != "https://gitlab.example.com/group/copy-trade.git" || name != "copy-trade" {
		t.Fatalf("normalize result = (%q, %q, %v)", repoURL, name, ok)
	}
}

func TestNormalizeBusinessRepositoryTagsExpandsCategoriesToRoleEnums(t *testing.T) {
	tags, err := normalizeBusinessRepositoryTags([]string{"frontend", "backend", "app", "BE"})
	if err != nil {
		t.Fatalf("normalizeBusinessRepositoryTags() error = %v", err)
	}
	want := []string{"FE", "WBE", "BE", "RD", "APP", "ANDROID", "IOS", "FLUTTER"}
	if !reflect.DeepEqual(tags, want) {
		t.Fatalf("tags = %#v, want %#v", tags, want)
	}
}

func TestNormalizeBusinessRepositoryTagsAcceptsAllRoleKeys(t *testing.T) {
	tags, err := normalizeBusinessRepositoryTags([]string{"PMO", "PD", "QC", "OPS", "HRBP"})
	if err != nil {
		t.Fatalf("normalizeBusinessRepositoryTags() error = %v", err)
	}
	want := []string{"PMO", "PD", "QC", "OPS", "HRBP"}
	if !reflect.DeepEqual(tags, want) {
		t.Fatalf("tags = %#v, want %#v", tags, want)
	}
}

func TestNormalizeBusinessRepositoryTagsRejectsInvalidRoleKey(t *testing.T) {
	if _, err := normalizeBusinessRepositoryTags([]string{"QC!"}); err == nil {
		t.Fatal("normalizeBusinessRepositoryTags() should reject malformed role key")
	}
}
