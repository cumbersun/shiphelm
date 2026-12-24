package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

// Keep the persistence boundary in memory while exercising the real creation
// flow and detail mapping. created_by is the column used by mine_created.
type replacementRequirementsModel struct {
	model.RequirementsModel
	rows map[string]*model.Requirements
}

func (m *replacementRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	row, ok := m.rows[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	copy := *row
	return &copy, nil
}

func (m *replacementRequirementsModel) Insert(_ context.Context, row *model.Requirements) (sql.Result, error) {
	copy := *row
	m.rows[row.Id] = &copy
	return nil, nil
}

func (m *replacementRequirementsModel) Update(_ context.Context, row *model.Requirements) error {
	copy := *row
	m.rows[row.Id] = &copy
	return nil
}

func (m *replacementRequirementsModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return "space-1", nil
}

type replacementPhasesModel struct{ model.RequirementPhasesModel }

func (*replacementPhasesModel) FindByRequirement(context.Context, string) ([]*model.RequirementPhases, error) {
	return nil, nil
}

type replacementNodesModel struct{ model.RequirementNodesModel }

func (*replacementNodesModel) FindByRequirement(context.Context, string) ([]*model.RequirementNodes, error) {
	return nil, nil
}

func (*replacementNodesModel) FindByPhases(context.Context, []string) ([]*model.RequirementNodes, error) {
	return nil, nil
}

type replacementUsersModel struct {
	model.UsersModel
	lookupError bool
}

func (m *replacementUsersModel) FindOne(_ context.Context, id string) (*model.Users, error) {
	if m.lookupError {
		return nil, errors.New("user lookup unavailable")
	}
	return &model.Users{Id: id, Username: "name-" + id}, nil
}

func TestTerminateAndCreateAttributesNewRequirementToActor(t *testing.T) {
	for _, tt := range []struct {
		name        string
		actor       string
		permissions map[string]interface{}
		lookupError bool
	}{
		{name: "original creator", actor: "creator-1"},
		{name: "system administrator", actor: "admin-1", permissions: map[string]interface{}{"is_system_admin": true}},
		{name: "space administrator", actor: "space-admin-1", permissions: map[string]interface{}{"is_space_admin": true, "managed_space_ids": []string{"space-1"}}},
		{name: "user lookup failure keeps actor identity", actor: "admin-1", permissions: map[string]interface{}{"is_system_admin": true}, lookupError: true},
		{name: "missing actor cannot create unowned requirement", permissions: map[string]interface{}{"is_system_admin": true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			extra, err := writeExtraBucket(nil, lifecycleRequirementExtra{CreatorID: "creator-1", CreatorName: "original creator"})
			if err != nil {
				t.Fatal(err)
			}
			rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{
				"old": {Id: "old", Title: "Replacement test", Status: "ACTIVE", CreatedBy: nullableStringFromRaw("creator-1"), Extra: extra},
			}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tt.actor)
			if tt.permissions != nil {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, tt.permissions)
			}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel:      rows,
				RequirementPhasesModel: &replacementPhasesModel{},
				RequirementNodesModel:  &replacementNodesModel{},
				UsersModel:             &replacementUsersModel{lookupError: tt.lookupError},
			}}
			oldID, newID, response, err := NewTerminateAndCreateLogic(ctx, service).TerminateAndCreate("old", "replace")
			if tt.actor == "" {
				if err == nil || err.Error() != "user not authenticated" || len(rows.rows) != 1 || rows.rows["old"].Status != "ACTIVE" {
					t.Fatalf("missing actor must fail without writes: err=%v rows=%+v", err, rows.rows)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if oldID != "old" || newID == "old" || response == nil || response.ID != newID {
				t.Fatalf("unexpected replacement result: %s %s %#v", oldID, newID, response)
			}
			created := rows.rows[newID]
			if created == nil {
				t.Fatal("new requirement was not persisted")
			}
			if !created.CreatedBy.Valid || created.CreatedBy.String != tt.actor {
				t.Errorf("mine_created cannot match actor %q: persisted created_by=%+v", tt.actor, created.CreatedBy)
			}
			if !created.UpdatedBy.Valid || created.UpdatedBy.String != tt.actor {
				t.Errorf("updated_by=%+v, want %s", created.UpdatedBy, tt.actor)
			}
			wantName := "name-" + tt.actor
			if tt.lookupError {
				wantName = ""
			}
			if response.CreatorID != tt.actor || response.CreatorName != wantName {
				t.Errorf("detail creator=%q/%q, want current actor", response.CreatorID, response.CreatorName)
			}
			var newExtra lifecycleRequirementExtra
			if _, err := parseExtraBucket(created.Extra, &newExtra); err != nil {
				t.Fatal(err)
			}
			if newExtra.CreatorID != tt.actor || newExtra.CreatorName != wantName {
				t.Errorf("extra creator=%q/%q, want current actor", newExtra.CreatorID, newExtra.CreatorName)
			}
			if !created.ParentRequirementId.Valid || created.ParentRequirementId.String != "old" {
				t.Error("replacement relation was lost")
			}
			if rows.rows["old"].Status != "TERMINATED" || rows.rows["old"].CreatedBy.String != "creator-1" || rows.rows["old"].Extra != extra {
				t.Error("old requirement must terminate without changing its creator")
			}
		})
	}
}
