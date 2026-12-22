package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// AbeeTodoWindowCollectionInput carries a proven thread-coverage result from
// the source index. Missing old-thread coverage cannot be called zero TODO.
type abeeTodoRecalledSourceReader interface {
	IsSourceRecalled(context.Context, string, string, string, string) (bool, error)
}

type abeeTodoResourceFailureRecorder interface {
	RecordResourceFailures(context.Context, repo.AbeeTodoResourceRetry, map[string]string) error
}

type AbeeTodoWindowCollectionInput struct {
	TaskContextDirectory       []abeeTodoTaskDirectoryEntry
	TaskContextMessages        []larkopenapi.ChatMessage
	TaskContextLookupComplete  bool
	TaskContextLookupTruncated bool
	FrozenIsolationVersion     int
	FrozenUnavailableContext   map[string]string
	FrozenReadOnlySources      []string
	RetryAttempt               int
	RunKind                    string
	DebugRunID                 string
	RetrySourceIDs             []string
	ResourceFailures           abeeTodoResourceFailureRecorder
	FrozenResourceFailures     map[string]string
	Environment                string
	AppID                      string
	Group                      AbeeTodoGroupContext
	WindowStart                time.Time
	WindowEnd                  time.Time
	CoverageComplete           bool
	KnownThreadIDs             []string
	IndexedMessageIDs          []string
	MembershipMaxAge           time.Duration
	ResourceLookup             larkabee.LarkResourceLookup
	RecalledSources            abeeTodoRecalledSourceReader
}

type abeeTodoThreadIndex interface {
	BackfillCursor(context.Context, string, string, string, int, time.Time) (time.Time, error)
	CoverageReady(context.Context, string, string, string, int, time.Time, time.Time) (bool, error)
	KnownThreadIDs(context.Context, string, string, string, int) ([]string, error)
	Remember(context.Context, string, string, string, int, []string) error
	MarkCovered(context.Context, string, string, string, int, time.Time, time.Time) error
}

// BackfillAbeeTodoThreads establishes contiguous old-topic coverage without
// presenting historical messages as new TODO candidates. Each complete Lark
// page advances a persisted cursor; incomplete reads leave that cursor intact.
func BackfillAbeeTodoThreads(ctx context.Context, reader AbeeDailyHistoryReader, membership abeeTodoMembershipReader, index abeeTodoThreadIndex, input AbeeTodoIndexedWindowInput, maxWindows int, now func() time.Time) (bool, error) {
	w := input.Window
	if reader == nil || membership == nil || index == nil || now == nil || maxWindows < 1 || maxWindows > 90 ||
		input.Baseline.IsZero() || !input.Baseline.Before(w.WindowStart) || w.MembershipMaxAge <= 0 || now().Before(w.WindowStart) {
		return false, fmt.Errorf("Abee TODO thread backfill requires bounded window and complete scope")
	}
	cursor, err := index.BackfillCursor(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, input.Baseline)
	if err != nil {
		return false, fmt.Errorf("read Abee TODO backfill cursor: %w", err)
	}
	if cursor.Before(input.Baseline) {
		return false, fmt.Errorf("Abee TODO backfill cursor predates baseline")
	}
	for count := 0; count < maxWindows && cursor.Before(w.WindowStart); count++ {
		if err := requireAbeeTodoGroupGeneration(ctx, membership, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, now(), w.MembershipMaxAge); err != nil {
			return false, err
		}
		if err := ensureAbeeCurrentMember(ctx, reader, w.Group.ChatID); err != nil {
			return false, err
		}
		end := cursor.Add(24 * time.Hour)
		if end.After(w.WindowStart) {
			end = w.WindowStart
		}
		messages, err := reader.ListChatMessages(ctx, w.Group.ChatID, cursor, end)
		if err != nil {
			return false, fmt.Errorf("read Abee TODO historical chat window: %w", err)
		}
		threadIDs := make([]string, 0)
		for _, message := range messages {
			include, err := abeeHistoryMessageInWindow(message, w.Group.ChatID, cursor, end)
			if err != nil {
				return false, fmt.Errorf("Abee TODO historical window contains invalid source")
			}
			if !include {
				continue
			}
			if id := strings.TrimSpace(message.ThreadID); id != "" {
				threadIDs = append(threadIDs, id)
			}
		}
		if err := index.Remember(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, threadIDs); err != nil {
			return false, fmt.Errorf("save Abee TODO historical thread IDs: %w", err)
		}
		if err := requireAbeeTodoGroupGeneration(ctx, membership, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, now(), w.MembershipMaxAge); err != nil {
			return false, err
		}
		if err := index.MarkCovered(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, cursor, end); err != nil {
			return false, fmt.Errorf("advance Abee TODO historical coverage: %w", err)
		}
		cursor = end
	}
	if cursor.Before(w.WindowStart) {
		return false, ErrAbeeBackfillBudgetExceeded
	}
	return true, nil
}

type AbeeTodoIndexedWindowInput struct {
	Window   AbeeTodoWindowCollectionInput
	Baseline time.Time
}

// CollectAbeeTodoIndexedWindowEvidence reads the durable generation-scoped
// thread index, then advances coverage only after a complete window succeeds.
func CollectAbeeTodoIndexedWindowEvidence(ctx context.Context, reader AbeeDailyHistoryReader, membership abeeTodoMembershipReader, index abeeTodoThreadIndex, input AbeeTodoIndexedWindowInput, now func() time.Time) (AbeeTodoEvidence, error) {
	var empty AbeeTodoEvidence
	w := input.Window
	if index == nil || input.Baseline.IsZero() || input.Baseline.After(w.WindowStart) {
		return empty, fmt.Errorf("Abee TODO indexed window requires coverage baseline and index")
	}
	if now == nil || now().Before(w.WindowEnd) {
		return empty, fmt.Errorf("Abee TODO indexed window is not finished")
	}
	var known []string
	if input.Baseline.Before(w.WindowStart) {
		ready, err := index.CoverageReady(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, input.Baseline, w.WindowStart)
		if err != nil {
			return empty, fmt.Errorf("check Abee TODO old-thread coverage: %w", err)
		}
		if !ready {
			return empty, ErrAbeeThreadCoverageUnknown
		}
		known, err = index.KnownThreadIDs(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration)
		if err != nil {
			return empty, fmt.Errorf("read Abee TODO old-thread IDs: %w", err)
		}
	}
	w.CoverageComplete = true
	w.KnownThreadIDs = known
	// First replies can start a topic on an old root, and chat history only
	// returns roots created in the requested interval. Event coordinates must
	// be read even when historical topic coverage was already established.
	if coordinates, ok := index.(interface {
		WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	}); ok {
		ids, err := coordinates.WindowMessageIDs(ctx, w.Environment, w.AppID, w.Group.ChatID, w.WindowStart, w.WindowEnd)
		if err != nil {
			return empty, fmt.Errorf("read Abee TODO message coordinates: %w", err)
		}
		w.IndexedMessageIDs = append(w.IndexedMessageIDs, ids...)
	}
	if w.RunKind != "" {
		w.ResourceFailures, _ = index.(abeeTodoResourceFailureRecorder)
	}
	evidence, err := CollectAbeeTodoWindowEvidence(ctx, reader, membership, w, now)
	if err != nil {
		return empty, err
	}
	if err := index.Remember(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, evidence.threadIDs); err != nil {
		return empty, fmt.Errorf("save Abee TODO thread IDs: %w", err)
	}
	if err := index.MarkCovered(ctx, w.Environment, w.AppID, w.Group.ChatID, w.Group.MembershipGeneration, w.WindowStart, w.WindowEnd); err != nil {
		return empty, fmt.Errorf("advance Abee TODO thread coverage: %w", err)
	}
	return evidence, nil
}

// CollectAbeeTodoWindowEvidence reuses the daily collector's complete page,
// old-thread and source-consistency checks, while retaining old messages only
// as context. The current membership generation is checked before and after
// history reads; neither a partial page nor a rejoin produces a valid input.
func CollectAbeeTodoWindowEvidence(ctx context.Context, reader AbeeDailyHistoryReader, membership abeeTodoMembershipReader, input AbeeTodoWindowCollectionInput, now func() time.Time) (AbeeTodoEvidence, error) {
	if reader == nil || membership == nil || now == nil || !input.CoverageComplete || input.MembershipMaxAge <= 0 ||
		input.WindowStart.IsZero() || !input.WindowStart.Before(input.WindowEnd) {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO window requires complete thread coverage and readers")
	}
	if now().Before(input.WindowEnd) {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO window has not ended")
	}
	check := func() error {
		return requireAbeeTodoGroupGeneration(ctx, membership, input.Environment, input.AppID, input.Group.ChatID, input.Group.MembershipGeneration, now(), input.MembershipMaxAge)
	}
	if err := check(); err != nil {
		return AbeeTodoEvidence{}, err
	}
	var confirmedRecall func(context.Context, string) (bool, error)
	if input.RecalledSources != nil {
		confirmedRecall = func(readCtx context.Context, messageID string) (bool, error) {
			return input.RecalledSources.IsSourceRecalled(readCtx, input.Environment, input.AppID, input.Group.ChatID, messageID)
		}
	}
	sourceFailures := map[string]string{}
	for id, code := range input.FrozenResourceFailures {
		sourceFailures[id] = code
	}
	var isolated map[string]string
	if input.ResourceFailures != nil {
		isolated = sourceFailures
	}
	collection, err := collectAbeeHistoryMessagesScoped(ctx, reader, input.Group.ChatID, input.WindowStart, input.WindowEnd, input.KnownThreadIDs, true, confirmedRecall, isolated, input.IndexedMessageIDs...)
	if err != nil {
		return AbeeTodoEvidence{}, fmt.Errorf("collect complete Abee TODO window: %w", err)
	}
	if len(collection.Warnings) != 0 && input.ResourceFailures == nil {
		return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO window has unreadable forwarded material: %s", strings.Join(collection.Warnings, "; "))
	}
	for _, message := range collection.Messages {
		if message.Deleted {
			if input.ResourceFailures != nil {
				sourceFailures[message.MessageID] = "SOURCE_RECALLED"
				continue
			}
			return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO window contains recalled source %s requiring tombstone reconciliation", message.MessageID)
		}
	}
	selectUserMessages := func(messages []larkopenapi.ChatMessage) []larkopenapi.ChatMessage {
		result := make([]larkopenapi.ChatMessage, 0, len(messages))
		for _, message := range messages {
			if message.Deleted || message.Sender.SenderType != "user" {
				continue
			}
			// The chat/thread endpoint may omit chat_id in an item. The entire
			// response was retrieved through this checked chat and nonempty
			// conflicting identities were rejected by the shared collector.
			if message.ChatID == "" {
				message.ChatID = input.Group.ChatID
			}
			result = append(result, message)
		}
		return result
	}
	sources := selectUserMessages(collection.Messages)
	if input.ResourceFailures != nil {
		evidence, err := collectAbeeTodoIsolatedEvidence(ctx, reader, input, sources, collection, sourceFailures)
		if err != nil {
			return AbeeTodoEvidence{}, err
		}
		if err := check(); err != nil {
			return AbeeTodoEvidence{}, err
		}
		evidence.threadIDs = append([]string(nil), collection.ThreadIDs...)
		if input.FrozenIsolationVersion > 0 && input.FrozenIsolationVersion < 5 {
			return evidence, nil
		}
		return bindAbeeTodoBotIdentity(ctx, reader, evidence)
	}
	contextSources, err := collectAbeeTodoReferencedContext(ctx, reader, input.Group.ChatID, sources, collection.Messages, collection.ContextMessages)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	resources, err := ReadAbeeTodoResources(ctx, input.ResourceLookup, append(append([]larkopenapi.ChatMessage(nil), sources...), contextSources...))
	if err != nil {
		return AbeeTodoEvidence{}, fmt.Errorf("read Abee TODO window resources: %w", err)
	}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: input.Group.ChatID, WindowStart: input.WindowStart, WindowEnd: input.WindowEnd,
		Complete: true, Messages: sources, ContextMessages: contextSources,
		Resources: resources, ResourceLookup: input.ResourceLookup,
	}, input.Group)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	if err := check(); err != nil {
		return AbeeTodoEvidence{}, err
	}
	evidence.threadIDs = append([]string(nil), collection.ThreadIDs...)
	if input.FrozenIsolationVersion > 0 && input.FrozenIsolationVersion < 5 {
		return evidence, nil
	}
	return bindAbeeTodoBotIdentity(ctx, reader, evidence)
}

// Only explicit reply roots/parents can import an app card. They remain
// background, never independent promises or task assignees. Missing roots are
// not silently converted into a complete input.
func collectAbeeTodoReferencedContext(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, sources, current, background []larkopenapi.ChatMessage) ([]larkopenapi.ChatMessage, error) {
	known := map[string]larkopenapi.ChatMessage{}
	primary := map[string]bool{}
	referenced := map[string]bool{}
	for _, message := range append(append([]larkopenapi.ChatMessage(nil), current...), background...) {
		known[message.MessageID] = message
	}
	for _, message := range sources {
		primary[message.MessageID] = true
		for _, id := range []string{message.RootID, message.ParentID} {
			if id = strings.TrimSpace(id); id != "" {
				referenced[id] = true
			}
		}
	}
	if len(referenced) > 128 {
		return nil, fmt.Errorf("Abee TODO reply context exceeds read budget")
	}
	result := []larkopenapi.ChatMessage{}
	seen := map[string]bool{}
	for _, message := range background {
		if !message.Deleted && message.Sender.SenderType == "user" {
			if message.ChatID == "" {
				message.ChatID = chatID
			}
			result = append(result, message)
			seen[message.MessageID] = true
		}
	}
	for id := range referenced {
		if primary[id] || seen[id] {
			continue
		}
		message, found := known[id]
		if !found {
			lookup, ok := reader.(abeeTodoSourceReader)
			if !ok {
				return nil, fmt.Errorf("Abee TODO reply context reader is unavailable")
			}
			items, err := lookup.GetMessageContents(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("read Abee TODO reply context: %w", err)
			}
			for _, item := range items {
				if item.MessageID == id {
					if found {
						return nil, fmt.Errorf("Abee TODO reply context is duplicated")
					}
					message, found = item, true
				}
			}
			// An unscoped message lookup must prove the chat independently.
			if !found || message.ChatID != chatID {
				return nil, fmt.Errorf("Abee TODO reply context is missing or outside chat")
			}
		} else if message.ChatID == "" {
			message.ChatID = chatID
		}
		if message.Deleted || message.ChatID != chatID {
			return nil, fmt.Errorf("Abee TODO reply context is recalled or outside chat")
		}
		result = append(result, message)
		seen[id] = true
	}
	return result, nil
}
