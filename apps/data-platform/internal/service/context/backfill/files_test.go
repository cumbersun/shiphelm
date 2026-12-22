package backfill_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/backfill"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type fakeFileSources struct {
	taskIDs               []string
	requirementIDs        []string
	activityAttachmentIDs []string
}

func (f *fakeFileSources) ListActiveTaskArtifactFileIDs(_ context.Context, afterID string, limit int) ([]string, error) {
	return pageIDs(f.taskIDs, afterID, limit), nil
}

func (f *fakeFileSources) ListActiveRequirementAssetFileIDs(_ context.Context, afterID string, limit int) ([]string, error) {
	return pageIDs(f.requirementIDs, afterID, limit), nil
}

func (f *fakeFileSources) ListActiveActivityAttachmentFileIDs(_ context.Context, afterID string, limit int) ([]string, error) {
	return pageIDs(f.activityAttachmentIDs, afterID, limit), nil
}

func pageIDs(ids []string, afterID string, limit int) []string {
	result := make([]string, 0, limit)
	for _, id := range ids {
		if id > afterID && len(result) < limit {
			result = append(result, id)
		}
	}
	return result
}

type fakeFileStates struct {
	items []contextrepo.FileCursor
}

func (f *fakeFileStates) ListKeys(_ context.Context, afterID string, limit int) ([]contextrepo.FileCursor, error) {
	result := make([]contextrepo.FileCursor, 0, limit)
	for _, item := range f.items {
		if item.ID > afterID && len(result) < limit {
			result = append(result, item)
		}
	}
	return result, nil
}

type fakeFileProcessor struct {
	mu       sync.Mutex
	requests []domain.ProcessRequest
	outcomes map[string]domain.Outcome
	failures map[string]error
}

func (f *fakeFileProcessor) Process(_ context.Context, request domain.ProcessRequest) (domain.ProcessResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	if err := f.failures[request.Ref.ObjectID]; err != nil {
		return domain.ProcessResult{}, err
	}
	outcome := f.outcomes[request.Ref.ObjectID]
	if outcome == "" {
		outcome = domain.OutcomeUnchanged
	}
	return domain.ProcessResult{Outcome: outcome, Ref: request.Ref}, nil
}

func (f *fakeFileProcessor) snapshot() []domain.ProcessRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.ProcessRequest(nil), f.requests...)
}

func TestFileRunnerHistoryScansBothSourcesThroughOnePipeline(t *testing.T) {
	sources := &fakeFileSources{taskIDs: []string{"task-1", "task-2"}, requirementIDs: []string{"asset-1"}}
	processor := &fakeFileProcessor{outcomes: map[string]domain.Outcome{
		"task-1":  domain.OutcomeCreated,
		"task-2":  domain.OutcomeUpdated,
		"asset-1": domain.OutcomeUnsupported,
	}}
	runner, err := backfill.NewFileRunner(sources, &fakeFileStates{}, processor)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "all", BatchSize: 1, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Discovered != 3 || stats.Processed != 3 || stats.Created != 1 || stats.Updated != 1 || stats.Unsupported != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.LastIDs[contextv1.ObjectTaskArtifact] != "task-2" || stats.LastIDs[contextv1.ObjectRequirementAsset] != "asset-1" {
		t.Fatalf("history cursors = %#v", stats.LastIDs)
	}
	for _, request := range processor.snapshot() {
		if request.Trigger != domain.TriggerHistorical || request.Ref.NamespaceID != "default" {
			t.Fatalf("history request = %#v", request)
		}
	}
}

func TestFileRunnerReconcileChecksStoredAndMissingActiveBindings(t *testing.T) {
	states := &fakeFileStates{items: []contextrepo.FileCursor{
		{ID: "cursor-1", Key: contextrepo.FileKey{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "deleted-task"}},
		{ID: "cursor-2", Key: contextrepo.FileKey{NamespaceID: "other", SourceType: contextv1.ObjectTaskArtifact, SourceID: "other-namespace"}},
	}}
	sources := &fakeFileSources{requirementIDs: []string{"missing-asset"}}
	processor := &fakeFileProcessor{outcomes: map[string]domain.Outcome{
		"deleted-task":  domain.OutcomeDeleted,
		"missing-asset": domain.OutcomeCreated,
	}}
	runner, err := backfill.NewFileRunner(sources, states, processor)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.Reconcile(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "all", BatchSize: 1, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Discovered != 2 || stats.Processed != 2 || stats.Deleted != 1 || stats.Created != 1 || stats.StateLastID != "cursor-2" {
		t.Fatalf("stats = %+v", stats)
	}
	requests := processor.snapshot()
	if len(requests) != 2 {
		t.Fatalf("requests = %#v", requests)
	}
	for _, request := range requests {
		if request.Trigger != domain.TriggerReconcile || request.Ref.ObjectID == "other-namespace" {
			t.Fatalf("reconcile request = %#v", request)
		}
	}
}

func TestFileRunnerDryRunAndPerFileFailure(t *testing.T) {
	processor := &fakeFileProcessor{
		outcomes: map[string]domain.Outcome{"task-1": domain.OutcomeCreated},
		failures: map[string]error{"task-2": errors.New("temporary failure")},
	}
	runner, err := backfill.NewFileRunner(
		&fakeFileSources{taskIDs: []string{"task-1", "task-2"}}, &fakeFileStates{}, processor,
	)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "task_artifact", BatchSize: 10, Concurrency: 1, DryRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Discovered != 2 || stats.Processed != 0 || len(processor.snapshot()) != 0 {
		t.Fatalf("dry-run stats = %+v requests = %#v", stats, processor.snapshot())
	}
	stats, err = runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "task_artifact", BatchSize: 10, Concurrency: 2,
	})
	var runErr *backfill.FileRunError
	if !errors.As(err, &runErr) || runErr.Failed != 1 {
		t.Fatalf("RunHistory() error = %#v", err)
	}
	if stats.Processed != 1 || stats.Created != 1 || stats.Failed != 1 || len(stats.Failures) != 1 ||
		stats.Failures[0].SourceType != contextv1.ObjectTaskArtifact || stats.Failures[0].SourceID != "task-2" {
		t.Fatalf("failure stats = %+v", stats)
	}
}

func TestFileRunnerHistoryUsesIndependentSourceCursors(t *testing.T) {
	runner, err := backfill.NewFileRunner(
		&fakeFileSources{taskIDs: []string{"task-1", "task-2"}, requirementIDs: []string{"asset-1", "asset-2"}},
		&fakeFileStates{}, &fakeFileProcessor{},
	)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "all", BatchSize: 10, Concurrency: 1,
		TaskAfterID: "task-1", RequirementAssetAfterID: "asset-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Discovered != 2 || stats.LastIDs[contextv1.ObjectTaskArtifact] != "task-2" ||
		stats.LastIDs[contextv1.ObjectRequirementAsset] != "asset-2" {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestFileRunnerHistoryKeepsCursorBeforeFirstFailedBatch(t *testing.T) {
	processor := &fakeFileProcessor{failures: map[string]error{"task-2": errors.New("temporary failure")}}
	runner, err := backfill.NewFileRunner(
		&fakeFileSources{taskIDs: []string{"task-1", "task-2", "task-3"}}, &fakeFileStates{}, processor,
	)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "task_artifact", BatchSize: 1, Concurrency: 1,
	})
	var runErr *backfill.FileRunError
	if !errors.As(err, &runErr) {
		t.Fatalf("RunHistory() error = %#v", err)
	}
	if stats.Processed != 2 || stats.Failed != 1 || stats.LastIDs[contextv1.ObjectTaskArtifact] != "task-1" ||
		len(stats.Failures) != 1 || stats.Failures[0].SourceID != "task-2" {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestFileRunnerRejectsSharedLegacyCursorForAllSources(t *testing.T) {
	runner, err := backfill.NewFileRunner(&fakeFileSources{}, &fakeFileStates{}, &fakeFileProcessor{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "all", BatchSize: 10, Concurrency: 1, AfterID: "shared-cursor",
	})
	if err == nil {
		t.Fatal("RunHistory() error = nil, want ambiguous cursor error")
	}
}

func TestFileRunnerReconcileKeepsStateCursorBeforeFailedBatch(t *testing.T) {
	states := &fakeFileStates{items: []contextrepo.FileCursor{
		{ID: "cursor-1", Key: contextrepo.FileKey{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "task-1"}},
		{ID: "cursor-2", Key: contextrepo.FileKey{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "task-2"}},
		{ID: "cursor-3", Key: contextrepo.FileKey{NamespaceID: "default", SourceType: contextv1.ObjectTaskArtifact, SourceID: "task-3"}},
	}}
	processor := &fakeFileProcessor{failures: map[string]error{"task-2": errors.New("temporary failure")}}
	runner, err := backfill.NewFileRunner(&fakeFileSources{}, states, processor)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.Reconcile(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "task_artifact", BatchSize: 1, Concurrency: 1,
	})
	var runErr *backfill.FileRunError
	if !errors.As(err, &runErr) {
		t.Fatalf("Reconcile() error = %#v", err)
	}
	if stats.StateLastID != "cursor-1" || stats.Failed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestFileRunnerReportsProgressAfterEachBatch(t *testing.T) {
	runner, err := backfill.NewFileRunner(
		&fakeFileSources{taskIDs: []string{"task-1", "task-2"}}, &fakeFileStates{}, &fakeFileProcessor{},
	)
	if err != nil {
		t.Fatal(err)
	}
	var snapshots []backfill.FileStats
	_, err = runner.RunHistory(context.Background(), backfill.FileOptions{
		NamespaceID: "default", Source: "task_artifact", BatchSize: 1, Concurrency: 1,
		OnProgress: func(stats backfill.FileStats) error {
			snapshots = append(snapshots, stats)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 2 || snapshots[1].Processed != 2 || snapshots[1].LastIDs[contextv1.ObjectTaskArtifact] != "task-2" {
		t.Fatalf("snapshots = %+v", snapshots)
	}
}
