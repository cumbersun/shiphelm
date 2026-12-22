package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http/httptest"
	"strings"
	"testing"
)

type linkPermissionRequirements struct {
	model.RequirementsModel
	status string
}

func (m *linkPermissionRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: "req-1", Status: m.status}, nil
}
func TestRequirementLinkPermissionHTTPStatus(t *testing.T) {
	for _, status := range []string{"ACTIVE", "DONE", "TERMINATED"} {
		t.Run(status, func(t *testing.T) {
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &linkPermissionRequirements{status: status}}, TaskArtifactRepo: &repo.ModelTaskArtifactRepository{}}
			request := httptest.NewRequest("POST", "/api/requirements/req-1/artifacts/links", strings.NewReader(`{"artifact_type":"FINAL","url":"https://example.com"}`))
			request.Header.Set("Content-Type", "application/json")
			request = pathvar.WithVars(request, map[string]string{"id": "req-1"})
			recorder := httptest.NewRecorder()
			CreateRequirementArtifactLinkHandler(service).ServeHTTP(recorder, request)
			expected := 403
			if status != "ACTIVE" {
				expected = 409
			}
			if recorder.Code != expected {
				t.Fatalf("got %d, want %d: %s", recorder.Code, expected, recorder.Body.String())
			}
		})
	}
}
