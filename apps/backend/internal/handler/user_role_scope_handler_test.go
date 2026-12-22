package handler

import (
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func TestBatchPutUserRoleScopesRequestAllowsMissingSpaceID(t *testing.T) {
	req := httptest.NewRequest(
		"PUT",
		"/api/user-role-scopes:batch",
		strings.NewReader(`{"items":[{"userId":"550e8400-e29b-41d4-a716-446655440000","systemAdmin":true,"spaceAdminSpaceIds":[],"owner":false}]}`),
	)
	req.Header.Set("Content-Type", "application/json")

	var body types.BatchPutUserRoleScopesRequest
	if err := httpx.Parse(req, &body); err != nil {
		t.Fatalf("parse request without spaceId: %v", err)
	}
	if body.SpaceID != "" {
		t.Fatalf("SpaceID = %q, want empty", body.SpaceID)
	}
	if len(body.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(body.Items))
	}
}
