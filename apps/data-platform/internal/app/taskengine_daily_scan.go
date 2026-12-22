package app

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/data-platform/internal/config"
)

type manualDailyScanTrigger interface {
	TriggerDailyScan(context.Context) (bool, error)
}

// registerTaskEngineDailyScanHandler only accepts an asynchronous scan request.
// The TaskEngine module owns the worker, Redis lock, renewal and execution
// timeout; no work-item pagination runs on the HTTP request goroutine.
func registerTaskEngineDailyScanHandler(mux *http.ServeMux, cfg config.Config, trigger manualDailyScanTrigger) error {
	if !cfg.Modules.TaskEngine.Enabled {
		return nil
	}
	if mux == nil || trigger == nil {
		return fmt.Errorf("manual daily scan trigger and HTTP mux are required")
	}
	var token string
	for key, value := range cfg.Modules.TaskEngine.Backend.Headers {
		if strings.EqualFold(key, "X-Service-Token") {
			token = strings.TrimSpace(value)
		}
	}
	if token == "" {
		return fmt.Errorf("TaskEngine X-Service-Token is required for manual daily scanning")
	}
	mux.HandleFunc("/internal/v1/task-progress/daily-scan", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Service-Token")), []byte(token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized", "a valid service token is required")
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed", "only POST is supported")
			return
		}
		accepted, err := trigger.TriggerDailyScan(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, "daily_scan_trigger_failed", "daily scan worker could not be started")
			return
		}
		if !accepted {
			writeJSONError(w, http.StatusConflict, "scan_in_progress", "daily scan is running or its lease has not expired")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "outcome": "scan_started"})
	})
	return nil
}
