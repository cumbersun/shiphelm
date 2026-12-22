package bugprogress

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	store "gateai_aicp/apps/data-platform/internal/database/postgres/repository/bugprogress"
	backend "gateai_aicp/apps/data-platform/internal/platform/backend"
	"gateai_aicp/apps/data-platform/internal/platform/observability"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

func scrapeBugMetrics(t *testing.T, m *observability.Metrics) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 {
		t.Fatalf("metrics status = %d", w.Code)
	}
	return w.Body.String()
}

func TestBugCalculationMetricsFollowDurableOutcome(t *testing.T) {
	for _, tt := range []struct {
		name, outcome, code, result string
		configure                   func(*fakeStore, *fakeBackend)
	}{
		{"success", "succeeded", "", `calculation_state="VALID",error_code="",rule_id="B09"`, func(*fakeStore, *fakeBackend) {}},
		{"missing suspension", "succeeded", "", `calculation_state="DATA_ERROR",error_code="MISSING_LAST_SUSPENDED_AT",rule_id=""`, func(_ *fakeStore, b *fakeBackend) { b.context.Status = "suspended" }},
		{"write failed", "retry", "RESULT_WRITE_FAILED", "", func(_ *fakeStore, b *fakeBackend) { b.putErr = errors.New("private backend failure") }},
		{"conflict", "replaced", "VERSION_CONFLICT", "", func(_ *fakeStore, b *fakeBackend) { b.putErr = backend.ErrBugProgressConflict }},
		{"new source", "replaced", "SOURCE_CHANGED", "", func(_ *fakeStore, b *fakeBackend) { b.context.ProgressRevision++ }},
		{"save failed", "retry", "REQUEST_PERSIST_FAILED", "", func(s *fakeStore, _ *fakeBackend) { s.saveErr = errors.New("private database failure") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc, s, b := workerFixture(t)
			metrics := observability.NewMetrics()
			svc.observer = metrics
			tt.configure(s, b)
			_, _ = svc.RunOne(t.Context())
			body := scrapeBugMetrics(t, metrics)
			labels := `cause="FIELD_CHANGED",error_code="` + tt.code + `",outcome="` + tt.outcome + `"`
			if !strings.Contains(body, "codrive_data_platform_bug_progress_calculations_total{"+labels+"} 1") || !strings.Contains(body, "codrive_data_platform_bug_progress_calculation_duration_seconds_count{"+labels+"} 1") {
				t.Fatalf("missing attempt outcome: %s", body)
			}
			if tt.result == "" {
				if strings.Contains(body, "codrive_data_platform_bug_progress_results_total{") {
					t.Fatal("uncommitted result counted as complete")
				}
			} else if !strings.Contains(body, "codrive_data_platform_bug_progress_results_total{"+tt.result+"} 1") {
				t.Fatalf("missing result/error code: %s", body)
			}
			for _, private := range []string{"private backend", "private database", "bug_id=", "workspace_id=", "calculation_id="} {
				if strings.Contains(body, private) {
					t.Fatalf("private/high-cardinality metric label: %s", private)
				}
			}
		})
	}
}

type observationStore struct {
	*fakeStore
	claimErr, commitErr, completeErr, retryErr error
}

func (s observationStore) Claim(ctx context.Context, lease time.Duration) (*store.Job, error) {
	if s.claimErr != nil || s.job == nil {
		return nil, s.claimErr
	}
	return s.fakeStore.Claim(ctx, lease)
}
func (s observationStore) Complete(ctx context.Context, j store.Job, r bugv1.ResultRequest, result string) error {
	if s.completeErr != nil {
		return s.completeErr
	}
	return s.fakeStore.Complete(ctx, j, r, result)
}
func (s observationStore) Retry(ctx context.Context, j store.Job, code string) error {
	if s.retryErr != nil {
		return s.retryErr
	}
	return s.fakeStore.Retry(ctx, j, code)
}
func (s observationStore) CommitScanPage(ctx context.Context, r store.ScanRun, p bugv1.ScanResponse, lease time.Duration) error {
	if s.commitErr != nil {
		return s.commitErr
	}
	return s.fakeStore.CommitScanPage(ctx, r, p, lease)
}

func TestBugCalculationMetricsDoNotHidePersistenceFailures(t *testing.T) {
	for _, tt := range []struct{ name, code string }{{"claim", "CLAIM_FAILED"}, {"receipt", "COMPLETE_FAILED"}, {"retry", "RETRY_PERSIST_FAILED"}, {"idle", ""}} {
		t.Run(tt.name, func(t *testing.T) {
			svc, s, b := workerFixture(t)
			metrics := observability.NewMetrics()
			svc.observer = metrics
			wrapped := observationStore{fakeStore: s}
			switch tt.name {
			case "claim":
				wrapped.claimErr = errors.New("database unavailable")
			case "receipt":
				wrapped.completeErr = errors.New("receipt failed")
			case "retry":
				b.putErr, wrapped.retryErr = errors.New("HTTP failed"), errors.New("retry failed")
			case "idle":
				s.job = nil
			}
			svc.store = wrapped
			_, err := svc.RunOne(t.Context())
			body := scrapeBugMetrics(t, metrics)
			if tt.name == "idle" {
				if err != nil || strings.Contains(body, "bug_progress_calculations_total{") {
					t.Fatal("empty polling is not a calculation")
				}
				return
			}
			if err == nil || !strings.Contains(body, `error_code="`+tt.code+`",outcome="failed"} 1`) || strings.Contains(body, "bug_progress_results_total{") {
				t.Fatalf("failed persistence reported as success: err=%v metrics=%s", err, body)
			}
		})
	}
}

func TestBugScanMetricsOnlyAdvanceOnCommittedPages(t *testing.T) {
	for _, mode := range []string{"success", "http", "lease", "invalid", "skip"} {
		t.Run(mode, func(t *testing.T) {
			svc, s, b := workerFixture(t)
			metrics := observability.NewMetrics()
			svc.observer = metrics
			scanAt := svc.now().Add(-10 * time.Minute)
			s.run = &store.ScanRun{ID: "private-run", Owner: "owner", ScanAt: scanAt, UpperBound: "z"}
			calls := 0
			b.scan = func(r bugv1.ScanRequest) (bugv1.ScanResponse, error) {
				calls++
				if mode == "http" && calls == 2 {
					return bugv1.ScanResponse{}, errors.New("private HTTP failure")
				}
				page := bugv1.ScanResponse{ScanAt: scanAt, UpperBound: "z"}
				if calls == 1 {
					page.NextCursor = "b"
					page.Items = []bugv1.ScanCandidate{{BugID: "b", WorkspaceID: "space", ProgressRevision: 1}}
				}
				if mode == "invalid" {
					page.ScanAt = scanAt.Add(time.Hour)
				}
				return page, nil
			}
			if mode == "lease" {
				svc.store = observationStore{fakeStore: s, commitErr: store.ErrLeaseLost}
			}
			if mode == "skip" {
				s.run = nil
			}
			_ = svc.Scan(t.Context(), "owner", 200)
			body := scrapeBugMetrics(t, metrics)
			wantPages, wantItems := "0", "0"
			switch mode {
			case "success":
				wantPages, wantItems = "2", "1"
				if !strings.Contains(body, `bug_progress_scans_total{error_code="",outcome="succeeded"} 1`) || !strings.Contains(body, "bug_progress_scan_window_completion_lag_seconds_sum 600") || !strings.Contains(body, "bug_progress_scan_last_completed_window_timestamp_seconds ") {
					t.Fatalf("missing completed window metrics: %s", body)
				}
			case "skip":
				if !strings.Contains(body, `bug_progress_scans_total{error_code="",outcome="skipped"} 1`) {
					t.Fatalf("missing skipped scan: %s", body)
				}
			default:
				code := map[string]string{"http": "SCAN_READ_FAILED", "lease": "SCAN_CHECKPOINT_FAILED", "invalid": "INVALID_SCAN_PAGE"}[mode]
				if !strings.Contains(body, `bug_progress_scans_total{error_code="`+code+`",outcome="failed"} 1`) || strings.Contains(body, "bug_progress_scan_window_completion_lag_seconds_count 1") {
					t.Fatalf("failed scan counted complete: %s", body)
				}
				if mode == "http" {
					wantPages, wantItems = "1", "1"
				}
			}
			if !strings.Contains(body, "bug_progress_scan_pages_total "+wantPages+"\n") || !strings.Contains(body, "bug_progress_scan_candidates_total "+wantItems+"\n") {
				t.Fatalf("checkpoint counters do not match durable progress: %s", body)
			}
		})
	}
}
