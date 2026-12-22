package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type projectCreateMembershipStub struct {
	model.UserGroupMembersModel
}

func (projectCreateMembershipStub) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return nil, nil
}

type projectCreateRepoStub struct {
	repo.ProjectRepository
}

func TestCreateProjectHandlerRejectsNonMemberSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-other"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/projects", strings.NewReader(`{"name":"越权项目","spaceId":"space-other"}`))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	CreateProjectHandler(&svc.ServiceContext{
		ProjectRepo: projectCreateRepoStub{},
		ModelStores: svc.ModelStores{UserGroupMembersModel: projectCreateMembershipStub{}},
	}).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
