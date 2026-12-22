package larkabee

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestLarkTurnResultUsesTheDecisionAlreadyMade(t *testing.T) {
	cases := []struct {
		name    string
		early   string
		err     error
		partial bool
		want    string
	}{
		{name: "identity reply", early: "identity_unmapped", want: "identity_unmapped"},
		{name: "answered", want: "success"},
		{name: "mention only", err: ErrEmptyMessage, want: "empty_mention"},
		{name: "partial then timeout", err: context.DeadlineExceeded, partial: true, want: "interrupted"},
		{name: "timeout", err: fmt.Errorf("read: %w", context.DeadlineExceeded), want: "timeout"},
		{name: "shutdown", err: context.Canceled, want: "stopped"},
		{name: "no text", err: ErrEmptyAbeeReply, want: "empty_reply"},
		{name: "other", err: errors.New("boom"), want: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := larkTurnResult(tc.early, tc.err, tc.partial); got != tc.want {
				t.Fatalf("larkTurnResult() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLimenOperationKeepsThreadIDsOutOfTheLabel(t *testing.T) {
	cases := map[string]string{
		"/limen/api/v1/threads":                      "threads",
		"/limen/api/v1/threads/thread-1/runs/stream": "runs_stream",
		"/limen/api/v1/uploads":                      "uploads",
		"/limen/api/v1/threads/thread-1/state":       "other",
	}
	for path, want := range cases {
		if got := limenOperation(path); got != want {
			t.Errorf("limenOperation(%q) = %q, want %q", path, got, want)
		}
	}
}
