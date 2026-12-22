package backfill

import (
	"context"
	"fmt"
	"strings"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/mongodb/repository/context"
	contextsearch "gateai_aicp/apps/data-platform/internal/service/context/search"
	sharedsearch "gateai_aicp/packages/context-search"
)

type MongoStore interface {
	ListOutdated(ctx context.Context, source contextrepo.SourceKind, afterID string, version, limit int) ([]contextrepo.BackfillItem, error)
	UpdateContextSearch(ctx context.Context, item contextrepo.BackfillItem, value contextrepo.ContextSearch) (bool, error)
}

type MongoOptions struct {
	Collection string
	BatchSize  int
	DryRun     bool
	OnProgress func(MongoStats) error
}

type MongoStats struct {
	Scanned     int
	WouldUpdate int
	Updated     int
	Stale       int
	Failed      int
	Failures    []MongoFailure
	StaleItems  []MongoItemRef
}

type MongoItemRef struct {
	Source contextrepo.SourceKind
	ID     string
}

type MongoFailure struct {
	MongoItemRef
	Error string
}

type MongoRunError struct {
	Failed int
	Stale  int
}

func (e *MongoRunError) Error() string {
	return fmt.Sprintf("MongoDB Context backfill incomplete: failed=%d stale=%d; rerun the idempotent backfill", e.Failed, e.Stale)
}

type MongoRunner struct {
	store     MongoStore
	tokenizer contextsearch.Tokenizer
}

func NewMongoRunner(store MongoStore) (*MongoRunner, error) {
	if store == nil {
		return nil, fmt.Errorf("MongoDB backfill store is required")
	}
	return &MongoRunner{store: store}, nil
}

func (r *MongoRunner) Run(ctx context.Context, opts MongoOptions) (MongoStats, error) {
	if opts.BatchSize <= 0 {
		return MongoStats{}, fmt.Errorf("MongoDB backfill batch size must be positive")
	}
	sources, err := resolveSources(opts.Collection)
	if err != nil {
		return MongoStats{}, err
	}
	stats := MongoStats{}
	for _, source := range sources {
		if err := r.runSource(ctx, source, opts, &stats); err != nil {
			return stats, err
		}
	}
	if stats.Failed > 0 || stats.Stale > 0 {
		return stats, &MongoRunError{Failed: stats.Failed, Stale: stats.Stale}
	}
	return stats, nil
}

func (r *MongoRunner) runSource(ctx context.Context, source contextrepo.SourceKind, opts MongoOptions, stats *MongoStats) error {
	afterID := ""
	for {
		items, err := r.store.ListOutdated(ctx, source, afterID, r.tokenizer.Version(), opts.BatchSize)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				return err
			}
			stats.Scanned++
			afterID = item.ID
			content := item.Content
			if item.Source == contextrepo.SourceTopicArtifact || (item.Source == contextrepo.SourceActivityComment && item.ContentFormat == "html") {
				content = contextsearch.HTMLText(content)
			}
			value := contextrepo.ContextSearch{
				Terms:           r.tokenizer.Terms(item.Title, item.PathText, content),
				ExactTerms:      sharedsearch.ExactTerms(item.Title, item.PathText, content),
				Version:         r.tokenizer.Version(),
				ExactVersion:    sharedsearch.ExactExtractorVersion,
				SourceUpdatedAt: item.UpdatedAt,
			}
			stats.WouldUpdate++
			if !opts.DryRun {
				updated, err := r.store.UpdateContextSearch(ctx, item, value)
				if err != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					stats.Failed++
					stats.Failures = append(stats.Failures, MongoFailure{
						MongoItemRef: MongoItemRef{Source: item.Source, ID: item.ID},
						Error:        compactFailure(err),
					})
					continue
				}
				if updated {
					stats.Updated++
				} else {
					stats.Stale++
					stats.StaleItems = append(stats.StaleItems, MongoItemRef{Source: item.Source, ID: item.ID})
				}
			}
		}
		if opts.OnProgress != nil {
			if err := opts.OnProgress(*stats); err != nil {
				return err
			}
		}
		if len(items) < opts.BatchSize {
			return nil
		}
	}
}

func resolveSources(collection string) ([]contextrepo.SourceKind, error) {
	switch strings.ToLower(strings.TrimSpace(collection)) {
	case "", "all":
		return []contextrepo.SourceKind{contextrepo.SourceTopicDocument, contextrepo.SourceTopicArtifact, contextrepo.SourceActivityComment, contextrepo.SourceFileChunk}, nil
	case string(contextrepo.SourceTopicDocument):
		return []contextrepo.SourceKind{contextrepo.SourceTopicDocument}, nil
	case string(contextrepo.SourceTopicArtifact):
		return []contextrepo.SourceKind{contextrepo.SourceTopicArtifact}, nil
	case string(contextrepo.SourceActivityComment):
		return []contextrepo.SourceKind{contextrepo.SourceActivityComment}, nil
	case string(contextrepo.SourceFileChunk):
		return []contextrepo.SourceKind{contextrepo.SourceFileChunk}, nil
	default:
		return nil, fmt.Errorf("unsupported MongoDB backfill collection %q", collection)
	}
}
