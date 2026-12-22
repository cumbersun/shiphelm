package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

type scheduleBusyMembers struct {
	model.UserGroupMembersModel
}

func (scheduleBusyMembers) UserSharesAnySpace(context.Context, string, []string) (bool, error) {
	return false, nil
}

func TestGetUserScheduleBusyDatesHandlerForbidsForeignUser(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	req := httptest.NewRequest(http.MethodGet, "/api/users/user-other/schedule-busy-dates?startDate=2026-10-01&endDate=2026-10-07", nil)
	req = req.WithContext(ctx)
	req = pathvar.WithVars(req, map[string]string{"userId": "user-other"})
	rec := httptest.NewRecorder()
	GetUserScheduleBusyDatesHandler(&svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: scheduleBusyMembers{}},
	}).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
