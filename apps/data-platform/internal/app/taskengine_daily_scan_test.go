package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
)

type dailyScanTriggerStub struct {
	calls    int
	accepted bool
	err      error
}

func (s *dailyScanTriggerStub) TriggerDailyScan(context.Context) (bool, error) {
	s.calls++
	return s.accepted, s.err
}

func TestManualDailyScanHTTPContract(t *testing.T) {
	for _, tc := range []struct {
		name, method, token string
		enabled, accepted   bool
		err                 error
		status, calls       int
		body                string
	}{
		{"success", "POST", "secret", true, true, nil, 202, 1, `"outcome":"scan_started"`},
		{"busy", "POST", "secret", true, false, nil, 409, 1, `"code":"scan_in_progress"`},
		{"failure", "POST", "secret", true, true, errors.New("private redis details"), 503, 1, `"code":"daily_scan_trigger_failed"`},
		{"unauthorized", "POST", "wrong", true, true, nil, 401, 0, `"code":"unauthorized"`},
		{"missing token", "POST", "", true, true, nil, 401, 0, `"code":"unauthorized"`},
		{"method", "GET", "secret", true, true, nil, 405, 0, `"code":"method_not_allowed"`},
		{"disabled", "POST", "secret", false, true, nil, 404, 0, "404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Modules.TaskEngine.Enabled = tc.enabled
			cfg.Modules.TaskEngine.Backend.Headers = map[string]string{"x-service-token": "secret"}
			stub := &dailyScanTriggerStub{accepted: tc.accepted, err: tc.err}
			mux := http.NewServeMux()
			if err := registerTaskEngineDailyScanHandler(mux, cfg, stub); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, "/internal/v1/task-progress/daily-scan", nil)
			req.Header.Set("X-Service-Token", tc.token)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.body) || stub.calls != tc.calls {
				t.Fatalf("status=%d body=%s calls=%d", response.Code, response.Body.String(), stub.calls)
			}
			if strings.Contains(response.Body.String(), "private redis") {
				t.Fatal("dependency details leaked")
			}
		})
	}
}

func TestManualDailyScanRequiresConfiguredToken(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Modules.TaskEngine.Enabled = true
	cfg.Modules.TaskEngine.Backend.Headers = nil
	if err := registerTaskEngineDailyScanHandler(http.NewServeMux(), cfg, &dailyScanTriggerStub{}); err == nil {
		t.Fatal("empty service token must not expose the endpoint")
	}
}
