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

type terminateAndCreatePermissionRequirementsModel struct {
	model.RequirementsModel
	row     *model.Requirements
	spaceID string
}

func (m *terminateAndCreatePermissionRequirementsModel) FindOne(_ context.Context, _ string) (*model.Requirements, error) {
	return m.row, nil
}

func (m *terminateAndCreatePermissionRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, _ string) (string, error) {
	return m.spaceID, nil
}

func TestTerminateAndCreatePermissionMatchesRequirementLifecycle(t *testing.T) {
	tests := []struct {
		name           string
		userID         string
		permissionData map[string]interface{}
		spaceID        string
		wantAllowed    bool
	}{
		{
			name:        "creator",
			userID:      "creator-1",
			wantAllowed: true,
		},
		{
			name:           "system administrator",
			userID:         "system-admin-1",
			permissionData: map[string]interface{}{"is_system_admin": true},
			wantAllowed:    true,
		},
		{
			name:   "administrator of requirement space",
			userID: "space-admin-1",
			permissionData: map[string]interface{}{
				"is_space_admin":    true,
				"managed_space_ids": []string{"space-1"},
			},
			spaceID:     "space-1",
			wantAllowed: true,
		},
		{
			name:        "pm related party",
			userID:      "pm-1",
			wantAllowed: false,
		},
		{
			name:   "administrator of another space",
			userID: "space-admin-1",
			permissionData: map[string]interface{}{
				"is_space_admin":    true,
				"managed_space_ids": []string{"space-2"},
			},
			spaceID:     "space-1",
			wantAllowed: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requirements := &terminateAndCreatePermissionRequirementsModel{
				row: &model.Requirements{
					Id:        "requirement-1",
					Status:    "DONE",
					CreatedBy: sql.NullString{String: "creator-1", Valid: true},
					PmUserId:  sql.NullString{String: "pm-1", Valid: true},
					Extra:     "{}",
				},
				spaceID: tt.spaceID,
			}
			requestContext := context.WithValue(context.Background(), ctxkey.UserIDKey, tt.userID)
			if tt.permissionData != nil {
				requestContext = context.WithValue(requestContext, ctxkey.PermissionDataKey, tt.permissionData)
			}
			serviceContext := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: requirements,
			}}
			apiLogic := NewLifecycleAPILogic(requestContext, serviceContext)
			logic := NewTerminateAndCreateLogic(requestContext, serviceContext)

			_, _, _, err := logic.terminateAndCreateInTx(apiLogic, "requirement-1", "replace requirement")
			if tt.wantAllowed {
				if err == nil || err.Error() != "requirement_already_terminated" {
					t.Fatalf("expected permission pass before status validation, got %v", err)
				}
				return
			}
			if !errors.Is(err, ErrPermTerminateCreate) {
				t.Fatalf("expected terminate-and-create permission error, got %v", err)
			}
		})
	}
}
