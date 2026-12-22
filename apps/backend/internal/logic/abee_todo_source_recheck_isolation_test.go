package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type isolationSourceStore struct {
	sources         []repo.AbeeTodoSourceRecheck
	mu              sync.Mutex
	codes           map[string]string
	finishCancelled atomic.Bool
	failReceipt     string
	panicReceipt    bool
}

func (f *isolationSourceStore) ClaimSourceRechecks(context.Context, repo.AbeeTodoSourceRecheckScope) ([]repo.AbeeTodoSourceRecheck, error) {
	return f.sources, nil
}
func (f *isolationSourceStore) CancelRecheckedSource(context.Context, repo.AbeeTodoSourceRecheck, time.Duration) (bool, error) {
	return true, nil
}
func (f *isolationSourceStore) FinishSourceRecheck(ctx context.Context, s repo.AbeeTodoSourceRecheck, code string) (bool, error) {
	if ctx.Err() != nil {
		f.finishCancelled.Store(true)
		return false, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[s.SourceMessageID] = code
	if s.SourceMessageID == f.failReceipt {
		if f.panicReceipt {
			panic("injected receipt panic")
		}
		return false, fmt.Errorf("injected receipt failure")
	}
	return true, nil
}

type isolationSourceReader struct{ failRead, recalled string }

func (f isolationSourceReader) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	if id == f.failRead {
		return nil, fmt.Errorf("injected read failure")
	}
	return []larkopenapi.ChatMessage{{MessageID: id, ChatID: "oc_a", Deleted: id == f.recalled}}, nil
}
func isolationSourceFixture(n int) (*isolationSourceStore, repo.AbeeTodoSourceRecheckScope) {
	s := &isolationSourceStore{codes: map[string]string{}}
	for i := 0; i < n; i++ {
		s.sources = append(s.sources, repo.AbeeTodoSourceRecheck{Environment: "test", AppID: "app", ChatID: "oc_a", SourceMessageID: fmt.Sprintf("om_%d", i), MembershipGeneration: 1, Revision: 1})
	}
	return s, repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, MembershipMaxAge: time.Minute, Interval: time.Minute, Limit: n}
}
func TestAbeeTodoSourceRecheckSlowEditDoesNotBlockOtherSources(t *testing.T) {
	store, scope := isolationSourceFixture(8)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	slow := make(chan struct{})
	var healthy atomic.Int32
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, _ = RunAbeeTodoSourceRecheckTick(ctx, store, isolationSourceReader{}, scope, func(ctx context.Context, s repo.AbeeTodoSourceRecheck, _ larkopenapi.ChatMessage) error {
			if s.SourceMessageID == "om_0" {
				close(slow)
				<-ctx.Done()
				return ctx.Err()
			}
			healthy.Add(1)
			return nil
		})
	}()
	<-slow
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	<-timer.C
	got := healthy.Load()
	cancel()
	<-finished
	if got != 7 {
		t.Fatalf("slow source blocked healthy sources: completed=%d want7", got)
	}
	if store.finishCancelled.Load() {
		t.Fatal("cancelled context discarded durable source receipt")
	}
}

func TestAbeeTodoSourceRecheckTimeoutAndPanicReleaseOtherBranches(t *testing.T) {
	for _, mode := range []string{"timeout", "panic", "receipt", "receipt-panic"} {
		t.Run(mode, func(t *testing.T) {
			store, scope := isolationSourceFixture(8)
			var healthy atomic.Int32
			if mode == "receipt" || mode == "receipt-panic" {
				store.failReceipt = "om_0"
				store.panicReceipt = mode == "receipt-panic"
			}
			started := time.Now()
			result, e := runAbeeTodoSourceRecheckTick(context.Background(), store, isolationSourceReader{}, scope, 2, 80*time.Millisecond, func(ctx context.Context, s repo.AbeeTodoSourceRecheck, _ larkopenapi.ChatMessage) error {
				if s.SourceMessageID == "om_0" {
					switch mode {
					case "timeout":
						<-ctx.Done()
						return ctx.Err()
					case "panic":
						panic("injected test panic")
					}
				}
				healthy.Add(1)
				return nil
			})
			if e == nil || result.Claimed != 8 || result.Failed != 1 || time.Since(started) > time.Second {
				t.Fatalf("branch failure lost or wedged: %+v %v", result, e)
			}
			want := int32(7)
			if mode == "receipt" || mode == "receipt-panic" {
				want = 8
			}
			if healthy.Load() != want || len(store.codes) != 8 || store.finishCancelled.Load() {
				t.Fatalf("later sources or receipts lost: healthy=%d codes=%v", healthy.Load(), store.codes)
			}
			if mode == "timeout" && store.codes["om_0"] != "SOURCE_CHECK_TIMEOUT" {
				t.Fatal(store.codes)
			}
			if mode == "panic" && store.codes["om_0"] != "SOURCE_CHECK_PANIC" {
				t.Fatal(store.codes)
			}
		})
	}
}

func TestAbeeTodoSourceRecheckPostgresMixedFailuresStayFencedAndRetryable(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, name := range []string{"group_memberships", "group_todo_source_rechecks"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	now := time.Now().UTC()
	app, chat := "app", "oc_a"
	members := repo.NewAbeeGroupMembershipRepository(db)
	for _, at := range []time.Time{now.Add(-time.Hour), now} {
		if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, at); e != nil {
			t.Fatal(e)
		}
	}
	store := repo.NewAbeeTodoRepository(db)
	for i := 0; i < 8; i++ {
		ok, e := store.Enqueue(ctx, repo.AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "daily", SourceMessageID: fmt.Sprintf("om_%d", i), SourceItemKey: "one", SourceVersion: "v1", Summary: "核对记录", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(time.Hour)})
		if e != nil || !ok {
			t.Fatal(e)
		}
	}
	_, scope := isolationSourceFixture(8)
	var healthy atomic.Int32
	result, e := runAbeeTodoSourceRecheckTick(ctx, store, isolationSourceReader{failRead: "om_3", recalled: "om_4"}, scope, 3, 80*time.Millisecond, func(ctx context.Context, s repo.AbeeTodoSourceRecheck, _ larkopenapi.ChatMessage) error {
		switch s.SourceMessageID {
		case "om_0":
			<-ctx.Done()
			return ctx.Err()
		case "om_1":
			panic("injected edit panic")
		case "om_2":
			return fmt.Errorf("injected model failure")
		}
		healthy.Add(1)
		return nil
	})
	if e == nil || result.Claimed != 8 || result.Failed != 4 || result.Recalled != 1 || healthy.Load() != 3 {
		t.Fatalf("mixed batch wrong: %+v healthy=%d %v", result, healthy.Load(), e)
	}
	var rows []struct {
		SourceMessageID, SourceCheckError string
		SourceCheckRevision               int64
	}
	if e = db.Table("lark_abee_group_todo_sources").Order("source_message_id").Find(&rows).Error; e != nil {
		t.Fatal(e)
	}
	wants := []string{"SOURCE_CHECK_TIMEOUT", "SOURCE_CHECK_PANIC", "SOURCE_EDIT_FAILED", "SOURCE_READ_FAILED", "", "", "", ""}
	if len(rows) != 8 {
		t.Fatal("missing durable receipts", len(rows))
	}
	for i, r := range rows {
		if r.SourceCheckError != wants[i] || r.SourceCheckRevision != 1 {
			t.Fatalf("receipt %d: %+v", i, r)
		}
	}
	var cancelled int64
	db.Table("lark_abee_group_todos").Where("status='CANCELLED'").Count(&cancelled)
	if cancelled != 1 {
		t.Fatal("recall of separate source lost", cancelled)
	}
	// Advance only the disposable schema's attempt clock; this is not a shared-state reset.
	if e = db.Exec(`UPDATE lark_abee_group_todo_sources SET source_check_started_at=now()-interval '2 minutes'`).Error; e != nil {
		t.Fatal(e)
	}
	fresh := repo.NewAbeeTodoRepository(db)
	claims, e := fresh.ClaimSourceRechecks(ctx, scope)
	if e != nil || len(claims) != 7 {
		t.Fatal("failures not retryable after restart", len(claims), e)
	}
	for _, c := range claims {
		if c.Revision != 2 {
			t.Fatal("attempt fence lost")
		}
	}
	stale := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: app, ChatID: chat, SourceMessageID: "om_0", MembershipGeneration: 1, Revision: 1}
	if ok, e := fresh.FinishSourceRecheck(ctx, stale, ""); e != nil || ok {
		t.Fatal("stale receipt overwrote new retry", e)
	}
}
