package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestPutRequirementTagsUsesRequirementMutationGuard(t *testing.T) {
	storageErr := errors.New("requirement storage unavailable")
	for _, test := range []struct {
		name    string
		ctx     context.Context
		status  string
		deleted bool
		missing bool
		loadErr error
		wantErr error
	}{
		{name: "unrelated user", ctx: ctxWithUser("stranger"), status: "ACTIVE", wantErr: ErrPermRequirementModify},
		{name: "completed creator", ctx: ctxWithUser("creator"), status: "DONE", wantErr: ErrRequirementCompleted},
		{name: "completed admin", ctx: ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), status: "DONE", wantErr: ErrRequirementCompleted},
		{name: "terminated admin", ctx: ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), status: "TERMINATED", wantErr: ErrRequirementTerminated},
		{name: "deleted requirement", ctx: ctxWithUser("creator"), status: "ACTIVE", deleted: true, wantErr: ErrRequirementNotFound},
		{name: "missing requirement", ctx: ctxWithUser("creator"), missing: true, wantErr: ErrRequirementNotFound},
		{name: "storage unavailable", ctx: ctxWithUser("creator"), status: "ACTIVE", loadErr: storageErr, wantErr: storageErr},
		{name: "active creator", ctx: ctxWithUser("creator"), status: "ACTIVE"},
		{name: "active admin", ctx: ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), status: "ACTIVE"},
		{name: "related product manager", ctx: ctxWithUser("pm"), status: "ACTIVE"},
		{name: "authorized business member", ctx: ctxWithUserAndPermission("business-member", map[string]interface{}{"authorized_business_ids": []string{"business-1"}}), status: "ACTIVE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := &model.Requirements{
				Id: "req-1", Status: test.status,
				CreatedBy:  sql.NullString{String: "creator", Valid: true},
				PmUserId:   sql.NullString{String: "pm", Valid: true},
				BusinessId: sql.NullString{String: "business-1", Valid: true},
			}
			if test.deleted {
				row.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			}
			if test.missing {
				row = nil
			}
			requirements := &requirementTagGuardModel{row: row, err: test.loadErr}
			tags := &requirementTagGuardDictionary{}
			bindings := &recordingRequirementTagRepository{}
			logic := NewTagLogic(test.ctx, &svc.ServiceContext{
				ModelStores: svc.ModelStores{RequirementsModel: requirements},
				TagRepo:     tags, RequirementTagRepo: bindings,
			})

			response, err := logic.PutRequirementTags("req-1", []string{"new-tag"})
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want %v", err, test.wantErr)
			}
			if test.wantErr != nil {
				if response != nil || tags.lookups != 0 || tags.creates != 0 || bindings.replaceCalls != 0 {
					t.Fatalf("rejected save must not resolve, create or replace tags: response=%v lookups=%d creates=%d replaces=%d", response, tags.lookups, tags.creates, bindings.replaceCalls)
				}
				return
			}
			if response == nil || tags.creates != 1 || bindings.replaceCalls != 1 || len(bindings.replacedIDs) != 1 || bindings.replacedIDs[0] != "tag-new" {
				t.Fatalf("authorized save must use existing tag creation and binding: response=%v creates=%d replaces=%d ids=%v", response, tags.creates, bindings.replaceCalls, bindings.replacedIDs)
			}
		})
	}
}

func TestPutRequirementTagsRequiresAuthenticatedUser(t *testing.T) {
	model := &requirementTagGuardModel{row: &model.Requirements{Id: "req-1", Status: "ACTIVE"}}
	tags := &requirementTagGuardDictionary{}
	bindings := &recordingRequirementTagRepository{}
	logic := NewTagLogic(context.Background(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: model},
		TagRepo:     tags, RequirementTagRepo: bindings,
	})
	_, err := logic.PutRequirementTags("req-1", []string{"new-tag"})
	if err == nil || err.Error() != "user not authenticated" {
		t.Fatalf("error = %v, want authentication failure", err)
	}
	if tags.lookups != 0 || tags.creates != 0 || bindings.replaceCalls != 0 {
		t.Fatal("unauthenticated save changed tags")
	}
}

type requirementTagGuardModel struct {
	model.RequirementsModel
	row *model.Requirements
	err error
}

func (m *requirementTagGuardModel) FindOne(context.Context, string) (*model.Requirements, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.row == nil {
		return nil, model.ErrNotFound
	}
	return m.row, nil
}

func (m *requirementTagGuardModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return "space-1", nil
}

type requirementTagGuardDictionary struct {
	repo.TagRepository
	lookups int
	creates int
}

func (r *requirementTagGuardDictionary) FindVisibleByName(context.Context, string, string) (repo.TagRecord, error) {
	r.lookups++
	return repo.TagRecord{}, repo.ErrTagNotFound
}

func (r *requirementTagGuardDictionary) Create(_ context.Context, input repo.CreateTagInput) (repo.TagRecord, error) {
	r.creates++
	return repo.TagRecord{ID: "tag-new", Name: input.Name, Kind: input.Kind, SpaceID: input.SpaceID}, nil
}
