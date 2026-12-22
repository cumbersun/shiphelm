package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"sort"
)

type abeeTodoResourcePartition struct {
	BotOpenID              string                          `json:"bot_open_id,omitempty"`
	RecoveryParentRunID    string                          `json:"recovery_parent_run_id,omitempty"`
	CoordinateIndexVersion int                             `json:"coordinate_index_version,omitempty"`
	CollectedSourceHandles []string                        `json:"collected_source_handles,omitempty"`
	UnavailableContextIDs  map[string]string               `json:"unavailable_context_ids,omitempty"`
	RootMetadata           map[string]abeeTodoRootMetadata `json:"root_metadata,omitempty"`
	ReadOnlySourceHandles  []string                        `json:"read_only_source_handles,omitempty"`
	ReviewIsolationVersion int                             `json:"review_isolation_version,omitempty"`
	RetryAttempt           int                             `json:"retry_attempt,omitempty"`
	ReviewSourceFailures   map[string]string               `json:"review_source_failures,omitempty"`
	Enabled                bool                            `json:"enabled"`
	UnavailableSources     map[string]string               `json:"unavailable_sources,omitempty"`
	RetrySourceHandles     []string                        `json:"retry_source_handles,omitempty"`
}

func abeeTodoResourcePartitionJSON(e AbeeTodoEvidence) string {
	roots := make(map[string]abeeTodoRootMetadata)
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		if m, ok := e.rootMetadata[s.Handle]; ok && m.Version == s.Version {
			roots[s.Handle] = m
		}
	}
	opaque := map[string]string{}
	collected := make([]string, 0, len(e.Sources)+len(e.UnavailableSources))
	for _, source := range e.Sources {
		collected = append(collected, source.Handle)
	}
	for id := range e.UnavailableSources {
		collected = append(collected, id)
	}
	sort.Strings(collected)
	for _, source := range e.ContextSources {
		if source.ResourceAvailability == "unavailable" {
			opaque[source.Handle] = "RESOURCE_UNAVAILABLE"
		}
	}
	raw, _ := json.Marshal(abeeTodoResourcePartition{BotOpenID: e.BotOpenID, RecoveryParentRunID: e.recoveryParentRunID, CoordinateIndexVersion: 1, CollectedSourceHandles: collected, UnavailableContextIDs: opaque, RootMetadata: roots, ReadOnlySourceHandles: e.ReadOnlySourceHandles, Enabled: e.isolationEnabled, ReviewIsolationVersion: e.ReviewIsolationVersion, UnavailableSources: e.UnavailableSources, RetrySourceHandles: e.RetrySourceHandles, RetryAttempt: e.RetryAttempt})
	return string(raw)
}
func decodeAbeeTodoResourcePartition(raw string) (abeeTodoResourcePartition, error) {
	var p abeeTodoResourcePartition
	if raw == "" {
		return p, nil
	}
	if json.Unmarshal([]byte(raw), &p) != nil {
		return p, fmt.Errorf("invalid frozen resource partition")
	}
	return p, nil
}

// The execution gate recreates the frozen partition without enqueueing work.
type abeeTodoReadOnlyResourceFailures struct{}

func (abeeTodoReadOnlyResourceFailures) RecordResourceFailures(context.Context, repo.AbeeTodoResourceRetry, map[string]string) error {
	return nil
}
func (p abeeTodoResourcePartition) recorder() abeeTodoResourceFailureRecorder {
	if p.Enabled {
		return abeeTodoReadOnlyResourceFailures{}
	}
	return nil
}
