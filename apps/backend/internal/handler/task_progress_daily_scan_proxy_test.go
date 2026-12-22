package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestTaskProgressDailyScanProxyForwardsConfiguredServiceIdentityAndResponse(t *testing.T) {
	const responseBody = `{"accepted":true,"outcome":"scan_started"}`
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/v1/task-progress/daily-scan" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if token := r.Header.Get("X-Service-Token"); token != "data-platform-secret" {
			t.Fatalf("X-Service-Token = %q", token)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) != 0 {
			t.Fatalf("body = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(responseBody))
	}))
	defer dataServer.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{TaskProgress: config.TaskProgressConf{
		DataPlatformBaseURL:            dataServer.URL,
		DailyScanTriggerTimeoutSeconds: 2,
		ServiceToken:                   "data-platform-secret",
	}}}
	request := httptest.NewRequest(http.MethodPost, "/internal/v1/task-progress/daily-scan", nil)
	response := httptest.NewRecorder()

	PostTaskProgressDailyScanProxyHandler(svcCtx)(response, request)

	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Body.String() != responseBody {
		t.Fatalf("body = %q", response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("Content-Type = %q", contentType)
	}
}

func TestTaskProgressDailyScanProxyPreservesDataPlatformOutcome(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantMarker string
	}{
		{name: "scan in progress", status: http.StatusConflict, body: `{"code":"scan_in_progress","message":"daily scan is running"}`, wantMarker: `"code":"scan_in_progress"`},
		{name: "trigger failed", status: http.StatusServiceUnavailable, body: `{"code":"daily_scan_trigger_failed","message":"retry later"}`, wantMarker: `"code":"daily_scan_trigger_failed"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer dataServer.Close()
			svcCtx := &svc.ServiceContext{Config: config.Config{TaskProgress: config.TaskProgressConf{
				DataPlatformBaseURL: dataServer.URL,
				ServiceToken:        "data-platform-secret",
			}}}
			response := httptest.NewRecorder()

			PostTaskProgressDailyScanProxyHandler(svcCtx)(response, httptest.NewRequest(http.MethodPost, "/internal/v1/task-progress/daily-scan", nil))

			if response.Code != test.status || !strings.Contains(response.Body.String(), test.wantMarker) {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestTaskProgressDailyScanProxyRejectsMissingDestination(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{TaskProgress: config.TaskProgressConf{ServiceToken: "data-platform-secret"}}}
	response := httptest.NewRecorder()

	PostTaskProgressDailyScanProxyHandler(svcCtx)(response, httptest.NewRequest(http.MethodPost, "/internal/v1/task-progress/daily-scan", nil))

	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "daily scan proxy is not configured") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestTaskProgressDailyScanProxyMapsNetworkFailureToBadGateway(t *testing.T) {
	dataServer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	baseURL := dataServer.URL
	dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{TaskProgress: config.TaskProgressConf{
		DataPlatformBaseURL:            baseURL,
		DailyScanTriggerTimeoutSeconds: 1,
		ServiceToken:                   "data-platform-secret",
	}}}
	response := httptest.NewRecorder()

	PostTaskProgressDailyScanProxyHandler(svcCtx)(response, httptest.NewRequest(http.MethodPost, "/internal/v1/task-progress/daily-scan", nil))

	if response.Code != http.StatusBadGateway || !strings.Contains(response.Body.String(), "Data Platform TaskEngine daily scan is unavailable") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), baseURL) {
		t.Fatalf("response leaks upstream address: %s", response.Body.String())
	}
}

func TestTaskProgressDailyScanInternalRoute(t *testing.T) {
	routes := taskProgressDailyScanRoutes(nil)
	if len(routes) != 1 || routes[0].Method+" "+routes[0].Path != "POST /task-progress/daily-scan" {
		t.Fatalf("routes = %+v", routes)
	}
}
