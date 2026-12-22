package handler

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http/httptest"
	"testing"
)

type listPerformanceModel struct{ model.QueryViewModel }

func (*listPerformanceModel) List(context.Context, model.QueryViewListFilter) ([]*model.QueryView, int64, error) {
	return nil, 0, nil
}

type listPerformancePins struct {
	model.QueryViewPinsModel
	calls int
}

func (m *listPerformancePins) ListPinnedViews(context.Context, string) ([]*model.QueryViewPinWithView, error) {
	m.calls++
	return nil, errors.New("pins unavailable")
}
func TestQueryViewListOmitPinnedHTTPContract(t *testing.T) {
	for _, omit := range []string{"", "false", "true"} {
		pins := &listPerformancePins{}
		service := &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}, ModelStores: svc.ModelStores{QueryViewModel: &listPerformanceModel{}, QueryViewPinsModel: pins}}
		req := httptest.NewRequest("GET", "/api/query/views?spaceId=space&page=2&omitPinned="+omit, nil)
		ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "user")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
		w := httptest.NewRecorder()
		ListQueryViewsHandler(service)(w, req.WithContext(ctx))
		if omit == "true" {
			if w.Code != 200 || pins.calls != 0 {
				t.Fatalf("omit pins: status=%d calls=%d body=%s", w.Code, pins.calls, w.Body.String())
			}
		} else if w.Code == 200 || pins.calls != 1 {
			t.Fatalf("changed default: status=%d calls=%d", w.Code, pins.calls)
		}
	}
}
