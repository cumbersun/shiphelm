package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type queryViewListModelStub struct {
	model.QueryViewModel
}

func TestListQueryViewsHandlerRequiresSpace(t *testing.T) {
	svcCtx := &svc.ServiceContext{}

	missing := httptest.NewRequest(http.MethodGet, "/api/query/views?entity=requirement", nil)
	missingRec := httptest.NewRecorder()
	ListQueryViewsHandler(svcCtx).ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusBadRequest || !strings.Contains(missingRec.Body.String(), "spaceId is required") {
		t.Fatalf("empty space status=%d body=%s", missingRec.Code, missingRec.Body.String())
	}

	other := httptest.NewRequest(http.MethodGet, "/api/query/views?entity=project", nil)
	otherRec := httptest.NewRecorder()
	ListQueryViewsHandler(svcCtx).ServeHTTP(otherRec, other)
	if otherRec.Code != http.StatusBadRequest || strings.Contains(otherRec.Body.String(), "spaceId is required") {
		t.Fatalf("project empty space status=%d body=%s", otherRec.Code, otherRec.Body.String())
	}

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	denied := httptest.NewRequest(http.MethodGet, "/api/query/views?entity=schedule&spaceId=space-other", nil)
	denied = denied.WithContext(ctx)
	deniedRec := httptest.NewRecorder()
	ListQueryViewsHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{QueryViewModel: queryViewListModelStub{}}}).ServeHTTP(deniedRec, denied)
	if deniedRec.Code != http.StatusForbidden {
		t.Fatalf("foreign space status=%d body=%s", deniedRec.Code, deniedRec.Body.String())
	}
}
