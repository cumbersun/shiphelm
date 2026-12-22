package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func TestContextBackfillRouteMiddlewareKeepsAuthAndAuditWithoutBusinessPermission(t *testing.T) {
	order := make([]string, 0, 4)
	marker := func(name string) rest.Middleware {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next(w, r)
			}
		}
	}
	wrapped := composeContextBackfillRouteMiddlewares(marker("auth"), marker("audit"), marker("request"))(func(http.ResponseWriter, *http.Request) {
		order = append(order, "handler")
	})

	wrapped(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/admin/context/backfill-jobs", nil))

	if got := strings.Join(order, ","); got != "auth,audit,request,handler" {
		t.Fatalf("middleware order=%q", got)
	}
}

func TestResolveContextBackfillConnectionUsesPREDefaults(t *testing.T) {
	if err := os.Unsetenv(contextBackfillTokenEnv); err != nil {
		t.Fatal(err)
	}

	baseURL, gotToken := resolveContextBackfillConnection(config.ContextBackfillConf{})
	if baseURL != defaultContextBackfillBaseURL {
		t.Fatalf("baseURL=%q want=%q", baseURL, defaultContextBackfillBaseURL)
	}
	if gotToken != defaultContextBackfillToken {
		t.Fatalf("token=%q want fixed PRE token", gotToken)
	}
}

func TestResolveContextBackfillConnectionPrefersEnvironmentToken(t *testing.T) {
	t.Setenv(contextBackfillTokenEnv, "environment-token")
	_, token := resolveContextBackfillConnection(config.ContextBackfillConf{})
	if token != "environment-token" {
		t.Fatalf("token=%q", token)
	}
}

func TestResolveContextBackfillConnectionAllowsExplicitOverride(t *testing.T) {
	t.Setenv(contextBackfillTokenEnv, "environment-token")
	baseURL, token := resolveContextBackfillConnection(config.ContextBackfillConf{
		BaseURL: "http://127.0.0.1:18080",
		Token:   "configured-token",
	})
	if baseURL != "http://127.0.0.1:18080" || token != "configured-token" {
		t.Fatalf("baseURL=%q token=%q", baseURL, token)
	}
}

func TestContextBackfillHandlersCreateAndReadJob(t *testing.T) {
	const jobID = "bf_0123456789abcdef0123456789abcdef"
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer data-secret" {
			t.Fatalf("authorization=%q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost:
			if r.Header.Get("X-Requested-By") != "user-1" || r.Header.Get("Idempotency-Key") != "dry-run-1" {
				t.Fatalf("headers=%v", r.Header)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"` + jobID + `","status":"queued"}`))
		case r.URL.Path == "/internal/admin/data/backfill-jobs":
			if r.URL.Query().Get("limit") != "10" {
				t.Fatalf("limit=%q", r.URL.Query().Get("limit"))
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"` + jobID + `","status":"running","progress":{"processed":5}}]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"` + jobID + `","status":"succeeded"}`))
		}
	}))
	defer dataServer.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}

	createRequest := httptest.NewRequest(http.MethodPost, "/api/admin/context/backfill-jobs", strings.NewReader(`{
		"type":"mongo-context-search",
		"options":{"collection":"all","dry_run":true}
	}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.Header.Set("Idempotency-Key", "dry-run-1")
	createRequest = withBackfillAdmin(createRequest, "user-1", false)
	createResponse := httptest.NewRecorder()
	CreateContextBackfillJobHandler(svcCtx)(createResponse, createRequest)
	if createResponse.Code != http.StatusAccepted {
		t.Fatalf("create status=%d body=%s", createResponse.Code, createResponse.Body.String())
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil || created.Data.ID != jobID {
		t.Fatalf("created=%+v err=%v body=%s", created, err, createResponse.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/admin/context/backfill-jobs/"+jobID, nil)
	getRequest.SetPathValue("id", jobID)
	getRequest = withBackfillAdmin(getRequest, "user-1", false)
	getResponse := httptest.NewRecorder()
	GetContextBackfillJobHandler(svcCtx)(getResponse, getRequest)
	if getResponse.Code != http.StatusOK || !strings.Contains(getResponse.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("get status=%d body=%s", getResponse.Code, getResponse.Body.String())
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/admin/context/backfill-jobs?limit=10", nil)
	listRequest = withBackfillAdmin(listRequest, "user-1", false)
	listResponse := httptest.NewRecorder()
	ListContextBackfillJobsHandler(svcCtx)(listResponse, listRequest)
	if listResponse.Code != http.StatusOK || !strings.Contains(listResponse.Body.String(), `"processed":5`) {
		t.Fatalf("list status=%d body=%s", listResponse.Code, listResponse.Body.String())
	}
}

func TestListContextBackfillJobsHandlerRejectsInvalidLimitBeforeCallingData(t *testing.T) {
	called := false
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodGet, "/api/admin/context/backfill-jobs?limit=101", nil)
	request = withBackfillAdmin(request, "admin-1", true)
	response := httptest.NewRecorder()

	ListContextBackfillJobsHandler(svcCtx)(response, request)

	if response.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestListContextFileFailuresHandlerForwardsDiagnosticsQuery(t *testing.T) {
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/admin/data/context/file-failures" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if strings.Join(query["status"], ",") != "FAILED,UNSUPPORTED" ||
			query.Get("source_type") != "task_artifact" || query.Get("source_id") != "artifact-1" ||
			query.Get("limit") != "200" || query.Get("offset") != "5" {
			t.Fatalf("query=%v", query)
		}
		_, _ = w.Write([]byte(`{
			"items":[{"namespace_id":"default","source_type":"task_artifact","source_id":"artifact-1","status":"FAILED","error_code":"FILE_PARSE_FAILED","parser_version":6,"normalizer_version":2,"tokenizer_version":2,"chunk_count":3,"active_chunk_count":0,"chunk_count_matches":false,"line_count":0,"updated_at":"2026-08-31T10:30:00Z"}],
			"limit":200,"offset":5,"total":118,"has_more":false
		}`))
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodGet,
		"/api/admin/context/file-failures?status=FAILED&status=UNSUPPORTED&source_type=task_artifact&source_id=artifact-1&limit=200&offset=5", nil)
	request = withBackfillAdmin(request, "admin-1", true)
	response := httptest.NewRecorder()

	ListContextFileFailuresHandler(svcCtx)(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"total":118`) ||
		!strings.Contains(response.Body.String(), `"error_code":"FILE_PARSE_FAILED"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestListContextFileFailuresHandlerRejectsInvalidQueryBeforeCallingData(t *testing.T) {
	called := false
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodGet, "/api/admin/context/file-failures?limit=501", nil)
	response := httptest.NewRecorder()

	ListContextFileFailuresHandler(svcCtx)(response, request)

	if response.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestContextBackfillHandlerMapsDataAuthenticationFailureToUnavailable(t *testing.T) {
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthorized","message":"bad internal token"}`))
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "wrong-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/backfill-jobs", strings.NewReader(`{
		"type":"mongo-context-search","options":{"collection":"all","dry_run":true}
	}`))
	request = withBackfillAdmin(request, "admin-1", true)
	response := httptest.NewRecorder()

	CreateContextBackfillJobHandler(svcCtx)(response, request)

	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "CONTEXT_BACKFILL_UNAVAILABLE") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestContextBackfillHandlerForwardsS3Reconcile(t *testing.T) {
	called := false
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"bf_reconcile","status":"queued"}`))
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/backfill-jobs", strings.NewReader(`{
		"type":"s3-reconcile","options":{"source":"all","dry_run":true}
	}`))
	request = withBackfillAdmin(request, "admin-1", true)
	response := httptest.NewRecorder()

	CreateContextBackfillJobHandler(svcCtx)(response, request)

	if response.Code != http.StatusAccepted || !called {
		t.Fatalf("status=%d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestContextBackfillHandlerRejectsUnsupportedJobBeforeCallingData(t *testing.T) {
	called := false
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusAccepted)
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL, Token: "data-secret", TimeoutSeconds: 2,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/backfill-jobs", strings.NewReader(`{
		"type":"unknown","options":{"dry_run":true}
	}`))
	request = withBackfillAdmin(request, "admin-1", true)
	response := httptest.NewRecorder()

	CreateContextBackfillJobHandler(svcCtx)(response, request)

	if response.Code != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestContextBackfillAdminRoutesExposeMinimumAsyncFlow(t *testing.T) {
	routes := contextBackfillAdminRoutes(nil)
	if len(routes) != 4 {
		t.Fatalf("routes=%d", len(routes))
	}
	got := []string{
		routes[0].Method + " " + routes[0].Path,
		routes[1].Method + " " + routes[1].Path,
		routes[2].Method + " " + routes[2].Path,
		routes[3].Method + " " + routes[3].Path,
	}
	want := []string{
		"POST /api/admin/context/backfill-jobs",
		"GET /api/admin/context/backfill-jobs",
		"GET /api/admin/context/backfill-jobs/:id",
		"GET /api/admin/context/file-failures",
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("route[%d]=%q want=%q", i, got[i], want[i])
		}
	}
}

func TestContextManualConsumeAdminRoutesExposeEndpoint(t *testing.T) {
	routes := contextManualConsumeAdminRoutes(nil)
	if len(routes) != 1 || routes[0].Method+" "+routes[0].Path != "POST /api/admin/context/consume" {
		t.Fatalf("routes=%v", routes)
	}
}

func TestContextManualConsumeHandlerForwardsEvent(t *testing.T) {
	const event = `{"event_id":"evt-1","ref":{"namespace_id":"default","object_type":"task_artifact","object_id":"artifact-1"}}`
	t.Setenv(contextManualConsumeTokenEnv, "manual-secret")
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/dev/context/consume" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer manual-secret" || r.Header.Get("X-Kafka-Key") != "manual-key" {
			t.Fatalf("headers=%v", r.Header)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != event {
			t.Fatalf("body=%q", body)
		}
		_, _ = w.Write([]byte(`{"handled":true,"outcome":"created","stream":"manual","event_id":"evt-1","object_id":"artifact-1"}`))
	}))
	defer dataServer.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/consume", strings.NewReader(event))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Kafka-Key", "manual-key")
	request = withBackfillAdmin(request, "user-1", false)
	response := httptest.NewRecorder()

	ContextManualConsumeHandler(svcCtx)(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"outcome":"created"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestContextManualConsumeHandlerRejectsOversizedEventBeforeCallingData(t *testing.T) {
	called := false
	t.Setenv(contextManualConsumeTokenEnv, "manual-secret")
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/consume", strings.NewReader(strings.Repeat("x", int(contextManualConsumeRequestMaxBytes)+1)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	ContextManualConsumeHandler(svcCtx)(response, request)

	if response.Code != http.StatusRequestEntityTooLarge || called {
		t.Fatalf("status=%d called=%t body=%s", response.Code, called, response.Body.String())
	}
}

func TestContextManualConsumeHandlerHidesDataAuthenticationFailure(t *testing.T) {
	t.Setenv(contextManualConsumeTokenEnv, "wrong-secret")
	dataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthorized","message":"bad internal token"}`))
	}))
	defer dataServer.Close()
	svcCtx := &svc.ServiceContext{Config: config.Config{ContextBackfill: config.ContextBackfillConf{
		BaseURL: dataServer.URL,
	}}}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/context/consume", strings.NewReader(`{"event_id":"evt-1"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	ContextManualConsumeHandler(svcCtx)(response, request)

	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "CONTEXT_CONSUMER_UNAVAILABLE") || strings.Contains(response.Body.String(), "bad internal token") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func withBackfillAdmin(request *http.Request, userID string, systemAdmin bool) *http.Request {
	ctx := context.WithValue(request.Context(), ctxkey.UserIDKey, userID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": systemAdmin})
	return request.WithContext(ctx)
}
