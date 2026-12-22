package workflowexecution

import (
	"context"
	"errors"
	"gorm.io/gorm"
)

// Legacy fixture builder only; production never registers reply text.
// Preserve the strict legacy helper for callers that require all-or-nothing validation.
func projectDocuments(tx *gorm.DB, i Instance, s Step, n Node, run, text string, sequence int64) (string, error) {
	status, err := projectDocumentsValidated(tx, i, s, n, run, text, sequence)
	var rejected *registrationError
	if errors.As(err, &rejected) {
		return "FAILED", nil
	}
	return status, err
}

func projectDocumentsValidated(tx *gorm.DB, i Instance, s Step, n Node, run, text string, sequence int64) (string, error) {
	docs, status := ParseDocumentResult(text, i.ID, s.ID, s.InputRevision, n.Outputs)
	if status != "SUCCEEDED" {
		return status, nil
	}
	return saveDocumentResults(tx, i, s, n, run, docs, sequence)
}

// Seed archived reply-backed records to test history reading, never used by production.
func seedHistoricalDocumentReplies(ctx context.Context, db *gorm.DB) error {
	var runs []struct {
		ID, ConversationID, FinalText                  string
		WorkflowInputRevision, WorkflowRequestSequence int64
	}
	if err := db.WithContext(ctx).Table("local_conversation_runs").Where("status='completed' AND workflow_projection_status='PENDING'").Order("created_at,id").Find(&runs).Error; err != nil {
		return err
	}
	for _, run := range runs {
		if err := db.Transaction(func(tx *gorm.DB) error {
			var step Step
			if err := tx.Model(&Step{}).Joins("JOIN local_conversations c ON c.workflow_step_id=workflow_execution_steps.id").Where("c.id=?", run.ConversationID).Take(&step).Error; err != nil {
				return err
			}
			var instance Instance
			if err := tx.First(&instance, "id=?", step.InstanceID).Error; err != nil {
				return err
			}
			var pub Publication
			if err := tx.Table("workflow_publications p").Select("p.*").Joins("JOIN work_items w ON w.workflow_publication_id=p.id").Where("w.id=?", instance.WorkItemID).Take(&pub).Error; err != nil {
				return err
			}
			nodes, err := ParseGraph(pub.Graph)
			if err != nil {
				return err
			}
			status := "NO_OUTPUT"
			for _, node := range nodes {
				if node.ID == step.NodeKey && node.Type != "human-check" {
					status, err = projectDocuments(tx, instance, step, node, run.ID, run.FinalText, run.WorkflowRequestSequence)
					if err != nil {
						return err
					}
				}
			}
			return tx.Table("local_conversation_runs").Where("id=?", run.ID).Update("workflow_projection_status", status).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
