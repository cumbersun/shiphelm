package bugprogress

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	store "gateai_aicp/apps/data-platform/internal/database/postgres/repository/bugprogress"
	backend "gateai_aicp/apps/data-platform/internal/platform/backend"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

type Repository interface {
	Ready(context.Context) error
	Enqueue(context.Context, store.Trigger) (bool, error)
	Claim(context.Context, time.Duration) (*store.Job, error)
	SaveRequest(context.Context, store.Job, bugv1.ResultRequest) error
	Complete(context.Context, store.Job, bugv1.ResultRequest, string) error
	Retry(context.Context, store.Job, string) error
	BeginScan(context.Context, string, time.Time, string, time.Duration) (*store.ScanRun, error)
	CommitScanPage(context.Context, store.ScanRun, bugv1.ScanResponse, time.Duration) error
}
type Backend interface {
	GetBugContext(context.Context, string, map[string]string) (bugv1.Context, error)
	PutBugResult(context.Context, string, bugv1.ResultRequest, map[string]string) (bugv1.ResultResponse, error)
	ScanBugs(context.Context, bugv1.ScanRequest, map[string]string) (bugv1.ScanResponse, error)
}
type Observer interface {
	ObserveBugCalculation(cause, outcome, code string, duration time.Duration)
	ObserveBugResult(state, rule, code string)
	ObserveBugScan(outcome, code string, duration time.Duration, scanAt, completedAt time.Time)
	ObserveBugScanPage(candidates int)
}
type Service struct {
	store    Repository
	backend  Backend
	now      func() time.Time
	observer Observer
}

func New(repository Repository, client Backend, observer Observer) (*Service, error) {
	if repository == nil || client == nil {
		return nil, errors.New("Bug progress store and Backend are required")
	}
	return &Service{store: repository, backend: client, observer: observer, now: func() time.Time { return time.Now().UTC() }}, nil
}
func (s *Service) Name() string                    { return "bug-progress" }
func (s *Service) Ready(ctx context.Context) error { return s.store.Ready(ctx) }

func (s *Service) IngestEvent(ctx context.Context, event bugv1.Event, traceparent string) error {
	if err := event.Validate(); err != nil {
		return err
	}
	_, err := s.store.Enqueue(ctx, store.Trigger{Key: "event:" + event.EventID, BugID: event.BugID, WorkspaceID: event.WorkspaceID, Revision: event.ProgressRevision, Cause: event.TriggerCause, Traceparent: strings.TrimSpace(traceparent)})
	return err
}

func (s *Service) RunOne(ctx context.Context) (bool, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	j, err := s.store.Claim(ctx, 2*time.Minute)
	if err != nil || j == nil {
		if err != nil && s.observer != nil {
			s.observer.ObserveBugCalculation("", "failed", "CLAIM_FAILED", time.Since(started))
		}
		return false, err
	}
	outcome, code := "failed", "COMPLETE_FAILED"
	defer func() {
		if s.observer != nil {
			s.observer.ObserveBugCalculation(j.Cause, outcome, code, time.Since(started))
		}
	}()
	fail := func(failureCode string, cause error) (bool, error) {
		retryErr := s.store.Retry(ctx, *j, failureCode)
		outcome, code = "retry", failureCode
		if retryErr != nil {
			outcome, code = "failed", "RETRY_PERSIST_FAILED"
		}
		return true, errors.Join(cause, retryErr)
	}
	replace := func(c bugv1.Context, cause, reason string) (bool, error) {
		err := s.replace(ctx, *j, c, cause)
		outcome, code = "replaced", reason
		if err != nil {
			outcome, code = "failed", "REPLACE_FAILED"
		}
		return true, err
	}
	headers := map[string]string{"traceparent": j.Traceparent}
	request := j.Request
	if request == nil {
		c, err := s.backend.GetBugContext(ctx, j.BugID, headers)
		if err != nil {
			if errors.Is(err, backend.ErrTaskProgressTargetUnavailable) {
				err = s.store.Complete(ctx, *j, bugv1.ResultRequest{}, "")
				if err == nil {
					outcome, code = "unavailable", ""
				}
				return true, err
			}
			return fail("CONTEXT_FAILED", err)
		}
		if c.BugID != j.BugID || c.WorkItemType != "bug" || c.WorkspaceID == "" || c.ProgressRevision < j.Revision || c.FetchedAt.IsZero() {
			return fail("INVALID_CONTEXT", errors.New("Bug context identity or revision mismatch"))
		}
		if c.ProgressRevision > j.Revision {
			return replace(c, bugv1.CauseFieldChanged, "SOURCE_CHANGED")
		}
		if c.WorkspaceID != j.WorkspaceID {
			return fail("WORKSPACE_MISMATCH", errors.New("Bug context workspace mismatch"))
		}
		cause := j.Cause
		// Suspension compensation keeps the existing Abee delivery policy even
		// though elapsed-time evaluation no longer waits for a calendar-day boundary.
		if cause == bugv1.CauseScan && c.Status == "suspended" {
			cause = bugv1.CauseSuspendedDay
		}
		r := bugv1.ResultRequest{BugID: c.BugID, WorkspaceID: c.WorkspaceID, SourceRevision: c.ProgressRevision, EngineGeneration: j.Generation, CalculationID: j.ID, ContextFetchedAt: c.FetchedAt, TriggerCause: cause, Result: Evaluate(c, s.now())}
		if err = s.store.SaveRequest(ctx, *j, r); err != nil {
			return fail("REQUEST_PERSIST_FAILED", err)
		}
		request = &r
	}
	response, err := s.backend.PutBugResult(ctx, j.BugID, *request, headers)
	if errors.Is(err, backend.ErrBugProgressConflict) {
		latest, readErr := s.backend.GetBugContext(ctx, j.BugID, headers)
		if readErr != nil {
			return fail("CONFLICT_CONTEXT_FAILED", readErr)
		}
		if latest.BugID != j.BugID || latest.WorkspaceID == "" || latest.ProgressRevision < j.Revision {
			return fail("INVALID_CONTEXT", errors.New("invalid conflict context"))
		}
		cause := request.TriggerCause
		if latest.ProgressRevision > j.Revision {
			cause = bugv1.CauseFieldChanged
		}
		return replace(latest, cause, "VERSION_CONFLICT")
	}
	if err != nil {
		return fail("RESULT_WRITE_FAILED", err)
	}
	if response.ResultID == "" || response.EngineGeneration != j.Generation {
		return fail("INVALID_RECEIPT", errors.New("Bug result receipt does not match calculation"))
	}
	if err = s.store.Complete(ctx, *j, *request, response.ResultID); err != nil {
		return true, err
	}
	outcome, code = "succeeded", ""
	if s.observer != nil {
		r := request.Result
		s.observer.ObserveBugResult(r.CalculationState, r.RuleID, r.ErrorCode)
	}
	return true, nil
}
func (s *Service) replace(ctx context.Context, j store.Job, c bugv1.Context, cause string) error {
	_, err := s.store.Enqueue(ctx, store.Trigger{Key: fmt.Sprintf("refresh:%s:%d", j.ID, c.ProgressRevision), BugID: c.BugID, WorkspaceID: c.WorkspaceID, Revision: c.ProgressRevision, Cause: cause, Traceparent: j.Traceparent})
	return err
}

func (s *Service) Scan(ctx context.Context, owner string, pageSize int) error {
	started := time.Now()
	outcome, code := "failed", "SCAN_BEGIN_FAILED"
	run, err := s.store.BeginScan(ctx, "", s.now(), owner, 2*time.Minute)
	defer func() {
		if s.observer != nil {
			var scanAt time.Time
			if run != nil {
				scanAt = run.ScanAt
			}
			s.observer.ObserveBugScan(outcome, code, time.Since(started), scanAt, s.now())
		}
	}()
	if err != nil || run == nil {
		if err == nil {
			outcome, code = "skipped", ""
		}
		return err
	}
	for {
		page, err := s.backend.ScanBugs(ctx, bugv1.ScanRequest{WorkspaceID: run.WorkspaceID, ScanAt: run.ScanAt, UpperBound: run.UpperBound, Cursor: run.Cursor, Limit: pageSize}, nil)
		if err != nil {
			code = "SCAN_READ_FAILED"
			return err
		}
		if err = validateScanPage(*run, page, pageSize); err != nil {
			code = "INVALID_SCAN_PAGE"
			return err
		}
		if err = s.store.CommitScanPage(ctx, *run, page, 2*time.Minute); err != nil {
			code = "SCAN_CHECKPOINT_FAILED"
			return err
		}
		if s.observer != nil {
			s.observer.ObserveBugScanPage(len(page.Items))
		}
		if page.NextCursor == "" {
			outcome, code = "succeeded", ""
			return nil
		}
		run.Cursor, run.UpperBound = page.NextCursor, page.UpperBound
	}
}
func validateScanPage(run store.ScanRun, page bugv1.ScanResponse, limit int) error {
	if !page.ScanAt.Equal(run.ScanAt) || (run.UpperBound != "" && page.UpperBound != run.UpperBound) || len(page.Items) > limit {
		return errors.New("Bug scan snapshot changed")
	}
	previous := run.Cursor
	for _, item := range page.Items {
		if item.BugID <= previous || item.BugID > page.UpperBound || item.WorkspaceID == "" || item.ProgressRevision < 1 || (run.WorkspaceID != "" && item.WorkspaceID != run.WorkspaceID) {
			return errors.New("invalid Bug scan page")
		}
		previous = item.BugID
	}
	if page.NextCursor != "" && (len(page.Items) == 0 || page.NextCursor != previous || page.NextCursor <= run.Cursor) {
		return errors.New("Bug scan cursor did not advance")
	}
	return nil
}
