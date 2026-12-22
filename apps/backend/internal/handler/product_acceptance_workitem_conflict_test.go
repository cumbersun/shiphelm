package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type acceptanceWorkItemConflictModel struct{ model.WorkItemsModel }

func (acceptanceWorkItemConflictModel) FindOne(context.Context, string) (*model.WorkItems, error) {
	return nil, fmt.Errorf("source owner changed: %w", logic.ErrWorkItemMutationConflict)
}
func TestAcceptanceWorkItemSourceConflictIsRefreshable(t *testing.T) {
	t.Run("delete HTTP", func(t *testing.T) {
		service := &svc.ServiceContext{}
		service.WorkItemsModel = acceptanceWorkItemConflictModel{}
		r := pathvar.WithVars(httptest.NewRequest(http.MethodDelete, "/api/work-items/42c2cdca-4b13-4b6f-a5d5-4146b23c46a2", nil), map[string]string{"id": "42c2cdca-4b13-4b6f-a5d5-4146b23c46a2"})
		w := httptest.NewRecorder()
		DeleteWorkItemHandler(service)(w, r)
		if w.Code != http.StatusConflict {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
	t.Run("patch HTTP", func(t *testing.T) {
		service := &svc.ServiceContext{}
		service.WorkItemsModel = acceptanceWorkItemConflictModel{}
		r := pathvar.WithVars(httptest.NewRequest(http.MethodPatch, "/api/work-items/42c2cdca-4b13-4b6f-a5d5-4146b23c46a2", strings.NewReader(`{"description":"change"}`)), map[string]string{"id": "42c2cdca-4b13-4b6f-a5d5-4146b23c46a2"})
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		PatchWorkItemHandler(service)(w, r)
		if w.Code != http.StatusConflict {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
	t.Run("agent error contract", func(t *testing.T) {
		result := logic.ClassifyAgentMCPError(fmt.Errorf("source owner changed: %w", logic.ErrWorkItemMutationConflict))
		if result.Status != http.StatusConflict || result.Code != "OBJECT_VERSION_CONFLICT" {
			t.Fatalf("got %+v", result)
		}
	})
}
