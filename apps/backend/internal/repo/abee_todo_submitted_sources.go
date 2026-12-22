package repo

import (
	"context"
	"fmt"
)

// SubmittedSourceVersions returns already frozen sources, including cancelled
// and completed intents. Replaying a window must not create a second set of
// candidates just because an unrelated attachment recovered.
func (r *AbeeTodoRepository) SubmittedSourceVersions(ctx context.Context, environment, app, chat, kind, campaign string, generation int, ids []string) (map[string]string, error) {
	if r == nil || r.db == nil || environment == "" || app == "" || chat == "" || generation < 1 {
		return nil, fmt.Errorf("submitted sources require exact scope")
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		SourceMessageID string
		SourceVersion   string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT source_message_id,source_version FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND membership_generation=? AND run_kind=? AND debug_run_id=? AND source_message_id IN ?`, environment, app, chat, generation, kind, campaign, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.SourceMessageID] = row.SourceVersion
	}
	return out, nil
}
