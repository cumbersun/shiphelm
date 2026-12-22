package backfill_test

import (
	"context"
	"errors"
	"testing"
	"time"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/backfill"
)

type fakeMongoStore struct {
	items    map[contextrepo.SourceKind][]contextrepo.BackfillItem
	updates  []contextrepo.ContextSearch
	failures map[string]error
	stale    map[string]bool
}

func (f *fakeMongoStore) ListOutdated(_ context.Context, source contextrepo.SourceKind, afterID string, _, limit int) ([]contextrepo.BackfillItem, error) {
	all := f.items[source]
	result := make([]contextrepo.BackfillItem, 0, limit)
	for _, item := range all {
		if item.ID > afterID && len(result) < limit {
			result = append(result, item)
		}
	}
	return result, nil
}

func (f *fakeMongoStore) UpdateContextSearch(_ context.Context, item contextrepo.BackfillItem, value contextrepo.ContextSearch) (bool, error) {
	f.updates = append(f.updates, value)
	if err := f.failures[item.ID]; err != nil {
		return false, err
	}
	if f.stale[item.ID] {
		return false, nil
	}
	return true, nil
}

func TestMongoRunnerBackfillsDocumentsAndCleansArtifactHTML(t *testing.T) {
	now := time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC)
	store := &fakeMongoStore{items: map[contextrepo.SourceKind][]contextrepo.BackfillItem{
		contextrepo.SourceTopicDocument: {{Source: contextrepo.SourceTopicDocument, ID: "doc-1", Title: "退款方案", Content: "退款失败", UpdatedAt: now}},
		contextrepo.SourceTopicArtifact: {{Source: contextrepo.SourceTopicArtifact, ID: "artifact-1", Title: "补偿", Content: `<script>secret</script><p>补偿队列</p>`, UpdatedAt: now}},
	}}
	runner, err := backfill.NewMongoRunner(store)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := runner.Run(context.Background(), backfill.MongoOptions{Collection: "all", BatchSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Scanned != 2 || stats.Updated != 2 || len(store.updates) != 2 {
		t.Fatalf("stats = %+v, updates = %d", stats, len(store.updates))
	}
	if store.updates[0].Version != 2 || store.updates[0].SourceUpdatedAt != now {
		t.Fatalf("document Context search = %+v", store.updates[0])
	}
	if got := store.updates[1].Terms; got != "补 偿 补偿 队 列 偿队 队列" {
		t.Fatalf("artifact terms = %q", got)
	}
}

func TestMongoRunnerContinuesAfterIndividualWriteFailure(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeMongoStore{
		items: map[contextrepo.SourceKind][]contextrepo.BackfillItem{
			contextrepo.SourceTopicDocument: {
				{Source: contextrepo.SourceTopicDocument, ID: "doc-1", Title: "one", UpdatedAt: now},
				{Source: contextrepo.SourceTopicDocument, ID: "doc-2", Title: "two", UpdatedAt: now},
			},
		},
		failures: map[string]error{"doc-1": errors.New("write unavailable")},
	}
	runner, _ := backfill.NewMongoRunner(store)
	stats, err := runner.Run(context.Background(), backfill.MongoOptions{Collection: "topic_documents", BatchSize: 1})
	var runErr *backfill.MongoRunError
	if !errors.As(err, &runErr) || runErr.Failed != 1 {
		t.Fatalf("Run() error = %#v", err)
	}
	if stats.Scanned != 2 || stats.Updated != 1 || stats.Failed != 1 || len(stats.Failures) != 1 ||
		stats.Failures[0].ID != "doc-1" {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestMongoRunnerReportsConcurrentStaleWriteAsIncomplete(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeMongoStore{
		items: map[contextrepo.SourceKind][]contextrepo.BackfillItem{
			contextrepo.SourceTopicArtifact: {{Source: contextrepo.SourceTopicArtifact, ID: "artifact-1", UpdatedAt: now}},
		},
		stale: map[string]bool{"artifact-1": true},
	}
	runner, _ := backfill.NewMongoRunner(store)
	stats, err := runner.Run(context.Background(), backfill.MongoOptions{Collection: "topic_artifacts", BatchSize: 10})
	var runErr *backfill.MongoRunError
	if !errors.As(err, &runErr) || runErr.Stale != 1 || stats.Stale != 1 || len(stats.StaleItems) != 1 ||
		stats.StaleItems[0].ID != "artifact-1" {
		t.Fatalf("stats = %+v, error = %#v", stats, err)
	}
}

func TestMongoRunnerDryRunDoesNotWrite(t *testing.T) {
	store := &fakeMongoStore{items: map[contextrepo.SourceKind][]contextrepo.BackfillItem{
		contextrepo.SourceTopicDocument: {{Source: contextrepo.SourceTopicDocument, ID: "doc-1", Title: "doc", UpdatedAt: time.Now()}},
	}}
	runner, _ := backfill.NewMongoRunner(store)
	stats, err := runner.Run(context.Background(), backfill.MongoOptions{Collection: "topic_documents", BatchSize: 1, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if stats.WouldUpdate != 1 || stats.Updated != 0 || len(store.updates) != 0 {
		t.Fatalf("stats = %+v, updates = %d", stats, len(store.updates))
	}
}

func TestMongoRunnerReportsBatchProgress(t *testing.T) {
	store := &fakeMongoStore{items: map[contextrepo.SourceKind][]contextrepo.BackfillItem{
		contextrepo.SourceTopicDocument: {
			{Source: contextrepo.SourceTopicDocument, ID: "doc-1", UpdatedAt: time.Now()},
			{Source: contextrepo.SourceTopicDocument, ID: "doc-2", UpdatedAt: time.Now()},
		},
	}}
	runner, _ := backfill.NewMongoRunner(store)
	var snapshots []backfill.MongoStats
	_, err := runner.Run(context.Background(), backfill.MongoOptions{
		Collection: "topic_documents", BatchSize: 1, DryRun: true,
		OnProgress: func(stats backfill.MongoStats) error {
			snapshots = append(snapshots, stats)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 2 || snapshots[1].Scanned != 2 || snapshots[1].WouldUpdate != 2 {
		t.Fatalf("snapshots = %+v", snapshots)
	}
}
