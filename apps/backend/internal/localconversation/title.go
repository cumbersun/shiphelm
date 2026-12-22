package localconversation

import (
	"context"
	"time"
)

// State version is advanced by manual title edits, including renames back to the
// initial placeholder. Execution event updates do not change this version.
func (r *sqlRepository) SetGeneratedTitle(ctx context.Context, userID, conversationID string, version int64, title string) error {
	return r.db.WithContext(ctx).Exec(`UPDATE local_conversations SET title=?,state_version=state_version+1,updated_at=? WHERE id=? AND user_id=? AND title='新会话' AND state_version=?`, title, time.Now().UTC(), conversationID, userID, version).Error
}
