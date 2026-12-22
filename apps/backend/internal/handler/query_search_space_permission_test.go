package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestSearchAndGroupsQueryHandlersMapSpaceErrors(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	svcCtx := &svc.ServiceContext{}

	denied := httptest.NewRequest(http.MethodPost, "/api/query/search", strings.NewReader(`{"entity":"work_item","spaceId":"space-other"}`))
	denied = denied.WithContext(ctx)
	deniedRec := httptest.NewRecorder()
	SearchQueryHandler(svcCtx).ServeHTTP(deniedRec, denied)
	if deniedRec.Code != http.StatusForbidden {
		t.Fatalf("search foreign space status=%d body=%s", deniedRec.Code, deniedRec.Body.String())
	}

	missing := httptest.NewRequest(http.MethodPost, "/api/query/groups", strings.NewReader(`{"entity":"schedule"}`))
	missing = missing.WithContext(ctx)
	missingRec := httptest.NewRecorder()
	GroupsQueryHandler(svcCtx).ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusBadRequest {
		t.Fatalf("groups empty space status=%d body=%s", missingRec.Code, missingRec.Body.String())
	}

	notFound := httptest.NewRequest(http.MethodPost, "/api/query/search", strings.NewReader(`{"entity":"requirement_bug","requirementId":"req-missing"}`))
	notFound = notFound.WithContext(ctx)
	notFoundRec := httptest.NewRecorder()
	SearchQueryHandler(svcCtx).ServeHTTP(notFoundRec, notFound)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("missing requirement status=%d body=%s", notFoundRec.Code, notFoundRec.Body.String())
	}
}
