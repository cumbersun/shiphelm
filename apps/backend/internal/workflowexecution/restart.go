package workflowexecution

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
)

type PublicationChange struct {
	Node   string `json:"node"`
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

func publicationChanges(before, after json.RawMessage) []PublicationChange {
	var a, b map[string]json.RawMessage
	_ = json.Unmarshal(before, &a)
	_ = json.Unmarshal(after, &b)
	var old, new []map[string]json.RawMessage
	_ = json.Unmarshal(a["nodes"], &old)
	_ = json.Unmarshal(b["nodes"], &new)
	value := func(v json.RawMessage) string {
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
		if len(v) == 0 {
			return "未配置"
		}
		var x any
		_ = json.Unmarshal(v, &x)
		raw, _ := json.Marshal(x)
		return string(raw)
	}
	byID := map[string]map[string]json.RawMessage{}
	for _, n := range old {
		byID[value(n["id"])] = n
	}
	changes := []PublicationChange{}

	for _, n := range new {
		id := value(n["id"])
		prior, ok := byID[id]
		name := value(n["name"])
		if !ok {
			raw, _ := json.Marshal(n)
			changes = append(changes, PublicationChange{name, "新增节点", "", publicationDescription("", raw)})
			continue
		}
		delete(byID, id)
		keys := map[string]bool{}
		for k := range prior {
			keys[k] = true
		}
		for k := range n {
			keys[k] = true
		}
		sorted := []string{}
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			if k == "position" {
				continue
			}
			if value(prior[k]) != value(n[k]) {
				label := publicationFieldLabel(k)
				if k == "name" {
					label = "节点名称"
				}
				if k == "type" {
					label = "节点类型"
				}
				changes = append(changes, PublicationChange{name, label, publicationDescription(k, prior[k]), publicationDescription(k, n[k])})
			}
		}
	}
	for _, n := range old {
		if _, ok := byID[value(n["id"])]; ok {
			raw, _ := json.Marshal(n)
			changes = append(changes, PublicationChange{value(n["name"]), "删除节点", publicationDescription("", raw), ""})
		}
	}
	if value(a["edges"]) != value(b["edges"]) {
		changes = append(changes, PublicationChange{"流程", "节点顺序与连接", publicationEdges(a["edges"], old), publicationEdges(b["edges"], new)})
	}
	return changes
}

type RestartInfo struct {
	Publication Publication         `json:"publication"`
	Processed   bool                `json:"processed"`
	Running     bool                `json:"running"`
	Changes     []PublicationChange `json:"changes"`
}

func (r *Runtime) restartState() (processed, running bool, err error) {
	var count int64
	runs := r.DB.Table("local_conversation_runs r").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("c.work_item_id=? AND c.workflow_step_id IS NOT NULL", r.TaskID)
	if err = runs.Where("(r.status IN ? OR (r.status='completed' AND r.workflow_projection_status='PENDING'))", []string{"queued", "dispatched", "running", "running_unconfirmed", "stopping"}).Count(&count).Error; err != nil {
		return
	}
	running = count > 0
	i, e := r.Latest()
	if e != nil {
		err = e
		return
	}
	if i == nil {
		return
	}
	if err = r.DB.Table("local_conversation_runs r").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Joins("JOIN workflow_execution_steps s ON s.id=c.workflow_step_id").Where("s.instance_id=?", i.ID).Count(&count).Error; err != nil {
		return
	}
	if count > 0 {
		processed = true
		return
	}
	if err = r.DB.Model(&Confirmation{}).Where("instance_id=?", i.ID).Count(&count).Error; err != nil {
		return
	}
	if count > 0 {
		processed = true
		return
	}
	var outputs []Output
	err = r.DB.Model(&Output{}).Joins("JOIN workflow_execution_steps s ON s.id=workflow_execution_outputs.step_id").Where("s.instance_id=?", i.ID).Find(&outputs).Error
	for _, o := range outputs {
		if len(o.Materials) > 0 || o.DraftVersion > 1 || o.DraftUpdatedBy != nil || o.SourceRunID != nil {
			processed = true
		}
	}
	return
}
func (r *Runtime) AvailableUpdate() (*RestartInfo, error) {
	if r.Publication.ID == "" {
		return nil, nil
	}
	var p Publication
	e := r.DB.Table("workflow_publications p").Select("p.*").Joins("JOIN workflows w ON w.id=p.workflow_id").Where("p.workflow_id=? AND p.version>? AND w.deleted_at IS NULL AND w.status<>'ARCHIVED' AND (w.scope_type='ORGANIZATION' OR w.owner_user_id=?)", r.Publication.WorkflowID, r.Publication.Version, r.ActorID).Order("p.version DESC").Limit(1).Scan(&p).Error
	if e != nil || p.ID == "" {
		return nil, e
	}
	processed, running, e := r.restartState()
	if e != nil {
		return nil, e
	}
	return &RestartInfo{Publication: p, Processed: processed, Running: running, Changes: publicationChanges(r.Publication.Graph, p.Graph)}, nil
}

type RestartRequest struct {
	ClientRequestID       string `json:"clientRequestId"`
	ExpectedPublicationID string `json:"expectedPublicationId"`
	TargetPublicationID   string `json:"targetPublicationId"`
	ExpectedInstanceID    string `json:"expectedInstanceId"`
	ConfirmRestart        bool   `json:"confirmRestart"`
}

// Caller holds the task lock; keep version switch, history and task state atomic.
func (r *Runtime) Restart(req RestartRequest) (Values, error) {
	if !validID(req.ClientRequestID) {
		return nil, fail(400, "INVALID_REQUEST", "clientRequestId 必须是 UUID")
	}
	if r.CheckReprocessable != nil {
		if e := r.CheckReprocessable(); e != nil {
			return nil, e
		}
	}
	var replay Instance
	e := r.DB.Where("work_item_id=? AND creation_request_id=?", r.TaskID, req.ClientRequestID).First(&replay).Error
	if e == nil {
		if replay.CreationRequestHash != Hash(req) {
			return nil, fail(409, "IDEMPOTENCY_CONFLICT", "请求标识已被使用")
		}
		return replay.CreationReceipt, nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, e
	}
	// Serialize with publication creation as well as other restarts/sends.
	var workflowID string
	if e = r.DB.Table("workflows").Clauses(clause.Locking{Strength: "SHARE"}).Where("id=?", r.Publication.WorkflowID).Pluck("id", &workflowID).Error; e != nil {
		return nil, e
	}
	if req.ExpectedPublicationID != r.Publication.ID {
		return nil, fail(409, "PUBLICATION_CHANGED", "当前版本已变化，请重新打开更新提示")
	}
	latest, e := r.Latest()
	if e != nil {
		return nil, e
	}
	id := ""
	round := 1
	if latest != nil {
		id = latest.ID
		round = latest.RoundNo + 1
	}
	if id != req.ExpectedInstanceID {
		return nil, fail(409, "INSTANCE_CHANGED", "当前执行流程已变化，请刷新")
	}
	info, e := r.AvailableUpdate()
	if e != nil {
		return nil, e
	}
	if info == nil || info.Publication.ID != req.TargetPublicationID {
		return nil, fail(409, "PUBLICATION_CHANGED", "最新发布版本已变化，请重新查看更新内容")
	}
	if info.Running {
		return nil, fail(409, "AI_RUNNING", "AI 正在运行、排队或保存结果，请等待结束后再更新 Workflow")
	}
	if info.Processed && !req.ConfirmRestart {
		return nil, fail(409, "RESTART_CONFIRM_REQUIRED", "当前流程已有处理记录，请确认从第一步重新开始")
	}
	if _, e = ParseGraph(info.Publication.Graph); e != nil {
		return nil, e
	}
	if latest != nil {
		if latest.Status == "CANCELLED" || latest.Status == "SUPERSEDED" {
			return nil, fail(409, "TASK_NOT_MUTABLE", "当前流程不可更新")
		}
		// Pin old data before changing the task's publication association.
		if e = r.DB.Model(&Instance{}).Where("id=?", latest.ID).Updates(map[string]any{"publication_id": r.Publication.ID, "status": "SUPERSEDED", "state_version": gorm.Expr("state_version+1")}).Error; e != nil {
			return nil, e
		}
	}
	r.Publication = info.Publication
	receipt, e := r.createRound(req.ClientRequestID, Hash(req), round)
	if e != nil {
		return nil, e
	}
	if e = r.DB.Table("work_items").Where("id=?", r.TaskID).Update("workflow_publication_id", info.Publication.ID).Error; e != nil {
		return nil, e
	}
	if r.TaskStatus == "completed" && r.ReopenTask != nil {
		if e = r.ReopenTask(); e != nil {
			return nil, e
		}
	}
	return receipt, nil
}

type HistoryEntry struct {
	ID      string `json:"id"`
	RoundNo int    `json:"roundNo"`
	Version int    `json:"version"`
	Status  string `json:"status"`
}

func (r *Runtime) History() ([]HistoryEntry, error) {
	rows := []HistoryEntry{}
	e := r.DB.Table("workflow_execution_instances i").Select("i.id,i.round_no,p.version,i.status").Joins("JOIN workflow_publications p ON p.id=i.publication_id").Where("i.work_item_id=?", r.TaskID).Order("i.round_no DESC").Scan(&rows).Error
	return rows, e
}
