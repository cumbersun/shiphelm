package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type querySpaceRequirementsModel struct {
	model.RequirementsModel
	spaceID string
	err     error
	calls   int
}

func (m *querySpaceRequirementsModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	m.calls++
	return m.spaceID, m.err
}

func querySpaceCtx(spaceIDs []string) context.Context {
	return context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": spaceIDs,
	})
}

func querySpaceSvc(requirements model.RequirementsModel) *svc.ServiceContext {
	return &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}}
}

func TestQueryEntitySpaceAccess(t *testing.T) {
	scoped := NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), &svc.ServiceContext{})

	for _, entity := range []string{"work_item", "schedule"} {
		err := scoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: entity})
		if !errors.Is(err, ErrQuerySpaceRequired) {
			t.Fatalf("%s empty space: got %v", entity, err)
		}
		err = scoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: entity, SpaceID: "space-other"})
		if !errors.Is(err, ErrQuerySpaceDenied) {
			t.Fatalf("%s foreign space: got %v", entity, err)
		}
		err = scoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: entity, SpaceIDs: []string{"space-1", "space-other"}})
		if !errors.Is(err, ErrQuerySpaceDenied) {
			t.Fatalf("%s mixed spaces: got %v", entity, err)
		}
		if err := scoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: entity, SpaceID: "space-1"}); err != nil {
			t.Fatalf("%s authorized space: %v", entity, err)
		}
	}

	admin := NewSearchQueryLogic(context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	}), &svc.ServiceContext{})
	if err := admin.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "work_item"}); !errors.Is(err, ErrQuerySpaceRequired) {
		t.Fatalf("admin empty space: got %v", err)
	}
	if err := admin.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "schedule", SpaceID: "space-other"}); err != nil {
		t.Fatalf("admin specified space: %v", err)
	}

	unscoped := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	if err := unscoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "work_item", SpaceID: "space-any"}); err != nil {
		t.Fatalf("unscoped specified space: %v", err)
	}
	if err := unscoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "schedule"}); !errors.Is(err, ErrQuerySpaceRequired) {
		t.Fatalf("unscoped empty space: got %v", err)
	}

	for _, entity := range []string{"requirement", "project", "bug", "mission"} {
		if err := scoped.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: entity}); err != nil {
			t.Fatalf("%s empty space must stay allowed: %v", entity, err)
		}
	}
}

func TestRequirementBugSpaceAccess(t *testing.T) {
	foreign := &querySpaceRequirementsModel{spaceID: "space-other"}
	l := NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), querySpaceSvc(foreign))
	err := l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "requirement_bug", RequirementID: "req-1"})
	if !errors.Is(err, ErrQuerySpaceDenied) {
		t.Fatalf("foreign requirement space: got %v", err)
	}

	missing := &querySpaceRequirementsModel{err: model.ErrNotFound}
	l = NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), querySpaceSvc(missing))
	err = l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "requirement_bug", RequirementID: "req-missing"})
	if !errors.Is(err, ErrQueryRequirementNotFound) {
		t.Fatalf("missing requirement: got %v", err)
	}

	emptySpace := &querySpaceRequirementsModel{spaceID: " "}
	l = NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), querySpaceSvc(emptySpace))
	err = l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "requirement_bug", RequirementID: "req-1"})
	if !errors.Is(err, ErrQueryRequirementNotFound) {
		t.Fatalf("empty requirement space: got %v", err)
	}

	allowed := &querySpaceRequirementsModel{spaceID: "space-1"}
	l = NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), querySpaceSvc(allowed))
	if err := l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "requirement_bug", RequirementID: " req-1 "}); err != nil {
		t.Fatalf("authorized requirement: %v", err)
	}

	unscopedModel := &querySpaceRequirementsModel{spaceID: "space-other"}
	l = NewSearchQueryLogic(context.Background(), querySpaceSvc(unscopedModel))
	if err := l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{Entity: "requirement_bug", RequirementID: "req-1"}); err != nil {
		t.Fatalf("unscoped requirement_bug: %v", err)
	}
	if unscopedModel.calls != 0 {
		t.Fatalf("unscoped lookup calls=%d", unscopedModel.calls)
	}
}

func TestSearchRejectsUnscopedWorkItemBeforeDatabase(t *testing.T) {
	l := NewSearchQueryLogic(querySpaceCtx([]string{"space-1"}), &svc.ServiceContext{})
	_, err := l.Search(&QuerySearchRequest{Entity: "work_item"})
	if !errors.Is(err, ErrQuerySpaceRequired) {
		t.Fatalf("search empty space: got %v", err)
	}
	_, err = l.Groups(&QueryGroupsRequest{Entity: "schedule"})
	if !errors.Is(err, ErrQuerySpaceRequired) {
		t.Fatalf("groups empty space: got %v", err)
	}
}
