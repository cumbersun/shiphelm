package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The real repository honors request cancellation; the historical fake did not.
type interruptedConversationRepo struct {
	fakeConversationRepo
	cleared atomic.Int32
	version int64
}

func (f *interruptedConversationRepo) Save(ctx context.Context, c, u, p, thread string, pending *PendingInterrupt) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return f.fakeConversationRepo.Save(ctx, c, u, p, thread, pending)
}
func (f *interruptedConversationRepo) ClearInterruptedThread(ctx context.Context, c, u, p, expected, version string) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.thread != expected || version != fmt.Sprint(f.version) {
		return false, nil
	}
	f.version++
	f.thread = ""
	f.pending = nil
	f.cleared.Add(1)
	return true, nil
}
func TestConversationCancelledRunDoesNotPoisonRestartOrOverwriteNewerThread(t *testing.T) {
	for _, newer := range []bool{false, true} {
		t.Run(fmt.Sprint(newer), func(t *testing.T) {
			repository := &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "busy-original"}}
			entered := make(chan struct{})
			var originalCalls atomic.Int32
			var newThreads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == limenAPIPrefix+"/threads" {
					newThreads.Add(1)
					fmt.Fprint(w, `{"thread_id":"fresh-next"}`)
					return
				}
				if strings.Contains(r.URL.Path, "busy-original") {
					if originalCalls.Add(1) > 1 {
						w.WriteHeader(409)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "event: metadata\ndata: {\"run_id\":\"old-run\"}\n\n")
					w.(http.Flusher).Flush()
					close(entered)
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
						t.Error("old stream did not disconnect")
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"next\"},{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
			}))
			defer server.Close()
			first := newClientWithRepo(t, server, repository)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			finished := make(chan error, 1)
			input := AskInput{ConversationID: "oc_one\x00ou_one", UserID: "user-one", Prompt: "read-only query"}
			go func() { _, e := first.Ask(ctx, input); finished <- e }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("first run did not start")
			}
			if newer {
				repository.mu.Lock()
				repository.thread = "newer-from-other-instance"
				repository.version++
				repository.mu.Unlock()
			}
			cancel()
			if e := <-finished; e == nil {
				t.Fatal("cancelled call unexpectedly succeeded")
			}
			// A new instance must never hydrate the interrupted busy thread again.
			second := newClientWithRepo(t, server, repository)
			input.Prompt = "next"
			nextCtx, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			reply, e := second.Ask(nextCtx, input)
			if e != nil || reply != "ok" || originalCalls.Load() != 1 {
				t.Fatalf("restart reused interrupted run: reply=%q old_calls=%d err=%v", reply, originalCalls.Load(), e)
			}
			if newer {
				if newThreads.Load() != 0 || repository.cleared.Load() != 0 {
					t.Fatal("old cancellation overwrote newer instance mapping")
				}
			} else if newThreads.Load() != 1 || repository.cleared.Load() != 1 {
				t.Fatal("cancelled mapping was not conditionally cleared")
			}
		})
	}
}

func (f *interruptedConversationRepo) LoadVersion(ctx context.Context, c, u, p string) (string, *PendingInterrupt, string, error) {
	thread, pending, err := f.Load(ctx, c, u, p)
	f.mu.Lock()
	defer f.mu.Unlock()
	return thread, pending, fmt.Sprint(f.version), err
}
func (f *interruptedConversationRepo) SaveVersion(ctx context.Context, c, u, p, thread string, pending *PendingInterrupt) (string, error) {
	if err := f.Save(ctx, c, u, p, thread, pending); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version++
	return fmt.Sprint(f.version), nil
}

func TestInterruptedCleanupDoesNotEraseNewTicketOnSameThread(t *testing.T) {
	ticket := &PendingInterrupt{Kind: PendingConfirmation}
	repository := &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "same-thread", pending: ticket}, version: 2}
	store := newConversationStore()
	store.repo = repository
	entry := &conversation{threadID: "", version: "1", hydrated: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !store.clearInterrupted(ctx, conversationKey{"oc_one\x00ou_one", "platform-user"}, entry, "same-thread") {
		t.Fatal("versioned cleanup not used")
	}
	if repository.thread != "same-thread" || repository.pending != ticket || repository.cleared.Load() != 0 || entry.hydrated {
		t.Fatal("old cancellation erased or cached over a newer ticket")
	}
}

func TestCancelledApprovalNudgeDoesNotHideInFlightRun(t *testing.T) {
	repository := &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "busy-original"}}
	entered := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"确认\"},{\"type\":\"ai\",\"content\":\"当前没有待确认的操作。\"}]}\n\n")
			return
		}
		fmt.Fprint(w, "event: metadata\ndata: {\"run_id\":\"approved-may-be-running\"}\n\n")
		w.(http.Flusher).Flush()
		close(entered)
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			t.Error("nudge connection not released")
		}
	}))
	defer server.Close()
	client := newClientWithRepo(t, server, repository)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, e := client.Ask(ctx, AskInput{ConversationID: "oc_one\x00ou_one", UserID: "user-one", Prompt: "确认", Approvals: []ConfirmationTicket{{Tool: "codrive.bug.save", ConfirmToken: nudgeToken}}})
		done <- e
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("nudge not started")
	}
	cancel()
	e := <-done
	if !errors.Is(e, errRunMayBeInFlight) || repository.cleared.Load() != 1 || calls.Load() != 2 {
		t.Fatalf("uncertain approved run hidden or replayed: err=%v cleanup=%d calls=%d", e, repository.cleared.Load(), calls.Load())
	}
}

// Service resolves a confirmation ticket before entering the per-conversation
// gate. Invalidating hydration on interruption must synchronize with that read.
func TestInterruptedCleanupConcurrentPendingLookup(t *testing.T) {
	repository := &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "newer-thread"}, version: 2}
	store := newConversationStore()
	store.repo = repository
	key := conversationKey{chat: "oc_one\x00ou_one", user: "user-one"}
	entry := &conversation{hydrated: true, version: "1"}
	store.entries[key] = entry
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 400; i++ {
			store.pendingForResolved(context.Background(), key)
		}
	}()
	close(start)
	for i := 0; i < 400; i++ {
		store.clearInterrupted(context.Background(), key, entry, "old-thread")
	}
	<-done
	if entry.hydrated || repository.cleared.Load() != 0 {
		t.Fatal("newer mapping should invalidate only this cached entry")
	}
}

func TestConversationHydrateConcurrentPendingLookup(t *testing.T) {
	repository := &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "saved-thread"}, version: 2}
	store := newConversationStore()
	store.repo = repository
	key := conversationKey{chat: "oc_one\x00ou_one", user: "user-one"}
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 400; i++ {
			store.pendingForResolved(context.Background(), key)
		}
	}()
	close(start)
	for i := 0; i < 400; i++ {
		entry := &conversation{}
		store.mu.Lock()
		store.entries[key] = entry
		store.mu.Unlock()
		store.hydrate(context.Background(), key, entry)
	}
	<-done
}

type delayedHydrateRepo struct {
	*interruptedConversationRepo
	entered chan struct{}
	release chan struct{}
}

func (r *delayedHydrateRepo) LoadVersion(ctx context.Context, c, u, p string) (string, *PendingInterrupt, string, error) {
	close(r.entered)
	select {
	case <-r.release:
		return r.interruptedConversationRepo.LoadVersion(ctx, c, u, p)
	case <-ctx.Done():
		return "", nil, "", ctx.Err()
	}
}

func TestHydrationPublishesPendingOnlyAfterDatabaseRead(t *testing.T) {
	ticket := &PendingInterrupt{Kind: PendingConfirmation}
	repository := &delayedHydrateRepo{interruptedConversationRepo: &interruptedConversationRepo{fakeConversationRepo: fakeConversationRepo{thread: "saved", pending: ticket}, version: 2}, entered: make(chan struct{}), release: make(chan struct{})}
	store := newConversationStore()
	store.repo = repository
	key := conversationKey{chat: "oc_one\x00ou_one", user: "user-one"}
	entry := &conversation{}
	store.entries[key] = entry
	done := make(chan struct{})
	go func() { defer close(done); store.hydrate(context.Background(), key, entry) }()
	defer func() { close(repository.release); <-done }()
	receive(t, repository.entered)
	if got := store.pendingForResolved(context.Background(), key); got != ticket {
		t.Fatal("in-flight hydration was advertised as loaded and hid the saved confirmation")
	}
}

func TestFailedHydrationRemainsRetryable(t *testing.T) {
	ticket := &PendingInterrupt{Kind: PendingConfirmation}
	repository := &fakeConversationRepo{loadErr: errors.New("temporary storage error")}
	store := newConversationStore()
	store.repo = repository
	key := conversationKey{chat: "oc_one\x00ou_one", user: "user-one"}
	entry := &conversation{}
	store.entries[key] = entry
	store.hydrate(context.Background(), key, entry)
	if entry.hydrated {
		t.Fatal("failed database load must not permanently cache an empty state")
	}
	repository.mu.Lock()
	repository.loadErr, repository.pending, repository.thread = nil, ticket, "recovered-thread"
	repository.mu.Unlock()
	store.hydrate(context.Background(), key, entry)
	if !entry.hydrated || entry.threadID != "recovered-thread" || store.pendingForResolved(context.Background(), key) != ticket {
		t.Fatal("healthy retry did not recover the saved mapping and confirmation")
	}
}
