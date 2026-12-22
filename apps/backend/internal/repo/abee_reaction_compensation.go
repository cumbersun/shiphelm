package repo

import (
	"context"
	"fmt"
	"time"
)

// ScheduleTodoRefreshes compensates missing notifications for known TODO
// sources. Open tasks do not expire merely because their source is old;
// completed tasks remain observable for a bounded post-completion period.
// Polling never fabricates a notification receipt or invalidates a dirty read.
func (r *AbeeReactionRepository) ScheduleTodoRefreshes(ctx context.Context, interval, membershipMaxAge time.Duration, completedDays, limit int) (int64, error) {
	if !r.valid() || interval < 10*time.Second || interval > time.Hour || membershipMaxAge <= 0 || membershipMaxAge > 2*time.Hour || completedDays < 1 || completedDays > 30 || limit < 1 || limit > 16 {
		return 0, fmt.Errorf("reaction compensation requires scoped bounded settings")
	}
	filter := ""
	args := []any{r.environment, r.appID, membershipMaxAge.Seconds(), completedDays, interval.Seconds()}
	if len(r.chatIDs) > 0 {
		filter = " AND src.chat_id IN ?"
		args = append(args, r.chatIDs)
	}
	args = append(args, limit, interval.Seconds())
	result := r.db.WithContext(ctx).Exec(`WITH candidates AS (
 SELECT src.environment,src.app_id,src.chat_id,src.source_message_id
 FROM lark_abee_group_todo_sources src
 JOIN lark_abee_group_memberships m ON m.environment=src.environment AND m.app_id=src.app_id AND m.chat_id=src.chat_id AND m.state='joined'
 JOIN lark_abee_group_membership_refreshes f ON f.environment=src.environment AND f.app_id=src.app_id
 LEFT JOIN lark_abee_message_reaction_sources s ON s.environment=src.environment AND s.app_id=src.app_id AND s.chat_id=src.chat_id AND s.message_id=src.source_message_id
 WHERE src.environment=? AND src.app_id=? AND src.recalled_at IS NULL
 AND f.refreshed_at BETWEEN now()-(? * interval '1 second') AND now()
 AND EXISTS(SELECT 1 FROM lark_abee_group_todos t WHERE t.environment=src.environment AND t.app_id=src.app_id AND t.chat_id=src.chat_id AND t.source_message_id=src.source_message_id AND t.membership_generation=m.generation AND
 (t.status IN ('PENDING','PRECHECKING','PRECHECK_BLOCKED','CREATING','CREATE_UNKNOWN','CREATED') OR (t.status='COMPLETED' AND t.completed_at>=now()-(? * interval '1 day'))))
 AND (s.message_id IS NULL OR (s.generation=s.applied_generation AND s.last_error_code<>'SOURCE_RECALLED' AND s.checked_at<=now()-(? * interval '1 second') AND (s.locked_until IS NULL OR s.locked_until<=now())))`+filter+`
 ORDER BY s.checked_at ASC NULLS FIRST,src.source_message_id LIMIT ? FOR UPDATE OF src SKIP LOCKED
 ) INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id)
 SELECT environment,app_id,chat_id,source_message_id FROM candidates
 ON CONFLICT(environment,app_id,chat_id,message_id)DO UPDATE SET generation=lark_abee_message_reaction_sources.generation+1,available_at=now(),updated_at=now()
 WHERE lark_abee_message_reaction_sources.generation=lark_abee_message_reaction_sources.applied_generation
 AND lark_abee_message_reaction_sources.last_error_code<>'SOURCE_RECALLED'
 AND lark_abee_message_reaction_sources.checked_at<=now()-(? * interval '1 second')
 AND (lark_abee_message_reaction_sources.locked_until IS NULL OR lark_abee_message_reaction_sources.locked_until<=now())`, args...)
	return result.RowsAffected, result.Error
}
