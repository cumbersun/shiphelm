package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"time"
)

type abeeTodoRecentTaskSourceReader interface {
	RecentCreatedTaskSources(context.Context, string, string, string, string, string, int, time.Time, int) ([]repo.AbeeTodoRecentTaskSource, bool, error)
}

func loadAbeeTodoTaskContext(ctx context.Context, store abeeTodoRecentTaskSourceReader, runs abeeTodoRunStore, reader abeeTodoSourceReader, scope repo.AbeeTodoResourceRetry) ([]larkopenapi.ChatMessage, bool, error) {
	if store == nil || reader == nil {
		return nil, false, fmt.Errorf("existing Task context requires trusted store and source reader")
	}
	rows, more, err := store.RecentCreatedTaskSources(ctx, scope.Environment, scope.AppID, scope.ChatID, scope.RunKind, scope.DebugRunID, scope.MembershipGeneration, scope.WindowEnd, 20)
	if err != nil {
		return nil, false, err
	}
	return readAbeeTodoTaskContextRows(ctx, runs, reader, scope, rows, more)
}

func readAbeeTodoTaskContextRows(ctx context.Context, runs abeeTodoRunStore, reader abeeTodoSourceReader, scope repo.AbeeTodoResourceRetry, rows []repo.AbeeTodoRecentTaskSource, more bool) ([]larkopenapi.ChatMessage, bool, error) {
	var out []larkopenapi.ChatMessage
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.SourceMessageID] {
			return nil, false, fmt.Errorf("duplicate recent Task source")
		}
		seen[row.SourceMessageID] = true
		messages, err := reader.GetMessageContents(ctx, row.SourceMessageID)
		if err != nil {
			return nil, false, fmt.Errorf("read existing Task source: %w", err)
		}
		var found *larkopenapi.ChatMessage
		for i := range messages {
			if messages[i].MessageID == row.SourceMessageID {
				if found != nil {
					return nil, false, fmt.Errorf("duplicate original source")
				}
				found = &messages[i]
			}
		}
		if found == nil || found.ChatID != scope.ChatID || found.Deleted {
			return nil, false, fmt.Errorf("existing Task source missing or outside exact group")
		}
		m := *found
		if m.UpperMessageID != "" || m.MsgType == "merge_forward" {
			more = true
			continue
		}
		version, err := abeeTodoMessageVersion(m)
		if err == nil && version != row.SourceVersion && row.RunID != "" {
			if loader, ok := runs.(interface {
				Load(context.Context, string, string, string) (repo.AbeeTodoRun, error)
			}); ok {
				run, loadErr := loader.Load(ctx, row.RunID, scope.Environment, scope.AppID)
				if loadErr != nil {
					return nil, false, loadErr
				}
				partition, decodeErr := decodeAbeeTodoResourcePartition(run.ResourcePartition)
				if decodeErr != nil {
					return nil, false, decodeErr
				}
				if normalized, ok := canonicalAbeeTodoRoot(m, partition.RootMetadata[m.MessageID], scope.ChatID); ok {
					m = normalized
					version, err = abeeTodoMessageVersion(m)
				}
			}
		}
		if err != nil || version != row.SourceVersion {
			return nil, false, fmt.Errorf("existing Task source changed since its trusted receipt")
		}
		out = append(out, m)
	}
	return out, more, nil
}

func validateAbeeTodoContextLookup(e AbeeTodoEvidence, value string) error {
	switch value {
	case "":
		return nil
	case "required":
		if !e.TaskContextLookupComplete {
			return nil
		}
	case "unresolved":
		if e.TaskContextLookupComplete {
			return nil
		}
	}
	return fmt.Errorf("invalid or repeated existing Task context lookup")
}
