package workflowexecution

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

// Result projection runs separately from event ACK/transactions. The persisted
// Run is the trusted identity; it never writes business fields or draft values.
func ProjectCompletedRuns(ctx context.Context, db *gorm.DB) error {
	var ids []string
	if err := db.WithContext(ctx).Table("local_conversation_runs").Where("status='completed' AND workflow_projection_status='PENDING' AND (workflow_projection_retry_at IS NULL OR workflow_projection_retry_at<=now())").Order("created_at,id").Limit(100).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var run struct {
				ID, ConversationID, FinalText, WorkflowProjectionStatus string
				WorkflowInputRevision, WorkflowRequestSequence          int64
			}
			if err := tx.Table("local_conversation_runs").Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("id=? AND status='completed' AND workflow_projection_status='PENDING'", id).Find(&run).Error; err != nil {
				return err
			}
			if run.ID == "" {
				return nil
			}
			var stepID string
			if err := tx.Table("local_conversations").Where("id=?", run.ConversationID).Pluck("workflow_step_id", &stepID).Error; err != nil {
				return err
			}
			var step Step
			if err := tx.Where("id=?", stepID).First(&step).Error; err != nil {
				return err
			}
			var instance Instance
			if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", step.InstanceID).First(&instance).Error; err != nil {
				return err
			}
			// Instance before step, as in confirmation. Cancellation updates the
			// instance; keep its state stable until projection commits. Only a
			// completed Run is locked here, never a queued Run cancelled by triggers.
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", stepID).First(&step).Error; err != nil {
				return err
			}
			status := "STALE"
			failureReason := "AI 返回的产物不符合当前步骤协议；请继续对话后重试"
			if instance.Status != "CANCELLED" && instance.Status != "SUPERSEDED" && step.InputRevision == run.WorkflowInputRevision && step.InputSnapshot.InitializedRevision == step.InputRevision {
				var pub Publication
				if err := tx.Table("workflow_publications p").Select("p.*").Joins("JOIN work_items w ON w.id=?", instance.WorkItemID).Where("p.id=COALESCE(NULLIF(?, '')::uuid,w.workflow_publication_id)", instance.PublicationID).Take(&pub).Error; err != nil {
					return err
				}
				nodes, err := ParseGraph(pub.Graph)
				if err != nil {
					return err
				}
				var node Node
				for _, n := range nodes {
					if n.ID == step.NodeKey {
						node = n
					}
				}
				if node.Type == "human-check" {
					status = "NO_OUTPUT"
				} else if !IsForm(node) {
					// Document outputs are persisted only by the run-scoped tool.
					status = "NO_OUTPUT"
					if strings.Contains(run.FinalText, "```workflow-result") {
						status = "FAILED"
						failureReason = "文档产物未登记：请使用产物登记工具提交，最终回复不能代替登记。"
					}

				} else {
					var output Output
					if err := tx.Where("step_id=?", step.ID).First(&output).Error; err != nil {
						return err
					}
					suggestions, result, reason := parseFORMResult(run.FinalText, instance.ID, step.ID, step.InputRevision, output.OutputID, step.InputSnapshot)
					status = result
					if reason != "" {
						failureReason = reason
					}
					if result == "SUCCEEDED" {
						if run.WorkflowRequestSequence <= output.SourceRequestSequence {
							status = "STALE"
						} else {
							data, _ := json.Marshal(suggestions)
							if err := tx.Model(&Output{}).Where("id=?", output.ID).Updates(map[string]any{"ai_suggestions": string(data), "suggestion_version": gorm.Expr("suggestion_version+1"), "source_run_id": id, "source_request_sequence": run.WorkflowRequestSequence, "updated_at": time.Now().UTC()}).Error; err != nil {
								return err
							}
						}
					}
				}
			}
			var message any
			if status == "FAILED" {
				message = failureReason
			}
			return tx.Table("local_conversation_runs").Where("id=?", id).Updates(map[string]any{"workflow_projection_status": status, "workflow_projection_error": message, "workflow_projection_retry_at": nil}).Error
		})
		if err != nil {
			// A temporary DB error must not change successful CLI execution into failure.
			_ = db.WithContext(ctx).Exec(`UPDATE local_conversation_runs SET workflow_projection_retry_at=now()+LEAST(interval '5 minutes',GREATEST(interval '30 seconds',COALESCE(workflow_projection_retry_at-updated_at,interval '15 seconds')*2)),updated_at=now() WHERE id=? AND workflow_projection_status='PENDING'`, id).Error
		}
	}
	return nil
}

func saveDocumentResults(tx *gorm.DB, i Instance, s Step, n Node, run string, docs []DocumentResult, sequence int64) (string, error) {
	var source struct{ GatewayID, WorkspaceRef, ConversationID string }
	for _, doc := range docs {
		needsLocal := false
		for _, ref := range doc.Materials {
			if ref.LocalFileRef != nil {
				needsLocal = true
			}
		}
		if needsLocal {
			if err := tx.Table("local_conversation_runs").Select("gateway_id,workspace_ref,conversation_id").Where("id=?", run).Take(&source).Error; err != nil {
				return "", err
			}
			if source.GatewayID == "" || source.WorkspaceRef == "" {
				return "", &registrationError{"文件来源缺少 Gateway 或工作目录，无法登记 localFileRef"}
			}
			break
		}
	}
	protected, err := protectedDocuments(tx, s)
	if err != nil {
		return "", err
	}
	// Paths cannot be reused across output declarations or steps either.
	var instanceOutputs []Output
	if err := tx.Model(&Output{}).Joins("JOIN workflow_execution_steps s ON s.id=workflow_execution_outputs.step_id").Joins("LEFT JOIN workflow_execution_instances i ON i.id=s.instance_id").Where("s.instance_id=? OR (i.work_item_id=? AND ?<>'')", s.InstanceID, i.WorkItemID, i.WorkItemID).Find(&instanceOutputs).Error; err != nil {
		return "", err
	}
	requestedPaths := map[string]bool{}
	for _, doc := range docs {
		for _, ref := range doc.Materials {
			if ref.LocalFileRef == nil {
				continue
			}
			p := ref.LocalFileRef.RelativePath
			if requestedPaths[p] {
				return "", &registrationError{"同一批次重复使用文件路径，请核对 localFileRef.relativePath"}
			}
			requestedPaths[p] = true
			for _, output := range instanceOutputs {
				for _, existing := range output.Materials {
					if existing.LocalFileRef != nil && existing.GatewayID == source.GatewayID && existing.WorkspaceRef == source.WorkspaceRef && existing.LocalFileRef.RelativePath == p && (output.StepID != s.ID || output.OutputID != doc.OutputID) {
						return "", &registrationError{"文件路径已被其他产物或步骤使用，请核对 localFileRef.relativePath"}
					}
				}
			}
		}
	}
	planned := map[string][]DocumentMaterial{}
	for _, doc := range docs {
		var out Output
		if err := tx.Where("step_id=? AND output_id=?", s.ID, doc.OutputID).First(&out).Error; err != nil {
			return "", err
		}
		// A replayed Run is idempotent; an older independent Run can still add files.
		if out.SourceRunID != nil && *out.SourceRunID == run {
			return "SUCCEEDED", nil
		}
		for _, material := range out.Materials {
			if material.SourceRunID == run {
				return "SUCCEEDED", nil
			}
		}
		if s.Status == "CONFIRMED" {
			for _, m := range out.Materials {
				protected[m.MaterialID] = true
			}
		}
		if doc.Materials != nil {
			merged, e := mergeDocumentReferences(out, doc.Materials, DocumentMaterial{SourceType: "LOCAL_FILE", SourceRunID: run, OutputID: doc.OutputID, Type: doc.Type, GatewayID: source.GatewayID, WorkspaceRef: source.WorkspaceRef, ConversationID: source.ConversationID}, protected)
			if e != nil {
				return "", &registrationError{documentUpdateErrorMessage(e)}
			}
			planned[doc.OutputID] = merged
		} else if len(out.Materials) >= 64 {
			return "", &registrationError{"材料历史版本已达到 64 条上限"}
		}
	}
	for _, doc := range docs {
		var out Output
		if err := tx.Where("step_id=? AND output_id=?", s.ID, doc.OutputID).First(&out).Error; err != nil {
			return "", err
		}
		title := doc.OutputID
		for _, decl := range n.Outputs {
			if decl.ID == doc.OutputID && decl.Name != "" {
				title = decl.Name
			}
		}
		if doc.Title != "" {
			title = doc.Title
		}
		if doc.Type == "JSON" {
			if !projectStructuredOutput(&out, doc, run, sequence) {
				continue
			}
		} else if doc.Materials != nil {
			out.Materials = planned[doc.OutputID]
		} else {
			out.Materials = append(out.Materials, DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: out.ID, MaterialID: uuid.NewString(), ContentVersion: "run:" + run + ":" + doc.OutputID}, SourceType: "RUN_INLINE", SourceRunID: run, OutputID: doc.OutputID, Type: doc.Type, Title: title})
		}
		out.MaterialVersion++
		out.SourceRunID = &run
		out.SourceRequestSequence = max(sequence, out.SourceRequestSequence)
		if err := tx.Save(&out).Error; err != nil {
			return "", err
		}
	}
	return "SUCCEEDED", nil
}

func projectStructuredOutput(out *Output, doc DocumentResult, run string, sequence int64) bool {
	if (out.SourceRunID != nil && *out.SourceRunID == run) || sequence < out.SourceRequestSequence {
		return false
	}
	// Decode into a new map so removed fields do not survive an update.
	var data Values
	if json.Unmarshal(doc.Data, &data) != nil || data == nil {
		return false
	}
	out.DraftValues = data
	out.DraftVersion++
	return true
}
