package bugprogress

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	store "gateai_aicp/apps/data-platform/internal/database/postgres/repository/bugprogress"
	backend "gateai_aicp/apps/data-platform/internal/platform/backend"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

type fakeStore struct {
	Repository
	job       *store.Job
	saved     *bugv1.ResultRequest
	saveErr   error
	completed bool
	retries   []string
	triggers  []store.Trigger
	run       *store.ScanRun
	pages     []bugv1.ScanResponse
}

func (f *fakeStore) Ready(context.Context) error { return nil }
func (f *fakeStore) Claim(context.Context, time.Duration) (*store.Job, error) {
	j := *f.job
	j.Request = f.saved
	return &j, nil
}
func (f *fakeStore) SaveRequest(_ context.Context, _ store.Job, r bugv1.ResultRequest) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = &r
	return nil
}
func (f *fakeStore) Complete(context.Context, store.Job, bugv1.ResultRequest, string) error {
	f.completed = true
	return nil
}
func (f *fakeStore) Retry(_ context.Context, _ store.Job, code string) error {
	f.retries = append(f.retries, code)
	return nil
}
func (f *fakeStore) Enqueue(_ context.Context, tr store.Trigger) (bool, error) {
	f.triggers = append(f.triggers, tr)
	return true, nil
}
func (f *fakeStore) BeginScan(context.Context, string, time.Time, string, time.Duration) (*store.ScanRun, error) {
	return f.run, nil
}
func (f *fakeStore) CommitScanPage(_ context.Context, _ store.ScanRun, p bugv1.ScanResponse, _ time.Duration) error {
	f.pages = append(f.pages, p)
	return nil
}

type fakeBackend struct {
	Backend
	context  bugv1.Context
	reads    int
	requests []bugv1.ResultRequest
	putErr   error
	scan     func(bugv1.ScanRequest) (bugv1.ScanResponse, error)
}

func (f *fakeBackend) GetBugContext(context.Context, string, map[string]string) (bugv1.Context, error) {
	f.reads++
	return f.context, nil
}
func (f *fakeBackend) PutBugResult(_ context.Context, _ string, r bugv1.ResultRequest, _ map[string]string) (bugv1.ResultResponse, error) {
	f.requests = append(f.requests, r)
	return bugv1.ResultResponse{ResultID: "result", EngineGeneration: r.EngineGeneration}, f.putErr
}
func (f *fakeBackend) ScanBugs(_ context.Context, r bugv1.ScanRequest, _ map[string]string) (bugv1.ScanResponse, error) {
	return f.scan(r)
}
func workerFixture(t *testing.T) (*Service, *fakeStore, *fakeBackend) {
	c := ruleContext()
	c.FetchedAt = c.CreatedAt
	s := &fakeStore{job: &store.Job{ID: "job", BugID: c.BugID, WorkspaceID: c.WorkspaceID, Revision: c.ProgressRevision, Generation: 5, Cause: bugv1.CauseFieldChanged}}
	b := &fakeBackend{context: c}
	svc, err := New(s, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return c.CreatedAt.Add(time.Hour) }
	return svc, s, b
}
func TestBugWorkerFreezesResponseLostRetry(t *testing.T) {
	svc, s, b := workerFixture(t)
	b.putErr = errors.New("response lost")
	if _, err := svc.RunOne(t.Context()); err == nil || s.saved == nil || s.completed {
		t.Fatal("must persist before ambiguous HTTP result")
	}
	first := b.requests[0]
	b.putErr = nil
	svc.now = func() time.Time { return first.Result.EvaluatedAt.Add(24 * time.Hour) }
	if _, err := svc.RunOne(t.Context()); err != nil || !s.completed {
		t.Fatal(err)
	}
	if b.reads != 1 || !reflect.DeepEqual(first, b.requests[1]) {
		t.Fatalf("retry changed request: %+v", b.requests)
	}
}
func TestBugWorkerSourceChangesAndPersistenceFailure(t *testing.T) {
	t.Run("save failure", func(t *testing.T) {
		svc, s, b := workerFixture(t)
		s.saveErr = errors.New("db down")
		if _, err := svc.RunOne(t.Context()); err == nil || len(b.requests) != 0 {
			t.Fatal("must not PUT an unpersisted result")
		}
	})
	t.Run("new source", func(t *testing.T) {
		svc, s, b := workerFixture(t)
		b.context.ProgressRevision++
		b.context.WorkspaceID = "new-space"
		if _, err := svc.RunOne(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(b.requests) != 0 || len(s.triggers) != 1 || s.triggers[0].WorkspaceID != "new-space" || s.triggers[0].Cause != bugv1.CauseFieldChanged {
			t.Fatal(s.triggers)
		}
	})
	t.Run("same revision wrong space", func(t *testing.T) {
		svc, _, b := workerFixture(t)
		b.context.WorkspaceID = "wrong"
		if _, err := svc.RunOne(t.Context()); err == nil || len(b.requests) != 0 {
			t.Fatal("canonical scope mismatch accepted")
		}
	})
	t.Run("conflict", func(t *testing.T) {
		svc, s, b := workerFixture(t)
		b.putErr = backend.ErrBugProgressConflict
		if _, err := svc.RunOne(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(s.triggers) != 1 || s.triggers[0].Key == s.job.ID || s.completed {
			t.Fatal("conflict needs a new generation")
		}
	})
	t.Run("scan midnight remains delayed", func(t *testing.T) {
		svc, s, b := workerFixture(t)
		s.job.Cause = bugv1.CauseScan
		b.context.Status = "suspended"
		start := b.context.CreatedAt.AddDate(0, 0, -20)
		b.context.LastSuspendedAt = &start
		if _, err := svc.RunOne(t.Context()); err != nil {
			t.Fatal(err)
		}
		if b.requests[0].TriggerCause != bugv1.CauseSuspendedDay {
			t.Fatal("scan must not bypass 08:00")
		}
	})
}
func TestBugWorkerSuspensionBoundaryAndCompensation(t *testing.T) {
	for _, cause := range []string{bugv1.CauseSuspendedDay, bugv1.CauseScan} {
		t.Run(cause, func(t *testing.T) {
			svc, s, b := workerFixture(t)
			s.job.Cause = cause
			b.context.Status = "suspended"
			start := instant("2026-12-17T07:55:37+08:00")
			b.context.LastSuspendedAt = &start
			boundary := start.Add(14 * 24 * time.Hour)
			svc.now = func() time.Time { return boundary }
			if _, err := svc.RunOne(t.Context()); err != nil {
				t.Fatal(err)
			}
			first := b.requests[0].Result
			if first.Urgency != "GREEN" || first.NextEvaluationAt == nil {
				t.Fatalf("boundary result: %+v", first)
			}
			// Run the scheduled next generation through the real worker and rule evaluator.
			s.saved = nil
			s.completed = false
			s.job.Generation++
			svc.now = func() time.Time { return *first.NextEvaluationAt }
			if _, err := svc.RunOne(t.Context()); err != nil {
				t.Fatal(err)
			}
			last := b.requests[1]
			if !s.completed || last.Result.Urgency != "YELLOW" || !last.Result.ActionRequired || last.Result.NextEvaluationAt != nil || last.TriggerCause != bugv1.CauseSuspendedDay {
				t.Fatalf("must update immediately while retaining Abee delivery policy: %+v", last)
			}
		})
	}
}

func TestBugScannerCheckpointsOnlyAcceptedPages(t *testing.T) {
	svc, s, b := workerFixture(t)
	now := svc.now()
	s.run = &store.ScanRun{ID: "run", Owner: "owner", ScanAt: now, Cursor: "a", UpperBound: "z"}
	calls := 0
	b.scan = func(r bugv1.ScanRequest) (bugv1.ScanResponse, error) {
		calls++
		if !r.ScanAt.Equal(now) || r.UpperBound != "z" {
			t.Fatal(r)
		}
		if calls == 1 {
			if r.Cursor != "a" {
				t.Fatal(r)
			}
			return bugv1.ScanResponse{ScanAt: now, UpperBound: "z", NextCursor: "b", Items: []bugv1.ScanCandidate{{BugID: "b", WorkspaceID: "space", ProgressRevision: 1}}}, nil
		}
		if r.Cursor != "b" {
			t.Fatal(r)
		}
		return bugv1.ScanResponse{}, errors.New("backend down")
	}
	if err := svc.Scan(t.Context(), "owner", 200); err == nil || len(s.pages) != 1 || s.pages[0].NextCursor != "b" {
		t.Fatal("checkpoint advanced past failing page")
	}
}
