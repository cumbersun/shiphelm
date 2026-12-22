package multica

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestMulticaLiveCreateIssue creates one real Mutica Issue through the client
// only. It does not start Codrive and does not write a local binding row.
// The created Issue must be deleted manually after verification.
//
// Required environment variables:
//   - MULTICA_BASE_URL
//   - MULTICA_API_TOKEN
//
// Optional overrides use the workspace/project/agent values from the existing
// REQ-1490 local verification data by default:
//   - MULTICA_CREATE_WORKSPACE_ID
//   - MULTICA_CREATE_WORKSPACE_SLUG
//   - MULTICA_CREATE_PROJECT_ID (empty disables project_id)
//   - MULTICA_CREATE_AGENT_ID
//   - MULTICA_LIVE_CREATE_WITH_ORIGIN=true (optional; sends codrive origin and
//     requires a Mutica deployment that supports origin_type=codrive)
func TestMulticaLiveCreateIssue(t *testing.T) {
	if !strings.EqualFold(os.Getenv("MULTICA_LIVE_CREATE_TEST"), "true") {
		t.Skip("set MULTICA_LIVE_CREATE_TEST=true to create one real Mutica Issue")
	}

	baseURL := requiredEnv(t, "MULTICA_BASE_URL")
	token := requiredEnv(t, "MULTICA_API_TOKEN")
	workspaceID := envOrDefault("MULTICA_CREATE_WORKSPACE_ID", testWorkspaceID)
	workspaceSlug := envOrDefault("MULTICA_CREATE_WORKSPACE_SLUG", "alleny")
	agentID := envOrDefault("MULTICA_CREATE_AGENT_ID", testAgentID)
	projectID := envOrDefault("MULTICA_CREATE_PROJECT_ID", testProjectID)

	client, err := NewClient(baseURL, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	originID := uuid.NewString()
	input := IssueRequest{
		WorkspaceID:   workspaceID,
		WorkspaceSlug: workspaceSlug,
		Title:         fmt.Sprintf("[Codrive live client test] %s", originID),
		Description:   "Temporary live verification created by the Codrive Mutica client test; delete this Issue after verification.",
		Status:        "backlog",
		AssigneeType:  "agent",
		AssigneeID:    agentID,
	}
	if strings.EqualFold(os.Getenv("MULTICA_LIVE_CREATE_WITH_ORIGIN"), "true") {
		input.OriginType = "codrive"
		input.OriginID = originID
	}
	if projectID != "" {
		input.ProjectID = &projectID
	}

	issue, resp, err := client.CreateIssue(
		context.Background(),
		token,
		strings.TrimSpace(os.Getenv("MULTICA_CODRIVE_TOKEN")),
		strings.TrimSpace(os.Getenv("MULTICA_CODRIVE_ENV")),
		"live-client-test-"+originID,
		input,
	)
	if err != nil {
		if resp != nil {
			t.Fatalf("live Mutica issue create failed: status=%d err=%v input=%+v", resp.StatusCode, err, input)
		}
		t.Fatalf("live Mutica issue create failed: err=%v input=%+v", err, input)
	}
	if issue.ID == "" {
		t.Fatalf("Mutica returned an empty issue ID: %+v", issue)
	}

	t.Logf("LIVE ISSUE CREATED - delete manually: id=%s identifier=%s url=%s origin_type=%s origin_id=%s workspace_id=%s workspace_slug=%s project_id=%s agent_id=%s", issue.ID, issue.Identifier, issue.URL, input.OriginType, input.OriginID, workspaceID, workspaceSlug, projectID, agentID)
}

func requiredEnv(t *testing.T, key string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		t.Fatalf("%s is required when MULTICA_LIVE_CREATE_TEST=true", key)
	}
	return value
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
