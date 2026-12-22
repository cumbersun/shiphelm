package limenproxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestRouteLabelDropsThreadIDs(t *testing.T) {
	cases := map[string]string{
		"/api/abee/limen/threads":                                      "/api/abee/limen/threads",
		"/api/abee/limen/threads/search":                               "/api/abee/limen/threads/search",
		"/api/abee/limen/threads/21970823-39c5-4fa8-bc5d-451876d1c0ef": "/api/abee/limen/threads/:id",
		"/api/abee/limen/threads/t1/runs/stream":                       "/api/abee/limen/threads/:id/runs/stream",
		"/api/abee/limen/threads/t1/runs/run-9/stream":                 "/api/abee/limen/threads/:id/runs/:runId/stream",
		"/api/abee/limen/uploads":                                      "/api/abee/limen/uploads",
		"/api/abee/limen/uploads/config":                               "/api/abee/limen/uploads/config",
		"/api/abee/limen/threads/t1/files/content":                     "/api/abee/limen/threads/:id/files/content",
	}
	for path, want := range cases {
		if got := RouteLabel(path); got != want {
			t.Errorf("RouteLabel(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestProxyCallRecordsLimenClientSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreTracing(t, provider)

	var gotTraceparent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTraceparent = r.Header.Get("Traceparent")
		if r.URL.Path != "/limen/api/v1/threads/21970823-39c5-4fa8-bc5d-451876d1c0ef" {
			t.Errorf("upstream path = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	proxy, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	before := proxyResultCount(t, "2xx")

	ctx, parent := provider.Tracer("test").Start(context.Background(), "inbound")
	req := httptest.NewRequest(http.MethodPatch, "/api/abee/limen/threads/21970823-39c5-4fa8-bc5d-451876d1c0ef", nil)
	req = req.WithContext(ctx)
	proxy.ServeHTTP(httptest.NewRecorder(), req)
	parent.End()

	limen := endedSpanNamed(t, recorder, "limen")
	if limen.SpanKind() != trace.SpanKindClient {
		t.Errorf("span kind = %s, want client", limen.SpanKind())
	}
	if got, want := limen.Parent().SpanID(), parent.SpanContext().SpanID(); got != want {
		t.Errorf("parent span = %s, want inbound %s", got, want)
	}
	if limen.SpanContext().TraceID() != parent.SpanContext().TraceID() {
		t.Errorf("trace id = %s, want %s", limen.SpanContext().TraceID(), parent.SpanContext().TraceID())
	}
	wantParent := "00-" + parent.SpanContext().TraceID().String() + "-" + limen.SpanContext().SpanID().String() + "-01"
	if gotTraceparent != wantParent {
		t.Errorf("traceparent = %q, want %q", gotTraceparent, wantParent)
	}
	if got := attributeInt(t, limen, "http.response.status_code"); got != http.StatusOK {
		t.Errorf("http.response.status_code = %d, want 200", got)
	}
	if got := attributeString(t, limen, "http.request.method"); got != http.MethodPatch {
		t.Errorf("http.request.method = %q", got)
	}
	if got := attributeString(t, limen, "url.path"); got != "/limen/api/v1/threads/21970823-39c5-4fa8-bc5d-451876d1c0ef" {
		t.Errorf("url.path = %q", got)
	}
	if got := proxyResultCount(t, "2xx"); got != before+1 {
		t.Errorf("2xx proxy calls = %v, want %v", got, before+1)
	}
}

func TestProxyCallMarksSpanErrorWhenLimenUnreachable(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreTracing(t, provider)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := listener.Addr().String()
	listener.Close()

	proxy, err := New("http://" + addr)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	before := proxyResultCount(t, "unreachable")
	req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads/t1/runs/stream", nil)
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", rec.Code)
	}
	limen := endedSpanNamed(t, recorder, "limen")
	if limen.Status().Code != codes.Error {
		t.Errorf("span status = %s, want error", limen.Status().Code)
	}
	if got := proxyResultCount(t, "unreachable"); got != before+1 {
		t.Errorf("unreachable proxy calls = %v, want %v", got, before+1)
	}
}

func proxyResultCount(t *testing.T, result string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	for _, family := range families {
		if family.GetName() != "aicp_abee_proxy_requests_total" {
			continue
		}
		for _, metric := range family.Metric {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "result" && label.GetValue() == result {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

func TestOnResponseSeesStatusWithoutDroppingLimenSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreTracing(t, provider)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	proxy, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	seen := 0
	hooked := proxy.OnResponse(func(res *http.Response) {
		seen++
		if res.StatusCode != http.StatusOK {
			t.Errorf("hook status = %d, want 200", res.StatusCode)
		}
	})
	req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads/t1/runs/stream", nil)
	req.Header.Set("X-Gate-Trace-Id", "0123456789abcdef0123456789abcdef")
	rec := httptest.NewRecorder()
	hooked.ServeHTTP(rec, req)
	proxy.ServeHTTP(httptest.NewRecorder(), req)

	if seen != 1 {
		t.Fatalf("hook calls = %d, want 1 on the hooked handler only", seen)
	}
	if got := rec.Header().Get("X-Request-Id"); got != "0123456789abcdef0123456789abcdef" {
		t.Errorf("X-Request-Id = %q", got)
	}
	spans := 0
	for _, span := range recorder.Ended() {
		if span.Name() != "limen" {
			continue
		}
		spans++
		if got := attributeInt(t, span, "http.response.status_code"); got != http.StatusOK {
			t.Errorf("http.response.status_code = %d, want 200", got)
		}
	}
	if spans != 2 {
		t.Fatalf("limen spans = %d, want one for the hooked call and one for the shared proxy", spans)
	}
}

func restoreTracing(t *testing.T, provider *sdktrace.TracerProvider) {
	t.Helper()
	previousProvider := otel.GetTracerProvider()
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(previousProvider)
		otel.SetTextMapPropagator(previousPropagator)
	})
}

func endedSpanNamed(t *testing.T, recorder *tracetest.SpanRecorder, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	var found sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != name {
			continue
		}
		if found != nil {
			t.Fatalf("more than one %q span", name)
		}
		found = span
	}
	if found == nil {
		t.Fatalf("no ended span named %q", name)
	}
	return found
}

func attributeString(t *testing.T, span sdktrace.ReadOnlySpan, key string) string {
	t.Helper()
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	t.Fatalf("attribute %s missing", key)
	return ""
}

func attributeInt(t *testing.T, span sdktrace.ReadOnlySpan, key string) int64 {
	t.Helper()
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsInt64()
		}
	}
	t.Fatalf("attribute %s missing", key)
	return 0
}
