package repo

import (
	"context"
	"fmt"
)

// A failed read-only latest-progress check has not sent a Task request. Keep
// the same intent/token, moving its due time behind other healthy work.
func (r *AbeeTodoRepository) DeferProgressClaim(ctx context.Context, item AbeeTodoItem, code string) (bool, error) {
	allowed := map[string]bool{"PROGRESS_READ_UNAVAILABLE": true, "PROGRESS_REVIEW_UNAVAILABLE": true, "PROGRESS_NEEDS_RECHECK": true, "PROGRESS_UPDATED_DURING_CHECK": true}
	if r == nil || r.db == nil || !allowed[code] || !validAbeeTodoScope(item) || item.ID == "" || item.Status != "PRECHECKING" || item.TaskGUID != "" || item.Revision < 1 {
		return false, fmt.Errorf("invalid unsent progress retry")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos
SET status='PENDING',locked_until=NULL,last_error_code=?,revision=revision+1,
    create_after=GREATEST(create_after,now()+LEAST(900,GREATEST(60,attempt_count*60))*interval '1 second'),updated_at=now()
WHERE id=?::uuid AND environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND source_version=? AND revision=?
 AND status='PRECHECKING' AND task_guid IS NULL AND locked_until>now()
 AND NOT EXISTS (SELECT 1 FROM lark_abee_group_todo_sources s WHERE s.environment=lark_abee_group_todos.environment AND s.app_id=lark_abee_group_todos.app_id AND s.chat_id=lark_abee_group_todos.chat_id AND s.source_message_id=lark_abee_group_todos.source_message_id AND s.recalled_at IS NOT NULL)`, code, item.ID, item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.SourceVersion, item.Revision)
	return result.RowsAffected == 1, result.Error
}
