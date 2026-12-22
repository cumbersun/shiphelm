package repo

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

// AbeeTodoStatusCursor is a keyset position within one daily summary's
// TODO candidate scan. Callers must keep the same scope and cutoff on
// every page and must not publish a partial result as complete.
type AbeeTodoStatusCursor struct {
	RecognizedAt time.Time
	ID           string
}

// ListStatusCandidates reads only TODOs recognized before the summary window
// ends. Debug tasks are isolated by their exact run ID; a natural-day summary
// never includes them. The extra row makes truncation observable to callers.
func (r *AbeeTodoRepository) ListStatusCandidates(ctx context.Context, environment, appID, chatID,
	runKind, debugRunID string, windowEnd time.Time, after AbeeTodoStatusCursor, limit int,
) ([]AbeeTodoItem, AbeeTodoStatusCursor, bool, error) {
	return r.listStatusCandidates(ctx, environment, appID, chatID, runKind, debugRunID, windowEnd, after, limit, 0)
}
func (r *AbeeTodoRepository) listStatusCandidates(ctx context.Context, environment, appID, chatID, runKind, debugRunID string, windowEnd time.Time, after AbeeTodoStatusCursor, limit, generation int) ([]AbeeTodoItem, AbeeTodoStatusCursor, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		strings.TrimSpace(chatID) == "" || windowEnd.IsZero() || limit < 1 || limit > 100 ||
		(runKind == "daily" && debugRunID != "") ||
		(runKind == "debug" && (environment != "test" || strings.TrimSpace(debugRunID) == "")) ||
		(runKind != "daily" && runKind != "debug") ||
		(after.ID == "") != after.RecognizedAt.IsZero() {
		return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("Abee TODO status candidates require exact scope, cutoff and cursor")
	}
	query := r.db.WithContext(ctx).Table("lark_abee_group_todos").
		Where("environment = ? AND app_id = ? AND chat_id = ? AND run_kind = ? AND debug_run_id = ? AND recognized_at < ?",
			environment, appID, chatID, runKind, debugRunID, windowEnd.UTC())
	if generation > 0 {
		query = query.Where("membership_generation = ?", generation)
	}
	if after.ID != "" {
		query = query.Where("(recognized_at, id) > (?, ?::uuid)", after.RecognizedAt.UTC(), after.ID)
	}
	items := make([]AbeeTodoItem, 0, limit+1)
	if err := query.Order("recognized_at ASC, id ASC").Limit(limit + 1).Find(&items).Error; err != nil {
		return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("list Abee TODO status candidates: %w", err)
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	next := after
	if len(items) > 0 {
		last := items[len(items)-1]
		next = AbeeTodoStatusCursor{RecognizedAt: last.RecognizedAt, ID: last.ID}
	}
	return items, next, !more, nil
}

type AbeeDailyOrdinaryTodoStatusReader struct {
	store      *AbeeTodoRepository
	generation int
}

func NewAbeeDailyOrdinaryTodoStatusReader(db *gorm.DB, generation int) *AbeeDailyOrdinaryTodoStatusReader {
	return &AbeeDailyOrdinaryTodoStatusReader{store: NewAbeeTodoRepository(db), generation: generation}
}
func (r *AbeeDailyOrdinaryTodoStatusReader) ListStatusCandidates(ctx context.Context, environment, appID, chatID, runKind, debugRunID string, windowEnd time.Time, after AbeeTodoStatusCursor, limit int) ([]AbeeTodoItem, AbeeTodoStatusCursor, bool, error) {
	if r == nil || r.store == nil || r.generation < 1 {
		return nil, after, false, fmt.Errorf("ordinary task status requires generation")
	}
	return r.store.listStatusCandidates(ctx, environment, appID, chatID, runKind, debugRunID, windowEnd, after, limit, r.generation)
}
