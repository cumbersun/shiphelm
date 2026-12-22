package larkabee

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
)

func TestStreamFailureDiagnosticsRetainSafeCause(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"deadline", &dependencyError{operation: "Limen stream", cause: context.DeadlineExceeded}, "deadline_exceeded"},
		{"budget", &dependencyError{operation: "Limen stream", cause: ErrRunBudgetExceeded}, "run_budget_exceeded"},
		{"disconnect", &dependencyError{operation: "Limen stream", cause: io.ErrUnexpectedEOF}, "stream_interrupted"},
		{"cancel", context.Canceled, "cancelled"},
		{"unknown_private_error", errors.New("private-url?token=private-secret"), "dependency_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			old := log.Writer()
			log.SetOutput(&b)
			defer log.SetOutput(old)
			d := newStreamDiagnostics("request", "thread", TurnContext{})
			d.finish(tc.err)
			if !strings.Contains(b.String(), `"error_code":"`+tc.want+`"`) {
				t.Fatalf("safe cause missing: %s", b.String())
			}
			if strings.Contains(b.String(), "private-") {
				t.Fatal("dependency content leaked")
			}
		})
	}
}
func TestStreamFailureCodesDistinguishProtocolFromUpstream(t *testing.T) {
	for _, tc := range []struct{ stream, want string }{
		{sse("error", `{"message":"private-secret"}`), "upstream_error"},
		{sse("values", `not-json-private-secret`), "protocol_invalid"},
	} {
		_, _, err := readAssistantStreamSnapshots(strings.NewReader(tc.stream), nil, nil)
		if err == nil {
			t.Fatal("invalid stream accepted")
		}
		var b bytes.Buffer
		old := log.Writer()
		log.SetOutput(&b)
		d := newStreamDiagnostics("r", "t", TurnContext{})
		d.finish(err)
		log.SetOutput(old)
		if !strings.Contains(b.String(), `"error_code":"`+tc.want+`"`) || strings.Contains(b.String(), "private-secret") {
			t.Fatalf("bad diagnostics %s", b.String())
		}
	}
}
