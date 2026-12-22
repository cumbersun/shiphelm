package workflowexecution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Tool state is durable and scoped to a Run, not to a provider process.
type ArtifactToolState struct {
	Failures map[string]int         `json:"failures"`
	Saved    map[string]string      `json:"saved"`
	Issues   map[string]OutputIssue `json:"issues"`
}

func (s ArtifactToolState) CanAttempt(id string) bool { return s.Failures[id] < 3 }
func (s *ArtifactToolState) Fail(id string) {
	if s.Failures == nil {
		s.Failures = map[string]int{}
	}
	s.Failures[id]++
}

type ArtifactToolReceipt struct {
	Saved            bool               `json:"saved"`
	OutputID         string             `json:"outputId"`
	Materials        []DocumentMaterial `json:"materials,omitempty"`
	Message          string             `json:"message,omitempty"`
	RemainingRepairs int                `json:"remainingRepairs"`
}

type artifactToolRun struct {
	ID, ConversationID, UserID, GatewayID, Status  string
	WorkflowInputRevision, WorkflowRequestSequence int64
	WorkflowToolState                              ArtifactToolState `gorm:"serializer:json"`
}

// CheckArtifactToolRun derives all business scope from persisted dispatch identity.
func CheckArtifactToolRun(tx *gorm.DB, runID, gatewayID, userID string) (Node, error) {
	_, _, _, node, err := artifactToolScope(tx, runID, gatewayID, userID, false)
	return node, err
}
func artifactToolScope(tx *gorm.DB, runID, gatewayID, userID string, lock bool) (artifactToolRun, Instance, Step, Node, error) {
	var run artifactToolRun
	var step Step
	var instance Instance
	var node Node
	fail := func(err error) (artifactToolRun, Instance, Step, Node, error) { return run, instance, step, node, err }
	q := tx.Table("local_conversation_runs")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Where("id=? AND gateway_id=? AND user_id=? AND status IN ('dispatched','running','running_unconfirmed')", runID, gatewayID, userID).Take(&run).Error; err != nil {
		return fail(err)
	}

	var stepID string
	if err := tx.Table("local_conversations").Where("id=? AND user_id=? AND gateway_id=?", run.ConversationID, userID, gatewayID).Pluck("workflow_step_id", &stepID).Error; err != nil {
		return fail(err)
	}
	if stepID == "" {
		return fail(ErrArtifactToolNotRequired)
	}
	if err := tx.Where("id=?", stepID).First(&step).Error; err != nil {
		return fail(err)
	}
	q = tx
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := q.Where("id=?", step.InstanceID).First(&instance).Error; err != nil {
		return fail(err)
	}
	if lock {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", stepID).First(&step).Error; err != nil {
			return fail(err)
		}
	}
	if instance.Status == "CANCELLED" || instance.Status == "SUPERSEDED" || (step.Status != "READY" && step.Status != "CONFIRMED") || step.InputRevision != run.WorkflowInputRevision || step.InputSnapshot.InitializedRevision != step.InputRevision {
		return fail(ErrArtifactToolUnavailable)
	}
	var pub Publication
	if err := tx.Table("workflow_publications p").Select("p.*").Joins("JOIN work_items w ON w.id=?", instance.WorkItemID).Where("p.id=COALESCE(NULLIF(?, '')::uuid,w.workflow_publication_id)", instance.PublicationID).Take(&pub).Error; err != nil {
		return fail(err)
	}
	nodes, err := ParseGraph(pub.Graph)
	if err != nil {
		return fail(err)
	}
	for _, n := range nodes {
		if n.ID == step.NodeKey {
			node = n
		}
	}
	if node.ID == "" {
		return fail(ErrArtifactToolUnavailable)
	}
	if node.Type == "human-check" || IsForm(node) {
		return fail(ErrArtifactToolNotRequired)
	}
	return run, instance, step, node, nil
}

var ErrArtifactToolNotRequired = errors.New("当前节点不使用产物登记工具")

var ErrArtifactToolUnavailable = errors.New("当前执行不允许登记产物，请核对任务状态或版本")

// One call submits one complete output. Successfully accepted outputs are immutable
// within this Run; exact retries return their receipt without repeating writes.
func RegisterArtifact(ctx context.Context, db *gorm.DB, runID, gatewayID, userID string, raw json.RawMessage) (ArtifactToolReceipt, error) {
	receipt := ArtifactToolReceipt{}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		run, instance, step, node, err := artifactToolScope(tx, runID, gatewayID, userID, true)
		if err != nil {
			return err
		}
		state := run.WorkflowToolState
		if state.Saved == nil {
			state.Saved = map[string]string{}
		}
		if state.Issues == nil {
			state.Issues = map[string]OutputIssue{}
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		var id string
		_ = json.Unmarshal(fields["outputId"], &id)
		known := false
		for _, d := range node.Outputs {
			if d.ID == id && d.Type != "FORM" {
				known = true
			}
		}
		key := id
		if !known {
			key = ""
		} // Invalid/unknown IDs share a bounded budget.
		receipt.OutputID = id
		var canonical any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		_ = decoder.Decode(&canonical)
		normalized, _ := json.Marshal(canonical)
		hash := sha256.Sum256(normalized)
		digest := hex.EncodeToString(hash[:])
		loadSaved := func() error {
			var out Output
			if err := tx.Where("step_id=? AND output_id=?", step.ID, id).First(&out).Error; err != nil {
				return err
			}
			receipt.Saved = true
			receipt.Materials = out.Materials
			receipt.Message = "产物已登记成功"
			return nil
		}
		if saved := state.Saved[key]; saved != "" {
			if saved == digest {
				return loadSaved()
			}
			receipt.Message = "该产物本轮已保存；不要重复提交或覆盖，请在下一轮更新"
			return nil
		}
		if !state.CanAttempt(key) {
			receipt.Message = "本轮已达到两次修复上限，请停止重试并说明未登记的产物"
			return nil
		}
		message := ""
		if !known {
			message = "outputId 必须是当前节点声明的非表单产物标识"
		}
		var doc DocumentResult
		if message == "" {
			if err := strictResultJSON(raw, &doc); err != nil {
				message = "产物字段格式错误：" + err.Error()
			}
		}
		if message == "" && len(raw) > 256*1024 {
			message = "产物超过256 KiB"
		}
		// Inline content refers to FinalText in legacy storage. Tool delivery must
		// use actual materials (or JSON data), never an unavailable final reply.
		if message == "" && doc.Type != "JSON" && (doc.Materials == nil || doc.Content != "") {
			message = "文件产物请在 materials 中提交文件或链接；不能提交 content 正文"
		}
		if message == "" && doc.Type == "JSON" {
			var current Output
			if err := tx.Where("step_id=? AND output_id=?", step.ID, id).First(&current).Error; err != nil {
				return err
			}
			if current.SourceRequestSequence > run.WorkflowRequestSequence {
				message = "产物已有更新轮次的结果，请在最新对话中重新处理"
			}
		}
		if message == "" {
			if _, status := validateDocumentResults([]DocumentResult{doc}, node.Outputs); status != "SUCCEEDED" {
				for _, decl := range node.Outputs {
					if decl.ID == id {
						message = documentValidationMessage(doc, decl)
					}
				}
			}
		}
		if message == "" {
			_, e := saveDocumentResults(tx, instance, step, node, runID, []DocumentResult{doc}, run.WorkflowRequestSequence)
			if e != nil {
				var rejected *registrationError
				if !errors.As(e, &rejected) {
					return e
				}
				message = rejected.message
			}
		}
		if message == "" {
			state.Saved[key] = digest
			delete(state.Issues, key)
			delete(state.Issues, "")
			if err := loadSaved(); err != nil {
				return err
			}
		} else {
			state.Fail(key)
			receipt.Message = message
			receipt.RemainingRepairs = max(0, 3-state.Failures[key])
			state.Issues[key] = OutputIssue{OutputID: id, OutputName: outputName(node, id), Message: message, Repairable: receipt.RemainingRepairs > 0}
		}
		savedIDs := []string{}
		issues := []OutputIssue{}
		for id := range state.Saved {
			savedIDs = append(savedIDs, id)
		}
		sort.Strings(savedIDs)
		keys := []string{}
		for key := range state.Issues {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			issues = append(issues, state.Issues[key])
		}
		stateJSON, _ := json.Marshal(state)
		issuesJSON, _ := json.Marshal(issues)
		savedJSON, _ := json.Marshal(savedIDs)
		status := "SUCCEEDED"
		var errorMessage any
		if len(issues) > 0 {
			status = "FAILED"
			errorMessage = outputIssueMessage(issues)
		}
		// No separate automatic repair Run: the tool returns errors inside this Run.
		return tx.Table("local_conversation_runs").Where("id=?", runID).Updates(map[string]any{
			"workflow_tool_state": string(stateJSON), "workflow_projection_status": status, "workflow_projection_error": errorMessage,
			"workflow_projection_issues": string(issuesJSON), "workflow_saved_output_ids": string(savedJSON),
			"workflow_repair_state": "NONE",
		}).Error
	})
	return receipt, err
}
