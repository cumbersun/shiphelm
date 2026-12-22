package app

import (
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/observability"
)

func TestBugProgressReadinessMetricTracksEnabledLifecycle(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := config.DefaultConfig()
		cfg.Modules.Context.Enabled = true
		cfg.Modules.TaskEngine.Enabled = true
		cfg.Modules.BugProgress.Enabled = enabled
		metrics := observability.NewMetrics()
		a := &App{config: cfg, dependencies: Dependencies{Metrics: metrics}}
		for _, ready := range []bool{false, true, false} {
			a.setModulesReady(ready)
			w := httptest.NewRecorder()
			metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
			body, value := w.Body.String(), "0"
			if ready {
				value = "1"
			}
			for _, module := range []string{"context", "task-engine", "bug-progress"} {
				prefix := `codrive_data_platform_module_ready{module="` + module + `"}`
				if module == "bug-progress" && !enabled {
					if strings.Contains(body, prefix) {
						t.Fatal("disabled Bug runtime must not be advertised as ready")
					}
					continue
				}
				if !strings.Contains(body, prefix+" "+value+"\n") {
					t.Fatalf("module %s readiness missing for ready=%v: %s", module, ready, body)
				}
			}
		}
	}
}
