package logic

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type dailySlowTaskGetter struct {
	active atomic.Int32
	peak   atomic.Int32
}

func (f *dailySlowTaskGetter) GetTodoTask(ctx context.Context, guid string) (*larktask.Task, error) {
	n := f.active.Add(1)
	defer f.active.Add(-1)
	for p := f.peak.Load(); n > p && !f.peak.CompareAndSwap(p, n); p = f.peak.Load() {
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(40 * time.Millisecond):
	}
	if guid == "guid-7" {
		return nil, errors.New("one task is inaccessible")
	}
	return &larktask.Task{Guid: strPtr(guid), Status: strPtr("todo")}, nil
}

func TestAbeeDailyStatusChecksNinetyTasksWithinBoundedPreparation(t *testing.T) {
	end := time.Now()
	rows := &abeeTodoStatusCandidatesFake{}
	for i := 0; i < 90; i++ {
		rows.items = append(rows.items, repo.AbeeTodoItem{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: fmt.Sprintf("guid-%d", i)})
	}
	getter := &dailySlowTaskGetter{}
	s := &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: &abeeDailyTodoStatusSnapshotFake{}}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	change, err := s.prepare(ctx, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end})
	if err != nil || ctx.Err() != nil || len(change.current) != 90 {
		t.Fatalf("preparation did not finish complete candidate coverage: count=%d err=%v deadline=%v", len(change.current), err, ctx.Err())
	}
	for i, fact := range change.current {
		want := "todo"
		if i == 7 {
			want = "unverified"
		}
		if fact.ItemID != rows.items[i].ID || fact.Status != want {
			t.Fatalf("task order or failure isolation lost at %d: %+v", i, fact)
		}
	}
	if peak := getter.peak.Load(); peak < 2 || peak > 4 || getter.active.Load() != 0 {
		t.Fatalf("unbounded or serial task checking: peak=%d active=%d", peak, getter.active.Load())
	}
	short, stop := context.WithCancel(context.Background())
	stop()
	if _, err := s.prepare(short, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}); !errors.Is(err, context.Canceled) || getter.active.Load() != 0 {
		t.Fatalf("cancelled preparation retained workers or returned partial facts: %v active=%d", err, getter.active.Load())
	}
	s.checkConcurrency = 17
	if _, err := s.prepare(context.Background(), repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}); err == nil {
		t.Fatal("unbounded Task check concurrency accepted")
	}
}

type abeeTodoStatusCandidatesFake struct {
	items []repo.AbeeTodoItem
	bad   bool
}

func (f *abeeTodoStatusCandidatesFake) ListStatusCandidates(_ context.Context, env, app, chat, kind, debug string,
	end time.Time, after repo.AbeeTodoStatusCursor, limit int,
) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error) {
	start := 0
	if after.ID != "" {
		for start < len(f.items) && f.items[start].ID != after.ID {
			start++
		}
		start++
	}
	if start > len(f.items) {
		return nil, after, false, errors.New("cursor missing")
	}
	stop := start + limit
	if stop > len(f.items) {
		stop = len(f.items)
	}
	items := f.items[start:stop]
	if f.bad && len(items) > 0 {
		items[0].ChatID = "oc_foreign"
	}
	next := after
	if len(items) > 0 {
		last := items[len(items)-1]
		next = repo.AbeeTodoStatusCursor{RecognizedAt: last.RecognizedAt, ID: last.ID}
	}
	return items, next, stop == len(f.items), nil
}

type abeeTodoStatusTaskGetterFake struct {
	tasks map[string]*larktask.Task
	reads []string
}

func (f *abeeTodoStatusTaskGetterFake) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	f.reads = append(f.reads, guid)
	if task := f.tasks[guid]; task != nil {
		return task, nil
	}
	return nil, errors.New("not readable")
}

func TestCollectAbeeTodoStatusFactsUsesRemoteTruthAndLocalCancellation(t *testing.T) {
	end := time.Date(2026, 10, 20, 8, 30, 0, 0, time.UTC)
	scope := AbeeTodoStatusScope{Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}
	item := func(id, status, guid string, offset int) repo.AbeeTodoItem {
		return repo.AbeeTodoItem{ID: id, Environment: scope.Environment, AppID: scope.AppID,
			ChatID: scope.ChatID, RunKind: scope.RunKind, SourceMessageID: "om_" + id,
			RecognizedAt: end.Add(time.Duration(offset) * time.Minute), Status: status, TaskGUID: guid}
	}
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{
		item("1", "CREATED", "guid-done", -5), item("2", "COMPLETED", "guid-reopened", -4),
		item("3", "CANCELLED", "", -3), item("4", "CREATED", "guid-unreadable", -2),
		item("5", "CREATE_UNKNOWN", "", -1),
	}}
	getter := &abeeTodoStatusTaskGetterFake{tasks: map[string]*larktask.Task{
		"guid-done":     {Guid: strPtr("guid-done"), Status: strPtr("done")},
		"guid-reopened": {Guid: strPtr("guid-reopened"), Status: strPtr("todo")},
	}}
	facts, err := CollectAbeeTodoStatusFacts(context.Background(), rows, getter, scope, end.Add(time.Minute), 5)
	if err != nil || len(facts) != 5 {
		t.Fatalf("facts=%+v err=%v", facts, err)
	}
	want := []string{"done", "todo", "cancelled", "unverified", "unverified"}
	for i, fact := range facts {
		if fact.Status != want[i] || fact.ItemID != rows.items[i].ID || fact.CheckedAt.IsZero() {
			t.Fatalf("fact %d=%+v want status %s", i, fact, want[i])
		}
	}
	if len(getter.reads) != 3 {
		t.Fatalf("remote read count=%d want 3", len(getter.reads))
	}
	if _, err := CollectAbeeTodoStatusFacts(context.Background(), rows, getter, scope, end.Add(time.Minute), 4); err == nil {
		t.Fatal("partial candidate page was accepted as complete")
	}
	rows.bad = true
	if _, err := CollectAbeeTodoStatusFacts(context.Background(), rows, getter, scope, end.Add(time.Minute), 5); err == nil {
		t.Fatal("cross-chat candidate was accepted")
	}
}
