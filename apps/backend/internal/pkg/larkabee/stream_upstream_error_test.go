package larkabee

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStreamErrorEventCarriesValidatedFailureSummary(t *testing.T) {
	stream := "event: error\ndata: {\"error\":\"EXECUTION_FAILED\",\"run_id\":\"r1\",\"detail\":{\"elapsedMs\":87000," +
		"\"error\":{\"name\":\"TypeError\",\"code\":null,\"status\":null,\"message\":\"fetch failed https://gw/x?k=secret\"," +
		"\"cause\":{\"name\":\"HeadersTimeoutError\",\"code\":\"UND_ERR_HEADERS_TIMEOUT\",\"status\":504,\"message\":\"private\",\"cause\":null}}}}\n\n"
	_, err := readAssistantStream(strings.NewReader(stream), nil)
	if !errors.Is(err, errAbeeStreamUpstream) {
		t.Fatalf("error event must stay an upstream error, got %v", err)
	}
	wrapped := &dependencyError{operation: "Limen stream", cause: err}
	got := FailureSummary(fmt.Errorf("run Abee daily summary skill: %w", wrapped))
	want := "class=upstream_error code=EXECUTION_FAILED cause=TypeError>HeadersTimeoutError/UND_ERR_HEADERS_TIMEOUT/504 elapsed_ms=87000"
	if got != want {
		t.Fatalf("summary\n got %q\nwant %q", got, want)
	}
	for _, leaked := range []string{"secret", "private", "fetch failed", "https://"} {
		if strings.Contains(got, leaked) || strings.Contains(err.Error(), leaked) {
			t.Fatalf("dependency text %q leaked: %q / %q", leaked, got, err.Error())
		}
	}
}

func TestStreamErrorEventRejectsUnvalidatedTokens(t *testing.T) {
	stream := "event: error\ndata: {\"error\":\"bad code; rm -rf\",\"detail\":{\"error\":{\"name\":\"Type Error!\",\"code\":\"x y\"}}}\n\n"
	_, err := readAssistantStream(strings.NewReader(stream), nil)
	if got := FailureSummary(err); got != "class=upstream_error" {
		t.Fatalf("unvalidated tokens must be dropped, got %q", got)
	}
	if got := FailureSummary(errors.New("plain")); got != "class=dependency_failed" {
		t.Fatalf("non-stream error keeps only its class, got %q", got)
	}
	if got := FailureSummary(nil); got != "" {
		t.Fatalf("nil error has no summary, got %q", got)
	}
}
