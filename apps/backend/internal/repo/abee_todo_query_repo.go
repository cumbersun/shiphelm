package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AbeeTodoQueryFilter is supplied by the authenticated query service, not by
// model arguments. Every page repeats app, current group generation and actor
// restrictions. There is no fallback from an empty authorized group list.
type AbeeTodoQueryFilter struct {
	Environment, AppID, AssigneeOpenID string
	Groups                             []AbeeDailyChatCandidate
	Cutoff                             time.Time
	After                              AbeeTodoStatusCursor
	Limit                              int
	IncludeDebug                       bool
	NewestFirst                        bool
}

func (r *AbeeTodoRepository) ListQueryCandidates(ctx context.Context, in AbeeTodoQueryFilter) ([]AbeeTodoItem, AbeeTodoStatusCursor, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(in.Environment) == "" || strings.TrimSpace(in.AppID) == "" || in.Cutoff.IsZero() ||
		in.Limit < 1 || in.Limit > 20 || len(in.Groups) > 64 || in.IncludeDebug && in.Environment != "test" ||
		(in.After.ID == "") != in.After.RecognizedAt.IsZero() {
		return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("Abee TODO query requires bounded authenticated scope")
	}
	if in.After.ID != "" {
		if _, err := uuid.Parse(in.After.ID); err != nil {
			return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("invalid Abee TODO query cursor")
		}
	}
	if in.AssigneeOpenID != "" && !strings.HasPrefix(in.AssigneeOpenID, "ou_") {
		return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("invalid Abee TODO query assignee")
	}
	rows := []AbeeTodoItem{}
	if len(in.Groups) == 0 {
		return rows, in.After, false, nil
	}
	query := r.db.WithContext(ctx).Table("lark_abee_group_todos").
		Select("*, to_char(due_date, 'YYYY-MM-DD') AS due_date").
		Where("environment = ? AND app_id = ? AND recognized_at < ?", in.Environment, in.AppID, in.Cutoff.UTC())
	conditions := []string{}
	args := []any{}
	seen := map[string]bool{}
	for _, g := range in.Groups {
		if !strings.HasPrefix(g.ChatID, "oc_") || g.Generation < 1 || seen[g.ChatID] {
			return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("invalid Abee TODO authorized group")
		}
		seen[g.ChatID] = true
		conditions = append(conditions, "(chat_id = ? AND membership_generation = ?)")
		args = append(args, g.ChatID, g.Generation)
	}
	query = query.Where("("+strings.Join(conditions, " OR ")+")", args...)
	if in.AssigneeOpenID != "" {
		query = query.Where("(assignee_open_id = ? OR assignee_open_ids @> ?::jsonb OR (status IN ('CREATED', 'COMPLETED') AND task_guid IS NOT NULL))", in.AssigneeOpenID, AbeeTodoOwners{in.AssigneeOpenID})
	}
	if !in.IncludeDebug {
		query = query.Where("run_kind = 'daily' AND debug_run_id = ''")
	} else {
		query = query.Where("run_kind IN ('daily', 'debug')")
	}
	if in.After.ID != "" {
		operator := ">"
		if in.NewestFirst {
			operator = "<"
		}
		query = query.Where("(recognized_at, id) "+operator+" (?, ?::uuid)", in.After.RecognizedAt.UTC(), in.After.ID)
	}
	order := "recognized_at ASC, id ASC"
	if in.NewestFirst {
		order = "recognized_at DESC, id DESC"
	}
	if err := query.Order(order).Limit(in.Limit + 1).Find(&rows).Error; err != nil {
		return nil, AbeeTodoStatusCursor{}, false, fmt.Errorf("read Abee TODO query: %w", err)
	}
	more := len(rows) > in.Limit
	if more {
		rows = rows[:in.Limit]
	}
	next := in.After
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		next = AbeeTodoStatusCursor{RecognizedAt: last.RecognizedAt, ID: last.ID}
	}
	return rows, next, more, nil
}
