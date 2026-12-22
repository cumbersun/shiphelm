package handler

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"testing"
)

type deleteRequirementHandlerModel struct {
	model.RequirementsModel
	missing bool
}

func (m *deleteRequirementHandlerModel) FindOneForUpdate(context.Context, string) (*model.Requirements, error) {
	if m.missing {
		return nil, model.ErrNotFound
	}
	return &model.Requirements{Id: "req-1", CreatedBy: sql.NullString{String: "creator", Valid: true}}, nil
}
func (*deleteRequirementHandlerModel) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return "space-1", nil
}

type deleteRequirementHandlerTasks struct{ model.RequirementTasksModel }

func (*deleteRequirementHandlerTasks) Count(context.Context, model.RequirementTasksFilter) (int64, error) {
	return 1, nil
}
func TestDeleteRequirementHTTPContract(t *testing.T) {
	for _, tc := range []struct {
		name    string
		system  bool
		spaces  []string
		missing bool
		status  int
	}{
		{name: "creator denied", status: 403},
		{name: "different space denied", spaces: []string{"space-2"}, status: 403},
		{name: "own space blocked by active execution", spaces: []string{"space-1"}, status: 409},
		{name: "system blocked by active execution", system: true, status: 409},
		{name: "missing or previously deleted", system: true, missing: true, status: 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := pathvar.WithVars(httptest.NewRequest(http.MethodDelete, "/api/requirements/req-1", nil), map[string]string{"id": "req-1"})
			ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "creator")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.system, "managed_space_ids": tc.spaces})
			recorder := httptest.NewRecorder()
			DeleteLifecycleRequirementHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &deleteRequirementHandlerModel{missing: tc.missing}, RequirementTasksModel: &deleteRequirementHandlerTasks{}}})(recorder, req.WithContext(ctx))
			if recorder.Code != tc.status {
				t.Fatalf("status %d want %d: %s", recorder.Code, tc.status, recorder.Body.String())
			}
		})
	}
}
