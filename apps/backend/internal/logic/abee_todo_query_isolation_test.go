package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type todoBoundedQueryGetter struct {
	t    *testing.T
	mode string
}

func (f todoBoundedQueryGetter) GetTodoTask(ctx context.Context, guid string) (*larktask.Task, error) {
	if guid == "slow" {
		if f.mode == "panic" {
			panic("unavailable isolated remote response")
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 3*time.Second {
			f.t.Error("remote task has no independent bounded read deadline")
			return nil, errors.New("unbounded request")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	status := "todo"
	created := "1793617200000"
	return &larktask.Task{Guid: &guid, Status: &status, CreatedAt: &created}, nil
}
func TestTodoQueryRemoteFailureDoesNotBlockIndependentItems(t *testing.T) {
	for _, mode := range []string{"timeout", "panic"} {
		t.Run(mode, func(t *testing.T) {
			defer func() {
				if recover() != nil {
					t.Fatal("remote panic escaped and blocked remaining task facts")
				}
			}()
			now := time.Now()
			scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", cutoff: now, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}}
			var rows []repo.AbeeTodoItem
			for _, id := range []string{"slow", "healthy"} {
				rows = append(rows, repo.AbeeTodoItem{ID: id, TaskGUID: id, Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-time.Minute)})
			}
			start := time.Now()
			out, err := readAbeeTodoQueryPage(context.Background(), scope, &todoQueryRowsFake{items: rows}, todoBoundedQueryGetter{t, mode}, repo.AbeeTodoStatusCursor{}, 20, now)
			if err != nil || len(out.Items) != 2 || out.Items[0].Status != "unverified" || out.Items[1].Status != "todo" || time.Since(start) > 3*time.Second {
				t.Fatalf("healthy fact blocked: %+v error=%v elapsed=%v", out, err, time.Since(start))
			}
		})
	}
}
func TestTodoQueryReturnsActualCreationSeparatelyFromBufferBoundary(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", cutoff: now, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}}
	row := repo.AbeeTodoItem{ID: "healthy", TaskGUID: "healthy", Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(-time.Hour)}
	out, err := readAbeeTodoQueryPage(context.Background(), scope, &todoQueryRowsFake{items: []repo.AbeeTodoItem{row}}, todoBoundedQueryGetter{t, ""}, repo.AbeeTodoStatusCursor{}, 20, now)
	if err != nil || len(out.Items) != 1 {
		t.Fatal(out, err)
	}
	raw, _ := json.Marshal(out.Items[0])
	var wire map[string]any
	json.Unmarshal(raw, &wire)
	if wire["task_created_at"] != "2026-11-02T19:00:00+08:00" {
		t.Fatalf("actual remote creation omitted or inferred from create_after: %s", raw)
	}
}

func TestTodoCreatedSinceUsesActualRemoteCreationNotRecognition(t *testing.T) {
	now := time.Date(2026, 11, 2, 20, 0, 0, 0, abeeDailyZone)
	since := now.Add(-2 * time.Hour)
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", cutoff: now, createdSince: since, newestFirst: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}}
	var rows []repo.AbeeTodoItem
	for _, id := range []string{"healthy", "old", "missing", "queued"} {
		rows = append(rows, repo.AbeeTodoItem{ID: id, TaskGUID: id, Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-8 * time.Hour)})
	}
	rows[3].Status = "PENDING"
	reader := &todoQueryRowsFake{items: rows}
	out, err := readAbeeTodoQueryPage(context.Background(), scope, reader, todoCreatedQueryGetter{}, repo.AbeeTodoStatusCursor{}, 20, now)
	if err != nil || len(out.Items) != 1 || out.Items[0].ID != "healthy" || out.UnverifiedCount != 1 || !reader.got.NewestFirst {
		t.Fatalf("creation filter/order was guessed from other clocks: %+v filter=%+v error=%v", out, reader.got, err)
	}
	changed := scope
	changed.createdSince = since.Add(time.Minute)
	if abeeTodoQueryScopeDigest(changed) == abeeTodoQueryScopeDigest(scope) {
		t.Fatal("cursor accepts a different creation-time scope")
	}
	changed = scope
	changed.newestFirst = false
	if abeeTodoQueryScopeDigest(changed) == abeeTodoQueryScopeDigest(scope) {
		t.Fatal("cursor accepts different ordering")
	}
}

type todoCreatedQueryGetter struct{}

func (todoCreatedQueryGetter) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	status := "todo"
	stamp := "1793617200000"
	if guid == "old" {
		stamp = "1793581200000"
	}
	task := &larktask.Task{Guid: &guid, Status: &status}
	if guid != "missing" {
		task.CreatedAt = &stamp
	}
	return task, nil
}
func TestTodoQueryLatestOrderKeepsStableScopedPagination(t *testing.T) {
	db := tasklistPipelineDB(t)
	store := repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		item := repo.AbeeTodoItem{Environment: "test", AppID: "query-latest", ChatID: "oc_a", MembershipGeneration: 1, SourceMessageID: []string{"om_older", "om_middle", "om_latest"}[i], SourceItemKey: "one", SourceVersion: "v", RunKind: "daily", Summary: "检查记录", AssigneeOpenID: "ou_me", RecognizedAt: now.Add(time.Duration(i-4) * time.Hour), CreateAfter: now.Add(time.Hour), DueDate: now.Add(24 * time.Hour).Format(time.DateOnly)}
		if ok, err := store.Enqueue(context.Background(), item); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	filter := repo.AbeeTodoQueryFilter{Environment: "test", AppID: "query-latest", Groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, Cutoff: now, Limit: 2, IncludeDebug: true, NewestFirst: true}
	first, cursor, more, err := store.ListQueryCandidates(context.Background(), filter)
	if err != nil || len(first) != 2 || !more || first[0].SourceMessageID != "om_latest" || first[1].SourceMessageID != "om_middle" {
		t.Fatalf("newest page: %+v %v %v", first, more, err)
	}
	filter.After = cursor
	last, _, more, err := store.ListQueryCandidates(context.Background(), filter)
	if err != nil || more || len(last) != 1 || last[0].SourceMessageID != "om_older" {
		t.Fatalf("continuation duplicated or omitted scoped rows: %+v %v %v", last, more, err)
	}
}

func TestTodoRestrictedQueryAppliesActualCreationFilter(t *testing.T) {
	now := time.Now()
	since := now.Add(-time.Hour).In(abeeDailyZone).Format(time.RFC3339)
	guid, status, created := "healthy", "todo", fmt.Sprint(now.Add(-time.Minute).UnixMilli())
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"请核对本群最近一小时创建的待办"}`}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
	p := &restrictedTodoPlannerFake{plan: `{"schema_version":"1","action":"read","view":"current_group","status":"all","task_created_since":"` + since + `"}`, snapshot: []map[string]any{{"type": "ai"}}}
	rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", TaskGUID: guid, Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_here", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-8 * time.Hour)}}}
	got, err := runAbeeTodoRestrictedQuery(context.Background(), p, f, f, f, rows, &todoQueryRemoteFake{task: &larktask.Task{Guid: &guid, Status: &status, CreatedAt: &created}}, "test", "app", "om_ask", "oc_here", "ou_me", []byte("local-disposable-test-key"), time.Minute)
	if err != nil || !strings.Contains(got, "实际创建") || !strings.Contains(got, now.Add(-time.Minute).In(abeeDailyZone).Format("01-02 15:04")) || !rows.got.NewestFirst {
		t.Fatalf("restricted time query unavailable or mislabels clocks: %s %v", got, err)
	}
}

func TestTodoQueryCreationTimeValidation(t *testing.T) {
	now := time.Date(2026, 11, 2, 20, 0, 0, 0, abeeDailyZone)
	for _, raw := range []string{"bad", "2026-11-02T15:00:00Z", "2026-11-02T15:00:00+09:00", "2026-11-03T15:00:00+08:00"} {
		if _, err := ParseAbeeTodoQueryCreatedSince(raw, now); err == nil {
			t.Errorf("invalid lower bound accepted: %s", raw)
		}
	}
	if got, err := ParseAbeeTodoQueryCreatedSince("2026-11-02T15:00:00+08:00", now); err != nil || got.Hour() != 15 {
		t.Fatal(got, err)
	}
}

type todoMalformedCreationGetter struct{}

func (todoMalformedCreationGetter) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	status, stamp := "todo", "not-a-timestamp"
	return &larktask.Task{Guid: &guid, Status: &status, CreatedAt: &stamp}, nil
}
func TestTodoMalformedOptionalCreationDoesNotHideVerifiedState(t *testing.T) {
	fact, err := ReadAbeeTodoTaskFact(context.Background(), todoMalformedCreationGetter{}, "healthy", time.Now())
	if err != nil || fact.Status != AbeeTodoRemoteOpen || !fact.CreatedAt.IsZero() {
		t.Fatalf("optional malformed clock blocks unrelated verified status: %+v %v", fact, err)
	}
}
func TestTodoQueryParentCancellationStopsPage(t *testing.T) {
	now := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", cutoff: now, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}}
	row := repo.AbeeTodoItem{ID: "healthy", TaskGUID: "healthy", Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-time.Minute)}
	out, err := readAbeeTodoQueryPage(ctx, scope, &todoQueryRowsFake{items: []repo.AbeeTodoItem{row}}, todoBoundedQueryGetter{t, ""}, repo.AbeeTodoStatusCursor{}, 20, now)
	if !errors.Is(err, context.Canceled) || len(out.Items) != 0 {
		t.Fatalf("parent cancellation ignored: %+v %v", out, err)
	}
}

func TestTodoRestrictedAmbiguousKindClarifiesBeforeReadingFacts(t *testing.T) {
	now := time.Now()
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"我的待办有哪些"}`}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
	planner := &restrictedTodoPlannerFake{plan: `{"schema_version":"1","action":"clarify","view":"mine","status":"all"}`, snapshot: []map[string]any{{"type": "ai"}}}
	rows := &todoQueryRowsFake{}
	got, err := runAbeeTodoRestrictedQuery(context.Background(), planner, f, f, f, rows, &todoQueryRemoteFake{}, "test", "app", "om_ask", "oc_here", "ou_me", []byte("local-disposable-test-key"), time.Minute)
	if err != nil || !strings.Contains(got, "Lark") || !strings.Contains(got, "Codrive") || rows.got.Environment != "" {
		t.Fatalf("ambiguous kind guessed or read facts: %q %v rows=%+v", got, err, rows.got)
	}
}

type todoParallelQueryGetter struct {
	active atomic.Int32
	peak   atomic.Int32
}

func (f *todoParallelQueryGetter) GetTodoTask(ctx context.Context, guid string) (*larktask.Task, error) {
	n := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		old := f.peak.Load()
		if old >= n || f.peak.CompareAndSwap(old, n) {
			break
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Millisecond):
	}
	status, created := "todo", "1793617200000"
	return &larktask.Task{Guid: &guid, Status: &status, CreatedAt: &created}, nil
}
func TestTodoQueryBoundedParallelFactsPreserveOrder(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", cutoff: now, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}}
	var rows []repo.AbeeTodoItem
	for i := 0; i < 20; i++ {
		id := fmt.Sprint(i)
		rows = append(rows, repo.AbeeTodoItem{ID: id, TaskGUID: id, Status: "CREATED", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, RunKind: "daily", RecognizedAt: now.Add(-time.Minute)})
	}
	getter := &todoParallelQueryGetter{}
	out, err := readAbeeTodoQueryPage(context.Background(), scope, &todoQueryRowsFake{items: rows}, getter, repo.AbeeTodoStatusCursor{}, 20, now)
	if err != nil || len(out.Items) != 20 || getter.peak.Load() < 2 || getter.peak.Load() > 4 {
		t.Fatalf("page reads serially or without bounded concurrency: peak=%d count=%d err=%v", getter.peak.Load(), len(out.Items), err)
	}
	for i, item := range out.Items {
		if item.ID != fmt.Sprint(i) || item.Status != "todo" {
			t.Fatal("parallel facts reordered or lost", out.Items)
		}
	}
}
