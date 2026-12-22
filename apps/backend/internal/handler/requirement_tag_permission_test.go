package handler

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestPutRequirementTagsHandlerMutationPermissionContract(t *testing.T) {
	for _, test := range []struct {
		name   string
		actor  string
		admin  bool
		status string
		want   int
		error  string
	}{
		{name: "creator can save", actor: "user-1", status: "ACTIVE", want: http.StatusOK},
		{name: "administrator can save", actor: "admin-1", admin: true, status: "ACTIVE", want: http.StatusOK},
		{name: "unrelated user forbidden", actor: "stranger", status: "ACTIVE", want: http.StatusForbidden, error: logic.ErrPermRequirementModify.Error()},
		{name: "unauthenticated user", status: "ACTIVE", want: http.StatusUnauthorized, error: "user not authenticated"},
		{name: "completed creator", actor: "user-1", status: "DONE", want: http.StatusConflict, error: logic.ErrRequirementCompleted.Error()},
		{name: "terminated administrator", actor: "admin-1", admin: true, status: "TERMINATED", want: http.StatusConflict, error: logic.ErrRequirementTerminated.Error()},
	} {
		t.Run(test.name, func(t *testing.T) {
			svcCtx, tags, bindings := newRequirementTagTestServiceContext()
			svcCtx.RequirementsModel.(*stubRequirementSpaceModel).row = &model.Requirements{
				Id: "req-1", Status: test.status, CreatedBy: sql.NullString{String: "user-1", Valid: true},
			}
			req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(`{"names":["new-tag"]}`)), map[string]string{"id": "req-1"})
			ctx := req.Context()
			if test.actor != "" {
				ctx = context.WithValue(ctx, ctxkey.UserIDKey, test.actor)
			}
			if test.admin {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			}
			req = req.WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			PutRequirementTagsHandler(svcCtx).ServeHTTP(rec, req)
			if test.error != "" {
				assertLifecycleError(t, rec, test.want, test.error)
				if len(tags.byID) != 0 || len(bindings.byReq["req-1"]) != 0 {
					t.Fatal("rejected save created or bound a tag")
				}
				return
			}
			assertLifecycleStatus(t, rec, test.want)
			if len(tags.byID) != 1 || len(bindings.byReq["req-1"]) != 1 {
				t.Fatal("authorized save did not persist tag")
			}
		})
	}
}
