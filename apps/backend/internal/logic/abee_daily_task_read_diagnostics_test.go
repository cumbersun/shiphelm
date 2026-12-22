package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"github.com/zeromicro/go-zero/core/logx"
	"strings"
	"testing"
	"time"
)

type dailyDiagnosticTaskGetter func(context.Context, string) (*larktask.Task, error)

func (f dailyDiagnosticTaskGetter) GetTodoTask(ctx context.Context, id string) (*larktask.Task, error) {
	return f(ctx, id)
}

// A preserved done comparison baseline is not a fresh done observation. Each
// failed read must have a scoped, safe diagnostic without publishing an error
// as business content or leaking the raw remote response.
func TestDailyTaskReadFailureDiagnosticsPreserveBusinessBaseline(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		panics bool
		want   string
		code   int
	}{
		{name: "rate", err: fmt.Errorf("wrapped: %w", &larkopenapi.TodoTaskRateLimitError{RetryAfterSeconds: 60}), want: "rate_limited"},
		{name: "scope", err: &larkopenapi.TodoTaskAPIError{Code: 99991672}, want: "task_api", code: 99991672},
		{name: "deadline", err: context.DeadlineExceeded, want: "deadline"},
		{name: "cancel", err: context.Canceled, want: "cancelled"},
		{name: "unknown", err: errors.New("PRIVATE_REMOTE_BODY_MARKER"), want: "unverified_read"},
		{name: "panic", panics: true, want: "dependency_panic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			old := logx.Reset()
			logx.SetWriter(logx.NewWriter(&logs))
			defer logx.SetWriter(old)
			end := time.Now()
			rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{
				{ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: "bad-guid"},
				{ID: "22222222-2222-4222-8222-222222222222", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: "good-guid"},
			}}
			getter := dailyDiagnosticTaskGetter(func(_ context.Context, id string) (*larktask.Task, error) {
				if id == "bad-guid" {
					if tc.panics {
						panic("PRIVATE_REMOTE_BODY_MARKER")
					}
					return nil, tc.err
				}
				return &larktask.Task{Guid: strPtr(id), Status: strPtr("todo")}, nil
			})
			s := &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: "11111111-1111-4111-8111-111111111111", Status: "done"}, {ItemID: "22222222-2222-4222-8222-222222222222", Status: "todo"}}}}
			change, e := s.prepare(context.Background(), repo.AbeeDailySummaryJob{ID: "job-read-coordinate", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end})
			if e != nil || len(change.current) != 2 || change.current[0].Status != "unverified" || change.current[1].Status != "todo" || len(change.changed) != 0 {
				t.Fatalf("read failure changed business truth: %+v %v", change, e)
			}
			if !strings.Contains(string(change.snapshot), `"status":"done"`) {
				t.Fatal("known comparison baseline lost")
			}
			text := logs.String()
			for _, part := range []string{"job_id=job-read-coordinate", "item_id=11111111-1111-4111-8111-111111111111", "failure_class=" + tc.want, fmt.Sprintf("api_code=%d", tc.code)} {
				if !strings.Contains(text, part) {
					t.Fatalf("safe diagnostic missing %s", part)
				}
			}
			b, _ := json.Marshal(change.current)
			if strings.Contains(text, "PRIVATE_REMOTE_BODY_MARKER") || strings.Contains(string(b), "PRIVATE_REMOTE_BODY_MARKER") || strings.Contains(string(b), "ReadFailure") {
				t.Fatal("diagnostic payload leaked into logs or public facts")
			}
		})
	}
}

func TestDailyTaskReadFailureDiagnosticsAreBoundedPerJob(t *testing.T) {
	var logs bytes.Buffer
	old := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logs))
	defer logx.SetWriter(old)
	end := time.Now()
	rows := &abeeTodoStatusCandidatesFake{}
	for n := 0; n < 20; n++ {
		rows.items = append(rows.items, repo.AbeeTodoItem{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", n), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: fmt.Sprintf("unreadable-%d", n)})
	}
	getter := dailyDiagnosticTaskGetter(func(context.Context, string) (*larktask.Task, error) {
		return nil, &larkopenapi.TodoTaskRateLimitError{RetryAfterSeconds: 60}
	})
	s := &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: &abeeDailyTodoStatusSnapshotFake{}}
	change, e := s.prepare(context.Background(), repo.AbeeDailySummaryJob{ID: "job-rate-batch", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end})
	if e != nil || len(change.current) != 20 || len(change.changed) != 0 {
		t.Fatalf("failed reads altered coverage or generated business: count=%d changes=%d err=%v", len(change.current), len(change.changed), e)
	}
	count := strings.Count(logs.String(), "task read unverified:")
	if count == 0 || count > 8 || !strings.Contains(logs.String(), "read_failures=20 detail_omitted=12") {
		t.Fatalf("unbounded/missing failure summary: details=%d", count)
	}
}
