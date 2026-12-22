package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	zerorouter "github.com/zeromicro/go-zero/rest/router"
)

func TestAgentMCPRouteCatalogRegistersEveryProtectedEndpointExactlyOnce(t *testing.T) {
	want := []string{
		"DELETE /api/agent/missions/:id",
		"GET /api/agent/missions/:id",
		"PATCH /api/agent/missions/:id",
		"POST /api/agent/missions",
		"POST /api/agent/missions:search",
		"DELETE /api/agent/work-items/:id",
		"GET /api/agent/abee-daily-summaries",
		"GET /api/agent/abee-todos",
		"GET /api/agent/actions/:actionId/result",
		"GET /api/agent/activity/attachments/:attachmentId/download-url",
		"GET /api/agent/artifacts/:artifactId",
		"GET /api/agent/bugs/:id",
		"GET /api/agent/bugs/batches/:id",
		"GET /api/agent/case-field-rules",
		"GET /api/agent/case-sets/:id",
		"GET /api/agent/case-write-requests/:requestId",
		"GET /api/agent/lark-chats",
		"GET /api/agent/projects/:id",
		"GET /api/agent/requirements/:id/context",
		"GET /api/agent/requirements/batches/:id",
		"GET /api/agent/reviews/:workItemId",
		"GET /api/agent/work-items/:id",
		"GET /api/agent/workbench/mentions",
		"PATCH /api/agent/bugs/:id",
		"PATCH /api/agent/projects/:id",
		"PATCH /api/agent/requirements/:id",
		"POST /api/agent/requirements/:ownerId/documents/:childId/remove",
		"GET /api/agent/requirements/:ownerId/documents/:childId/remove-preview",
		"POST /api/agent/requirements/:ownerId/artifacts/:childId/remove",
		"GET /api/agent/requirements/:ownerId/artifacts/:childId/remove-preview",
		"POST /api/agent/missions/:ownerId/artifacts/:childId/remove",
		"GET /api/agent/missions/:ownerId/artifacts/:childId/remove-preview",
		"POST /api/agent/bugs/:ownerId/documents/:childId/remove",
		"GET /api/agent/bugs/:ownerId/documents/:childId/remove-preview",
		"POST /api/agent/requirements/:ownerId/attachments/:childId/remove",
		"GET /api/agent/requirements/:ownerId/attachments/:childId/remove-preview",
		"POST /api/agent/projects/:ownerId/attachments/:childId/remove",
		"GET /api/agent/projects/:ownerId/attachments/:childId/remove-preview",
		"POST /api/agent/bugs/:ownerId/attachments/:childId/remove",
		"GET /api/agent/bugs/:ownerId/attachments/:childId/remove-preview",
		"GET /api/agent/projects/:id/delete-preview",
		"DELETE /api/agent/projects/:id",
		"GET /api/agent/bugs/:id/delete-preview",
		"DELETE /api/agent/bugs/:id",
		"DELETE /api/agent/requirements/:id",
		"POST /api/agent/requirements/:id/type-switch",
		"GET /api/agent/requirements/:id/type-switch/preview",
		"PATCH /api/agent/work-items/:id",
		"POST /api/agent/activity/items",
		"POST /api/agent/activity:list",
		"POST /api/agent/artifact-uploads/:uploadId:complete",
		"POST /api/agent/audit-logs:search",
		"POST /api/agent/bugs",
		"POST /api/agent/bugs/:id/remind",
		"POST /api/agent/bugs/remind-candidates:search",
		"POST /api/agent/bugs:batch",
		"POST /api/agent/bugs:search",
		"POST /api/agent/businesses:search",
		"GET /api/agent/case-sets",
		"GET /api/agent/case-sets/:id/markdown/content",
		"POST /api/agent/case-docs",
		"GET /api/agent/case-sets/:id/reviews",
		"GET /api/agent/case-reviews/:id",
		"POST /api/agent/case-reviews",
		"POST /api/agent/case-reviews/:id/marks",
		"POST /api/agent/case-reviews/:id/close",
		"POST /api/agent/case-reviews/:id/participants/:userId/done",
		"POST /api/agent/case-reviews/:id/comments",
		"GET /api/agent/case-reviews/:id/comments",
		"POST /api/agent/case-sets/:id/publish",
		"POST /api/agent/case-sets/:id/archive",
		"POST /api/agent/case-sets/:id/move",
		"POST /api/agent/case-sets/:id/delete",
		"POST /api/agent/case-sets/:id/unarchive",
		"POST /api/agent/case-sets/save",
		"POST /api/agent/comments",
		"POST /api/agent/comments:search",
		"POST /api/agent/context/v1/browse",
		"POST /api/agent/context/v1/read",
		"POST /api/agent/context/v2/read",
		"POST /api/agent/context/v2/search",
		"POST /api/agent/entities:resolve",
		"POST /api/agent/enums:search",
		"POST /api/agent/images:upload",
		"POST /api/agent/iterations:search",
		"POST /api/agent/lark-bitable-records:search",
		"POST /api/agent/lark-chats",
		"POST /api/agent/lark-document-blocks:search",
		"POST /api/agent/lark-spreadsheet-sheets:search",
		"POST /api/agent/lark-spreadsheet-values:search",
		"POST /api/agent/lark-wiki-nodes:get",
		"POST /api/agent/missions/:id/acceptance/actions",
		"POST /api/agent/missions/:id/acceptance/result",
		"POST /api/agent/projects",
		"POST /api/agent/projects/:id/requirements:link",
		"POST /api/agent/projects:search",
		"POST /api/agent/query-views/:id:run",
		"POST /api/agent/query-views:search",
		"POST /api/agent/requirement-artifacts:search",
		"POST /api/agent/requirement-nodes:search",
		"POST /api/agent/requirements",
		"POST /api/agent/requirements/:id/gates/:nodeId:pass",
		"POST /api/agent/requirements/:id/nodes/:nodeId:complete",
		"POST /api/agent/requirements/:id/nodes:assign",
		"POST /api/agent/requirements/:id/stages:advance",
		"POST /api/agent/requirements:batch",
		"POST /api/agent/requirements:search",
		"POST /api/agent/reviews/:workItemId:act",
		"POST /api/agent/schedules:query",
		"POST /api/agent/spaces:search",
		"POST /api/agent/tasks:search",
		"POST /api/agent/templates:search",
		"POST /api/agent/users:search",
		"POST /api/agent/work-items",
		"POST /api/agent/work-items/:workItemId/artifact-uploads:prepare",
		"POST /api/agent/work-items:search",
		"POST /api/agent/workbench/board:query",
		"POST /api/agent/workload:query",
		"GET /api/agent/feedbacks/:id",
		"POST /api/agent/feedbacks:search",
		"GET /api/agent/bugs/:ownerId/documents/:documentId",
		"GET /api/agent/projects/:ownerId/materials/:documentId",
		"POST /api/agent/feedbacks",
		"PATCH /api/agent/feedbacks/:id/draft",
		"POST /api/agent/feedbacks/:id/actions",
		"POST /api/agent/feedbacks/:id/delete",
		"POST /api/agent/feedbacks/:id/links",
		"DELETE /api/agent/feedbacks/:id/links/:linkId",
		"POST /api/agent/feedbacks/:id/bugs",
		"POST /api/agent/feedbacks/:id/requirements",
		"POST /api/agent/iteration-calendars:preview",
		"POST /api/agent/iterations",
		"PATCH /api/agent/iterations/:id",
		"POST /api/agent/iteration-calendars:batch",
		"POST /api/agent/requirements/:id/nodes/:nodeId/rollback",
		"POST /api/agent/requirements/:id/nodes/:nodeId/own-part",
		"PATCH /api/agent/iteration-calendars/:id",
		"GET /api/agent/topic/rooms",
		"GET /api/agent/topic/rooms/:roomId/topics",
		"GET /api/agent/topic/topics/:topicId/messages",
		"GET /api/agent/topic/topics/:topicId/documents",
		"GET /api/agent/topic/topics/:topicId/artifacts",
		"GET /api/agent/topic/topics/:topicId",
		"GET /api/agent/topic/documents/:id",
		"GET /api/agent/topic/artifacts/:id",
		"POST /api/agent/topic/rooms/:roomId/topics",
		"PATCH /api/agent/topic/topics/:topicId",
		"POST /api/agent/topic/topics/:topicId/documents",
		"PATCH /api/agent/topic/documents/:id",
		"POST /api/agent/topic/topics/:topicId/discussions",
		"POST /api/agent/releases:query",
		"POST /api/agent/work-items/:ownerId/artifacts",
		"POST /api/agent/work-items/:ownerId/artifacts/links",
		"PATCH /api/agent/work-items/:ownerId/artifacts/:artifactId",
		"POST /api/agent/work-items/:ownerId/artifacts/:artifactId/finalization",
		"POST /api/agent/missions/:ownerId/artifacts",
		"POST /api/agent/missions/:ownerId/artifacts/links",
		"PATCH /api/agent/missions/:ownerId/artifacts/:artifactId",
		"POST /api/agent/missions/:ownerId/artifacts/:artifactId/finalization",
		"POST /api/agent/bugs/:ownerId/documents/links",
		"POST /api/agent/missions/:ownerId/artifact-uploads:prepare",
		"POST /api/agent/missions/:ownerId/artifact-uploads/:uploadId:complete",
		"POST /api/agent/bugs/:ownerId/artifact-uploads:prepare",
		"POST /api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete",
		"POST /api/agent/projects/:ownerId/artifact-uploads:prepare",
		"POST /api/agent/projects/:ownerId/artifact-uploads/:uploadId:complete",
	}

	sort.Strings(want)
	routes := agentMCPRoutes(nil)
	got := make([]string, 0, len(routes))
	seen := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if _, duplicated := seen[key]; duplicated {
			t.Fatalf("duplicate Agent route: %s", key)
		}
		seen[key] = struct{}{}
		got = append(got, key)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Agent route catalog = %v, want %v", got, want)
	}
}

func TestGetAgentArtifactHandlerForwardsPathAndContentMode(t *testing.T) {
	called := false
	handler := getAgentArtifactHandler(nil, func(ctx context.Context, artifactID, contentMode string) (*types.AgentArtifactGetResponse, error) {
		called = true
		if artifactID != "artifact-1" || contentMode != "download" {
			t.Fatalf("artifactID=%q contentMode=%q", artifactID, contentMode)
		}
		return &types.AgentArtifactGetResponse{
			ArtifactID: "artifact-1", ArtifactKind: "LINK", ArtifactType: "FINAL",
			SourceURL: "https://docs.example/spec", CreatedAt: "2026-08-27T12:00:00Z",
		}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/api/agent/artifacts/artifact-1?content_mode=download", nil)
	req = pathvar.WithVars(req, map[string]string{"artifactId": "artifact-1"})
	recorder := httptest.NewRecorder()

	handler(recorder, req)

	if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"artifact_id":"artifact-1"`) {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestGetAgentArtifactHandlerValidatesPath(t *testing.T) {
	handler := getAgentArtifactHandler(nil, func(context.Context, string, string) (*types.AgentArtifactGetResponse, error) {
		t.Fatal("getter must not be called")
		return nil, nil
	})
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodGet, "/api/agent/artifacts/", nil))

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), `"code":"VALIDATION_FAILED"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGetAgentAbeeDailySummariesHandlerRejectsInvalidDateRanges(t *testing.T) {
	for _, query := range []string{
		"start_date=2026-10-12&end_date=2026-10-11",
		"start_date=2026-10-01&end_date=2026-11-05",
		"start_date=2026-02-30&end_date=2026-03-01",
		"start_date=2026-10-11&end_date=2026-10-11&start_time=2026-10-11T10:40:00%2B08:00",
		"start_date=2026-10-11&end_date=2026-10-11&start_time=2026-10-11T10:55:00%2B08:00&end_time=2026-10-11T10:40:00%2B08:00",
		"start_date=2026-10-11&end_date=2026-10-11&start_time=2026-10-11T10:40:00&end_time=2026-10-11T10:55:00",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/agent/abee-daily-summaries?"+query, nil)
		GetAgentAbeeDailySummariesHandler(nil)(recorder, request)
		if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), `"code":"VALIDATION_FAILED"`) {
			t.Fatalf("invalid range %q: status=%d body=%s", query, recorder.Code, recorder.Body.String())
		}
	}
}

func TestListAgentBugRemindCandidatesHandlerForwardsRequirement(t *testing.T) {
	called := false
	handler := listAgentBugRemindCandidatesHandler(func(_ context.Context, request *types.AgentBugRemindCandidateRequest) (*types.AgentBugRemindCandidateResponse, error) {
		called = true
		if request.RequirementID != "req-1" {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentBugRemindCandidateResponse{Items: []types.AgentBugRemindCandidateItem{{BugID: "bug-1"}}, Total: 1}, nil
	})
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/bugs/remind-candidates:search", strings.NewReader(`{"requirement_id":"req-1"}`)))

	if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"bug_id":"bug-1"`) {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestRemindAgentBugHandlerForwardsConfirmedEnvelope(t *testing.T) {
	called := false
	handler := remindAgentBugHandler(nil, func(_ context.Context, bugID string, request *types.AgentBugRemindRequest) (*types.AgentActionResponse, error) {
		called = true
		if bugID != "bug-1" || request.MCPContext.MCPTool != "codrive.bug.remind" || !strings.Contains(string(request.Arguments), `"note":"请处理"`) {
			t.Fatalf("bug=%q request=%+v", bugID, request)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID, ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
	body := `{"arguments":{"bug_id":"bug-1","note":"请处理"},"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000096","mcp_tool":"codrive.bug.remind","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/bugs/bug-1/remind", strings.NewReader(body))
	req = pathvar.WithVars(req, map[string]string{"id": "bug-1"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestListAgentEnumsHandlerUsesDedicatedResponse(t *testing.T) {
	called := false
	var capturedEntityType string
	handler := listAgentEnumsHandler(func(_ context.Context, request *types.AgentEnumListRequest) (*types.AgentEnumListResponse, error) {
		called = true
		capturedEntityType = request.EntityType
		return &types.AgentEnumListResponse{Fields: []types.AgentEnumField{{
			FieldKey: "severity",
			Items:    []types.AgentEnumItem{{ItemKey: "critical", CnValue: "严重 P1", EnValue: "Critical"}},
		}}}, nil
	})
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/enums:search", strings.NewReader(`{"entity_type":"bug"}`)))

	if recorder.Code != http.StatusOK || !called || capturedEntityType != "bug" ||
		!strings.Contains(recorder.Body.String(), `"item_key":"critical"`) {
		t.Fatalf("status=%d called=%v entityType=%s body=%s", recorder.Code, called, capturedEntityType, recorder.Body.String())
	}
}

func TestAgentMCPReadyHandlerFailsWhenDatabaseIsUnavailable(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/agent/health/ready", nil)
	rec := httptest.NewRecorder()
	AgentMCPReadyHandler(nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestAgentMCPSessionHandlerReturnsAuthenticatedUserOnly(t *testing.T) {
	t.Run("authenticated", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, " user-1 "))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{AuthMode: "platform_session", Scopes: []string{"codrive:read", "codrive:write"}}))
		rec := httptest.NewRecorder()
		AgentMCPSessionHandler(nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"user_id":"user-1"`) || !strings.Contains(rec.Body.String(), `"auth_mode":"platform_session"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("api credential", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
		ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "user-2")
		ctx = context.WithValue(ctx, ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{AuthMode: "api_credential", CredentialID: "cred-1", Scopes: []string{"codrive:read"}})
		req = req.WithContext(ctx)
		rec := httptest.NewRecorder()
		AgentMCPSessionHandler(nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"credential_id":"cred-1"`) || !strings.Contains(rec.Body.String(), `"auth_mode":"api_credential"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
		rec := httptest.NewRecorder()
		AgentMCPSessionHandler(nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"code":"AUTH_REQUIRED"`) {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestAgentMCPRouteCatalogReachesValidationAfterSharedProtection(t *testing.T) {
	router := zerorouter.NewRouter()
	var middlewareCalls []string
	guard := func(name, header, value string, deniedStatus int) rest.Middleware {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				middlewareCalls = append(middlewareCalls, name)
				if r.Header.Get(header) != value {
					w.WriteHeader(deniedStatus)
					return
				}
				next(w, r)
			}
		}
	}
	trace := func(name string) rest.Middleware {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				middlewareCalls = append(middlewareCalls, name)
				next(w, r)
			}
		}
	}
	_, protected := composeOuterRouteMiddlewares(
		guard("platform-auth", "Authorization", "Bearer user-token", http.StatusUnauthorized),
		guard("platform-auth", "Authorization", "Bearer user-token", http.StatusUnauthorized),
		guard("permission", "X-Test-Permission", "allowed", http.StatusForbidden),
		guard("permission", "X-Test-Permission", "allowed", http.StatusForbidden),
		trace("generic-audit"),
		guard("service-auth", "X-MCP-Service-Token", "service-token", http.StatusUnauthorized),
		trace("credential-scope"),
		trace("request-event"),
	)
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if err := router.Handle(route.Method, route.Path, protected(route.Handler)); err != nil {
			t.Fatalf("register %s %s: %v", route.Method, route.Path, err)
		}
	}

	tests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/agent/actions/not-an-action/result", ""},
		{http.MethodGet, "/api/agent/requirements/req-1/context?include_sections=unsupported", ""},
		{http.MethodPatch, "/api/agent/requirements/req-1", "{"},
		{http.MethodPatch, "/api/agent/projects/project-1", "{"},
		{http.MethodPatch, "/api/agent/work-items/work-1", "{"},
		{http.MethodDelete, "/api/agent/work-items/work-1", "{"},
		{http.MethodPost, "/api/agent/audit-logs:search", "{"},
		{http.MethodPost, "/api/agent/enums:search", "{"},
		{http.MethodPost, "/api/agent/businesses:search", "{"},
		{http.MethodPost, "/api/agent/comments", "{"},
		{http.MethodPost, "/api/agent/comments:search", "{"},
		{http.MethodPost, "/api/agent/bugs/bug-1/remind", "{"},
		{http.MethodPost, "/api/agent/bugs/remind-candidates:search", "{"},
		{http.MethodPost, "/api/agent/entities:resolve", "{"},
		{http.MethodPost, "/api/agent/projects:search", "{"},
		{http.MethodPost, "/api/agent/projects", "{"},
		{http.MethodPost, "/api/agent/requirements", "{"},
		{http.MethodPost, "/api/agent/requirement-nodes:search", "{"},
		{http.MethodPost, "/api/agent/requirements:search", "{"},
		{http.MethodPost, "/api/agent/spaces:search", "{"},
		{http.MethodPost, "/api/agent/templates:search", "{"},
		{http.MethodPost, "/api/agent/requirements/req-1/nodes/node-1:complete", "{"},
		{http.MethodPost, "/api/agent/requirements/req-1/nodes:assign", "{"},
		{http.MethodPost, "/api/agent/users:search", "{"},
		{http.MethodPost, "/api/agent/work-items", "{"},
		{http.MethodPost, "/api/agent/work-items:search", "{"},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			request := func(headers map[string]string) *httptest.ResponseRecorder {
				middlewareCalls = nil
				req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
				for name, value := range headers {
					req.Header.Set(name, value)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}

			rec := request(nil)
			if rec.Code != http.StatusUnauthorized || !reflect.DeepEqual(middlewareCalls, []string{"platform-auth"}) {
				t.Fatalf("platform auth status=%d calls=%v", rec.Code, middlewareCalls)
			}
			rec = request(map[string]string{"Authorization": "Bearer user-token"})
			if rec.Code != http.StatusUnauthorized || !reflect.DeepEqual(middlewareCalls, []string{"platform-auth", "service-auth"}) {
				t.Fatalf("service auth status=%d calls=%v", rec.Code, middlewareCalls)
			}
			rec = request(map[string]string{
				"Authorization":       "Bearer user-token",
				"X-MCP-Service-Token": "service-token",
			})
			if rec.Code != http.StatusForbidden || !reflect.DeepEqual(middlewareCalls, []string{"platform-auth", "service-auth", "credential-scope", "permission"}) {
				t.Fatalf("permission status=%d calls=%v", rec.Code, middlewareCalls)
			}

			middlewareCalls = nil
			req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			req.Header.Set("Authorization", "Bearer user-token")
			req.Header.Set("X-MCP-Service-Token", "service-token")
			req.Header.Set("X-Test-Permission", "allowed")
			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_FAILED"`) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			// REQ-3774：鉴权全部通过、真正进到 handler 的这一次，链上多了 request-event。
			// 它挂在最内层，因此上面几次被鉴权拦下的请求不会捕获——与人工链一致。
			if wantCalls := []string{"platform-auth", "service-auth", "credential-scope", "permission", "request-event"}; !reflect.DeepEqual(middlewareCalls, wantCalls) {
				t.Fatalf("middleware calls=%v want=%v", middlewareCalls, wantCalls)
			}
		})
	}
}

func TestContextRoutesUseUserAuthCredentialScopeAndAgentPermission(t *testing.T) {
	router := zerorouter.NewRouter()
	var middlewareCalls []string
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			middlewareCalls = append(middlewareCalls, "user-auth")
			if r.Header.Get("Authorization") != "Bearer user-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "user-1")
			next(w, r.WithContext(ctx))
		}
	}
	credentialScope := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			middlewareCalls = append(middlewareCalls, "credential-scope")
			next(w, r)
		}
	}
	permission := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			middlewareCalls = append(middlewareCalls, "agent-permission")
			if got, _ := r.Context().Value(ctxkey.UserIDKey).(string); got != "user-1" {
				t.Fatalf("permission middleware user=%q, want user-1", got)
			}
			if r.Header.Get("X-Test-Permission") != "allowed" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			ctx := context.WithValue(r.Context(), ctxkey.PermissionDataKey, map[string]any{
				"is_system_admin": false,
			})
			next(w, r.WithContext(ctx))
		}
	}
	protected := composeContextRouteMiddlewares(auth, credentialScope, permission)
	for _, route := range contextRoutes(nil) {
		route := route
		handler := func(w http.ResponseWriter, r *http.Request) {
			middlewareCalls = append(middlewareCalls, "handler")
			if got, _ := r.Context().Value(ctxkey.UserIDKey).(string); got != "user-1" {
				t.Fatalf("handler user=%q, want user-1", got)
			}
			permissionData, ok := r.Context().Value(ctxkey.PermissionDataKey).(map[string]any)
			if !ok || permissionData["is_system_admin"] != false {
				t.Fatalf("handler permission data=%v", r.Context().Value(ctxkey.PermissionDataKey))
			}
			route.Handler(w, r)
		}
		if err := router.Handle(route.Method, route.Path, protected(handler)); err != nil {
			t.Fatalf("register %s %s: %v", route.Method, route.Path, err)
		}
	}

	for _, path := range []string{
		"/api/agent/context/v1/browse",
		"/api/agent/context/v1/read",
		"/api/agent/context/v2/search",
		"/api/agent/context/v2/read",
	} {
		t.Run(path, func(t *testing.T) {
			request := func(headers map[string]string) *httptest.ResponseRecorder {
				middlewareCalls = nil
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{"))
				for name, value := range headers {
					req.Header.Set(name, value)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}

			rec := request(nil)
			if rec.Code != http.StatusUnauthorized || !reflect.DeepEqual(middlewareCalls, []string{"user-auth"}) {
				t.Fatalf("user auth status=%d calls=%v", rec.Code, middlewareCalls)
			}

			rec = request(map[string]string{"Authorization": "Bearer user-token"})
			if rec.Code != http.StatusForbidden || !reflect.DeepEqual(middlewareCalls, []string{"user-auth", "credential-scope", "agent-permission"}) {
				t.Fatalf("permission status=%d calls=%v", rec.Code, middlewareCalls)
			}

			// Context V1 uses the authenticated user. Neither a private MCP
			// service credential nor a caller-asserted X-User-Id is required.
			rec = request(map[string]string{
				"Authorization":     "Bearer user-token",
				"X-Test-Permission": "allowed",
			})
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_FAILED"`) {
				t.Fatalf("validation status=%d body=%s", rec.Code, rec.Body.String())
			}
			if want := []string{"user-auth", "credential-scope", "agent-permission", "handler"}; !reflect.DeepEqual(middlewareCalls, want) {
				t.Fatalf("middleware calls=%v want=%v", middlewareCalls, want)
			}
		})
	}
}

func TestGetAgentRequirementContextHandler(t *testing.T) {
	getter := func(ctx context.Context, requirementID, node string, sections, nodeSections []string) (*types.AgentRequirementContextResponse, error) {
		// 不传 node 时节点相关参数必须都是空的，否则"既有行为不变"就不成立。
		if node != "" || len(nodeSections) != 0 {
			t.Fatalf("node=%q nodeSections=%v", node, nodeSections)
		}
		if got, _ := ctx.Value(ctxkey.UserIDKey).(string); got != "user-1" {
			t.Fatalf("actor=%q", got)
		}
		if requirementID != "req-1" {
			t.Fatalf("requirementID=%q", requirementID)
		}
		if len(sections) != 2 || sections[0] != "nodes" || sections[1] != "work_items" {
			t.Fatalf("sections=%v", sections)
		}
		return &types.AgentRequirementContextResponse{
			Requirement: types.AgentRequirementSummary{ID: requirementID, Title: "Title"},
			Members:     []types.AgentRoleMembers{},
			Phases:      []types.AgentPhaseSummary{},
		}, nil
	}
	handler := getAgentRequirementContextHandler(nil, getter)

	req := httptest.NewRequest(http.MethodGet, "/api/agent/requirements/req-1/context?include_sections=nodes%2Cwork_items", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Requirement struct {
				ID string `json:"id"`
			} `json:"requirement"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != http.StatusOK || body.Message != "success" || body.Data.Requirement.ID != "req-1" {
		t.Fatalf("body=%+v", body)
	}
}

func TestGetAgentRequirementContextHandlerValidatesPath(t *testing.T) {
	handler := getAgentRequirementContextHandler(nil, func(context.Context, string, string, []string, []string) (*types.AgentRequirementContextResponse, error) {
		t.Fatal("getter must not be called")
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/api/agent/requirements//context", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "VALIDATION_FAILED" {
		t.Fatalf("code=%q", body.Code)
	}
}

func TestGetAgentRequirementContextHandlerRejectsUnknownIncludeSection(t *testing.T) {
	called := false
	handler := getAgentRequirementContextHandler(nil, func(context.Context, string, string, []string, []string) (*types.AgentRequirementContextResponse, error) {
		called = true
		return &types.AgentRequirementContextResponse{}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/api/agent/requirements/req-1/context?include_sections=raw_extra", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("getter must not be called for an unknown include section")
	}
}

func TestResolveAgentEntitiesHandlerDecodesSnakeCaseRequest(t *testing.T) {
	handler := resolveAgentEntitiesHandler(nil, func(ctx context.Context, request *types.AgentEntityResolveRequest) (*types.AgentEntityResolveResponse, error) {
		if got, _ := ctx.Value(ctxkey.UserIDKey).(string); got != "user-1" {
			t.Fatalf("actor=%q", got)
		}
		if request.Query != "开发" || len(request.EntityTypes) != 1 || request.EntityTypes[0] != "node" || request.RequirementID != "req-1" {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentEntityResolveResponse{Resolution: "not_found", Candidates: []types.AgentEntityCandidate{}}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/entities:resolve", strings.NewReader(`{"query":"开发","entity_types":["node"],"requirement_id":"req-1"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resolution":"not_found"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSearchAgentUsersHandlerRejectsUnknownFields(t *testing.T) {
	called := false
	handler := searchAgentUsersHandler(nil, func(context.Context, *types.AgentUserSearchRequest) (*types.AgentUserSearchResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/users:search", strings.NewReader(`{"keyword":"李","page_size":20,"phone":true}`))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestSearchAgentWorkItemsHandlerDecodesStrictSnakeCase(t *testing.T) {
	called := false
	handler := searchAgentWorkItemsHandler(nil, func(ctx context.Context, request *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchResponse, error) {
		called = true
		if got, _ := ctx.Value(ctxkey.UserIDKey).(string); got != "user-1" {
			t.Fatalf("actor=%q", got)
		}
		if request.RequirementID != "req-1" || request.NodeID != "node-1" || request.AssigneeUserID != "user-2" || request.PlannedEndFrom != "2026-07-01" || request.PlannedEndTo != "2026-07-31" || request.PageSize != 20 {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentWorkItemSearchResponse{Items: []types.AgentWorkItemSearchItem{}, Total: 0, Page: 1, PageSize: 20}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items:search", strings.NewReader(`{"requirement_id":"req-1","node_id":"node-1","assignee_user_id":"user-2","planned_end_from":"2026-07-01","planned_end_to":"2026-07-31","page_size":20}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK || !called || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestSearchAgentRequirementNodesHandlerDecodesStrictSnakeCase(t *testing.T) {
	called := false
	handler := searchAgentRequirementNodesHandler(func(ctx context.Context, request *types.AgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, error) {
		called = true
		if got, _ := ctx.Value(ctxkey.UserIDKey).(string); got != "user-1" {
			t.Fatalf("actor=%q", got)
		}
		if request.AssigneeUserID != "11111111-1111-4111-8111-111111111111" ||
			!reflect.DeepEqual(request.RoleKeys, []string{"PD"}) ||
			!reflect.DeepEqual(request.Statuses, []string{"pending", "in_progress", "blocked"}) ||
			request.NodeCode != "P3" || request.PageSize != 20 {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentRequirementNodeSearchResponse{Items: []types.AgentRequirementNodeSearchItem{}, Total: 0, Page: 1, PageSize: 20}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirement-nodes:search", strings.NewReader(`{
		"assignee_user_id":"11111111-1111-4111-8111-111111111111",
		"role_keys":["PD"],
		"statuses":["pending","in_progress","blocked"],
		"node_code":"P3",
		"page_size":20
	}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK || !called || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestSearchAgentRequirementNodesHandlerRejectsUnknownFields(t *testing.T) {
	called := false
	handler := searchAgentRequirementNodesHandler(func(context.Context, *types.AgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirement-nodes:search", strings.NewReader(`{"assignee_user_id":"11111111-1111-4111-8111-111111111111","mine":true}`))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestSearchAgentWorkItemsHandlerRejectsRemovedMine(t *testing.T) {
	called := false
	handler := searchAgentWorkItemsHandler(nil, func(context.Context, *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items:search", strings.NewReader(`{"mine":true}`))
	recorder := httptest.NewRecorder()

	handler(recorder, req)

	if recorder.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestCreateAgentWorkItemHandlerDecodesConfirmedEnvelope(t *testing.T) {
	called := false
	handler := createAgentWorkItemHandler(nil, func(_ context.Context, request *types.AgentWorkItemCreateRequest) (*types.AgentActionResponse, error) {
		called = true
		if request.MCPContext.MCPTool != "codrive.work_item.create" || string(request.Arguments) == "" {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items", strings.NewReader(`{
		"arguments":{"requirement_id":"req-1","node_id":"node-1","title":"T","assignee_user_id":"user-1"},
		"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000081","mcp_tool":"codrive.work_item.create","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}
	}`))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusCreated || !called {
		t.Fatalf("status=%d body=%s called=%v", recorder.Code, recorder.Body.String(), called)
	}
}

func TestUpdateAgentWorkItemHandlerUsesPathAndRejectsCamelCase(t *testing.T) {
	handler := updateAgentWorkItemHandler(nil, func(_ context.Context, id string, request *types.AgentWorkItemUpdateRequest) (*types.AgentActionResponse, error) {
		if id != "work-1" {
			t.Fatalf("id=%s", id)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID}, nil
	})
	valid := `{"arguments":{"work_item_id":"work-1","patch":{"status":"in_progress"}},"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000082","mcp_tool":"codrive.work_item.update","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}}`
	req := httptest.NewRequest(http.MethodPatch, "/api/agent/work-items/work-1", strings.NewReader(valid))
	req = pathvar.WithVars(req, map[string]string{"id": "work-1"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	invalidReq := httptest.NewRequest(http.MethodPatch, "/api/agent/work-items/work-1", strings.NewReader(`{"arguments":{},"confirmationToken":"forbidden","mcp_context":{}}`))
	invalidReq = pathvar.WithVars(invalidReq, map[string]string{"id": "work-1"})
	invalidRecorder := httptest.NewRecorder()
	handler.ServeHTTP(invalidRecorder, invalidReq)
	if invalidRecorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", invalidRecorder.Code, invalidRecorder.Body.String())
	}
}

func TestDeleteAgentWorkItemHandlerUsesPathAndConfirmedEnvelope(t *testing.T) {
	called := false
	handler := deleteAgentWorkItemHandler(nil, func(_ context.Context, id string, request *types.AgentWorkItemDeleteRequest) (*types.AgentActionResponse, error) {
		called = true
		if id != "work-1" || request.MCPContext.MCPTool != "codrive.work_item.delete" {
			t.Fatalf("id=%q request=%+v", id, request)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID}, nil
	})
	valid := `{"arguments":{"work_item_id":"work-1"},"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000083","mcp_tool":"codrive.work_item.delete","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}}`
	req := httptest.NewRequest(http.MethodDelete, "/api/agent/work-items/work-1", strings.NewReader(valid))
	req = pathvar.WithVars(req, map[string]string{"id": "work-1"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d body=%s called=%v", recorder.Code, recorder.Body.String(), called)
	}

	invalidReq := httptest.NewRequest(http.MethodDelete, "/api/agent/work-items/work-1", strings.NewReader(`{"arguments":{"work_item_id":"work-1"},"confirmationToken":"forbidden","mcp_context":{}}`))
	invalidReq = pathvar.WithVars(invalidReq, map[string]string{"id": "work-1"})
	invalidRecorder := httptest.NewRecorder()
	handler.ServeHTTP(invalidRecorder, invalidReq)
	if invalidRecorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", invalidRecorder.Code, invalidRecorder.Body.String())
	}
}

func TestSearchAgentAuditLogsHandlerRejectsUnknownFields(t *testing.T) {
	called := false
	handler := searchAgentAuditLogsHandler(nil, func(context.Context, *types.AgentAuditSearchRequest) (*types.AgentAuditSearchResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/audit-logs:search", strings.NewReader(`{"action_id":"act-1","headers":true}`))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestSearchAgentProjectsHandlerAcceptsStrictSnakeCaseFilters(t *testing.T) {
	called := false
	handler := searchAgentProjectsHandler(nil, func(ctx context.Context, request *types.AgentProjectListRequest) (*types.AgentProjectListResponse, error) {
		called = true
		if userID, _ := ctx.Value(ctxkey.UserIDKey).(string); userID != "viewer-1" {
			t.Fatalf("context user_id=%q", userID)
		}
		if request.View == nil || *request.View != "participating" ||
			request.Name == nil || *request.Name != "工作台" ||
			request.ProjectID == nil || *request.ProjectID != "project-1" ||
			request.SpaceID == nil || *request.SpaceID != "space-1" ||
			request.BusinessID == nil || *request.BusinessID != "business-1" ||
			!reflect.DeepEqual(request.Statuses, []string{"planning", "in_progress"}) ||
			!reflect.DeepEqual(request.ProjectLevels, []string{"S", "A"}) {
			t.Fatalf("request=%+v", request)
		}
		// REQ-9603 新增的筛选也要能通过严格解码（未知字段会被拒成 400）。
		if request.CreatedFrom == nil || *request.CreatedFrom != "2026-11-16" ||
			request.CreatedTo == nil || *request.CreatedTo != "2026-11-30" ||
			request.Keyword == nil || *request.Keyword != "安全" ||
			request.Sort == nil || *request.Sort != "created_at" ||
			request.SpaceScope == nil || *request.SpaceScope != "current" ||
			!reflect.DeepEqual(request.HealthStatuses, []string{"at_risk", "off_track"}) {
			t.Fatalf("REQ-9603 filters=%+v", request)
		}
		return &types.AgentProjectListResponse{Projects: []types.AgentProjectListItem{}, SpaceScope: "space"}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/projects:search", strings.NewReader(`{
		"view":"participating",
		"statuses":["planning","in_progress"],
		"project_levels":["S","A"],
		"name":"工作台",
		"project_id":"project-1",
		"space_id":"space-1",
		"business_id":"business-1",
		"created_from":"2026-11-16",
		"created_to":"2026-11-30",
		"health_statuses":["at_risk","off_track"],
		"keyword":"安全",
		"sort":"created_at",
		"space_scope":"current"
	}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer-1"))
	recorder := httptest.NewRecorder()

	handler(recorder, req)

	if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"data":{"total":0,"projects":[],"space_scope":"space"}`) {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestAgentReferenceListHandlersAcceptStrictSnakeCaseFilters(t *testing.T) {
	t.Run("templates", func(t *testing.T) {
		called := false
		handler := listAgentTemplatesHandler(func(_ context.Context, request *types.AgentTemplateListRequest) (*types.AgentTemplateListResponse, error) {
			called = true
			if request.Keyword == nil || *request.Keyword != "标准" || request.TemplateID == nil || *request.TemplateID != "template-1" || request.SpaceID == nil || *request.SpaceID != "space-1" {
				t.Fatalf("request=%+v", request)
			}
			return &types.AgentTemplateListResponse{Templates: []types.AgentTemplateListItem{}}, nil
		})
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/templates:search", strings.NewReader(`{"keyword":"标准","template_id":"template-1","space_id":"space-1"}`)))
		if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"templates":[]`) {
			t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
		}
	})

	t.Run("spaces", func(t *testing.T) {
		called := false
		handler := listAgentSpacesHandler(func(_ context.Context, request *types.AgentSpaceListRequest) (*types.AgentSpaceListResponse, error) {
			called = true
			if request.SpaceID == nil || *request.SpaceID != "space-1" || request.Status == nil || *request.Status != "ACTIVE" {
				t.Fatalf("request=%+v", request)
			}
			return &types.AgentSpaceListResponse{Spaces: []types.AgentSpaceListItem{}}, nil
		})
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/spaces:search", strings.NewReader(`{"space_id":"space-1","status":"ACTIVE"}`)))
		if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"spaces":[]`) {
			t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
		}
	})

	t.Run("businesses", func(t *testing.T) {
		called := false
		handler := listAgentBusinessesHandler(func(_ context.Context, request *types.AgentBusinessListRequest) (*types.AgentBusinessListResponse, error) {
			called = true
			if request.BusinessID == nil || *request.BusinessID != "business-1" ||
				request.SpaceID == nil || *request.SpaceID != "space-1" ||
				request.ParentBusinessID == nil || *request.ParentBusinessID != "parent-1" {
				t.Fatalf("request=%+v", request)
			}
			return &types.AgentBusinessListResponse{Businesses: []types.AgentBusinessListItem{}}, nil
		})
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/businesses:search", strings.NewReader(`{"business_id":"business-1","space_id":"space-1","parent_business_id":"parent-1"}`)))
		if recorder.Code != http.StatusOK || !called || !strings.Contains(recorder.Body.String(), `"businesses":[]`) {
			t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
		}
	})
}

func TestAgentReferenceListHandlersRejectUnknownFields(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"templates", listAgentTemplatesHandler(func(context.Context, *types.AgentTemplateListRequest) (*types.AgentTemplateListResponse, error) {
			t.Fatal("called")
			return nil, nil
		})},
		{"spaces", listAgentSpacesHandler(func(context.Context, *types.AgentSpaceListRequest) (*types.AgentSpaceListResponse, error) {
			t.Fatal("called")
			return nil, nil
		})},
		{"businesses", listAgentBusinessesHandler(func(context.Context, *types.AgentBusinessListRequest) (*types.AgentBusinessListResponse, error) {
			t.Fatal("called")
			return nil, nil
		})},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			test.handler(recorder, httptest.NewRequest(http.MethodPost, "/api/agent/"+test.name+":search", strings.NewReader(`{"page":1}`)))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestSearchAgentRequirementsHandlerAcceptsStrictSnakeCaseFilters(t *testing.T) {
	called := false
	handler := searchAgentRequirementsHandler(nil, func(ctx context.Context, request *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error) {
		called = true
		if userID, _ := ctx.Value(ctxkey.UserIDKey).(string); userID != "viewer-1" {
			t.Fatalf("context user_id=%q", userID)
		}
		if request.UserID == nil || *request.UserID != "user-1" ||
			request.Title == nil || *request.Title != "codr" ||
			request.ProjectID == nil || *request.ProjectID != "project-1" ||
			request.AvailableForProject == nil || *request.AvailableForProject != "project-target" ||
			request.ProjectName == nil || *request.ProjectName != "工作台" ||
			request.ExpectedGoLiveFrom == nil || *request.ExpectedGoLiveFrom != "2026-07-01" ||
			request.ExpectedGoLiveTo == nil || *request.ExpectedGoLiveTo != "2026-07-31" ||
			request.Limit == nil || *request.Limit != 10 ||
			!reflect.DeepEqual(request.Statuses, []string{"in_progress", "completed"}) ||
			!reflect.DeepEqual(request.Priorities, []string{"P0", "P1"}) {
			t.Fatalf("request=%+v", request)
		}
		return &types.AgentRequirementListResponse{Requirements: []types.AgentRequirementListItem{}}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements:search", strings.NewReader(`{
		"user_id":"user-1",
		"statuses":["in_progress","completed"],
		"priorities":["P0","P1"],
		"title":"codr",
		"project_id":"project-1",
		"available_for_project":"project-target",
		"project_name":"工作台",
		"expected_go_live_from":"2026-07-01",
		"expected_go_live_to":"2026-07-31",
		"limit":10
	}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer-1"))
	recorder := httptest.NewRecorder()

	handler(recorder, req)

	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"data":{"total":0,"truncated":false,"requirements":[]}`) {
		t.Fatalf("body=%s", recorder.Body.String())
	}
}

func TestSearchAgentRequirementsHandlerRejectsNonStrictJSON(t *testing.T) {
	tests := []string{
		`{"title":"codr","page":1}`,
		`{"projectName":"工作台"}`,
		`{"mine":true}`,
		`{} {}`,
	}
	for _, body := range tests {
		t.Run(body, func(t *testing.T) {
			called := false
			handler := searchAgentRequirementsHandler(nil, func(context.Context, *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error) {
				called = true
				return nil, nil
			})
			req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements:search", strings.NewReader(body))
			recorder := httptest.NewRecorder()

			handler(recorder, req)

			if recorder.Code != http.StatusBadRequest || called {
				t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
			}
		})
	}
}

func TestDecodeAgentMCPJSONRejectsTrailingDocument(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items", strings.NewReader(`{} {}`))
	var body types.AgentWriteRequest
	if err := decodeAgentMCPJSON(req, &body); err == nil {
		t.Fatal("expected trailing JSON document to be rejected")
	}
}

func TestWriteAgentMCPErrorPrioritizesAuditWriteFailure(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/api/agent/requirements/req-1", nil)
	rec := httptest.NewRecorder()
	const secretMarker = "password=secret SQLSTATE 23505 audit_logs"
	writeAgentMCPError(rec, req, errors.Join(
		logic.ErrObjectVersionConflict,
		fmt.Errorf("%w: %s", logic.ErrAgentAuditWrite, secretMarker),
	))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "AUDIT_WRITE_FAILED" {
		t.Fatalf("code=%q body=%s", body.Code, rec.Body.String())
	}
	if !strings.Contains(body.Message, secretMarker) || body.Data != nil {
		t.Fatalf("audit diagnostics not preserved: %+v body=%s", body, rec.Body.String())
	}
}

func TestWriteAgentMCPErrorPreservesUnclassifiedInternalFailure(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items", nil)
	rec := httptest.NewRecorder()
	const secretMarker = "postgres://secret@database/internal"

	writeAgentMCPError(rec, req, errors.New(secretMarker))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"PLATFORM_5XX"`) ||
		!strings.Contains(rec.Body.String(), secretMarker) {
		t.Fatalf("unexpected public response: %s", rec.Body.String())
	}
}

func TestWriteAgentMCPErrorDoesNotMistakeInternalNotFoundTextForObjectAbsence(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items", nil)
	rec := httptest.NewRecorder()
	const secretMarker = "database host not found password=secret"

	writeAgentMCPError(rec, req, errors.New(secretMarker))

	if rec.Code != http.StatusInternalServerError ||
		!strings.Contains(rec.Body.String(), `"code":"PLATFORM_5XX"`) ||
		!strings.Contains(rec.Body.String(), secretMarker) {
		t.Fatalf("unexpected public response: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWriteAgentMCPErrorMapsTypedModelNotFound(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/agent/work-items", nil)
	rec := httptest.NewRecorder()

	writeAgentMCPError(rec, req, model.ErrNotFound)

	if rec.Code != http.StatusNotFound ||
		!strings.Contains(rec.Body.String(), `"code":"OBJECT_NOT_FOUND"`) {
		t.Fatalf("unexpected public response: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWriteAgentMCPErrorMapsTypedProjectFailures(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{logic.ErrProjectValidation, http.StatusBadRequest, "VALIDATION_FAILED"},
		{logic.ErrProjectPermissionDenied, http.StatusForbidden, "PERMISSION_DENIED"},
		{logic.ErrProjectConflict, http.StatusConflict, "BUSINESS_RULE_BLOCKED"},
		{logic.ErrProjectNotFound, http.StatusNotFound, "OBJECT_NOT_FOUND"},
	}
	for _, test := range tests {
		req := httptest.NewRequest(http.MethodPatch, "/api/agent/projects/project-1", nil)
		rec := httptest.NewRecorder()
		writeAgentMCPError(rec, req, test.err)
		if rec.Code != test.status || !strings.Contains(rec.Body.String(), `"code":"`+test.code+`"`) {
			t.Fatalf("error=%v status=%d body=%s", test.err, rec.Code, rec.Body.String())
		}
	}
}

func TestAssignAgentNodesHandlerDecodesStrictRequestAndPath(t *testing.T) {
	called := false
	handler := assignAgentNodesHandler(nil, func(ctx context.Context, requirementID string, request *types.AgentNodeAssignRequest) (*types.AgentActionResponse, error) {
		called = true
		if got, _ := ctx.Value(ctxkey.UserIDKey).(string); got != "user-1" {
			t.Fatalf("actor=%q", got)
		}
		if requirementID != "req-1" || request.MCPContext.MCPTool != "codrive.node.assign" {
			t.Fatalf("requirementID=%q request=%+v", requirementID, request)
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID,
			Result: map[string]any{"requirement_id": requirementID}, ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	})
	body := `{
		"arguments":{"requirement_id":"req-1","assignments":[{"node_id":"node-1","member_user_ids":[]}]},
		"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000001","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1","mcp_tool":"codrive.node.assign"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes:assign", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK || !called || !strings.Contains(rec.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestAssignAgentNodesHandlerRejectsUnknownEnvelopeField(t *testing.T) {
	called := false
	handler := assignAgentNodesHandler(nil, func(context.Context, string, *types.AgentNodeAssignRequest) (*types.AgentActionResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes:assign", strings.NewReader(`{"arguments":{},"confirmation":{},"mcp_context":{},"actor_id":"forged"}`))
	req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}

func TestCompleteAgentNodeHandlerForwardsStrictConfirmedEnvelope(t *testing.T) {
	called := false
	handler := completeAgentNodeHandler(nil, func(_ context.Context, requirementID, nodeID string, request *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error) {
		called = true
		if requirementID != "req-1" || nodeID != "node-1" || request.MCPContext.MCPTool != "codrive.node.transition" {
			t.Fatalf("requirement=%q node=%q request=%+v", requirementID, nodeID, request)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID, ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
	body := `{"arguments":{"requirement_id":"req-1","node_id":"node-1","transition":"complete"},"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000092","mcp_tool":"codrive.node.transition","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes/node-1:complete", strings.NewReader(body))
	req = pathvar.WithVars(req, map[string]string{"id": "req-1", "nodeId:complete": "node-1:complete"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestCompleteAgentNodeHandlerRejectsWrongActionSuffix(t *testing.T) {
	called := false
	handler := completeAgentNodeHandler(nil, func(context.Context, string, string, *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error) {
		called = true
		return nil, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes/node-1:skip", strings.NewReader(`{}`))
	req = pathvar.WithVars(req, map[string]string{"id": "req-1", "nodeId:complete": "node-1:skip"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestSetAgentActionReferenceHeaderRequiresTrustedMCPContext(t *testing.T) {
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000095"
	recorder := httptest.NewRecorder()
	setAgentActionReferenceHeader(recorder, types.AgentMCPContext{
		ActionID: actionID, SourceApp: "agent-mcp", MCPTool: "codrive.requirement.update", RequestID: "request-1",
	})
	if got := recorder.Header().Get(agentActionIDHeader); got != actionID {
		t.Fatalf("header=%q", got)
	}

	for _, context := range []types.AgentMCPContext{
		{ActionID: actionID, SourceApp: "external", MCPTool: "codrive.requirement.update", RequestID: "request-1"},
		{ActionID: "invalid", SourceApp: "agent-mcp", MCPTool: "codrive.requirement.update", RequestID: "request-1"},
		{ActionID: actionID, SourceApp: "agent-mcp", MCPTool: "codrive.requirement.update"},
		{ActionID: actionID, SourceApp: "agent-mcp", MCPTool: "codrive.unknown", RequestID: "request-1"},
	} {
		recorder = httptest.NewRecorder()
		setAgentActionReferenceHeader(recorder, context)
		if got := recorder.Header().Get(agentActionIDHeader); got != "" {
			t.Fatalf("context=%+v header=%q", context, got)
		}
	}
}

func TestCompleteAgentNodeRouteParsesRealGoZeroParameterSuffix(t *testing.T) {
	called := false
	handler := completeAgentNodeHandler(nil, func(_ context.Context, requirementID, nodeID string, request *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error) {
		called = true
		if requirementID != "req-1" || nodeID != "node-1" {
			t.Fatalf("requirement=%q node=%q", requirementID, nodeID)
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: request.MCPContext.ActionID, ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
	router := zerorouter.NewRouter()
	if err := router.Handle(http.MethodPost, "/api/agent/requirements/:id/nodes/:nodeId:complete", handler); err != nil {
		t.Fatal(err)
	}
	body := `{"arguments":{"requirement_id":"req-1","node_id":"node-1","transition":"complete"},"mcp_context":{"action_id":"act_1720000020000_00000000-0000-4000-8000-000000000093","mcp_tool":"codrive.node.transition","source_app":"agent-mcp","mcp_client_id":"client-1","request_id":"request-1"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes/node-1:complete", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("status=%d called=%v body=%s", recorder.Code, called, recorder.Body.String())
	}
}

func TestWriteAgentMCPErrorPreservesStructuredCompletionBlockers(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/agent/requirements/req-1/nodes/node-1:complete", nil)
	recorder := httptest.NewRecorder()
	writeAgentMCPError(recorder, req, &logic.AgentBusinessRuleBlockedError{Blockers: []types.AgentBlocker{{
		Type: "artifact", ID: "artifact-1", Title: "Draft", Reason: "no final", SuggestedAction: "mark final",
	}}})
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Code string `json:"code"`
		Data struct {
			Blockers []types.AgentBlocker `json:"blockers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "BUSINESS_RULE_BLOCKED" || len(body.Data.Blockers) != 1 || body.Data.Blockers[0].ID != "artifact-1" {
		t.Fatalf("body=%s", recorder.Body.String())
	}
}

func TestAgentMCPRouteConfigurationValidRequiresExactRouteContract(t *testing.T) {
	expected := []agentMCPRouteExpectation{
		{Key: "AGENT_READ", Path: "/api/agent/objects/*", Method: "GET"},
		{Key: "AGENT_WRITE", Path: "/api/agent/objects", Method: "POST"},
	}
	actual := append([]agentMCPRouteExpectation(nil), expected...)
	if !agentMCPRouteConfigurationValid(expected, actual) {
		t.Fatal("exact configuration should be ready")
	}

	for _, mutate := range []func([]agentMCPRouteExpectation){
		func(rows []agentMCPRouteExpectation) { rows[0].Path = "/api/agent/wrong" },
		func(rows []agentMCPRouteExpectation) { rows[0].Method = "POST" },
		func(rows []agentMCPRouteExpectation) { rows[0].Key = rows[1].Key },
	} {
		rows := append([]agentMCPRouteExpectation(nil), expected...)
		mutate(rows)
		if agentMCPRouteConfigurationValid(expected, rows) {
			t.Fatalf("mismatched configuration accepted: %+v", rows)
		}
	}
}

func TestAgentMCPRoutePermissionMappingsCoverExactCatalog(t *testing.T) {
	routes := agentMCPRoutes(nil)
	mappings := agentmcp.RoutePermissionMappings()
	if !agentMCPProtectedRouteMappingsValid(routes, mappings) {
		t.Fatal("protected Agent routes must exactly match permission mappings")
	}
	if agentMCPProtectedRouteMappingsValid(routes, mappings[:len(mappings)-1]) {
		t.Fatal("missing permission mapping was accepted")
	}
	if agentMCPProtectedRouteMappingsValid(routes[:len(routes)-1], mappings) {
		t.Fatal("permission mapping without a protected route was accepted")
	}
	if !agentMCPRoutePermissionMappingsValid(agentMCPPermissionExpectations, agentmcp.RoutePermissionMappings()) {
		t.Fatal("Agent route permission mappings must exactly cover the route catalog")
	}
	rows := make([]agentMCPPermissionKeyRow, 0, len(agentmcp.PlatformPermissionKeys()))
	for _, key := range agentmcp.PlatformPermissionKeys() {
		rows = append(rows, agentMCPPermissionKeyRow{Key: key})
	}
	if !agentMCPPlatformPermissionKeysValid(agentmcp.PlatformPermissionKeys(), rows) {
		t.Fatal("complete platform permission catalog should be ready")
	}
	if agentMCPPlatformPermissionKeysValid(agentmcp.PlatformPermissionKeys(), rows[:len(rows)-1]) {
		t.Fatal("missing platform permission key was accepted")
	}
}

func TestAgentMCPReadinessCatalogExcludesHTTPFirstContextRoutes(t *testing.T) {
	routes := agentMCPUserAuthenticatedRoutes(nil)
	mappings := agentMCPRoutePermissionMappingsForRoutes(routes, agentmcp.RoutePermissionMappings())
	expectations := agentMCPPermissionExpectationsFromMappings(mappings)
	// T28 新增 GET /api/agent/requirements/batches/:id 后为 36。计数是刻意的守卫：
	// 新增受保护端点必须同时补路由登记与权限映射，不允许无声新增。
	// REQ-2847 新增 GET /api/agent/bugs/:id（Bug 正文直读）后为 38；
	// 再加动态区读写三个端点后为 41；补齐迭代与需求产物两个读端点后为 43；
	// REQ-3560 新增 Artifact 直传 prepare/complete 两个写端点后为 45；
	// REQ-3774 G-1 新增工作项详情、我的工作看板、@我的评论三个读端点后为 48；
	// REQ-3774 E 新增审查读与审查处理两个端点后为 50；
	// REQ-3774 F 新增保存视图列表与运行两个读端点后为 52；
	// REQ-3774 G-2 新增任务查询与排期查询两个读端点后为 54。
	// REQ-5209 新增 POST /api/agent/images:upload（内联图片落图床换公网 URL）后为 58。
	// REQ-5237 搬入五个只读飞书资料端点后为 63；群日报范围读取后为 64。
	// master 120 条 + 用例管理平台（§8）save/get/write-request/field-rules 四端点 = 124。
	if len(routes) != 162 || len(mappings) != len(routes) || len(expectations) != len(routes) {
		t.Fatalf("readiness catalog sizes routes=%d mappings=%d expectations=%d", len(routes), len(mappings), len(expectations))
	}
	if !agentMCPProtectedRouteMappingsValid(routes, mappings) || !agentMCPRoutePermissionMappingsValid(expectations, mappings) {
		t.Fatal("existing MCP readiness catalog must remain internally consistent")
	}
	for _, mapping := range mappings {
		if strings.HasPrefix(mapping.Path, "/api/agent/context/") {
			t.Fatalf("HTTP-first Context route leaked into MCP readiness: %+v", mapping)
		}
	}
}

// REQ-3774 G-1：node 参数与节点分段的入参契约。
func TestGetAgentRequirementContextHandlerNodeSections(t *testing.T) {
	t.Run("节点分段随 node 一起下发", func(t *testing.T) {
		var gotNode string
		var gotRequirementSections, gotNodeSections []string
		handler := getAgentRequirementContextHandler(nil, func(_ context.Context, requirementID, node string, sections, nodeSections []string) (*types.AgentRequirementContextResponse, error) {
			gotNode, gotRequirementSections, gotNodeSections = node, sections, nodeSections
			return &types.AgentRequirementContextResponse{
				Requirement: types.AgentRequirementSummary{ID: requirementID},
			}, nil
		})
		req := httptest.NewRequest(http.MethodGet,
			"/api/agent/requirements/req-1/context?node=design_2&include_sections=nodes%2Cnode_input%2Cnode_progress", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		if gotNode != "design_2" {
			t.Fatalf("node=%q", gotNode)
		}
		// 需求级与节点级分段必须被拆开，各走各的加载路径。
		if len(gotRequirementSections) != 1 || gotRequirementSections[0] != "nodes" {
			t.Fatalf("requirement sections=%v", gotRequirementSections)
		}
		if len(gotNodeSections) != 2 || gotNodeSections[0] != "node_input" || gotNodeSections[1] != "node_progress" {
			t.Fatalf("node sections=%v", gotNodeSections)
		}
	})

	t.Run("只点名节点分段却不给 node 是入参错误", func(t *testing.T) {
		handler := getAgentRequirementContextHandler(nil, func(context.Context, string, string, []string, []string) (*types.AgentRequirementContextResponse, error) {
			// 默默忽略会让调用方以为自己拿到了节点明细，必须在这里就拦下。
			t.Fatal("getter must not be called")
			return nil, nil
		})
		req := httptest.NewRequest(http.MethodGet,
			"/api/agent/requirements/req-1/context?include_sections=node_input", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("不认识的分段仍然被拒", func(t *testing.T) {
		handler := getAgentRequirementContextHandler(nil, func(context.Context, string, string, []string, []string) (*types.AgentRequirementContextResponse, error) {
			t.Fatal("getter must not be called")
			return nil, nil
		})
		req := httptest.NewRequest(http.MethodGet,
			"/api/agent/requirements/req-1/context?node=design_2&include_sections=node_bogus", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "req-1"})
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestSearchAgentRequirementsHandlerStatisticsContract(t *testing.T) {
	called := false
	handler := searchAgentRequirementsHandler(nil, func(ctx context.Context, req *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error) {
		called = true
		if !req.AllVisibleSpaces || !req.SummaryOnly || req.EnteredStages == nil || req.EnteredStages.From != "2026-10-23" || req.Filter == nil || req.Filter.Field != "info_review_complexity" || !reflect.DeepEqual(req.GroupBy, []string{"initiator_business", "entered_workflow_status"}) {
			t.Fatalf("lost statistics contract: %+v", req)
		}
		return &types.AgentRequirementListResponse{Total: 1, Requirements: []types.AgentRequirementListItem{}, Summary: &types.AgentListSummary{Total: 1, ByStatus: []types.AgentCountBucket{}, CountBasis: "distinct requirements", GroupBy: req.GroupBy, Groups: []types.AgentSummaryGroup{{Count: 1, Dimensions: map[string]types.AgentSummaryDimension{"entered_workflow_status": {Key: "completed", Label: "已完成"}}}}}}, nil
	})
	request := httptest.NewRequest(http.MethodPost, "/api/agent/requirements:search", strings.NewReader(`{"summary_only":true,"all_visible_spaces":true,"filter":{"field":"info_review_complexity","operator":"in","value":["L2","L3"]},"entered_stages":{"from":"2026-10-23","to":"2026-11-05","statuses":["completed"]},"group_by":["initiator_business","entered_workflow_status"]}`))
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	if !called || recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"count_basis":"distinct requirements"`) || !strings.Contains(recorder.Body.String(), `"requirements":[]`) {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
}
