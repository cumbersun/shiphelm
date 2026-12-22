/**
 * @file internal/handler/agent_mcp_optional_paths_test.go
 * @module handler
 * @description Verify shared MCP path parameters through native routes and handlers.
 * @owner Jory
 */
package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zerorouter "github.com/zeromicro/go-zero/rest/router"
)

type agentPathBodyProbe struct {
	io.Reader
	read bool
}

func (p *agentPathBodyProbe) Read(b []byte) (int, error) {
	p.read = true
	return p.Reader.Read(b)
}

// Exercise real handlers and router parameters: shared path structs must not
// require parameters belonging only to another operation on the same resource.
func TestAgentSharedPathsReachBodyDecoder(t *testing.T) {
	router := zerorouter.NewRouter()
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if err := router.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/agent/missions/owner/artifacts"},
		{"POST", "/api/agent/work-items/owner/artifacts/links"},
		{"POST", "/api/agent/bugs/owner/documents/links"},
		{"PATCH", "/api/agent/missions/owner/artifacts/artifact"},
		{"POST", "/api/agent/feedbacks"},
		{"PATCH", "/api/agent/feedbacks/feedback/draft"},
		{"POST", "/api/agent/feedbacks/feedback/actions"},
		{"POST", "/api/agent/feedbacks/feedback/links"},
		{"DELETE", "/api/agent/feedbacks/feedback/links/link"},
		{"POST", "/api/agent/iterations"},
		{"POST", "/api/agent/iteration-calendars:batch"},
		{"PATCH", "/api/agent/iterations/iteration"},
		{"POST", "/api/agent/topic/rooms/room/topics"},
		{"PATCH", "/api/agent/topic/topics/topic"},
		{"POST", "/api/agent/topic/topics/topic/documents"},
		{"PATCH", "/api/agent/topic/documents/document"},
		{"POST", "/api/agent/topic/topics/topic/discussions"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			probe := &agentPathBodyProbe{Reader: strings.NewReader("{")}
			r := httptest.NewRequest(tc.method, tc.path, probe)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if !probe.read {
				t.Fatalf("valid route failed before body decoding: HTTP%d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestAgentTopicSharedReadPathsReachServiceReadiness(t *testing.T) {
	router := zerorouter.NewRouter()
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if err := router.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		"/api/agent/topic/rooms", "/api/agent/topic/rooms/room/topics",
		"/api/agent/topic/topics/topic/messages", "/api/agent/topic/topics/topic/documents",
		"/api/agent/topic/topics/topic/artifacts", "/api/agent/topic/topics/topic",
		"/api/agent/topic/documents/document", "/api/agent/topic/artifacts/artifact",
	} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "path-test-user"))
			router.ServeHTTP(w, r)
			if !strings.Contains(w.Body.String(), "topic module not ready") {
				t.Fatalf("expected service readiness after path parsing, got HTTP%d %s", w.Code, w.Body.String())
			}
		})
	}
}
