package app

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
)

type bugBackendTransport func(*http.Request) (*http.Response, error)

func (f bugBackendTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBugBackendUsesTaskEngineConnection(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Modules.TaskEngine.Backend = config.TaskEngineBackendConfig{
		BaseURL: "https://shared-backend.invalid", Timeout: "3s",
		Headers: map[string]string{"X-Service-Token": "shared-test-token"},
	}
	client, err := newBugProgressBackendClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	called := false
	http.DefaultTransport = bugBackendTransport(func(r *http.Request) (*http.Response, error) {
		called = true
		if r.URL.String() != "https://shared-backend.invalid/internal/v1/task-progress/bugs/bug/context" || r.Header.Get("X-Service-Token") != "shared-test-token" {
			t.Fatal("Bug request did not use the shared Backend URL and authorization")
		}
		deadline, ok := r.Context().Deadline()
		if remaining := time.Until(deadline); !ok || remaining <= 0 || remaining > 3*time.Second {
			t.Fatal("Bug request did not use the shared timeout")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"bugId":"bug","assigneeUserIds":[]}`))}, nil
	})
	result, err := client.GetBugContext(t.Context(), "bug", nil)
	if err != nil || !called || result.BugID != "bug" {
		t.Fatalf("Bug context request failed: %v", err)
	}
}
