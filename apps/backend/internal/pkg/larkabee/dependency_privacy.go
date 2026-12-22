package larkabee

import (
	"context"
	"errors"
	"io"
	"net"
)

// Keep dependency cancellation/timeout identity without rendering untrusted
// response text or request URLs in caller logs and durable failure records.
type dependencyError struct {
	operation string
	cause     error
}

func (e *dependencyError) Error() string { return e.operation + ": dependency failed" }
func (e *dependencyError) Unwrap() error { return e.cause }

// Logs classify failures without accepting dependency-controlled descriptions.
func dependencyErrorClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, ErrRunBudgetExceeded):
		return "run_budget_exceeded"
	case errors.Is(err, errAbeeStreamUpstream):
		return "upstream_error"
	case errors.Is(err, errAbeeStreamProtocol):
		return "protocol_invalid"
	case errors.Is(err, errAbeeStreamInterrupted), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "stream_interrupted"
	case errors.Is(err, ErrLarkUserNotMapped):
		return "user_not_mapped"
	case errors.Is(err, errRunMayBeInFlight):
		return "run_may_be_in_flight"
	default:
		var network net.Error
		if errors.As(err, &network) {
			if network.Timeout() {
				return "transport_timeout"
			}
			return "transport_error"
		}
		return "dependency_failed"
	}
}
