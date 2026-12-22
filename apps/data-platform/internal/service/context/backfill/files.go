package backfill

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type FileSourceScanner interface {
	ListActiveTaskArtifactFileIDs(ctx context.Context, afterID string, limit int) ([]string, error)
	ListActiveRequirementAssetFileIDs(ctx context.Context, afterID string, limit int) ([]string, error)
	ListActiveActivityAttachmentFileIDs(ctx context.Context, afterID string, limit int) ([]string, error)
}

type FileStateScanner interface {
	ListKeys(ctx context.Context, afterID string, limit int) ([]contextrepo.FileCursor, error)
}

type FileProcessor interface {
	Process(ctx context.Context, req domain.ProcessRequest) (domain.ProcessResult, error)
}

type FileOptions struct {
	NamespaceID               string
	Source                    string
	BatchSize                 int
	Concurrency               int
	RatePerSecond             int
	MaxItems                  int
	DryRun                    bool
	AfterID                   string
	TaskAfterID               string
	RequirementAssetAfterID   string
	ActivityAttachmentAfterID string
	StateAfterID              string
	OnProgress                func(FileStats) error
}

type FileFailure struct {
	SourceType contextv1.ObjectType
	SourceID   string
	Error      string
}

type FileStats struct {
	Discovered  int
	Processed   int
	Created     int
	Updated     int
	Deleted     int
	Unchanged   int
	Unsupported int
	Stale       int
	Failed      int
	Failures    []FileFailure
	LastIDs     map[contextv1.ObjectType]string
	StateLastID string
}

type FileRunError struct {
	Failed int
}

func (e *FileRunError) Error() string {
	return fmt.Sprintf("%d Context files failed; resume from the reported safe cursors", e.Failed)
}

type FileRunner struct {
	sources   FileSourceScanner
	states    FileStateScanner
	processor FileProcessor
}

func NewFileRunner(sources FileSourceScanner, states FileStateScanner, processor FileProcessor) (*FileRunner, error) {
	if sources == nil || states == nil || processor == nil {
		return nil, fmt.Errorf("file source scanner, state scanner, and processor are required")
	}
	return &FileRunner{sources: sources, states: states, processor: processor}, nil
}

func (r *FileRunner) RunHistory(ctx context.Context, opts FileOptions) (FileStats, error) {
	if err := validateFileOptions(opts); err != nil {
		return FileStats{}, err
	}
	stats := newFileStats()
	sources, err := resolveFileSources(opts.Source)
	if err != nil {
		return stats, err
	}
	gate := newRateGate(opts.RatePerSecond)
	for _, source := range sources {
		if err := r.scanSource(ctx, source, domain.TriggerHistorical, opts, gate, &stats); err != nil {
			return stats, err
		}
		if opts.MaxItems > 0 && stats.Discovered >= opts.MaxItems {
			break
		}
	}
	return stats, fileRunError(stats)
}

func (r *FileRunner) Reconcile(ctx context.Context, opts FileOptions) (FileStats, error) {
	if err := validateFileOptions(opts); err != nil {
		return FileStats{}, err
	}
	stats := newFileStats()
	sources, err := resolveFileSources(opts.Source)
	if err != nil {
		return stats, err
	}
	allowed := make(map[contextv1.ObjectType]struct{}, len(sources))
	for _, source := range sources {
		allowed[source] = struct{}{}
	}
	gate := newRateGate(opts.RatePerSecond)
	afterID := strings.TrimSpace(opts.StateAfterID)
	safeAfterID := afterID
	stats.StateLastID = safeAfterID
	checkpointBlocked := false
	for {
		items, err := r.states.ListKeys(ctx, afterID, opts.BatchSize)
		if err != nil {
			return stats, err
		}
		if len(items) == 0 {
			break
		}
		requests := make([]domain.ProcessRequest, 0, len(items))
		for _, item := range items {
			if item.Key.NamespaceID != opts.NamespaceID {
				afterID = item.ID
				continue
			}
			if _, ok := allowed[item.Key.SourceType]; !ok {
				afterID = item.ID
				continue
			}
			if opts.MaxItems > 0 && stats.Discovered >= opts.MaxItems {
				break
			}
			afterID = item.ID
			stats.Discovered++
			requests = append(requests, fileRequest(item.Key.NamespaceID, item.Key.SourceType, item.Key.SourceID, domain.TriggerReconcile))
		}
		batchFailed := 0
		if !opts.DryRun {
			batchFailed = r.processBatch(ctx, requests, opts.Concurrency, gate, &stats)
		}
		if batchFailed > 0 {
			checkpointBlocked = true
		}
		if !checkpointBlocked {
			safeAfterID = afterID
			stats.StateLastID = safeAfterID
		}
		if err := notifyFileProgress(opts, stats); err != nil {
			return stats, err
		}
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		if opts.MaxItems > 0 && stats.Discovered >= opts.MaxItems {
			return stats, fileRunError(stats)
		}
		if len(items) < opts.BatchSize {
			break
		}
	}
	for _, source := range sources {
		if opts.MaxItems > 0 && stats.Discovered >= opts.MaxItems {
			break
		}
		if err := r.scanSource(ctx, source, domain.TriggerReconcile, opts, gate, &stats); err != nil {
			return stats, err
		}
	}
	return stats, fileRunError(stats)
}

func (r *FileRunner) scanSource(ctx context.Context, source contextv1.ObjectType, trigger domain.Trigger, opts FileOptions, gate *rateGate, stats *FileStats) error {
	afterID := sourceAfterID(opts, source)
	safeAfterID := afterID
	if safeAfterID != "" {
		stats.LastIDs[source] = safeAfterID
	}
	checkpointBlocked := false
	for {
		limit := opts.BatchSize
		if opts.MaxItems > 0 {
			remaining := opts.MaxItems - stats.Discovered
			if remaining <= 0 {
				return nil
			}
			if remaining < limit {
				limit = remaining
			}
		}
		ids, err := r.listSourceIDs(ctx, source, afterID, limit)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		requests := make([]domain.ProcessRequest, 0, len(ids))
		for _, id := range ids {
			afterID = id
			stats.Discovered++
			requests = append(requests, fileRequest(opts.NamespaceID, source, id, trigger))
		}
		batchFailed := 0
		if !opts.DryRun {
			batchFailed = r.processBatch(ctx, requests, opts.Concurrency, gate, stats)
		}
		if batchFailed > 0 {
			checkpointBlocked = true
		}
		if !checkpointBlocked {
			safeAfterID = afterID
			stats.LastIDs[source] = safeAfterID
		}
		if err := notifyFileProgress(opts, *stats); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(ids) < limit {
			return nil
		}
	}
}

func (r *FileRunner) listSourceIDs(ctx context.Context, source contextv1.ObjectType, afterID string, limit int) ([]string, error) {
	switch source {
	case contextv1.ObjectTaskArtifact:
		return r.sources.ListActiveTaskArtifactFileIDs(ctx, afterID, limit)
	case contextv1.ObjectRequirementAsset:
		return r.sources.ListActiveRequirementAssetFileIDs(ctx, afterID, limit)
	case contextv1.ObjectActivityAttachment:
		return r.sources.ListActiveActivityAttachmentFileIDs(ctx, afterID, limit)
	default:
		return nil, fmt.Errorf("unsupported file source %q", source)
	}
}

func (r *FileRunner) processBatch(ctx context.Context, requests []domain.ProcessRequest, concurrency int, gate *rateGate, stats *FileStats) int {
	if len(requests) == 0 {
		return 0
	}
	type response struct {
		request domain.ProcessRequest
		result  domain.ProcessResult
		err     error
	}
	results := make(chan response, len(requests))
	semaphore := make(chan struct{}, concurrency)
	var wait sync.WaitGroup
	for _, request := range requests {
		request := request
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				results <- response{request: request, err: ctx.Err()}
				return
			}
			defer func() { <-semaphore }()
			if err := gate.Wait(ctx); err != nil {
				results <- response{request: request, err: err}
				return
			}
			result, err := r.processor.Process(ctx, request)
			results <- response{request: request, result: result, err: err}
		}()
	}
	wait.Wait()
	close(results)
	failed := 0
	for response := range results {
		if response.err != nil {
			stats.Failed++
			failed++
			stats.Failures = append(stats.Failures, FileFailure{
				SourceType: response.request.Ref.ObjectType,
				SourceID:   response.request.Ref.ObjectID,
				Error:      compactFailure(response.err),
			})
			continue
		}
		stats.Processed++
		switch response.result.Outcome {
		case domain.OutcomeCreated:
			stats.Created++
		case domain.OutcomeUpdated:
			stats.Updated++
		case domain.OutcomeDeleted:
			stats.Deleted++
		case domain.OutcomeUnchanged:
			stats.Unchanged++
		case domain.OutcomeUnsupported:
			stats.Unsupported++
		case domain.OutcomeStaleDuringProcessing:
			stats.Stale++
		}
	}
	return failed
}

func fileRequest(namespaceID string, source contextv1.ObjectType, id string, trigger domain.Trigger) domain.ProcessRequest {
	return domain.ProcessRequest{
		Ref:     domain.ObjectRef{NamespaceID: namespaceID, SyncMode: contextv1.SyncModeObjectDirty, ObjectType: source, ObjectID: id},
		Trigger: trigger, EventID: fmt.Sprintf("%s:%s:%s", strings.ToLower(string(trigger)), source, id),
	}
}

func validateFileOptions(opts FileOptions) error {
	if strings.TrimSpace(opts.NamespaceID) == "" {
		return fmt.Errorf("file backfill namespace ID is required")
	}
	if opts.BatchSize <= 0 || opts.BatchSize > 1000 {
		return fmt.Errorf("file backfill batch size must be between 1 and 1000")
	}
	if opts.Concurrency <= 0 || opts.Concurrency > 128 {
		return fmt.Errorf("file backfill concurrency must be between 1 and 128")
	}
	if opts.RatePerSecond < 0 || opts.RatePerSecond > 10000 {
		return fmt.Errorf("file backfill rate must be between 0 and 10000 per second")
	}
	if opts.MaxItems < 0 {
		return fmt.Errorf("file backfill maximum item count cannot be negative")
	}
	if strings.TrimSpace(opts.AfterID) != "" {
		sources, err := resolveFileSources(opts.Source)
		if err != nil {
			return err
		}
		if len(sources) != 1 {
			return fmt.Errorf("legacy after ID is ambiguous for multiple sources; use task and requirement-asset cursors")
		}
	}
	return nil
}

func sourceAfterID(opts FileOptions, source contextv1.ObjectType) string {
	var value string
	switch source {
	case contextv1.ObjectTaskArtifact:
		value = opts.TaskAfterID
	case contextv1.ObjectRequirementAsset:
		value = opts.RequirementAssetAfterID
	case contextv1.ObjectActivityAttachment:
		value = opts.ActivityAttachmentAfterID
	}
	if strings.TrimSpace(value) == "" {
		value = opts.AfterID
	}
	return strings.TrimSpace(value)
}

func fileRunError(stats FileStats) error {
	if stats.Failed == 0 {
		return nil
	}
	return &FileRunError{Failed: stats.Failed}
}

func compactFailure(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	const maximum = 512
	if len(message) > maximum {
		message = message[:maximum]
	}
	return message
}

func resolveFileSources(value string) ([]contextv1.ObjectType, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "all":
		return []contextv1.ObjectType{contextv1.ObjectTaskArtifact, contextv1.ObjectRequirementAsset, contextv1.ObjectActivityAttachment}, nil
	case string(contextv1.ObjectTaskArtifact):
		return []contextv1.ObjectType{contextv1.ObjectTaskArtifact}, nil
	case string(contextv1.ObjectRequirementAsset):
		return []contextv1.ObjectType{contextv1.ObjectRequirementAsset}, nil
	case string(contextv1.ObjectActivityAttachment):
		return []contextv1.ObjectType{contextv1.ObjectActivityAttachment}, nil
	default:
		return nil, fmt.Errorf("unsupported file source %q", value)
	}
}

func newFileStats() FileStats {
	return FileStats{LastIDs: make(map[contextv1.ObjectType]string)}
}

func notifyFileProgress(opts FileOptions, stats FileStats) error {
	if opts.OnProgress == nil {
		return nil
	}
	return opts.OnProgress(stats)
}

type rateGate struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func newRateGate(perSecond int) *rateGate {
	if perSecond <= 0 {
		return &rateGate{}
	}
	return &rateGate{interval: time.Second / time.Duration(perSecond)}
}

func (g *rateGate) Wait(ctx context.Context) error {
	if g == nil || g.interval <= 0 {
		return ctx.Err()
	}
	g.mu.Lock()
	now := time.Now()
	if g.next.Before(now) {
		g.next = now
	}
	wait := time.Until(g.next)
	g.next = g.next.Add(g.interval)
	g.mu.Unlock()
	if wait <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
