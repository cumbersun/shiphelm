package localconversation

import "context"

func (r *ArtifactRegistry) Remove(ctx context.Context, userID, workItemID, id string) error {
	if r == nil || r.db == nil {
		return ErrRepositoryNotConfigured
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE local_conversation_artifacts SET deleted_at=COALESCE(deleted_at,now()),updated_at=now() WHERE id=? AND user_id=? AND work_item_id=?`, id, userID, workItemID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrArtifactNotFound
	}
	return nil
}
