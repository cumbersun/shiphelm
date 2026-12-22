package multica

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMulticaLiveQueries verifies the real Mutica query APIs without starting
// Codrive, writing Codrive data, or creating a remote Issue.
// Required inputs are only MULTICA_BASE_URL and MULTICA_API_TOKEN.
func TestMulticaLiveQueries(t *testing.T) {
	if !strings.EqualFold(os.Getenv("MULTICA_LIVE_QUERY_TEST"), "true") {
		t.Skip("set MULTICA_LIVE_QUERY_TEST=true to query the real Mutica service")
	}
	baseURL := strings.TrimSpace(os.Getenv("MULTICA_BASE_URL"))
	if baseURL == "" {
		t.Fatal("MULTICA_BASE_URL is required when MULTICA_LIVE_QUERY_TEST=true")
	}
	token := strings.TrimSpace(os.Getenv("MULTICA_API_TOKEN"))
	if token == "" {
		t.Fatal("MULTICA_API_TOKEN is required when MULTICA_LIVE_QUERY_TEST=true")
	}

	client, err := NewClient(baseURL, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	workspaces, err := client.Workspaces(ctx, token)
	if err != nil {
		t.Fatalf("query workspaces failed: %v", err)
	}
	if len(workspaces) == 0 {
		t.Fatal("Mutica returned no accessible workspaces")
	}

	for _, workspace := range workspaces {
		projects, err := client.Projects(ctx, token, workspace.ID)
		if err != nil {
			t.Fatalf("query projects for workspace %s failed: %v", workspace.ID, err)
		}
		agents, err := client.Agents(ctx, token, workspace.ID)
		if err != nil {
			t.Fatalf("query agents for workspace %s failed: %v", workspace.ID, err)
		}
		t.Logf("workspace=%s (%s), projects=%d, agents=%d", workspace.Name, workspace.ID, len(projects), len(agents))
	}
}
