package repo

import (
	"context"
	"database/sql"
	"fmt"
)

type artifactPublicationExecutor interface {
	ExecCtx(context.Context, string, ...any) (sql.Result, error)
}

// Called inside the task-document transaction: a failed insert/status update
// rolls back both facts. Re-publication updates the latest document reference.
func markLocalArtifactPublished(ctx context.Context, tx artifactPublicationExecutor, input CreateArtifactInput, documentID string) error {
	if input.LocalArtifactID == "" {
		return nil
	}
	result, err := tx.ExecCtx(ctx, `UPDATE local_conversation_artifacts SET status='published',last_published_artifact_id=$1,published_at=now()
        WHERE id=$2 AND user_id=$3 AND work_item_id=$4 AND requirement_id=$5 AND deleted_at IS NULL`, documentID, input.LocalArtifactID, input.CreatedBy, input.WorkItemID, input.RequirementID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("local artifact not found")
	}
	return nil
}
