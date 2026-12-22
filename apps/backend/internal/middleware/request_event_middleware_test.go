package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequestEventCompletionStatus(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name       string
		statusCode int
		want       string
	}{
		{name: "success", statusCode: http.StatusOK, want: "completed"},
		{name: "redirect", statusCode: http.StatusTemporaryRedirect, want: "failed"},
		{name: "forbidden", statusCode: http.StatusForbidden, want: "failed"},
		{name: "conflict", statusCode: http.StatusConflict, want: "failed"},
		{name: "unprocessable", statusCode: http.StatusUnprocessableEntity, want: "failed"},
		{name: "server error", statusCode: http.StatusInternalServerError, want: "failed"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := requestEventCompletionStatus(testCase.statusCode); got != testCase.want {
				t.Fatalf("requestEventCompletionStatus(%d) = %q, want %q", testCase.statusCode, got, testCase.want)
			}
		})
	}
}

func TestRequestEventMiddlewarePersistsFailedMutation(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		statusCode int
	}{
		{name: "forbidden", statusCode: http.StatusForbidden},
		{name: "conflict", statusCode: http.StatusConflict},
		{name: "server error", statusCode: http.StatusInternalServerError},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("open sqlmock: %v", err)
			}
			defer sqlDB.Close()

			gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatalf("open gorm: %v", err)
			}
			enabled := true
			svcCtx := &svc.ServiceContext{
				Config:    config.Config{RequestEvent: config.RequestEventConf{Enabled: &enabled}},
				DefaultDB: gormDB,
			}

			// 列清单要跟着 recordRequestEvent 走：operation_id 是后来加的一列，
			// 这里的期望没跟上，本用例在 test 分支上一直是红的（2026-09-10 在 origin/test
			// 上单独跑过确认）。顺手补齐——它就在本次改动的同一个中间件里。
			mock.ExpectExec(regexp.QuoteMeta("INSERT INTO request_events (request_id, trace_id, env, method, path, user_id, username, operation_id, request_body, response_body, status_code, status, completed_at)")).
				WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "default", http.MethodPatch, "/api/work-items/work-1", nil, nil, nil, sqlmock.AnyArg(), sqlmock.AnyArg(), testCase.statusCode, "failed").
				WillReturnResult(sqlmock.NewResult(1, 1))

			req := httptest.NewRequest(http.MethodPatch, "/api/work-items/work-1", bytes.NewBufferString(`{"title":"new title"}`))
			req.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()

			wrapped := NewRequestEventMiddleware(svcCtx)(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(testCase.statusCode)
				_, _ = w.Write([]byte(`{"error":"failed"}`))
			})
			wrapped(recorder, req)

			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("failed request event status was not persisted: %v", err)
			}
		})
	}
}

func TestRequestEventMiddlewarePersistsMultipartMutationBeforeReturn(t *testing.T) {
	t.Parallel()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	enabled := true
	svcCtx := &svc.ServiceContext{
		Config:    config.Config{RequestEvent: config.RequestEventConf{Enabled: &enabled}},
		DefaultDB: gormDB,
	}

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO request_events (request_id, trace_id, env, method, path, user_id, username, operation_id, request_body, response_body, status_code, status, completed_at)")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "default", http.MethodPost, "/internal/v1/tasks/task-1/artifacts", nil, nil, nil, nil, sqlmock.AnyArg(), http.StatusOK, "completed").WillReturnResult(sqlmock.NewResult(1, 1))

	body := io.NopCloser(bytes.NewBufferString("multipart payload"))
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/tasks/task-1/artifacts", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
	recorder := httptest.NewRecorder()

	wrapped := NewRequestEventMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != body {
			t.Error("multipart body was replaced by request-event middleware")
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"data":{"artifact_id":"artifact-1"}}`))
	})
	wrapped(recorder, req)

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("request event was not persisted before middleware returned: %v", err)
	}
}
func TestRequestEventMiddlewareUsesOperationIDFromContext(t *testing.T) {
	t.Parallel()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	enabled := true
	svcCtx := &svc.ServiceContext{Config: config.Config{RequestEvent: config.RequestEventConf{Enabled: &enabled}}, DefaultDB: gormDB}
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO request_events (request_id, trace_id, env, method, path, user_id, username, operation_id, request_body, response_body, status_code, status, completed_at)")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "default", http.MethodPost, "/api/activity/comments", nil, nil, "operation-1", nil, nil, http.StatusCreated, "completed").WillReturnResult(sqlmock.NewResult(1, 1))
	req := httptest.NewRequest(http.MethodPost, "/api/activity/comments", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.ActivityOperationIDKey, "operation-1"))
	wrapped := NewRequestEventMiddleware(svcCtx)(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	wrapped(httptest.NewRecorder(), req)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("operation ID was not persisted: %v", err)
	}
}

// TestMatchIgnoreRuleSupportsMidPathWildcard 钉住 REQ-3774 给忽略名单加的中段通配：
// 新写法必须能挡住 artifact 直传的 prepare（响应体里是预签名 URL），
// 同时不能误伤同一前缀下 work_item 的更新与删除，历史两种写法的命中面也不能变。
func TestMatchIgnoreRuleSupportsMidPathWildcard(t *testing.T) {
	t.Parallel()
	const prepareRule = "/api/agent/work-items/*/artifact-uploads:prepare"
	for _, testCase := range []struct {
		name       string
		rulePath   string
		ruleMethod string
		method     string
		path       string
		want       bool
	}{
		{
			name:     "prepare hit with uuid segment",
			rulePath: prepareRule, ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/work-items/2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb/artifact-uploads:prepare",
			want: true,
		},
		{
			name:     "prepare rule does not touch work item update",
			rulePath: prepareRule, ruleMethod: http.MethodPost,
			method: http.MethodPatch, path: "/api/agent/work-items/2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb",
			want: false,
		},
		{
			name:     "prepare rule does not touch work item delete",
			rulePath: prepareRule, ruleMethod: "*",
			method: http.MethodDelete, path: "/api/agent/work-items/2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb",
			want: false,
		},
		{
			name:     "prepare rule does not touch sibling action on same resource",
			rulePath: prepareRule, ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/work-items/2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb/artifact-uploads:complete",
			want: false,
		},
		{
			name:     "wildcard segment must consume exactly one segment",
			rulePath: prepareRule, ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/work-items/a/b/artifact-uploads:prepare",
			want: false,
		},
		{
			name:     "wildcard segment must not match empty segment",
			rulePath: prepareRule, ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/work-items//artifact-uploads:prepare",
			want: false,
		},
		{
			// 既有死规则：中段通配上线前永远不命中，上线后必须生效。
			name:     "existing dead rule becomes effective",
			rulePath: "/api/requirements/*/cards/start_1/complete", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/requirements/e2d9a0ea-2bfa-4a2e-a978-cc8c3742180d/cards/start_1/complete",
			want: true,
		},
		{
			name:     "dead rule stays scoped to start_1",
			rulePath: "/api/requirements/*/cards/start_1/complete", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/requirements/e2d9a0ea-2bfa-4a2e-a978-cc8c3742180d/cards/design_2/complete",
			want: false,
		},
		{
			name:     "method mismatch never hits",
			rulePath: prepareRule, ruleMethod: http.MethodPost,
			method: http.MethodPut, path: "/api/agent/work-items/abc/artifact-uploads:prepare",
			want: false,
		},
		{
			name:     "legacy exact match unchanged",
			rulePath: "/api/gateway/config", ruleMethod: http.MethodPut,
			method: http.MethodPut, path: "/api/gateway/config",
			want: true,
		},
		{
			name:     "legacy suffix wildcard still spans multiple segments",
			rulePath: "/api/query/views/*", ruleMethod: "*",
			method: http.MethodPost, path: "/api/query/views/abc/run",
			want: true,
		},
		{
			name:     "legacy suffix wildcard still matches single segment",
			rulePath: "/api/query/views/*", ruleMethod: "*",
			method: http.MethodDelete, path: "/api/query/views/abc",
			want: true,
		},
		{
			// 段内通配：Agent 的只读检索接口全是"资源:动作"形状，
			// 一条规则盖住一片，不必给每个接口在三个环境各配一条。
			name:     "in-segment wildcard hits read route",
			rulePath: "/api/agent/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/bugs:search",
			want: true,
		},
		{
			name:     "in-segment wildcard does not hit the write route next to it",
			rulePath: "/api/agent/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/bugs",
			want: false,
		},
		{
			name:     "in-segment wildcard does not hit a different action suffix",
			rulePath: "/api/agent/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/bugs:batch",
			want: false,
		},
		{
			name:     "in-segment wildcard stays inside one segment",
			rulePath: "/api/agent/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/bugs/remind-candidates:search",
			want: false,
		},
		{
			name:     "two-segment rule covers the nested read route",
			rulePath: "/api/agent/*/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/bugs/remind-candidates:search",
			want: true,
		},
		{
			name:     "in-segment wildcard must consume at least one character",
			rulePath: "/api/agent/*:search", ruleMethod: http.MethodPost,
			method: http.MethodPost, path: "/api/agent/:search",
			want: false,
		},
		{
			// 一段里两个通配没人写得清语义，直接判不命中，而不是猜一个。
			name:     "two wildcards in one segment are rejected",
			rulePath: "/api/agent/*:*", ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/bugs:search",
			want: false,
		},
		{
			name:     "double star matches any remaining suffix",
			rulePath: "/api/agent/topic/**", ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/topic/a/b/c",
			want: true,
		},
		{
			name:     "double star in the middle is rejected rather than guessed",
			rulePath: "/api/agent/**/messages", ruleMethod: "*",
			method: http.MethodPost, path: "/api/agent/topic/messages",
			want: false,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			rule := IgnoreRoute{Path: testCase.rulePath, Method: testCase.ruleMethod}
			if got := matchIgnoreRule(rule, testCase.method, testCase.path); got != testCase.want {
				t.Fatalf("matchIgnoreRule(%q %q, %q %q) = %v, want %v",
					testCase.ruleMethod, testCase.rulePath, testCase.method, testCase.path, got, testCase.want)
			}
		})
	}
}

// TestRedactSignedURLCredentials 钉住与路由无关的兜底脱敏：忽略名单漏配时，
// 预签名 URL 的凭证也不能落进 request_events。
func TestRedactSignedURLCredentials(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name    string
		body    string
		want    string
		changed bool
	}{
		{
			name:    "plain body untouched",
			body:    `{"title":"new title"}`,
			want:    `{"title":"new title"}`,
			changed: false,
		},
		{
			name:    "presigned put url masked in json body",
			body:    `{"upload_url":"https://gate-codriver-prod.s3.amazonaws.com/a/b?X-Amz-Credential=AKIAEXAMPLE%2F20260910%2Fap-east-1%2Fs3%2Faws4_request&X-Amz-Date=20260910T024400Z&X-Amz-Signature=1f3c9a55deadbeef&X-Amz-SignedHeaders=host"}`,
			want:    `{"upload_url":"https://gate-codriver-prod.s3.amazonaws.com/a/b?X-Amz-Credential=<redacted>&X-Amz-Date=20260910T024400Z&X-Amz-Signature=<redacted>&X-Amz-SignedHeaders=host"}`,
			changed: true,
		},
		{
			name:    "security token masked",
			body:    `{"url":"https://x/y?X-Amz-Security-Token=FwoGZXIvYXdz&other=1"}`,
			want:    `{"url":"https://x/y?X-Amz-Security-Token=<redacted>&other=1"}`,
			changed: true,
		},
		{
			name:    "lowercase signature param masked",
			body:    `{"url":"https://x/y?signature=abc123"}`,
			want:    `{"url":"https://x/y?signature=<redacted>"}`,
			changed: true,
		},
		{
			name:    "Codrive raw upload signature header masked",
			body:    `{"upload_request":{"headers":{"Content-Length":"7","X-Codrive-Upload-Signature":"` + strings.Repeat("a", 64) + `"}}}`,
			want:    `{"upload_request":{"headers":{"Content-Length":"7","X-Codrive-Upload-Signature":"<redacted>"}}}`,
			changed: true,
		},
		{
			// test 环境的对象存储是腾讯 COS，签名参数名与 S3 完全不同，
			// 只按 X-Amz-* 写会在 test 上失效。
			name:    "tencent cos presigned url masked",
			body:    `{"upload_url":"https://bucket.cos.ap-hongkong.myqcloud.com/a/b?q-sign-algorithm=sha1&q-ak=AKIDEXAMPLE&q-sign-time=1789008000;1789011600&q-key-time=1789008000;1789011600&q-header-list=host&q-url-param-list=&q-signature=0f1e2d3c4b5a69788796a5b4c3d2e1f0"}`,
			want:    `{"upload_url":"https://bucket.cos.ap-hongkong.myqcloud.com/a/b?q-sign-algorithm=sha1&q-ak=<redacted>&q-sign-time=1789008000;1789011600&q-key-time=1789008000;1789011600&q-header-list=host&q-url-param-list=&q-signature=<redacted>"}`,
			changed: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got := redactSignedURLCredentials(testCase.body)
			if got != testCase.want {
				t.Fatalf("redactSignedURLCredentials(%q) = %q, want %q", testCase.body, got, testCase.want)
			}
			if testCase.changed && strings.Contains(got, "1f3c9a55deadbeef") {
				t.Fatalf("signature value survived redaction: %q", got)
			}
		})
	}
}

func TestAcceptancePrivateManagementNeverCapturedAsPublicRequestEvent(t *testing.T) {
	mw := &RequestEventMiddleware{enabled: true, captureBody: true}
	for _, tt := range []struct{ method, path string }{{http.MethodPost, "/api/product-acceptance-review/manual"}, {http.MethodPut, "/api/product-acceptance-review/selections/selection/assignee"}} {
		if !mw.shouldIgnore(tt.method, tt.path) {
			t.Fatalf("private management request enters generic downstream event source: %+v", tt)
		}
		called := false
		handler := mw.Handle(func(w http.ResponseWriter, r *http.Request) {
			called = true
			if _, captured := w.(*captureResponseWriter); captured {
				t.Fatal("private management response captured")
			}
			w.WriteHeader(http.StatusOK)
		})
		handler(httptest.NewRecorder(), httptest.NewRequest(tt.method, tt.path, strings.NewReader(`{"reason":"private repair"}`)))
		if !called {
			t.Fatal("private route skipped handler")
		}
	}
	if mw.shouldIgnore(http.MethodPatch, "/api/missions/mission") {
		t.Fatal("public task changes stopped reaching downstream events")
	}
}

func TestBugReadRequestEventNeverBuffersPayload(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/agent/bugs:search", strings.NewReader(`{"keyword":"private-query"}`))
	req = req.WithContext(ctxkey.WithAgentBugReadAll(req.Context()))
	rec := httptest.NewRecorder()
	// Capture is enabled: the capability must skip both body buffering and storage.
	mw := &RequestEventMiddleware{svcCtx: &svc.ServiceContext{}, enabled: true, captureBody: true}
	mw.Handle(func(w http.ResponseWriter, r *http.Request) {
		if w != rec {
			t.Fatal("BUG response is being buffered")
		}
		if r.Context().Value(ctxkey.HTTPPathKey) != "/api/agent/bugs:search" {
			t.Fatal("request context missing")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(data, []byte("private-query")) {
			t.Fatal("body changed")
		}
		_, _ = w.Write([]byte("private-BUG-description"))
	})(rec, req)
	if rec.Body.String() != "private-BUG-description" {
		t.Fatal("response changed")
	}
}

func TestRequestEventMiddlewareDoesNotBufferGatewayBinary(t *testing.T) {
	t.Parallel()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	enabled := true
	svcCtx := &svc.ServiceContext{
		Config:    config.Config{RequestEvent: config.RequestEventConf{Enabled: &enabled}},
		DefaultDB: gormDB,
	}

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO request_events (request_id, trace_id, env, method, path, user_id, username, operation_id, request_body, response_body, status_code, status, completed_at)")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "default", http.MethodPut, "/api/console/storage/files", nil, nil, nil, nil, sqlmock.AnyArg(), http.StatusOK, "completed").WillReturnResult(sqlmock.NewResult(1, 1))

	body := io.NopCloser(bytes.NewBufferString("binary payload"))
	req := httptest.NewRequest(http.MethodPut, "/api/console/storage/files", body)
	req.ContentLength = 14
	req.Header.Set("Content-Type", "application/octet-stream")
	recorder := httptest.NewRecorder()

	wrapped := NewRequestEventMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != body {
			t.Error("binary body was replaced by request-event middleware")
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"data":{"artifact_id":"artifact-1"}}`))
	})
	wrapped(recorder, req)

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("request event was not persisted before middleware returned: %v", err)
	}
}

func TestStatisticsBatchExcludedFromGenericRequestEvents(t *testing.T) {
	mw := &RequestEventMiddleware{enabled: true, captureBody: true}
	if !mw.shouldIgnore(http.MethodPost, "/internal/v1/mcp-statistics") || !mw.shouldIgnore(http.MethodPost, "/api/agent/mcp-statistics") {
		t.Fatal("statistics payload would be captured twice")
	}
}
