package multica

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	testWorkspaceID = "386411a8-214d-4217-b3e6-cc2a68e1b1a0"
	testProjectID   = "5f00532e-0526-4fa2-aace-605d86b04787"
	testAgentID     = "3c060fda-9a15-4ee5-b7d0-60b2aa4c2674"
	testWorkItemID  = "a877fb40-6bbb-6256-74d1-6bc0cfc0b7ff"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestCreateIssueSendsSeparateCredentialsAndFixedStatusPayload(t *testing.T) {
	client, err := NewClient("https://mutica.test", 0)
	if err != nil {
		t.Fatal(err)
	}
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/issues" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer mutica-token" {
			t.Errorf("authorization=%q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Multica-Codrive-Token") != "codrive-token" {
			t.Errorf("codrive=%q", r.Header.Get("X-Multica-Codrive-Token"))
		}
		if r.Header.Get("X-Multica-Codrive-ENV") != "https://codrive.test/agent-mcp/mcp" {
			t.Errorf("codrive env=%q", r.Header.Get("X-Multica-Codrive-ENV"))
		}
		if _, exists := r.Header["X-Multica-Codrive-Mcp"]; exists {
			t.Errorf("deprecated X-Multica-Codrive-MCP header must not be sent")
		}
		if r.Header.Get("X-Request-ID") != "request-1" {
			t.Errorf("request id=%q", r.Header.Get("X-Request-ID"))
		}
		if r.Header.Get("X-Workspace-ID") != "workspace-1" || r.Header.Get("X-Workspace-Slug") != "workspace-slug" {
			t.Errorf("workspace headers: id=%q slug=%q", r.Header.Get("X-Workspace-ID"), r.Header.Get("X-Workspace-Slug"))
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"title":"title","description":"description","status":"backlog","assignee_type":"agent","assignee_id":"agent-1","project_id":null,"work_item_id":"work-item-1","origin_type":"codrive","origin_id":"work-item-1"}` {
			t.Errorf("body=%s", body)
		}
		return response(http.StatusOK, `{"id":"issue-1","identifier":"MUT-1"}`), nil
	})
	issue, _, err := client.CreateIssue(context.Background(), "mutica-token", "codrive-token", "https://codrive.test/agent-mcp/mcp", "request-1", IssueRequest{WorkspaceID: "workspace-1", WorkspaceSlug: "workspace-slug", Title: "title", Description: "description", Status: "backlog", AssigneeType: "agent", AssigneeID: "agent-1", WorkItemID: "work-item-1", OriginType: "codrive", OriginID: "work-item-1"})
	if err != nil {
		t.Fatal(err)
	}
	if issue.ID != "issue-1" || issue.Identifier != "MUT-1" {
		t.Fatalf("issue=%+v", issue)
	}
}

func TestCreateIssueUsesSelectedWorkspaceContext(t *testing.T) {
	client, err := NewClient("https://mutica.test", 0)
	if err != nil {
		t.Fatal(err)
	}
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/issues" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer mutica-token" {
			t.Errorf("authorization=%q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Multica-Codrive-Token") != "codrive-token" {
			t.Errorf("codrive=%q", r.Header.Get("X-Multica-Codrive-Token"))
		}
		if r.Header.Get("X-Workspace-ID") != testWorkspaceID || r.Header.Get("X-Workspace-Slug") != "alleny" {
			t.Fatalf("workspace headers: id=%q slug=%q", r.Header.Get("X-Workspace-ID"), r.Header.Get("X-Workspace-Slug"))
		}
		var payload struct {
			ProjectID  string `json:"project_id"`
			AssigneeID string `json:"assignee_id"`
			WorkItemID string `json:"work_item_id"`
			OriginType string `json:"origin_type"`
			OriginID   string `json:"origin_id"`
			Status     string `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload.ProjectID != testProjectID || payload.AssigneeID != testAgentID {
			t.Fatalf("selected context lost: %+v", payload)
		}
		if payload.WorkItemID != testWorkItemID || payload.OriginType != "codrive" || payload.OriginID != testWorkItemID {
			t.Fatalf("origin=%s/%s", payload.OriginType, payload.OriginID)
		}
		if payload.Status != "backlog" {
			t.Fatalf("status=%s", payload.Status)
		}
		return response(http.StatusCreated, `{"id":"issue-real-context","identifier":"MUT-1490"}`), nil
	})

	issue, _, err := client.CreateIssue(context.Background(), "mutica-token", "codrive-token", "https://codrive.test/agent-mcp/mcp", "request-real-context", IssueRequest{
		WorkspaceID:   testWorkspaceID,
		WorkspaceSlug: "alleny",
		Title:         "Codrive requirement test",
		Description:   "work item context",
		Status:        "backlog",
		AssigneeType:  "agent",
		AssigneeID:    testAgentID,
		ProjectID:     stringPtr(testProjectID),
		WorkItemID:    testWorkItemID,
		OriginType:    "codrive",
		OriginID:      testWorkItemID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if issue.ID != "issue-real-context" || issue.Identifier != "MUT-1490" {
		t.Fatalf("issue=%+v", issue)
	}
}

func TestCreateIssueFallsBackWhenMuticaDoesNotSupportCodriveOrigin(t *testing.T) {
	client, err := NewClient("https://mutica.test", 0)
	if err != nil {
		t.Fatal(err)
	}
	attempt := 0
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		attempt++
		if r.Header.Get("X-Multica-Codrive-ENV") != "https://codrive.test/agent-mcp/mcp" {
			t.Fatalf("attempt %d codrive env=%q", attempt, r.Header.Get("X-Multica-Codrive-ENV"))
		}
		if _, exists := r.Header["X-Multica-Codrive-Mcp"]; exists {
			t.Fatalf("attempt %d sent deprecated X-Multica-Codrive-MCP header", attempt)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if attempt == 1 {
			if payload["work_item_id"] == "" || payload["origin_type"] != "codrive" || payload["origin_id"] == "" {
				t.Fatalf("first request lost origin: %+v", payload)
			}
			return response(http.StatusBadRequest, `{"error":"unsupported origin_type"}`), nil
		}
		if _, ok := payload["origin_type"]; ok {
			t.Fatalf("fallback request still contains origin_type: %+v", payload)
		}
		if _, ok := payload["origin_id"]; ok {
			t.Fatalf("fallback request still contains origin_id: %+v", payload)
		}
		if _, ok := payload["work_item_id"]; ok {
			t.Fatalf("fallback request still contains work_item_id: %+v", payload)
		}
		return response(http.StatusCreated, `{"id":"issue-fallback","identifier":"ALL-7"}`), nil
	})

	issue, _, err := client.CreateIssue(context.Background(), "mutica-token", "codrive-token", "https://codrive.test/agent-mcp/mcp", "request-fallback", IssueRequest{
		WorkspaceID: "workspace-1", WorkspaceSlug: "workspace-slug", Title: "title", Status: "backlog",
		AssigneeType: "agent", AssigneeID: "agent-1", WorkItemID: "work-item-1", OriginType: "codrive", OriginID: "work-item-1",
	})
	if err != nil || attempt != 2 || issue.ID != "issue-fallback" {
		t.Fatalf("issue=%+v err=%v attempts=%d", issue, err, attempt)
	}
}

func stringPtr(value string) *string { return &value }

func TestClientPreservesBadRequestMessage(t *testing.T) {
	client, _ := NewClient("https://mutica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, `{"code":"WORKSPACE_REQUIRED","message":"workspace_id is required"}`), nil
	})
	_, err := client.Workspaces(context.Background(), "token")
	remote, ok := err.(*Error)
	if !ok || remote.Status != http.StatusBadRequest || remote.Code != "WORKSPACE_REQUIRED" || remote.Message != "workspace_id is required" {
		t.Fatalf("err=%T %+v", err, err)
	}
}

func TestCreateIssuePreservesActiveDuplicateIssue(t *testing.T) {
	client, _ := NewClient("https://mutica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusConflict, `{"code":"active_duplicate_issue","error":"duplicate","issue":{"id":"issue-11","identifier":"ALL-11"}}`), nil
	})

	_, _, err := client.CreateIssue(context.Background(), "mutica-token", "codrive-token", "https://codrive.test/agent-mcp/mcp", "request-duplicate", IssueRequest{
		WorkspaceID: "workspace-1", Title: "title", Status: "backlog",
	})
	remote, ok := err.(*Error)
	if !ok || remote.Code != "active_duplicate_issue" || remote.Issue == nil {
		t.Fatalf("err=%T %+v", err, err)
	}
	if remote.Issue.ID != "issue-11" || remote.Issue.Identifier != "ALL-11" {
		t.Fatalf("duplicate issue=%+v", remote.Issue)
	}
}

func TestClientFallsBackToRawBadRequestBody(t *testing.T) {
	client, _ := NewClient("https://mutica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, `{"error":"workspace or agent is invalid"}`), nil
	})
	_, err := client.Workspaces(context.Background(), "token")
	remote, ok := err.(*Error)
	if !ok || remote.Message != "workspace or agent is invalid" {
		t.Fatalf("err=%T %+v", err, err)
	}
}

func TestClientClassifiesUnauthorized(t *testing.T) {
	client, _ := NewClient("https://mutica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusUnauthorized, `{"code":"TOKEN_INVALID"}`), nil
	})
	_, err := client.Workspaces(context.Background(), "bad")
	remote, ok := err.(*Error)
	if !ok || remote.Status != http.StatusUnauthorized || remote.Code != "TOKEN_INVALID" {
		t.Fatalf("err=%T %+v", err, err)
	}
}

func TestAgentsUsesLiteEndpoint(t *testing.T) {
	client, err := NewClient("https://mutica.test", 0)
	if err != nil {
		t.Fatal(err)
	}
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/agents/lite" {
			t.Errorf("request=%s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("workspace_id") != testWorkspaceID {
			t.Errorf("workspace_id=%q", r.URL.Query().Get("workspace_id"))
		}
		if r.Header.Get("Authorization") != "Bearer multica-token" {
			t.Error("missing Multica authorization")
		}
		return response(http.StatusOK, `[{"id":"agent-1","name":"QA Agent","runtime_available":true}]`), nil
	})
	agents, err := client.Agents(context.Background(), "multica-token", testWorkspaceID)
	if err != nil || len(agents) != 1 || agents[0].ID != "agent-1" || agents[0].Name != "QA Agent" || !agents[0].RuntimeAvailable {
		t.Fatalf("agents=%+v err=%v", agents, err)
	}
}

func TestProjectsAcceptsMuticaEnvelopeAndMapsTitleToName(t *testing.T) {
	client, _ := NewClient("https://mutica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusOK, `{"projects":[{"id":"project-1","title":"QA Project"}],"total":1}`), nil
	})
	projects, err := client.Projects(context.Background(), "token", "workspace-1")
	if err != nil || len(projects) != 1 || projects[0].Name != "QA Project" {
		t.Fatalf("projects=%+v err=%v", projects, err)
	}
}

func TestRemotePublicMessage(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"message":"runtime unavailable","error":"ignored"}`, "runtime unavailable"},
		{`{"error":"agent offline"}`, "agent offline"},
		{`{"detail":"invalid api-secret and mcp-secret"}`, "invalid [redacted] and [redacted]"},
		{`<html>api-secret</html>`, ""},
		{`{"message":"agent unavailable\n    at secret/runtime.go:42"}`, "agent unavailable"},
		{`{"message":"<html>internal proxy response</html>"}`, ""},
		{`{"detail":{"token":"api-secret"}}`, ""},
	} {
		t.Run(tc.body, func(t *testing.T) {
			client, _ := NewClient("https://multica.test", 0)
			client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return response(502, tc.body), nil })
			_, _, err := client.CreateIssue(context.Background(), "api-secret", "mcp-secret", "", "", IssueRequest{})
			remote, ok := err.(*Error)
			if !ok || remote.PublicMessage != tc.want {
				t.Fatalf("error=%+v", err)
			}
		})
	}
}

func TestMissionOriginMustNotFallBackToAnonymousIssue(t *testing.T) {
	for _, message := range []string{"unsupported origin_type", "work_item_id is required for Codrive issue creation"} {
		t.Run(message, func(t *testing.T) {
			client, _ := NewClient("https://multica.test", 0)
			calls := 0
			client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				body, _ := json.Marshal(map[string]string{"message": message})
				return response(http.StatusBadRequest, string(body)), nil
			})
			_, _, err := client.CreateIssue(context.Background(), "token", "mcp", "", "request", IssueRequest{WorkItemID: "mission-id", OriginType: "codrive", OriginID: "mission-id", RequireOrigin: true})
			remote, ok := err.(*Error)
			if !ok || calls != 1 || remote.PublicMessage != message {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestMissionUsesExistingCreateWireContract(t *testing.T) {
	client, _ := NewClient("https://multica.test", 0)
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/issues" || r.Header.Get("X-Workspace-ID") != "ws" || r.Header.Get("X-Workspace-Slug") != "quality" || r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("X-Multica-Codrive-Token") != "mcp" || r.Header.Get("X-Multica-Codrive-ENV") != "https://codrive.test/agent-mcp/mcp" || r.Header.Get("X-Request-ID") != "request" {
			t.Fatal("legacy create endpoint or headers changed")
		}
		body, _ := io.ReadAll(r.Body)
		// Exact legacy field set: no mission_id, target_type or internal policy flag.
		if string(body) != `{"title":"Mission","description":"mission context","status":"backlog","assignee_type":"agent","assignee_id":"agent","project_id":null,"work_item_id":"mission-id","origin_type":"codrive","origin_id":"mission-id"}` {
			t.Fatalf("wire request=%s", body)
		}
		return response(http.StatusCreated, `{"id":"remote","identifier":"MUL-1"}`), nil
	})
	issue, _, err := client.CreateIssue(context.Background(), "token", "mcp", "https://codrive.test/agent-mcp/mcp", "request", IssueRequest{
		WorkspaceID: "ws", WorkspaceSlug: "quality", Title: "Mission", Description: "mission context", Status: "backlog", AssigneeType: "agent", AssigneeID: "agent",
		WorkItemID: "mission-id", OriginType: "codrive", OriginID: "mission-id", RequireOrigin: true,
	})
	if err != nil || issue.ID != "remote" {
		t.Fatalf("issue=%+v err=%v", issue, err)
	}
}
