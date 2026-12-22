package workflowexecution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"sync"
	"time"
)

type Values map[string]any
type Instance struct {
	PublicationID       string     `json:"publicationId" gorm:"default:null"`
	ID                  string     `json:"id"`
	WorkItemID          string     `json:"workItemId"`
	CreationRequestID   string     `json:"-"`
	CreationRequestHash string     `json:"-"`
	CreationReceipt     Values     `json:"-" gorm:"serializer:json"`
	RoundNo             int        `json:"roundNo"`
	Status              string     `json:"status"`
	CurrentStepID       *string    `json:"currentStepId"`
	StateVersion        int64      `json:"stateVersion"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	StartedAt           *time.Time `json:"startedAt"`
	CompletedAt         *time.Time `json:"completedAt"`
	Steps               []Step     `json:"steps" gorm:"-"`
}

func (Instance) TableName() string { return "workflow_execution_instances" }

type Snapshot struct {
	ExcludedEntries     map[string]bool      `json:"excludedEntries,omitempty"`
	ExcludedOutputs     map[string]bool      `json:"excludedOutputs,omitempty"`
	UpstreamMaterials   []MaterialRef        `json:"upstreamMaterials,omitempty"`
	AIEnabled           map[string]bool      `json:"aiEnabled,omitempty"`
	InitializedRevision int64                `json:"initializedRevision"`
	ResolvedFormSchema  []fieldwriter.Writer `json:"resolvedFormSchema"`
}
type Step struct {
	ID            string    `json:"id"`
	InstanceID    string    `json:"instanceId"`
	NodeKey       string    `json:"nodeKey"`
	StepOrder     int       `json:"stepOrder"`
	Status        string    `json:"status"`
	InputRevision int64     `json:"inputRevision"`
	StateVersion  int64     `json:"stateVersion"`
	InputSnapshot Snapshot  `json:"inputSnapshot" gorm:"serializer:json"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (Step) TableName() string { return "workflow_execution_steps" }

type Output struct {
	StructuredMaterials   []DocumentMaterial    `json:"structuredMaterials,omitempty" gorm:"-"`
	ExcludedFromNext      bool                  `json:"excludedFromNext,omitempty" gorm:"-"`
	StructuredData        *Values               `json:"structuredData,omitempty" gorm:"-"`
	Materials             []DocumentMaterial    `json:"materials" gorm:"serializer:json;default:'[]'"`
	MaterialVersion       int64                 `json:"materialVersion" gorm:"default:1"`
	AISuggestions         map[string]Suggestion `json:"aiSuggestions" gorm:"serializer:json"`
	SuggestionVersion     int64                 `json:"suggestionVersion"`
	SourceRunID           *string               `json:"sourceRunId"`
	SourceRequestSequence int64                 `json:"sourceRequestSequence"`
	ID                    string                `json:"id"`
	StepID                string                `json:"stepId"`
	OutputID              string                `json:"outputId"`
	InputRevision         int64                 `json:"inputRevision"`
	BaseValues            Values                `json:"baseValues" gorm:"serializer:json"`
	DraftValues           Values                `json:"draftValues" gorm:"serializer:json"`
	FieldSources          Values                `json:"fieldSources" gorm:"serializer:json"`
	DraftVersion          int64                 `json:"draftVersion"`
	DraftUpdatedBy        *string               `json:"draftUpdatedBy"`
	CreatedAt             time.Time             `json:"createdAt"`
	UpdatedAt             time.Time             `json:"updatedAt"`
}

func (Output) TableName() string { return "workflow_execution_outputs" }

type Confirmation struct {
	MaterialSnapshot           []DocumentMaterial `gorm:"serializer:json;default:'[]'"`
	ID                         string
	InstanceID                 string
	StepID                     string
	InputRevision              int64
	ActorID                    string
	IdempotencyKey             string
	RequestHash                string
	Action                     string
	ValuesSnapshot             Values   `gorm:"serializer:json"`
	ResolvedFormSchemaSnapshot Snapshot `gorm:"serializer:json"`
	ResponseSnapshot           Values   `gorm:"serializer:json"`
	CreatedAt                  time.Time
}

func (Confirmation) TableName() string { return "workflow_execution_confirmations" }

type Publication struct {
	ID         string          `json:"id"`
	WorkflowID string          `json:"workflowId"`
	Version    int             `json:"version"`
	Graph      json.RawMessage `json:"graph"`
}

// Runtime is transaction scoped. The caller locks/authorizes the task first and
// supplies existing domain services bound to the SAME transaction.
type Runtime struct {
	Launches                *RedisResearchLaunchStore
	DeletePublishedArtifact func(string) error
	ResolveManualArtifact   func(string) (ManualArtifact, error)
	ReadManualArtifact      func(string) (string, error)
	DB                      *gorm.DB
	ActorID                 string
	TaskID                  string
	Publication             Publication
	HideGatePay             bool
	ReadAIContext           func() (Values, error)
	ReadCollaboration       func() (Values, error)
	WriteCollaboration      func(Values) error
	ReadValues              func() (Values, error)
	ReadDisplayValues       func() (Values, error)
	WriteValues             func(Values) error
	CheckReprocessable      func() error
	StartTask               func() error
	ReopenTask              func() error
	CheckWritable           func() error
	TaskStatus              string
	CompleteTask            func() error
	CompleteManualTask      func() error
}

func Hash(v any) string {
	b, _ := json.Marshal(v)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func validID(id string) bool { _, err := uuid.Parse(id); return err == nil }
func (r *Runtime) Latest() (*Instance, error) {
	var i Instance
	err := r.DB.Where("work_item_id = ?", r.TaskID).Order("round_no DESC").First(&i).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	err = r.DB.Where("instance_id = ?", i.ID).Order("step_order").Find(&i.Steps).Error
	return &i, err
}
func (r *Runtime) Create(requestID string) (Values, error) {
	if !validID(requestID) {
		return nil, fail(400, "INVALID_REQUEST", "clientRequestId 必须是 UUID")
	}
	i, err := r.Latest()
	if err != nil {
		return nil, err
	}
	if i != nil {
		if i.CreationRequestID == requestID {
			return i.CreationReceipt, nil
		}
		return nil, fail(409, "ACTIVE_INSTANCE_EXISTS", "该任务已有执行实例，请加载现有实例")
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	return r.createRound(requestID, Hash(requestID), 1)
}
func (r *Runtime) createRound(requestID, hash string, round int) (Values, error) {
	nodes, err := ParseGraph(r.Publication.Graph)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	i := &Instance{PublicationID: r.Publication.ID, ID: uuid.NewString(), WorkItemID: r.TaskID, CreationRequestID: requestID, CreationRequestHash: hash, RoundNo: round, Status: "ACTIVE", StateVersion: 1, CreationReceipt: Values{}, StartedAt: &now}
	if err = r.DB.Create(i).Error; err != nil {
		return nil, err
	}
	ids := []string{}
	for idx, n := range nodes {
		s := Step{ID: uuid.NewString(), InstanceID: i.ID, NodeKey: n.ID, StepOrder: idx + 1, Status: "LOCKED", InputRevision: 1, StateVersion: 1}
		if idx == 0 {
			s.Status = "READY"
			i.CurrentStepID = &s.ID
		}
		if err = r.DB.Create(&s).Error; err != nil {
			return nil, err
		}
		ids = append(ids, s.ID)
	}
	i.CreationReceipt = Values{"instanceId": i.ID, "roundNo": round, "stateVersion": 1, "stepIds": ids}
	if err = r.DB.Save(i).Error; err != nil {
		return nil, err
	}
	return i.CreationReceipt, nil
}
func (r *Runtime) load(instanceID, stepID string, lock bool) (*Instance, *Step, Node, error) {
	var i Instance
	var s Step
	var n Node
	q := r.DB
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Where("id = ? AND work_item_id = ?", instanceID, r.TaskID).First(&i).Error; err != nil {
		return nil, nil, n, err
	}
	q = r.DB
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Where("id = ? AND instance_id = ?", stepID, instanceID).First(&s).Error; err != nil {
		return nil, nil, n, err
	}
	nodes, err := ParseGraph(r.Publication.Graph)
	if err != nil {
		return nil, nil, n, err
	}
	for _, node := range nodes {
		if node.ID == s.NodeKey {
			return &i, &s, node, nil
		}
	}
	return nil, nil, n, fail(409, "INVALID_STEP", "步骤不属于固定发布版本")
}
func writable(i *Instance, s *Step, revision int64) error {
	if i.Status != "ACTIVE" || s.Status != "READY" {
		return fail(409, "STEP_NOT_READY", "当前步骤不可修改，请刷新状态")
	}
	if revision != s.InputRevision {
		return fail(409, "INPUT_REVISION_CONFLICT", "步骤输入已变化，请刷新")
	}
	return nil
}
func (r *Runtime) Detail(instanceID, stepID string) (Values, error) {
	i, s, n, err := r.load(instanceID, stepID, false)
	if err != nil {
		return nil, err
	}
	outputs := []Output{}
	if err = r.DB.Where("step_id = ?", s.ID).Find(&outputs).Error; err != nil {
		return nil, err
	}
	materials := []*DocumentMaterial{}
	for x := range outputs {
		if err = r.applyFormOutputPolicy(n.OutputSchema, &outputs[x]); err != nil {
			return nil, err
		}
		outputs[x].ExcludedFromNext = s.InputSnapshot.ExcludedOutputs[outputs[x].OutputID]
		for _, decl := range n.Outputs {
			if decl.ID == outputs[x].OutputID && decl.Type == "JSON" && outputs[x].SourceRunID != nil {
				outputs[x].StructuredData = &outputs[x].DraftValues
				outputs[x].StructuredMaterials = structuredMaterials(outputs[x], decl.Name, s.InputSnapshot)
			}
		}
		for y := range outputs[x].Materials {
			materials = append(materials, &outputs[x].Materials[y])
		}
	}
	if err = r.hydrateDocumentPublications(materials); err != nil {
		return nil, err
	}
	documents, err := r.ReviewDocuments(i.ID, s.ID)
	if err != nil {
		return nil, err
	}
	nodes, err := ParseGraph(r.Publication.Graph)
	if err != nil {
		return nil, err
	}
	final := nodes[len(nodes)-1].ID == n.ID
	review := []ReviewDocument{}
	if final || n.Type == "human-check" {
		review = documents
		if final {
			review = finalDeliveryDocuments(documents)
		}
	}
	available := []ReviewDocument{}
	for _, doc := range documents {
		if doc.SourceStepID != s.ID {
			available = append(available, doc)
		}
	}
	inputMaterials, err := r.InputMaterials(i.ID, s)
	if err != nil {
		return nil, err
	}
	upstream := []DocumentMaterial{}
	refs := map[MaterialRef]bool{}
	for _, ref := range inputMaterials {
		refs[ref] = true
	}
	for _, doc := range documents {
		if refs[doc.MaterialRef] {
			upstream = append(upstream, doc.DocumentMaterial)
			delete(refs, doc.MaterialRef)
		}
	}
	for _, ref := range inputMaterials {
		if refs[ref] {
			material, _, e := r.UpstreamDocument(ref, i.ID)
			if e != nil {
				return nil, e
			}
			upstream = append(upstream, material)
		}
	}
	// The published node defines the display schema. Only the four review
	// attributes always come from the requirement, including cleared values.
	var displayFields []fieldwriter.Writer
	var requirementFormValues, manualFormValues, currentFormValues Values
	if IsForm(n) {
		fields, err := ResolveFields(n.OutputSchema)
		if err != nil {
			return nil, err
		}
		displayFields = r.visibleFormFields(n.OutputSchema, fields)
		readRequirement := sync.OnceValues(r.readDisplayValues)
		var remaining []fieldwriter.Writer
		for _, f := range displayFields {
			if !isLiveRequirementField(f.FieldKey) {
				remaining = append(remaining, f)
				continue
			}
			current, err := readRequirement()
			if err != nil {
				return nil, err
			}
			if requirementFormValues == nil {
				requirementFormValues = Values{}
			}
			requirementFormValues[f.FieldKey] = current[f.FieldKey]
		}
		if len(remaining) > 0 {
			closed, err := r.closedFormSource(i, n, readRequirement)
			if err != nil {
				return nil, err
			}
			if closed != nil {
				manualFormValues = projectFormValues(remaining, closed)
			}
		}
		if i.Status == "ACTIVE" && s.Status == "READY" && s.InputSnapshot.InitializedRevision == s.InputRevision {
			var current Values
			if isCollaboration(n.OutputSchema) {
				current, err = r.readFormValues(n.OutputSchema)
			} else {
				current, err = readRequirement()
			}
			if err != nil {
				return nil, err
			}
			currentFormValues = projectFormValues(displayFields, current)
		}
	}
	return Values{"requirementFormValues": requirementFormValues, "manualFormValues": manualFormValues, "currentFormValues": currentFormValues, "readOnly": i.Status == "SUPERSEDED", "isFinalStep": final, "availableDocuments": available, "reviewDocuments": review, "upstreamDocuments": upstream, "instanceVersion": i.StateVersion, "step": s, "config": n, "initialized": s.InputSnapshot.InitializedRevision == s.InputRevision, "resolvedFormSchema": displayFields, "outputs": outputs}, nil

}
func (r *Runtime) Init(instanceID, stepID string, revision int64) (Values, error) {
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, revision); err != nil {
		return nil, err
	}
	var out Output
	if s.InputSnapshot.InitializedRevision == revision {
		if n.Type == "human-check" {
			return Values{"stepVersion": s.StateVersion}, nil
		}
		if out, err = r.readFormOutput(n.OutputSchema, s.ID); err != nil {
			return nil, err
		}
		return initView(r.formSnapshot(n.OutputSchema, s.InputSnapshot), s, &out), nil
	}
	if !IsForm(n) {
		return r.initDocuments(i, s, n)
	}
	fields, err := ResolveFields(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	business, err := r.readFormValues(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	base := Values{}
	for _, f := range r.visibleFormFields(n.OutputSchema, fields) {
		base[f.FieldKey] = business[f.FieldKey]
	}
	out = Output{AISuggestions: map[string]Suggestion{}, SuggestionVersion: 1, ID: uuid.NewString(), StepID: s.ID, OutputID: n.Outputs[0].ID, InputRevision: revision, BaseValues: base, DraftValues: base, FieldSources: Values{}, DraftVersion: 1}
	if err = r.DB.Create(&out).Error; err != nil {
		return nil, err
	}
	upstream, err := r.upstreamMaterials(i.ID, s.StepOrder)
	if err != nil {
		return nil, err
	}
	s.InputSnapshot = Snapshot{UpstreamMaterials: upstream, AIEnabled: AIEnabled(n.OutputSchema), InitializedRevision: revision, ResolvedFormSchema: fields}
	s.StateVersion++
	if err = r.DB.Save(s).Error; err != nil {
		return nil, err
	}
	return initView(r.formSnapshot(n.OutputSchema, s.InputSnapshot), s, &out), nil
}
func initView(snapshot Snapshot, s *Step, o *Output) Values {
	return Values{"stepVersion": s.StateVersion, "draftVersion": o.DraftVersion, "resolvedFormSchema": snapshot.ResolvedFormSchema, "baseValues": o.BaseValues, "draftValues": o.DraftValues}
}

type Change struct {
	ExpectedSuggestionVersion int64  `json:"expectedSuggestionVersion,omitempty"`
	Op                        string `json:"op"`
	Key                       string `json:"key"`
	Value                     any    `json:"value"`
}
type PatchRequest struct {
	ExpectedInputRevision int64    `json:"expectedInputRevision"`
	ExpectedDraftVersion  int64    `json:"expectedDraftVersion"`
	Changes               []Change `json:"changes"`
}

func (r *Runtime) Patch(instanceID, stepID string, req PatchRequest) (Values, error) {
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if !IsForm(n) {
		return nil, fail(422, "NOT_FORM_STEP", "当前步骤不是表单节点")
	}
	out, err := r.readFormOutput(n.OutputSchema, s.ID)
	if err != nil {
		return nil, err
	}
	if out.DraftVersion != req.ExpectedDraftVersion {
		return nil, fail(409, "DRAFT_VERSION_CONFLICT", "草稿已被修改，请刷新后再编辑")
	}
	fields := map[string]fieldwriter.Writer{}
	for _, f := range r.visibleFormFields(n.OutputSchema, s.InputSnapshot.ResolvedFormSchema) {
		fields[f.FieldKey] = f
	}
	for _, c := range req.Changes {
		if _, ok := fields[c.Key]; !ok || (c.Op != "SET" && c.Op != "ADOPT") {
			return nil, fail(422, "INVALID_CHANGE", "仅允许手动修改配置中的表单字段")
		}
		if c.Op == "ADOPT" {
			suggestion, exists := out.AISuggestions[c.Key]
			if !exists || !s.InputSnapshot.AIEnabled[c.Key] || c.ExpectedSuggestionVersion != out.SuggestionVersion {
				return nil, fail(409, "SUGGESTION_VERSION_CONFLICT", "AI 建议已更新，请刷新后重新采纳")
			}
			out.DraftValues[c.Key] = suggestion.Value
			out.FieldSources[c.Key] = Values{"kind": "AI", "runId": out.SourceRunID, "suggestionVersion": out.SuggestionVersion, "value": suggestion.Value}
		} else {
			if !reflect.DeepEqual(out.DraftValues[c.Key], c.Value) || out.FieldSources[c.Key] == nil {
				out.FieldSources[c.Key] = Values{"kind": "MANUAL"}
			}
			out.DraftValues[c.Key] = c.Value
		}
	}
	out.DraftVersion++
	out.DraftUpdatedBy = &r.ActorID
	if err = r.DB.Save(&out).Error; err != nil {
		return nil, err
	}
	return Values{"draftVersion": out.DraftVersion, "draftValues": out.DraftValues, "fieldSources": out.FieldSources}, nil
}

type ConfirmRequest struct {
	IdempotencyKey          string `json:"idempotencyKey"`
	ExpectedInstanceVersion int64  `json:"expectedInstanceVersion"`
	ExpectedStepVersion     int64  `json:"expectedStepVersion"`
	ExpectedInputRevision   int64  `json:"expectedInputRevision"`
	DraftVersion            int64  `json:"draftVersion"`
}

func (r *Runtime) Confirm(instanceID, stepID string, req ConfirmRequest) (Values, error) {
	if !validID(req.IdempotencyKey) {
		return nil, fail(400, "INVALID_REQUEST", "idempotencyKey 必须是 UUID")
	}
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return nil, err
	}
	hash := Hash(Values{"stepId": stepID, "actorId": r.ActorID, "request": req})
	var old Confirmation
	err = r.DB.Where("instance_id = ? AND idempotency_key = ?", instanceID, req.IdempotencyKey).First(&old).Error
	if err == nil {
		if old.RequestHash != hash {
			return nil, fail(409, "IDEMPOTENCY_CONFLICT", "该请求标识已用于不同确认")
		}
		return old.ResponseSnapshot, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if i.StateVersion != req.ExpectedInstanceVersion || s.StateVersion != req.ExpectedStepVersion {
		return nil, fail(409, "STATE_VERSION_CONFLICT", "步骤状态已变化，请刷新")
	}
	if !IsForm(n) {
		return nil, fail(422, "DOCUMENT_CONFIRM_REQUIRED", "请使用文档确认接口")
	}
	out, err := r.readFormOutput(n.OutputSchema, s.ID)
	if err != nil {
		return nil, err
	}
	if out.DraftVersion != req.DraftVersion {
		return nil, fail(409, "DRAFT_VERSION_CONFLICT", "草稿已变化，请刷新")
	}
	if err = ValidateForm(r.visibleFormFields(n.OutputSchema, s.InputSnapshot.ResolvedFormSchema), out.DraftValues); err != nil {
		return nil, err
	}
	current, err := r.readFormValues(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	if err = validateSavedForm(out, current); err != nil {
		return nil, err
	}
	return r.advance(i, s, n, req.IdempotencyKey, hash, out.DraftValues, nil)
}

func (r *Runtime) advance(i *Instance, s *Step, n Node, key, hash string, values Values, materials []DocumentMaterial) (Values, error) {
	s.Status = "CONFIRMED"
	s.StateVersion++
	if err := r.DB.Save(s).Error; err != nil {
		return nil, err
	}
	var next Step
	err := r.DB.Where("instance_id = ? AND status <> ?", i.ID, "CONFIRMED").Order("step_order").First(&next).Error
	taskStatus := r.TaskStatus
	if taskStatus == "" {
		taskStatus = "pending"
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		i.Status = "COMPLETED"
		i.CurrentStepID = nil
		now := time.Now().UTC()
		i.CompletedAt = &now
		taskStatus = "completed"
	} else if err != nil {
		return nil, err
	} else {
		if next.Status == "LOCKED" {
			next.Status = "READY"
			next.StateVersion++
		}
		if err = r.DB.Save(&next).Error; err != nil {
			return nil, err
		}
		i.CurrentStepID = &next.ID
	}
	i.StateVersion++
	if err = r.DB.Save(i).Error; err != nil {
		return nil, err
	}
	if i.Status == "COMPLETED" {
		if err = r.CompleteTask(); err != nil {
			return nil, err
		}
	}
	receipt := Values{"confirmationId": uuid.NewString(), "instanceStatus": i.Status, "instanceVersion": i.StateVersion, "confirmedStepId": s.ID, "stepVersion": s.StateVersion, "nextStepId": i.CurrentStepID, "taskStatus": taskStatus, "entityRefreshKeys": []string{"requirement", "work-item"}}
	action := n.StepGate.Action
	if action == "" {
		action = "CONFIRM_OUTPUTS"
	}
	confirmation := Confirmation{ID: receipt["confirmationId"].(string), InstanceID: i.ID, StepID: s.ID, InputRevision: s.InputRevision, ActorID: r.ActorID, IdempotencyKey: key, RequestHash: hash, Action: action, ValuesSnapshot: values, MaterialSnapshot: materials, ResolvedFormSchemaSnapshot: r.formSnapshot(n.OutputSchema, s.InputSnapshot), ResponseSnapshot: receipt}
	if err = r.DB.Create(&confirmation).Error; err != nil {
		return nil, err
	}
	return receipt, nil
}

type Resolution struct {
	Key                  string `json:"key"`
	ExpectedCurrentValue any    `json:"expectedCurrentValue"`
	Value                any    `json:"value"`
}
type Conflict struct {
	Key          string `json:"key"`
	BaseValue    any    `json:"baseValue"`
	CurrentValue any    `json:"currentValue"`
	DraftValue   any    `json:"draftValue"`
}
type RefreshRequest struct {
	Automatic             bool         `json:"automatic,omitempty"`
	ProtectedFields       []string     `json:"protectedFields,omitempty"`
	ExpectedInputRevision int64        `json:"expectedInputRevision"`
	ExpectedDraftVersion  int64        `json:"expectedDraftVersion"`
	Resolutions           []Resolution `json:"resolutions,omitempty"`
}

func MergeForm(base, draft, current Values, resolutions []Resolution) (Values, error) {
	chosen := map[string]Resolution{}
	for _, v := range resolutions {
		if _, ok := base[v.Key]; !ok {
			return nil, fail(422, "INVALID_FIELD", "未知的冲突字段")
		}
		chosen[v.Key] = v
	}
	merged := Values{}
	conflicts := []Conflict{}
	for key, b := range base {
		d, c := draft[key], current[key]
		if resolution, ok := chosen[key]; ok {
			if !reflect.DeepEqual(c, resolution.ExpectedCurrentValue) {
				conflicts = append(conflicts, Conflict{key, b, c, d})
				continue
			}
			merged[key] = resolution.Value
			continue
		}
		switch {
		case reflect.DeepEqual(d, b):
			merged[key] = c
		case reflect.DeepEqual(c, b) || reflect.DeepEqual(d, c):
			merged[key] = d
		default:
			conflicts = append(conflicts, Conflict{key, b, c, d})
		}
	}
	if len(conflicts) > 0 {
		return nil, &Error{Status: 409, Code: "FIELD_CONFLICT", Message: "请选择冲突字段要保留的值", Conflicts: conflicts}
	}
	return merged, nil
}
func (r *Runtime) Refresh(instanceID, stepID string, req RefreshRequest) (Values, error) {
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return nil, err
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err = writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if !IsForm(n) {
		return nil, fail(422, "NOT_FORM_STEP", "当前步骤不是表单节点")
	}
	out, err := r.readFormOutput(n.OutputSchema, stepID)
	if err != nil {
		return nil, err
	}
	if out.DraftVersion != req.ExpectedDraftVersion {
		return nil, fail(409, "DRAFT_VERSION_CONFLICT", "草稿版本已变化，请重新加载")
	}
	current, err := r.readFormValues(n.OutputSchema)
	if err != nil {
		return nil, err
	}
	base := Values{}
	for key := range out.BaseValues {
		base[key] = current[key]
	}
	if req.Automatic {
		protected := map[string]bool{}
		for _, key := range req.ProtectedFields {
			protected[key] = true
		}
		changed := false
		for key, previous := range out.BaseValues {
			if protected[key] || !reflect.DeepEqual(out.DraftValues[key], previous) || reflect.DeepEqual(base[key], previous) {
				continue
			}
			out.BaseValues[key], out.DraftValues[key] = base[key], base[key]
			delete(out.FieldSources, key)
			changed = true
		}
		if changed {
			out.DraftVersion++
			out.DraftUpdatedBy = &r.ActorID
			if err = r.DB.Save(&out).Error; err != nil {
				return nil, err
			}
		}
		return Values{"draftVersion": out.DraftVersion, "baseValues": out.BaseValues, "draftValues": out.DraftValues}, nil
	}
	merged, err := MergeForm(out.BaseValues, out.DraftValues, base, req.Resolutions)
	if err != nil {
		return nil, err
	}
	out.BaseValues = base
	out.DraftValues = merged
	out.DraftVersion++
	out.DraftUpdatedBy = &r.ActorID
	if err = r.DB.Save(&out).Error; err != nil {
		return nil, err
	}
	return Values{"draftVersion": out.DraftVersion, "baseValues": base, "draftValues": merged, "conflicts": []Conflict{}}, nil
}
