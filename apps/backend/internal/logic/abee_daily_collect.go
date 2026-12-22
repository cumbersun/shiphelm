package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

var ErrAbeeNotInChat = errors.New("Abee is no longer in the chat")
var ErrAbeeThreadCoverageUnknown = errors.New("Abee old-thread coverage is unknown")
var ErrAbeeBackfillBudgetExceeded = errors.New("Abee old-thread backfill needs another run")
var ErrAbeeBackfillBeforeEligibleDay = errors.New("Abee daily backfill target predates eligible day")

type AbeeDailyHistoryReader interface {
	ListChats(context.Context) ([]larkopenapi.ChatSummary, error)
	ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error)
	ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error)
}

type AbeeDailyCollection struct {
	// Corrections are refreshed original sources, negative context only.
	Corrections           []larkopenapi.ChatMessage
	Messages              []larkopenapi.ChatMessage
	ContextMessages       []larkopenapi.ChatMessage
	RecentContextMessages []larkopenapi.ChatMessage
	Warnings              []string
	ThreadIDs             []string
	RecalledMessageIDs    []string
}

func ExcludeAbeeDailySelfMessages(messages []larkopenapi.ChatMessage, appID string) []larkopenapi.ChatMessage {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return messages
	}
	filtered := make([]larkopenapi.ChatMessage, 0, len(messages))
	for _, message := range messages {
		if message.Sender.SenderType == "app" && strings.TrimSpace(message.Sender.ID) == appID && isAbeeDailyCard(message) {
			continue
		}
		filtered = append(filtered, message)
	}
	return filtered
}

// Lark exposes sent cards under header.title, but can flatten it to title in
// history. Match the card title we generate, not all replies from this app.
func isAbeeDailyCard(message larkopenapi.ChatMessage) bool {
	if message.MsgType != "interactive" {
		return false
	}
	var card struct {
		Title  json.RawMessage `json:"title"`
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
	}
	if json.Unmarshal([]byte(message.Body.Content), &card) != nil {
		return false
	}
	title := card.Header.Title.Content
	if title == "" {
		_ = json.Unmarshal(card.Title, &title)
	}
	return strings.HasPrefix(title, "讨论总结 · ") || strings.HasPrefix(title, "昨日讨论总结") || strings.HasPrefix(title, "测试窗口讨论摘要 · ")
}

type abeeDailyThreadIndex interface {
	WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	KnownThreadIDs(context.Context, string, string, string) ([]string, error)
	RecalledMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error)
	Remember(context.Context, string, string, string, []string) error
	CoverageReady(context.Context, string, string, string, time.Time) (bool, error)
	MarkCovered(context.Context, string, string, string, time.Time, time.Time) error
}

type abeeDailyBackfillIndex interface {
	BackfillCursor(context.Context, string, string, string) (time.Time, error)
	Remember(context.Context, string, string, string, []string) error
	MarkCovered(context.Context, string, string, string, time.Time, time.Time) error
}

// BackfillAbeeDailyThreads builds the thread index from the first eligible
// binding through the job start. Each complete chat window advances a durable
// cursor, so a later run can resume without trusting partial page results.
func BackfillAbeeDailyThreads(ctx context.Context, reader AbeeDailyHistoryReader, index abeeDailyBackfillIndex, job repo.AbeeDailySummaryJob, maxWindows int) (bool, error) {
	if reader == nil || index == nil || maxWindows <= 0 || strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" || job.WindowStart.IsZero() {
		return false, fmt.Errorf("Abee daily backfill requires reader, index, scope, target and positive budget")
	}
	cursor, err := index.BackfillCursor(ctx, job.Environment, job.AppID, job.ChatID)
	if err != nil {
		return false, fmt.Errorf("read Abee daily backfill cursor: %w", err)
	}
	if cursor.IsZero() {
		return false, fmt.Errorf("Abee daily backfill cursor is missing")
	}
	if cursor.After(job.WindowStart) {
		return false, ErrAbeeBackfillBeforeEligibleDay
	}
	if cursor.Equal(job.WindowStart) {
		// A group whose first eligible day begins at the summary boundary has
		// no prior history to backfill. Store a tiny sentinel interval so the
		// daily claim predicate can distinguish this from unknown coverage.
		if err := index.MarkCovered(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart.Add(-time.Second), job.WindowStart); err != nil {
			return false, fmt.Errorf("mark empty Abee historical coverage: %w", err)
		}
		return true, nil
	}
	if err := ensureAbeeCurrentMember(ctx, reader, job.ChatID); err != nil {
		return false, err
	}
	for n := 0; n < maxWindows && cursor.Before(job.WindowStart); n++ {
		end := cursor.Add(24 * time.Hour)
		if end.After(job.WindowStart) {
			end = job.WindowStart
		}
		messages, err := reader.ListChatMessages(ctx, job.ChatID, cursor, end)
		if err != nil {
			return false, fmt.Errorf("read Abee backfill chat history: %w", err)
		}
		ids := make([]string, 0)
		for _, message := range messages {
			include, err := abeeHistoryMessageInWindow(message, job.ChatID, cursor, end)
			if err != nil {
				return false, fmt.Errorf("Abee backfill contains message outside requested window")
			}
			if !include {
				continue
			}
			if id := strings.TrimSpace(message.ThreadID); id != "" {
				ids = append(ids, id)
			}
		}
		if err := index.Remember(ctx, job.Environment, job.AppID, job.ChatID, ids); err != nil {
			return false, fmt.Errorf("save Abee backfill thread IDs: %w", err)
		}
		if err := index.MarkCovered(ctx, job.Environment, job.AppID, job.ChatID, cursor, end); err != nil {
			return false, fmt.Errorf("advance Abee backfill coverage: %w", err)
		}
		cursor = end
	}
	if cursor.Before(job.WindowStart) {
		return false, ErrAbeeBackfillBudgetExceeded
	}
	return true, nil
}

// CollectAbeeDailyJobMessages includes the already indexed old threads and
// records newly discovered thread IDs. A caller must establish initial thread
// index coverage before using this result to decide that a day was quiet.
func CollectAbeeDailyJobMessages(ctx context.Context, reader AbeeDailyHistoryReader, threads abeeDailyThreadIndex, job repo.AbeeDailySummaryJob) (AbeeDailyCollection, error) {
	var empty AbeeDailyCollection
	if threads == nil {
		return empty, fmt.Errorf("Abee daily thread index is required")
	}
	ready, err := threads.CoverageReady(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart)
	if err != nil {
		return empty, fmt.Errorf("check Abee old-thread coverage: %w", err)
	}
	if !ready {
		return empty, ErrAbeeThreadCoverageUnknown
	}
	known, err := threads.KnownThreadIDs(ctx, job.Environment, job.AppID, job.ChatID)
	if err != nil {
		return empty, fmt.Errorf("read Abee daily thread index: %w", err)
	}
	recalled, err := threads.RecalledMessageIDs(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart, job.WindowEnd)
	if err != nil {
		return empty, fmt.Errorf("read Abee recall events: %w", err)
	}
	ids, err := threads.WindowMessageIDs(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart, job.WindowEnd)
	if err != nil {
		return empty, fmt.Errorf("read Abee daily message index: %w", err)
	}
	result, err := collectAbeeDailyMessagesWithEditIsolation(ctx, reader, job.ChatID, job.WindowStart, job.WindowEnd, known, ids...)
	if err != nil {
		return empty, err
	}
	if err := collectAbeeDailyRecentContext(ctx, reader, job, &result); err != nil {
		return empty, err
	}
	if err := threads.Remember(ctx, job.Environment, job.AppID, job.ChatID, result.ThreadIDs); err != nil {
		return empty, fmt.Errorf("save Abee daily thread index: %w", err)
	}
	if err := threads.MarkCovered(ctx, job.Environment, job.AppID, job.ChatID, job.WindowStart, job.WindowEnd); err != nil {
		return empty, fmt.Errorf("advance Abee old-thread coverage: %w", err)
	}
	result.RecalledMessageIDs = recalled
	return result, nil
}

// CollectAbeeDailyMessages reads a complete chat window and each supplied or
// newly discovered thread. Callers must supply the persisted old-thread index;
// this function cannot discover older threads from a single day's chat window.
// On any page, timestamp or membership failure it discards all partial input.
func CollectAbeeDailyMessages(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, start, end time.Time, knownThreadIDs []string, indexedIDs ...string) (AbeeDailyCollection, error) {
	return collectAbeeHistoryMessages(ctx, reader, chatID, start, end, knownThreadIDs, false, nil, indexedIDs...)
}

// TODO evidence accepts only human statements. Discover all threads first, then
// exclude non-user content before validating mutable source timestamps.
func collectAbeeHistoryMessages(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, start, end time.Time, knownThreadIDs []string, usersOnly bool, confirmedRecall func(context.Context, string) (bool, error), indexedIDs ...string) (AbeeDailyCollection, error) {
	return collectAbeeHistoryMessagesScoped(ctx, reader, chatID, start, end, knownThreadIDs, usersOnly, confirmedRecall, nil, indexedIDs...)
}

func collectAbeeHistoryMessagesScoped(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, start, end time.Time, knownThreadIDs []string, usersOnly bool, confirmedRecall func(context.Context, string) (bool, error), sourceFailures map[string]string, indexedIDs ...string) (AbeeDailyCollection, error) {
	return collectAbeeHistoryMessagesWithEditPolicy(ctx, reader, chatID, start, end, knownThreadIDs, usersOnly, confirmedRecall, sourceFailures, false, indexedIDs...)
}

// Scheduled summaries isolate versions that are unavailable for the frozen
// window. Strict history/TODO callers keep their existing rejection policy.
func collectAbeeDailyMessagesWithEditIsolation(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, start, end time.Time, knownThreadIDs []string, indexedIDs ...string) (AbeeDailyCollection, error) {
	return collectAbeeHistoryMessagesWithEditPolicy(ctx, reader, chatID, start, end, knownThreadIDs, false, nil, nil, true, indexedIDs...)
}

// abeeTodoSourceReadConflict holds back one message whose two reads disagree.
// Nothing proves which copy was said, so it grounds no task.
const abeeTodoSourceReadConflict = "SOURCE_READ_CONFLICT"

// abeeHistoryConflicts names the fields on which two reads of one message
// disagree. It never returns message content.
func abeeHistoryConflicts(a, b larkopenapi.ChatMessage) (identity, content []string) {
	differs := func(x, y string) bool { return x != "" && y != "" && x != y }
	if a.CreateTime != b.CreateTime {
		identity = append(identity, "create_time")
	}
	if differs(a.ChatID, b.ChatID) {
		identity = append(identity, "chat_id")
	}
	if differs(a.ThreadID, b.ThreadID) {
		identity = append(identity, "thread_id")
	}
	if differs(a.RootID, b.RootID) {
		identity = append(identity, "root_id")
	}
	if differs(a.Sender.ID, b.Sender.ID) {
		identity = append(identity, "sender_id")
	}
	if a.UpdateTime != b.UpdateTime {
		content = append(content, "update_time")
	}
	if a.Body.Content != b.Body.Content {
		content = append(content, "content")
	}
	if a.Deleted != b.Deleted {
		content = append(content, "deleted")
	}
	return identity, content
}

// abeeHistoryCopyIsNewer keeps a recall over any readable copy, then the later
// update. Equal copies keep the first read, so the result is stable.
func abeeHistoryCopyIsNewer(candidate, current larkopenapi.ChatMessage) bool {
	if candidate.Deleted != current.Deleted {
		return candidate.Deleted
	}
	a, _ := parseAbeeMessageTime(candidate.UpdateTime)
	b, _ := parseAbeeMessageTime(current.UpdateTime)
	return a.After(b)
}

func collectAbeeHistoryMessagesWithEditPolicy(ctx context.Context, reader AbeeDailyHistoryReader, chatID string, start, end time.Time, knownThreadIDs []string, usersOnly bool, confirmedRecall func(context.Context, string) (bool, error), sourceFailures map[string]string, isolatePostWindowEdits bool, indexedIDs ...string) (AbeeDailyCollection, error) {
	var empty AbeeDailyCollection
	chatID = strings.TrimSpace(chatID)
	if reader == nil || chatID == "" || start.IsZero() || !start.Before(end) {
		return empty, fmt.Errorf("Abee daily collection requires reader, chat and valid window")
	}
	if err := ensureAbeeCurrentMember(ctx, reader, chatID); err != nil {
		return empty, err
	}
	chatMessages, err := reader.ListChatMessages(ctx, chatID, start, end)
	if err != nil {
		return empty, fmt.Errorf("read Abee chat history: %w", err)
	}
	listed := map[string]bool{}
	for _, m := range chatMessages {
		listed[m.MessageID] = true
	}
	for _, id := range indexedIDs {
		if listed[id] {
			continue
		}
		lookup, ok := reader.(abeeDailyMessageReader)
		if !ok {
			return empty, fmt.Errorf("Abee daily indexed message reader is unavailable")
		}
		items, err := lookup.GetMessageContents(ctx, id)
		if err != nil {
			return empty, fmt.Errorf("read indexed daily message: %w", err)
		}
		found := false
		for _, m := range items {
			if m.MessageID == id {
				chatMessages = append(chatMessages, m)
				found = true
				listed[id] = true
				break
			}
		}
		if !found {
			return empty, fmt.Errorf("indexed daily message missing from response")
		}
	}
	threadIDs := make(map[string]bool, len(knownThreadIDs))
	for _, id := range knownThreadIDs {
		if id = strings.TrimSpace(id); id != "" {
			threadIDs[id] = true
		}
	}
	for _, message := range chatMessages {
		if message.MessageID == "" || (message.ChatID != "" && message.ChatID != chatID) {
			return empty, fmt.Errorf("Abee chat history contains invalid message identity")
		}
		created, err := parseAbeeMessageTime(message.CreateTime)
		if err != nil {
			return empty, fmt.Errorf("Abee history contains invalid create_time: %w", err)
		}
		updated := time.Time{}
		if message.UpdateTime != "" {
			updated, err = parseAbeeMessageTime(message.UpdateTime)
			if err != nil {
				return empty, fmt.Errorf("Abee history contains invalid update_time: %w", err)
			}
		}
		inWindow := func(at time.Time) bool { return !at.IsZero() && !at.Before(start) && at.Before(end) }
		if !inWindow(created) && !inWindow(updated) {
			// Rounded future items cannot discover a topic in this window.
			// A current root still needs its thread read after a later edit:
			// the root's unreadable old version does not erase human replies.
			// Known historical topics retain their separate complete read path.
			continue
		}
		if id := strings.TrimSpace(message.ThreadID); id != "" {
			threadIDs[id] = true
		}
	}
	ids := make([]string, 0, len(threadIDs))
	for id := range threadIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	all := make([]larkopenapi.ChatMessage, 0, len(chatMessages))
	all = append(all, chatMessages...)
	for _, id := range ids {
		messages, err := reader.ListThreadMessages(ctx, id)
		if err != nil {
			return empty, fmt.Errorf("read Abee thread history: %w", err)
		}
		all = append(all, messages...)
	}
	seen := make(map[string]larkopenapi.ChatMessage, len(all))
	postWindowEdits := make(map[string]bool)
	result := AbeeDailyCollection{ThreadIDs: ids}
	for _, message := range all {
		if strings.TrimSpace(message.MessageID) == "" || (message.ChatID != "" && message.ChatID != chatID) {
			return empty, fmt.Errorf("Abee history contains invalid message identity")
		}
		if usersOnly && message.Sender.SenderType != "user" {
			continue
		}
		if usersOnly && message.Deleted && confirmedRecall != nil {
			confirmed, err := confirmedRecall(ctx, message.MessageID)
			if err != nil {
				return empty, fmt.Errorf("read durable TODO source recall: %w", err)
			}
			if confirmed {
				continue
			}
		}
		created, err := parseAbeeMessageTime(message.CreateTime)
		if err != nil {
			return empty, fmt.Errorf("Abee history contains invalid create_time: %w", err)
		}
		updated := time.Time{}
		if message.UpdateTime != "" {
			updated, err = parseAbeeMessageTime(message.UpdateTime)
			if err != nil {
				return empty, fmt.Errorf("Abee history contains invalid update_time: %w", err)
			}
		}
		if sourceFailures != nil && message.Deleted {
			sourceFailures[message.MessageID] = "SOURCE_RECALLED"
			continue
		}
		if message.Deleted && updated.IsZero() {
			return empty, fmt.Errorf("Abee deleted message has no update_time")
		}
		inWindow := func(at time.Time) bool { return !at.IsZero() && !at.Before(start) && at.Before(end) }
		if inWindow(created) && !updated.IsZero() && !updated.Before(end) {
			if sourceFailures != nil {
				sourceFailures[message.MessageID] = "SOURCE_CHANGED_AFTER_WINDOW"
				continue
			}
			if !isolatePostWindowEdits {
				return empty, fmt.Errorf("Abee day message changed after frozen window; historical content is unavailable")
			}
			// Lark provides only the current version. Never pass a later edit
			// off as evidence from the frozen window, but do not fail unrelated
			// discussion or stall every subsequent recurring window. The edit
			// is eligible in the window containing its update_time.
			if !postWindowEdits[message.MessageID] {
				result.Warnings = append(result.Warnings, abeeDailyPostWindowOmissionWarning(message.MessageID))
				postWindowEdits[message.MessageID] = true
			}
			continue
		}
		if !inWindow(created) && !inWindow(updated) {
			continue
		}
		if earlier, exists := seen[message.MessageID]; exists {
			identity, content := abeeHistoryConflicts(earlier, message)
			if len(identity) == 0 && len(content) > 0 && sourceFailures != nil {
				sourceFailures[message.MessageID] = abeeTodoSourceReadConflict
				continue
			}
			if len(identity) > 0 || len(content) > 0 && !isolatePostWindowEdits {
				return empty, fmt.Errorf("Abee history changed during collection: %s", strings.Join(append(identity, content...), ","))
			}
			if len(content) > 0 && abeeHistoryCopyIsNewer(message, earlier) {
				seen[message.MessageID] = message
				for i := range result.Messages {
					if result.Messages[i].MessageID == message.MessageID {
						result.Messages[i] = message
					}
				}
			}
			continue
		}
		seen[message.MessageID] = message
		result.Messages = append(result.Messages, message)
	}
	if sourceFailures != nil {
		result.Messages = slices.DeleteFunc(result.Messages, func(m larkopenapi.ChatMessage) bool {
			return sourceFailures[m.MessageID] == abeeTodoSourceReadConflict
		})
	}
	// Background is separate from new evidence: it cannot make an empty window
	// publish, and only topics with an actual in-window update are included.
	activeThreads := map[string]bool{}
	parents := map[string]bool{}
	for _, message := range result.Messages {
		if message.ThreadID != "" {
			activeThreads[message.ThreadID] = true
		}
		if message.RootID != "" {
			parents[message.RootID] = true
		}
		if message.ParentID != "" {
			parents[message.ParentID] = true
		}
	}
	for _, message := range all {
		if usersOnly && message.Sender.SenderType != "user" {
			continue
		}
		if _, exists := seen[message.MessageID]; exists {
			continue
		}
		if !activeThreads[message.ThreadID] && !parents[message.MessageID] {
			continue
		}
		created, _ := parseAbeeMessageTime(message.CreateTime)
		updated, _ := parseAbeeMessageTime(message.UpdateTime)
		if message.Deleted || !created.Before(start) || (!updated.IsZero() && !updated.Before(end)) {
			continue
		}
		seen[message.MessageID] = message
		result.ContextMessages = append(result.ContextMessages, message)
	}
	expandAbeeDailyForwards(ctx, reader, &result, end)
	return result, nil
}

func ensureAbeeCurrentMember(ctx context.Context, reader AbeeDailyHistoryReader, chatID string) error {
	chats, err := reader.ListChats(ctx)
	if err != nil {
		return fmt.Errorf("read Abee chat membership: %w", err)
	}
	member := false
	for _, chat := range chats {
		if chat.ChatID == chatID {
			member = true
			break
		}
	}
	if !member {
		return ErrAbeeNotInChat
	}
	return nil
}

func parseAbeeMessageTime(raw string) (time.Time, error) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1_000_000_000_000 {
		return time.Time{}, fmt.Errorf("expected millisecond timestamp")
	}
	return time.UnixMilli(value), nil
}
