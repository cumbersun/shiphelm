package multica

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestMulticaLiveMissionOrigin creates a backlog Issue for a dedicated test
// Mission and retries with a different request ID to verify origin deduplication.
// It writes only to Multica, not the local binding table. Delete the logged
// Issue manually afterwards. MCP execution and Webhook delivery need separate
// end-to-end verification; sending their headers alone does not prove them.
func TestMulticaLiveMissionOrigin(t *testing.T) {
	if !strings.EqualFold(os.Getenv("MULTICA_LIVE_MISSION_TEST"), "true") {
		t.Skip("set MULTICA_LIVE_MISSION_TEST=true to verify real Mission creation and deduplication")
	}
	require := func(key string) string {
		t.Helper()
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			t.Fatalf("%s is required when MULTICA_LIVE_MISSION_TEST=true", key)
		}
		return value
	}
	baseURL := require("MULTICA_BASE_URL")
	token := require("MULTICA_API_TOKEN")
	mcpToken := require("MULTICA_CODRIVE_TOKEN")
	mcpEnv := require("MULTICA_CODRIVE_ENV")
	missionID := require("MULTICA_TEST_MISSION_ID")
	if _, err := uuid.Parse(missionID); err != nil {
		t.Fatal("MULTICA_TEST_MISSION_ID must be a dedicated test Mission UUID")
	}
	input := IssueRequest{
		WorkspaceID:   require("MULTICA_CREATE_WORKSPACE_ID"),
		WorkspaceSlug: require("MULTICA_CREATE_WORKSPACE_SLUG"),
		AssigneeID:    require("MULTICA_CREATE_AGENT_ID"),
		AssigneeType:  "agent",
		Status:        "backlog",
		OriginType:    "codrive",
		OriginID:      missionID,
		WorkItemID:    missionID, // Existing remote field; local ownership remains Mission.
		RequireOrigin: true,
		Title:         "[Codrive REQ-11304 verification] " + missionID,
		Description:   "Dedicated Mission origin/deduplication test. Mission ID: " + missionID + ". Delete this Issue manually after verification.",
	}
	client, err := NewClient(baseURL, 20*time.Second)
	if err != nil {
		t.Fatal("invalid MULTICA_BASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	create := func() Issue {
		t.Helper()
		issue, resp, err := client.CreateIssue(ctx, token, mcpToken, mcpEnv, uuid.NewString(), input)
		if err != nil {
			var remote *Error
			if errors.As(err, &remote) && remote.Code == "active_duplicate_issue" && remote.Issue != nil {
				issue = *remote.Issue
			} else {
				status := 0
				if resp != nil {
					status = resp.StatusCode
				}
				// Do not print raw responses or transport errors that may echo credentials.
				t.Fatalf("Mission create failed (HTTP %d); verify origin support, credentials and connectivity", status)
			}
		} else if resp == nil || resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			t.Fatal("Mission create did not return a successful HTTP response")
		}
		if issue.ID == "" || issue.Identifier == "" {
			t.Fatal("Mission create/duplicate response must contain issue.id and issue.identifier")
		}
		t.Logf("REMOTE ISSUE - inspect and delete manually: id=%s identifier=%s mission_id=%s", issue.ID, issue.Identifier, missionID)
		return issue
	}
	first := create()
	second := create()
	if first.ID != second.ID || first.Identifier != second.Identifier {
		t.Fatalf("same Mission with different request IDs created different Issues: first=%s/%s second=%s/%s; inspect both", first.ID, first.Identifier, second.ID, second.Identifier)
	}
}
