package backend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

type bugTransport func(*http.Request) (*http.Response, error)

func (f bugTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBugProgressHTTPContract(t *testing.T) {
	c, _ := NewTaskProgressClient(Config{BaseURL: "https://backend.invalid", Headers: map[string]string{"X-Service-Token": "test-token"}})
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	step := 0
	c.client.Transport = bugTransport(func(r *http.Request) (*http.Response, error) {
		step++
		if r.Header.Get("X-Service-Token") != "test-token" || r.Header.Get("traceparent") != "trace" {
			t.Fatal("missing auth/trace")
		}
		body := ""
		switch step {
		case 1:
			if r.Method != "GET" || r.URL.Path != "/internal/v1/task-progress/bugs/bug/context" {
				t.Fatal(r.Method, r.URL)
			}
			body = `{"bugId":"bug","workspaceId":"space","assigneeUserIds":[],"fetchedAt":"2026-10-22T00:00:00Z"}`
		case 2:
			var got bugv1.ResultRequest
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if r.Method != "PUT" || r.URL.Path != "/internal/v1/task-progress/bugs/bug/result" || got.CalculationID != "calc" || got.Result.NextHandlerUserIDs == nil {
				t.Fatalf("request: %s %s %+v", r.Method, r.URL, got)
			}
			body = `{"resultId":"result","engineGeneration":2,"replayed":true}`
		case 3:
			var got bugv1.ScanRequest
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if r.Method != "POST" || r.URL.Path != "/internal/v1/task-progress/bugs/scan" || !got.ScanAt.Equal(now) || got.Cursor != "cursor" {
				t.Fatalf("scan: %+v", got)
			}
			body = `{"items":[],"scanAt":"2026-10-22T00:00:00Z","upperBound":"bound"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	headers := map[string]string{"traceparent": "trace"}
	contextBug, err := c.GetBugContext(context.Background(), "bug", headers)
	if err != nil || contextBug.AssigneeUserIDs == nil {
		t.Fatal(contextBug, err)
	}
	r, err := c.PutBugResult(t.Context(), "bug", bugv1.ResultRequest{CalculationID: "calc", Result: bugv1.Result{NextHandlerUserIDs: []string{}}}, headers)
	if err != nil || !r.Replayed {
		t.Fatal(r, err)
	}
	p, err := c.ScanBugs(t.Context(), bugv1.ScanRequest{ScanAt: now, Cursor: "cursor"}, headers)
	if err != nil || p.UpperBound != "bound" {
		t.Fatal(p, err)
	}
}

func TestBugProgressConflictIsTyped(t *testing.T) {
	c, _ := NewTaskProgressClient(Config{BaseURL: "https://backend.invalid"})
	c.client.Transport = bugTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{"code":409,"message":"stale"}`)), Header: make(http.Header)}, nil
	})
	_, err := c.PutBugResult(t.Context(), "bug", bugv1.ResultRequest{}, nil)
	if !errors.Is(err, ErrBugProgressConflict) {
		t.Fatalf("unclassified conflict: %v", err)
	}
}
