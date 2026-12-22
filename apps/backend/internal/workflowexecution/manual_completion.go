package workflowexecution

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sync"
	"time"
)

type ManualCompletionGroup struct {
	ID     string               `json:"id"`
	Title  string               `json:"title"`
	Fields []fieldwriter.Writer `json:"fields"`
	Values Values               `json:"values"`
	Schema Schema               `json:"-"`
}

// Resolve only published writable fields. Duplicate business fields appear once.
func manualCompletionGroups(raw json.RawMessage) ([]ManualCompletionGroup, bool, error) {
	var graph Graph
	if err := json.Unmarshal(raw, &graph); err != nil {
		return nil, false, err
	}
	groups := []ManualCompletionGroup{}
	seen := map[string]bool{}
	required := false
	for _, node := range graph.Nodes {
		for _, output := range node.Outputs {
			if output.Type != "FORM" && output.Required {
				required = true
			}
		}
		if !IsForm(node) {
			continue
		}
		fields, err := ResolveFields(node.OutputSchema)
		if err != nil {
			return nil, false, err
		}
		group := ManualCompletionGroup{ID: node.ID, Title: node.Name, Schema: node.OutputSchema, Fields: []fieldwriter.Writer{}, Values: Values{}}
		for _, f := range fields {
			key := f.EntityType + ":" + f.FieldKey
			if !seen[key] {
				group.Fields = append(group.Fields, f)
				seen[key] = true
			}
		}
		if len(group.Fields) > 0 {
			groups = append(groups, group)
		}
	}
	return groups, required, nil
}
func (r *Runtime) ManualCompletionView() (Values, error) {
	check := r.CheckWritable
	// Manual completion is available in every task state; retain requirement guards.
	if r.CheckReprocessable != nil {
		check = r.CheckReprocessable
	}
	if check != nil {
		if err := check(); err != nil {
			return nil, err
		}
	}
	groups, _, err := manualCompletionGroups(r.Publication.Graph)
	if err != nil {
		return nil, err
	}
	for idx := range groups {
		groups[idx].Fields = r.visibleFormFields(groups[idx].Schema, groups[idx].Fields)
		values, e := r.readFormValues(groups[idx].Schema)
		if e != nil {
			return nil, e
		}
		for _, f := range groups[idx].Fields {
			groups[idx].Values[f.FieldKey] = values[f.FieldKey]
		}
	}
	// Manual completion accepts optional supporting documents independently of node output requirements.
	return Values{"publicationId": r.Publication.ID, "groups": groups, "baseHash": Hash(groups), "requiresDocument": false}, nil
}

type ManualCompletionRequest struct {
	IdempotencyKey string            `json:"idempotencyKey"`
	PublicationID  string            `json:"publicationId"`
	BaseHash       string            `json:"baseHash"`
	Values         map[string]Values `json:"values"`
	ArtifactIDs    []string          `json:"artifactIds"`
}
type manualCompletion struct {
	ID             string
	WorkItemID     string
	PublicationID  string
	ActorID        string
	IdempotencyKey string
	RequestHash    string
	Snapshot       Values `gorm:"serializer:json"`
	CreatedAt      time.Time
}

func (manualCompletion) TableName() string { return "workflow_manual_completions" }

// Caller locks and authorizes the task and owns one transaction for domain writes,
// audit, lifecycle completion and instance closure. Steps retain their real status.
func (r *Runtime) CompleteManually(req ManualCompletionRequest) (Values, error) {
	if !validID(req.IdempotencyKey) {
		return nil, fail(400, "INVALID_REQUEST", "无效的提交标识")
	}
	hash := Hash(req)
	var prior manualCompletion
	err := r.DB.Where("work_item_id=? AND idempotency_key=?", r.TaskID, req.IdempotencyKey).First(&prior).Error
	if err == nil {
		if prior.ActorID != r.ActorID || prior.RequestHash != hash {
			return nil, fail(409, "IDEMPOTENCY_CONFLICT", "提交内容已变化")
		}
		return Values{"taskStatus": "completed"}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	view, err := r.ManualCompletionView()
	if err != nil {
		return nil, err
	}
	if req.PublicationID != r.Publication.ID || req.BaseHash != view["baseHash"] {
		return nil, fail(409, "FORM_BASE_CONFLICT", "需求信息或 Workflow 配置已变化，请关闭后重新打开")
	}
	groups := view["groups"].([]ManualCompletionGroup)
	if len(req.Values) != len(groups) {
		return nil, fail(422, "FORM_INVALID", "表单配置不匹配")
	}
	for _, g := range groups {
		if err = ValidateForm(g.Fields, req.Values[g.ID]); err != nil {
			return nil, err
		}
	}
	artifacts := []ManualArtifact{}
	for _, id := range req.ArtifactIDs {
		if !validID(id) {
			return nil, fail(422, "ARTIFACT_NOT_FOUND", "文档标识无效")
		}
		a, e := r.ResolveManualArtifact(id)
		if e != nil {
			return nil, e
		}
		artifacts = append(artifacts, a)
	}
	if err = r.writeManualGroups(groups, req.Values); err != nil {
		return nil, err
	}
	record := manualCompletion{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, ActorID: r.ActorID, IdempotencyKey: req.IdempotencyKey, RequestHash: hash, Snapshot: Values{"groups": groups, "values": req.Values, "artifacts": artifacts}, CreatedAt: time.Now().UTC()}
	if err = r.DB.Create(&record).Error; err != nil {
		return nil, err
	}
	if r.TaskStatus == "completed" {
		return Values{"taskStatus": "completed"}, nil
	}
	if r.CompleteManualTask == nil {
		return nil, fail(503, "COMPLETION_UNAVAILABLE", "人工完成服务不可用")
	}
	if err = r.CompleteManualTask(); err != nil {
		return nil, err
	}
	if err = r.DB.Model(&Instance{}).Where("work_item_id=? AND status IN ?", r.TaskID, []string{"ACTIVE", "NOT_STARTED"}).Updates(map[string]any{"status": "CANCELLED", "current_step_id": nil, "state_version": gorm.Expr("state_version+1"), "updated_at": time.Now().UTC()}).Error; err != nil {
		return nil, err
	}
	return Values{"taskStatus": "completed"}, nil
}

// Apply entity fields together so dependencies spanning configured groups are
// checked against the same final requirement state.
func (r *Runtime) writeManualGroups(groups []ManualCompletionGroup, values map[string]Values) error {
	entity := Values{}
	for _, g := range groups {
		if !isCollaboration(g.Schema) {
			for key, value := range values[g.ID] {
				entity[key] = value
			}
		}
	}
	if len(entity) > 0 {
		if err := r.WriteValues(entity); err != nil {
			return err
		}
	}
	for _, g := range groups {
		if isCollaboration(g.Schema) {
			if err := r.writeFormValues(g.Schema, values[g.ID], values[g.ID]); err != nil {
				return err
			}
		}
	}
	return nil
}

// The current closed round presents live requirement data. A cancelled round
// additionally needs a manual receipt, since cancellation has other causes.
func (r *Runtime) closedFormSource(instance *Instance, node Node, readRequirement func() (Values, error)) (Values, error) {
	if r.TaskStatus != "completed" || !IsForm(node) || (instance.Status != "CANCELLED" && instance.Status != "COMPLETED") {
		return nil, nil
	}
	var latest string
	err := r.DB.Model(&Instance{}).Select("id").Where("work_item_id = ?", r.TaskID).Order("round_no DESC").Limit(1).Scan(&latest).Error
	if err != nil || latest != instance.ID {
		return nil, err
	}
	if instance.Status == "CANCELLED" || isCollaboration(node.OutputSchema) {
		record, err := r.displayReceipt(instance)
		if err != nil || record == nil {
			return nil, err
		}
		if isCollaboration(node.OutputSchema) {
			return record.submittedValues()
		}
	}
	return readRequirement()
}

func (r *Runtime) readDisplayValues() (Values, error) {
	if r.ReadDisplayValues != nil {
		return r.ReadDisplayValues()
	}
	return r.ReadValues()
}

func (r *Runtime) displayReceipt(instance *Instance) (*manualCompletion, error) {
	query := r.DB.Where("work_item_id = ? AND publication_id = ?", r.TaskID, r.Publication.ID)
	if instance != nil {
		query = query.Where("created_at >= ?", instance.CreatedAt)
	}
	var record manualCompletion
	err := query.Order("created_at DESC, id DESC").First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &record, err
}

func (record *manualCompletion) submittedValues() (Values, error) {
	raw, err := json.Marshal(record.Snapshot["values"])
	if err != nil {
		return nil, err
	}
	var groups map[string]Values
	if err = json.Unmarshal(raw, &groups); err != nil {
		return nil, err
	}
	merged := Values{}
	for _, group := range groups {
		for key, value := range group {
			merged[key] = value
		}
	}
	return merged, nil
}

func projectFormValues(fields []fieldwriter.Writer, source Values) Values {
	values := Values{}
	for _, field := range fields {
		values[field.FieldKey] = source[field.FieldKey]
	}
	return values
}

// ConfiguredForms renders the published nodes even before an execution exists.
// Submission de-duplicates shared fields; display keeps them in every node.
func (r *Runtime) ConfiguredForms() ([]ManualCompletionGroup, error) {
	if r.Publication.ID == "" {
		return nil, nil
	}
	var graph Graph
	if err := json.Unmarshal(r.Publication.Graph, &graph); err != nil {
		return nil, err
	}
	var groups []ManualCompletionGroup
	requirement := sync.OnceValues(r.readDisplayValues)
	submitted := sync.OnceValues(func() (Values, error) {
		record, err := r.displayReceipt(nil)
		if err != nil || record == nil {
			return nil, err
		}
		return record.submittedValues()
	})
	for _, n := range graph.Nodes {
		if !IsForm(n) {
			continue
		}
		fields, err := ResolveFields(n.OutputSchema)
		if err != nil {
			return nil, err
		}
		fields = r.visibleFormFields(n.OutputSchema, fields)
		var source Values
		if isCollaboration(n.OutputSchema) {
			source, err = submitted()
		} else {
			source, err = requirement()
		}
		if err != nil {
			return nil, err
		}
		groups = append(groups, ManualCompletionGroup{ID: n.ID, Title: n.Name, Fields: fields, Values: projectFormValues(fields, source)})
	}
	return groups, nil
}

func isLiveRequirementField(key string) bool {
	switch key {
	case "info_review_complexity", "info_review_requirement_type", "info_review_client_types", "info_review_sites":
		return true
	}
	return false
}
