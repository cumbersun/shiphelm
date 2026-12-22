package larkabee

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// Worker 打给 Limen 的这次 HTTP 必须是一条导出的客户端 Span。
// trace id 固定为这一轮的 T，出站 traceparent 的父 Span id 就是这条 Span，
// 不能再另写一个对不上的 Span id。
func TestLimenCallRecordsClientSpanOnTurnTraceID(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreLarkTracing(t, provider)

	const traceID = "0123456789abcdef0123456789abcdef"
	var gotTraceparent, gotGateTraceID string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTraceparent = r.Header.Get("Traceparent")
		gotGateTraceID = r.Header.Get("X-Gate-Trace-Id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"thread_id":"thread-1"}`))
	}))
	t.Cleanup(upstream.Close)

	client, err := NewServerClient(ServerClientConfig{BaseURL: upstream.URL, AssistantID: "a"}, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTurnContext(context.Background(), TurnContext{TurnID: traceID})
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := client.doJSON(ctx, http.MethodPost, "/threads", map[string]any{}, &response, "user-1", "session-1"); err != nil {
		t.Fatal(err)
	}

	if gotGateTraceID != traceID {
		t.Fatalf("X-Gate-Trace-Id = %q, want %q", gotGateTraceID, traceID)
	}
	limen := endedLimenSpan(t, recorder)
	if limen.SpanKind() != trace.SpanKindClient {
		t.Errorf("span kind = %s, want client", limen.SpanKind())
	}
	if got := limen.SpanContext().TraceID().String(); got != traceID {
		t.Fatalf("span trace id = %s, want %s", got, traceID)
	}
	wantParent := "00-" + traceID + "-" + limen.SpanContext().SpanID().String() + "-01"
	if gotTraceparent != wantParent {
		t.Errorf("traceparent = %q, want %q", gotTraceparent, wantParent)
	}
	if got := limenAttributeInt(t, limen, "http.response.status_code"); got != http.StatusOK {
		t.Errorf("http.response.status_code = %d, want 200", got)
	}
}

func TestLimenSpanStaysOpenUntilBodyClosed(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreLarkTracing(t, provider)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(upstream.Close)

	client, err := NewServerClient(ServerClientConfig{BaseURL: upstream.URL, AssistantID: "a"}, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTurnContext(context.Background(), TurnContext{TurnID: "0123456789abcdef0123456789abcdef"})
	req, err := client.newRequest(ctx, http.MethodPost, "/threads", nil, "user-1", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.roundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if ended := recorder.Ended(); len(ended) != 0 {
		t.Fatalf("span ended before body close: %d", len(ended))
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	endedLimenSpan(t, recorder)
}

func TestLimenCallWithoutTurnContextUsesGeneratedTraceID(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreLarkTracing(t, provider)

	var gotTraceparent, gotGateTraceID string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTraceparent = r.Header.Get("Traceparent")
		gotGateTraceID = r.Header.Get("X-Gate-Trace-Id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"thread_id":"thread-1"}`))
	}))
	t.Cleanup(upstream.Close)

	client, err := NewServerClient(ServerClientConfig{BaseURL: upstream.URL, AssistantID: "a"}, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := client.doJSON(context.Background(), http.MethodPost, "/threads", map[string]any{}, &response, "user-1", "session-1"); err != nil {
		t.Fatal(err)
	}
	limen := endedLimenSpan(t, recorder)
	if got := limen.SpanContext().TraceID().String(); got != gotGateTraceID {
		t.Fatalf("span trace id = %s, X-Gate-Trace-Id = %s", got, gotGateTraceID)
	}
	wantParent := "00-" + gotGateTraceID + "-" + limen.SpanContext().SpanID().String() + "-01"
	if gotTraceparent != wantParent {
		t.Errorf("traceparent = %q, want %q", gotTraceparent, wantParent)
	}
}

func TestLimenCallMarksSpanErrorWhenUnreachable(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	restoreLarkTracing(t, provider)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()

	client, err := NewServerClient(ServerClientConfig{BaseURL: "http://" + addr, AssistantID: "a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTurnContext(context.Background(), TurnContext{TurnID: "0123456789abcdef0123456789abcdef"})
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := client.doJSON(ctx, http.MethodPost, "/threads", map[string]any{}, &response, "user-1", "session-1"); err == nil {
		t.Fatal("unreachable limen should fail")
	}
	limen := endedLimenSpan(t, recorder)
	if limen.Status().Code != codes.Error {
		t.Errorf("span status = %s, want error", limen.Status().Code)
	}
}

func restoreLarkTracing(t *testing.T, provider *sdktrace.TracerProvider) {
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

func endedLimenSpan(t *testing.T, recorder *tracetest.SpanRecorder) sdktrace.ReadOnlySpan {
	t.Helper()
	var found sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != "limen" {
			continue
		}
		if found != nil {
			t.Fatal("more than one limen span")
		}
		found = span
	}
	if found == nil {
		t.Fatal("no ended span named limen")
	}
	return found
}

func limenAttributeInt(t *testing.T, span sdktrace.ReadOnlySpan, key string) int64 {
	t.Helper()
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsInt64()
		}
	}
	t.Fatalf("attribute %s missing", key)
	return 0
}
