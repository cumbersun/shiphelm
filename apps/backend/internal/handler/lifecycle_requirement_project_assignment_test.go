package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type assignmentHTTPRequirements struct {
	*lifecycleFormHTTPRequirementsModel
}

func (s *assignmentHTTPRequirements) FindOneForUpdate(ctx context.Context, id string) (*model.Requirements, error) {
	return s.FindOne(ctx, id)
}

type assignmentHTTPProjects struct {
	model.ProjectsModel
	row model.Projects
}

func (s *assignmentHTTPProjects) FindOne(context.Context, string) (*model.Projects, error) {
	return &s.row, nil
}

func TestRequirementProjectAssignmentHTTP(t *testing.T) {
	for _, status := range []string{"closed", "cancelled", "terminated", "deleted", "executing"} {
		for _, unchanged := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/unchanged=%v", status, unchanged), func(t *testing.T) {
				current := "old"
				if unchanged {
					current = "target"
				}
				store := &lifecycleFormHTTPRequirementsModel{row: model.Requirements{
					Id: "11111111-1111-4111-8111-111111111111", Title: "原需求", Description: "描述", Priority: "P1", Status: "ACTIVE",
					ProjectId: sql.NullString{String: current, Valid: true}, Extra: `{"lifecycle":{"members":[],"cards":{}}}`,
				}}
				projects := &assignmentHTTPProjects{row: model.Projects{Id: "target", Status: status}}
				if status == "deleted" {
					projects.row.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
				}
				service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &assignmentHTTPRequirements{store}, ProjectsModel: projects}}
				r := httptest.NewRequest(http.MethodPatch, "/api/requirements/"+store.row.Id, strings.NewReader(`{"projectId":"target","title":"更新标题"}`))
				r.Header.Set("Content-Type", "application/json")
				r = r.WithContext(context.WithValue(r.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
				r = pathvar.WithVars(r, map[string]string{"id": store.row.Id})
				w := httptest.NewRecorder()
				PatchLifecycleRequirementHandler(service)(w, r)
				blocked := !unchanged && status != "executing"
				if blocked {
					if w.Code != http.StatusBadRequest || store.updates != 0 || !strings.Contains(w.Body.String(), "项目") {
						t.Fatalf("status=%d updates=%d body=%s", w.Code, store.updates, w.Body.String())
					}
				} else if w.Code != http.StatusOK || store.updates != 1 || store.row.Title != "更新标题" || store.row.ProjectId.String != "target" {
					t.Fatalf("status=%d updates=%d body=%s", w.Code, store.updates, w.Body.String())
				}
			})
		}
	}
}
