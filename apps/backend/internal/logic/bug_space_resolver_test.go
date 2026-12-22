package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type bugSpaceRequirementsModel struct {
	model.RequirementsModel
	spaceID string
	err     error
	calls   int
}

func (m *bugSpaceRequirementsModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	m.calls++
	return m.spaceID, m.err
}

type bugSpaceProjectsModel struct {
	model.ProjectsModel
	spaceID string
	err     error
	calls   int
}

func (m *bugSpaceProjectsModel) GetSpaceIDByProjectID(context.Context, string) (string, error) {
	m.calls++
	return m.spaceID, m.err
}

type bugSpaceQueryRepo struct {
	repo.SpaceIDQueryRepo
	spaceID string
	err     error
	calls   int
}

func (r *bugSpaceQueryRepo) GetSpaceIDByBusinessID(context.Context, string) (string, error) {
	r.calls++
	return r.spaceID, r.err
}

func TestResolveCanonicalBugSpaceIDPriority(t *testing.T) {
	requirements := &bugSpaceRequirementsModel{spaceID: "space-requirement"}
	projects := &bugSpaceProjectsModel{spaceID: "space-project"}
	businesses := &bugSpaceQueryRepo{spaceID: "space-business"}
	ctxSvc := &svc.ServiceContext{
		ModelStores:      svc.ModelStores{RequirementsModel: requirements, ProjectsModel: projects},
		SpaceIDQueryRepo: businesses,
	}

	spaceID, err := resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "requirement-1", "project-1", "business-1")
	if err != nil {
		t.Fatalf("resolveCanonicalBugSpaceID() error = %v", err)
	}
	if spaceID != "space-requirement" {
		t.Fatalf("spaceID = %q, want requirement space", spaceID)
	}
	if requirements.calls != 1 || projects.calls != 0 || businesses.calls != 0 {
		t.Fatalf("calls requirement/project/business = %d/%d/%d, want 1/0/0", requirements.calls, projects.calls, businesses.calls)
	}

	requirements.calls = 0
	spaceID, err = resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "", "project-1", "business-1")
	if err != nil {
		t.Fatalf("resolveCanonicalBugSpaceID() project error = %v", err)
	}
	if spaceID != "space-project" {
		t.Fatalf("spaceID = %q, want project space", spaceID)
	}
	if requirements.calls != 0 || projects.calls != 1 || businesses.calls != 0 {
		t.Fatalf("calls requirement/project/business = %d/%d/%d, want 0/1/0", requirements.calls, projects.calls, businesses.calls)
	}

	projects.calls = 0
	spaceID, err = resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "", "", "business-1")
	if err != nil {
		t.Fatalf("resolveCanonicalBugSpaceID() business error = %v", err)
	}
	if spaceID != "space-business" {
		t.Fatalf("spaceID = %q, want business space", spaceID)
	}
	if requirements.calls != 0 || projects.calls != 0 || businesses.calls != 1 {
		t.Fatalf("calls requirement/project/business = %d/%d/%d, want 0/0/1", requirements.calls, projects.calls, businesses.calls)
	}
}

func TestResolveCanonicalBugSpaceIDDoesNotFallThroughBrokenRelation(t *testing.T) {
	requirements := &bugSpaceRequirementsModel{err: errors.New("missing requirement")}
	projects := &bugSpaceProjectsModel{spaceID: "space-project"}
	businesses := &bugSpaceQueryRepo{spaceID: "space-business"}
	ctxSvc := &svc.ServiceContext{
		ModelStores:      svc.ModelStores{RequirementsModel: requirements, ProjectsModel: projects},
		SpaceIDQueryRepo: businesses,
	}

	if _, err := resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "requirement-1", "project-1", "business-1"); err == nil {
		t.Fatal("resolveCanonicalBugSpaceID() error = nil, want broken requirement error")
	}
	if projects.calls != 0 || businesses.calls != 0 {
		t.Fatalf("lower-priority resolvers called project/business = %d/%d, want 0/0", projects.calls, businesses.calls)
	}

	requirements.calls = 0
	projects.err = errors.New("missing project")
	if _, err := resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "", "project-1", "business-1"); err == nil {
		t.Fatal("resolveCanonicalBugSpaceID() error = nil, want broken project error")
	}
	if requirements.calls != 0 || businesses.calls != 0 {
		t.Fatalf("unselected resolvers called requirement/business = %d/%d, want 0/0", requirements.calls, businesses.calls)
	}
}

func TestResolveCanonicalBugSpaceIDRejectsEmptyAuthoritativeSpace(t *testing.T) {
	requirements := &bugSpaceRequirementsModel{}
	projects := &bugSpaceProjectsModel{spaceID: "space-project"}
	ctxSvc := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements, ProjectsModel: projects}}

	if _, err := resolveCanonicalBugSpaceID(context.Background(), ctxSvc, "requirement-1", "project-1", ""); err == nil {
		t.Fatal("resolveCanonicalBugSpaceID() error = nil, want empty requirement space error")
	}
	if projects.calls != 0 {
		t.Fatalf("project resolver calls = %d, want 0", projects.calls)
	}
}
