package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func (r *businessRepositoryBusinessRepo) List(_ context.Context, f repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	rows := []repo.BusinessRecord{}
	for _, row := range r.rows {
		if f.SpaceID != "" && row.SpaceID != f.SpaceID {
			continue
		}
		if f.ParentID != nil && row.ParentID != *f.ParentID {
			continue
		}
		if f.Status != "" && row.Status != f.Status {
			continue
		}
		if len(f.BusinessIDs) > 0 && !containsTrimmedString(f.BusinessIDs, row.ID) {
			continue
		}
		rows = append(rows, row)
	}
	return rows, int64(len(rows)), nil
}

func TestConfigurableBusinessesIncludesInactiveChildrenAndParentRepositories(t *testing.T) {
	for _, parentFilter := range []string{"", "parent-1"} {
		t.Run("parent="+parentFilter, func(t *testing.T) {
			logic, bindings := newBusinessRepositoryLogic()
			businesses := logic.svcCtx.BusinessRepo.(*businessRepositoryBusinessRepo)
			child := businesses.rows["child-1"]
			child.Status = "INACTIVE"
			businesses.rows[child.ID] = child
			bindings.rows = append(bindings.rows, repo.BusinessRepositoryRecord{ID: "parent-repository", BusinessID: "parent-1", RepoName: "parent-repo"})
			result, err := logic.ListConfigurableBusinesses(&types.ConfigurableBusinessesQuery{SpaceID: "space-1", ParentID: &parentFilter})
			if err != nil {
				t.Fatal(err)
			}
			// Verify the public response, including serialized children/status and repository fields.
			payload, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var response types.ConfigurableBusinessesResponse
			if err := json.Unmarshal(payload, &response); err != nil {
				t.Fatal(err)
			}
			if len(response.List) != 1 {
				t.Fatalf("unexpected list: %s", payload)
			}
			parent := response.List[0]
			if !parent.HasChildren || len(parent.Children) != 1 || parent.Children[0].Status != "INACTIVE" || len(parent.Children[0].Repositories) != 1 {
				t.Fatalf("inactive child and its repository must remain visible: %s", payload)
			}
			if len(parent.Repositories) != 1 || parent.Repositories[0].ID != "parent-repository" {
				t.Fatalf("parent repository must remain visible: %s", payload)
			}
		})
	}
}

func TestConfigurableBusinessesPreservesOwnerScope(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	logic.ctx = context.WithValue(logic.ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner": true, "owner_authorized_business_ids": []string{"parent-1"},
	})
	result, err := logic.ListConfigurableBusinesses(&types.ConfigurableBusinessesQuery{SpaceID: "space-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.List) != 1 || len(result.List[0].Children) != 0 {
		t.Fatalf("unexpected scope: %#v", result)
	}
}

func TestGeneralBusinessesStillExcludesInactiveChildren(t *testing.T) {
	logic, _ := newBusinessRepositoryLogic()
	businesses := logic.svcCtx.BusinessRepo.(*businessRepositoryBusinessRepo)
	child := businesses.rows["child-1"]
	child.Status = "INACTIVE"
	businesses.rows[child.ID] = child
	result, err := logic.ListBusinesses(&types.LifecycleBusinessesQuery{SpaceID: "space-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.List) != 1 || len(result.List[0].Children) != 0 {
		t.Fatalf("unexpected general list: %#v", result)
	}
}
