package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/workflowoutput"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	workflowScopePersonal     = "PERSONAL"
	workflowScopeOrganization = "ORGANIZATION"
	workflowStatusDraft       = "DRAFT"
	workflowStatusPublished   = "PUBLISHED"
)

type workflowPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type workflowFormFieldDTO struct {
	AISuggestions   *bool             `json:"aiSuggestions,omitempty"`
	AIReview        *bool             `json:"aiReview,omitempty"`
	OptionsSource   string            `json:"optionsSource,omitempty"`
	ExclusiveOption string            `json:"exclusiveOption,omitempty"`
	TargetField     string            `json:"targetField,omitempty"`
	Key             string            `json:"key"`
	Label           string            `json:"label"`
	Type            string            `json:"type"`
	Required        bool              `json:"required"`
	Placeholder     string            `json:"placeholder,omitempty"`
	Options         []string          `json:"options,omitempty"`
	OptionLabels    map[string]string `json:"optionLabels,omitempty"`
}

type workflowOutputSchemaDTO struct {
	Profile        string                         `json:"profile,omitempty"`
	ProfileVersion workflowScenarioProfileVersion `json:"profileVersion,omitempty"`
	Mode           string                         `json:"mode,omitempty"`
	TargetType     string                         `json:"targetType,omitempty"`
	SubmitMode     string                         `json:"submitMode,omitempty"`
	AISuggestions  bool                           `json:"aiSuggestions,omitempty"`
	Title          string                         `json:"title"`
	Description    string                         `json:"description,omitempty"`
	Fields         []workflowFormFieldDTO         `json:"fields"`
}

type workflowConversationPolicyDTO struct {
	AllowMultiple bool `json:"allowMultiple"`
}

type workflowNodeDTO struct {
	ConversationPolicy   *workflowConversationPolicyDTO `json:"conversationPolicy,omitempty"`
	ID                   string                         `json:"id"`
	Type                 string                         `json:"type"`
	NodeCategory         workflowNodeCategory           `json:"nodeCategory,omitempty"`
	Name                 string                         `json:"name"`
	Description          string                         `json:"description"`
	Position             workflowPosition               `json:"position"`
	Capabilities         *workflowNodeCapabilitiesDTO   `json:"capabilities,omitempty"`
	AgentID              string                         `json:"agentId,omitempty"`
	AgentVersion         string                         `json:"agentVersion,omitempty"`
	AgentScopeType       string                         `json:"agentScopeType,omitempty"`
	AgentReadOnly        bool                           `json:"agentReadOnly,omitempty"`
	Instruction          string                         `json:"instruction,omitempty"`
	SkillIDs             []string                       `json:"skillIds,omitempty"`
	InputMapping         string                         `json:"inputMapping,omitempty"`
	OutputName           string                         `json:"outputName,omitempty"`
	OutputType           string                         `json:"outputType,omitempty"`
	OutputTypes          []string                       `json:"outputTypes,omitempty"`
	OutputSchema         *workflowOutputSchemaDTO       `json:"outputSchema,omitempty"`
	Outputs              []workflowoutput.Declaration   `json:"outputs,omitempty"`
	ScenarioStep         string                         `json:"scenarioStep,omitempty"`
	StepGate             *workflowoutput.StepGate       `json:"stepGate,omitempty"`
	ConditionSource      string                         `json:"conditionSource,omitempty"`
	ConditionInstruction string                         `json:"conditionInstruction,omitempty"`
	ConditionExpression  string                         `json:"conditionExpression,omitempty"`
	MissingBehavior      string                         `json:"missingBehavior,omitempty"`
	Reviewer             string                         `json:"reviewer,omitempty"`
	ReviewerUserID       string                         `json:"reviewerUserId,omitempty"`
	ReviewerUserName     string                         `json:"reviewerUserName,omitempty"`
	CheckInstruction     string                         `json:"checkInstruction,omitempty"`
	Timeout              string                         `json:"timeout,omitempty"`
	TimeoutAction        string                         `json:"timeoutAction,omitempty"`
}

type workflowEdgeDTO struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	SourceHandle string `json:"sourceHandle,omitempty"`
	Target       string `json:"target"`
	TargetHandle string `json:"targetHandle,omitempty"`
}

type workflowGraphDTO struct {
	SchemaVersion workflowSchemaVersion `json:"schemaVersion,omitempty"`
	Nodes         []workflowNodeDTO     `json:"nodes"`
	Edges         []workflowEdgeDTO     `json:"edges"`
}

type workflowWriteRequest struct {
	Name           string           `json:"name"`
	Description    string           `json:"description"`
	ScopeType      string           `json:"scopeType"`
	BusinessLineID string           `json:"businessLineId,optional"`
	Scene          string           `json:"scene"`
	Graph          workflowGraphDTO `json:"graph"`
}

type workflowRow struct {
	ID             string          `gorm:"column:id;primaryKey"`
	Name           string          `gorm:"column:name"`
	Description    string          `gorm:"column:description"`
	ScopeType      string          `gorm:"column:scope_type"`
	BusinessLineID string          `gorm:"column:scope_business_id"`
	Scene          string          `gorm:"column:scene"`
	Status         string          `gorm:"column:status"`
	OwnerUserID    string          `gorm:"column:owner_user_id"`
	OwnerName      sql.NullString  `gorm:"column:owner_name"`
	OwnerAvatarURL sql.NullString  `gorm:"column:owner_avatar_url"`
	Graph          json.RawMessage `gorm:"column:graph;type:jsonb"`
	CallCount      int64           `gorm:"column:call_count"`
	UsageCount     *int64          `gorm:"column:usage_count;->"`
	CurrentVersion int             `gorm:"-"`
	BindingSummary string          `gorm:"-"`
	Bindings       []bindingDTO    `gorm:"-"`
	FavoriteCount  int64           `gorm:"column:favorite_count;->"`
	IsFavorited    bool            `gorm:"column:is_favorited;->"`
	IsOwned        bool            `gorm:"-"`
	CreatedAt      time.Time       `gorm:"column:created_at"`
	UpdatedAt      time.Time       `gorm:"column:updated_at"`
	DeletedAt      gorm.DeletedAt  `gorm:"column:deleted_at"`
}

func (workflowRow) TableName() string { return "workflows" }

type workflowResponse struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Description    string           `json:"description"`
	ScopeType      string           `json:"scopeType"`
	BusinessLineID string           `json:"businessLineId,omitempty"`
	Scene          string           `json:"scene"`
	Status         string           `json:"status"`
	Owner          string           `json:"owner"`
	OwnerAvatarURL string           `json:"ownerAvatarUrl,omitempty"`
	NodeCount      int              `json:"nodeCount"`
	CallCount      int64            `json:"callCount"`
	FavoriteCount  int64            `json:"favoriteCount"`
	CurrentVersion string           `json:"currentVersion,omitempty"`
	Binding        string           `json:"binding,omitempty"`
	Bindings       []bindingDTO     `json:"bindings,omitempty"`
	IsOwned        bool             `json:"isOwned"`
	IsFavorited    bool             `json:"isFavorited"`
	Graph          workflowGraphDTO `json:"graph"`
	CreatedAt      string           `json:"createdAt"`
	UpdatedAt      string           `json:"updatedAt"`
}

type workflowListResponse struct {
	List     []workflowResponse `json:"list"`
	Total    *int64             `json:"total,omitempty"`
	Page     int                `json:"page,omitempty"`
	PageSize int                `json:"pageSize,omitempty"`
}

func currentWorkflowUserID(r *http.Request) string {
	value, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	return strings.TrimSpace(value)
}

func parseWorkflowWriteRequest(r *http.Request, allowSharedScope bool, creating bool) (workflowWriteRequest, error) {
	var req workflowWriteRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var validationErr *workflowValidationError
		if errors.As(err, &validationErr) {
			return req, err
		}
		return req, errors.New("工作流数据格式不正确，请检查后重试")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.ScopeType = strings.TrimSpace(req.ScopeType)
	req.BusinessLineID = strings.TrimSpace(req.BusinessLineID)
	req.Scene = strings.TrimSpace(req.Scene)
	if req.Name == "" || len([]rune(req.Name)) > 30 {
		return req, errors.New("请填写工作流名称，且不超过 30 个字")
	}
	if req.ScopeType == "" {
		req.ScopeType = workflowScopePersonal
	}
	if req.ScopeType != workflowScopePersonal && req.ScopeType != workflowScopeOrganization {
		return req, errors.New("工作流可见范围不正确")
	}
	if !allowSharedScope && req.ScopeType != workflowScopePersonal {
		return req, errors.New("只有管理员可以设置为共享工作流")
	}
	if creating && req.ScopeType != workflowScopePersonal {
		return req, errors.New("新建时只能创建个人工作流")
	}
	req.BusinessLineID = ""
	if req.Scene == "" {
		return req, errors.New("请选择工作流场景")
	}
	if err := validateWorkflowGraph(req.Graph); err != nil {
		return req, err
	}
	return req, nil
}

var workflowFormFieldKeyPattern = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,127}$`)

func validateWorkflowOutputContract(node workflowNodeDTO, requireComplete bool) error {
	if err := workflowoutput.ValidateStepGate(node.StepGate, requireComplete); err != nil {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "stepGate", err.Error())
	}
	if node.Outputs != nil {
		if err := workflowoutput.ValidateDeclarations(node.Outputs, requireComplete); err != nil {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputs", err.Error())
		}
		selected := node.OutputTypes
		if selected == nil {
			selected = []string{node.OutputType}
			if node.OutputType == "" {
				selected = []string{"TEXT"}
			}
		}
		declared := map[string]bool{}
		for _, output := range node.Outputs {
			declared[output.Type] = true
		}
		if len(selected) != len(declared) {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputs", "output declarations must match selected types")
		}
		for _, kind := range selected {
			if !declared[kind] {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputs", "output declarations must match selected types")
			}
		}
	}

	if node.OutputTypes != nil {
		if len(node.OutputTypes) == 0 {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputTypes", "select at least one output type")
		}
		seen := make(map[string]bool)
		for _, outputType := range node.OutputTypes {
			if seen[outputType] || !workflowoutput.ValidType(outputType) {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputTypes", "workflow output types are invalid or duplicated")
			}
			seen[outputType] = true
		}
		legacy := node
		legacy.OutputTypes = nil
		legacy.Outputs = nil
		legacy.OutputType = node.OutputTypes[0]
		if seen["FORM"] {
			legacy.OutputType = "FORM"
		}
		return validateWorkflowOutputContract(legacy, requireComplete)
	}
	outputType := strings.TrimSpace(node.OutputType)
	if outputType == "" {
		return nil
	}
	switch outputType {
	case "TEXT", "MARKDOWN", "JSON", "HTML", "FILE", "LINK":
		if node.OutputSchema != nil {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "only form output may configure an output schema")
		}
		return nil
	case "FORM":
		if node.OutputSchema == nil {
			if !requireComplete {
				return nil
			}
			return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "outputSchema", "form output must configure a title")
		}
		if err := validateWorkflowBoundForm(node); err != nil {
			return err
		}
		if !requireComplete {
			return nil
		}
		if strings.TrimSpace(node.OutputSchema.Title) == "" {
			return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "outputSchema", "form output must configure a title")
		}
		if len(node.OutputSchema.Fields) == 0 || len(node.OutputSchema.Fields) > 30 {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "form output must configure between 1 and 30 fields")
		}
		keys := make(map[string]struct{}, len(node.OutputSchema.Fields))
		for _, field := range node.OutputSchema.Fields {
			if field.OptionsSource != "" && node.OutputSchema.Mode != "SCENARIO_FIELDS" && node.OutputSchema.Mode != "ENTITY_FIELDS" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "dynamic option sources require a canonical scenario profile")
			}
			fieldKey := strings.TrimSpace(field.Key)
			if !workflowFormFieldKeyPattern.MatchString(fieldKey) {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "form field key is invalid")
			}
			if _, exists := keys[fieldKey]; exists {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "form field key must be unique")
			}
			keys[fieldKey] = struct{}{}
			if strings.TrimSpace(field.Label) == "" {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "outputSchema", "form field label is required")
			}
			switch field.Type {
			case "TEXT", "TEXTAREA", "SINGLE_SELECT", "MULTI_SELECT", "NUMBER", "DATE", "BOOLEAN":
			default:
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputSchema", "form field type is invalid")
			}
			if (field.Type == "SINGLE_SELECT" || field.Type == "MULTI_SELECT") && len(field.Options) == 0 && field.OptionsSource == "" {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "outputSchema", "select field must configure options")
			}
		}
		return nil
	default:
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputType", "workflow output type is invalid")
	}
}

func validateWorkflowGraph(graph workflowGraphDTO) error {
	if len(graph.Nodes) > 200 || len(graph.Edges) > 400 {
		return errors.New("workflow graph is too large")
	}
	if err := validateWorkflowConfiguration(graph, false); err != nil {
		return err
	}
	nodeIDs := make(map[string]struct{}, len(graph.Nodes))
	nodeTypes := make(map[string]string, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if strings.TrimSpace(node.ID) == "" || strings.TrimSpace(node.Name) == "" {
			return errors.New("workflow node id and name are required")
		}
		if node.Type != "agent" && node.Type != "condition" && node.Type != "human-check" && node.Type != "competitive-research" {
			return errors.New("workflow node type is invalid")
		}
		if node.Type == "competitive-research" {
			if err := validateResearchWorkflowNode(node); err != nil {
				return err
			}
		}
		if node.Type == "agent" {
			if err := validateWorkflowOutputContract(node, false); err != nil {
				return err
			}
		}
		if _, exists := nodeIDs[node.ID]; exists {
			return errors.New("workflow node id must be unique")
		}
		nodeIDs[node.ID] = struct{}{}
		nodeTypes[node.ID] = node.Type
	}
	edgeIDs := make(map[string]struct{}, len(graph.Edges))
	connections := make(map[string]struct{}, len(graph.Edges))
	conditionBranches := make(map[string]map[string]struct{})
	indegree := make(map[string]int, len(graph.Nodes))
	outgoing := make(map[string][]string, len(graph.Nodes))
	for _, edge := range graph.Edges {
		_, sourceExists := nodeIDs[edge.Source]
		_, targetExists := nodeIDs[edge.Target]
		if strings.TrimSpace(edge.ID) == "" || !sourceExists || !targetExists || edge.Source == edge.Target {
			return newWorkflowValidationError(workflowValidationInvalidGraph, "", "", "workflow edge is invalid")
		}
		if _, exists := edgeIDs[edge.ID]; exists {
			return newWorkflowValidationError(workflowValidationInvalidGraph, "", "", "workflow edge id must be unique")
		}
		edgeIDs[edge.ID] = struct{}{}
		connectionKey := edge.Source + "\x00" + edge.SourceHandle + "\x00" + edge.Target + "\x00" + edge.TargetHandle
		if _, exists := connections[connectionKey]; exists {
			return newWorkflowValidationError(workflowValidationInvalidGraph, "", "", "workflow connection must be unique")
		}
		connections[connectionKey] = struct{}{}
		if nodeTypes[edge.Source] == "condition" {
			if edge.SourceHandle != "matched" && edge.SourceHandle != "fallback" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, edge.Source, "sourceHandle", "condition branch must be matched or fallback")
			}
			if conditionBranches[edge.Source] == nil {
				conditionBranches[edge.Source] = make(map[string]struct{}, 2)
			}
			if _, exists := conditionBranches[edge.Source][edge.SourceHandle]; exists {
				return newWorkflowValidationError(workflowValidationInvalidGraph, edge.Source, "sourceHandle", "condition branch must be unique")
			}
			conditionBranches[edge.Source][edge.SourceHandle] = struct{}{}
		} else if strings.TrimSpace(edge.SourceHandle) != "" {
			return newWorkflowValidationError(workflowValidationInvalidGraph, edge.Source, "sourceHandle", "only condition nodes may use a condition branch")
		}
		indegree[edge.Target]++
		outgoing[edge.Source] = append(outgoing[edge.Source], edge.Target)
	}
	queue := make([]string, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if indegree[node.ID] == 0 {
			queue = append(queue, node.ID)
		}
	}
	visited := 0
	for len(queue) > 0 {
		source := queue[0]
		queue = queue[1:]
		visited++
		for _, target := range outgoing[source] {
			indegree[target]--
			if indegree[target] == 0 {
				queue = append(queue, target)
			}
		}
	}
	if visited != len(graph.Nodes) {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "", "workflow graph must not contain a cycle")
	}
	return nil
}

// Bound-form persistence stores keys and field AI settings; definitions are resolved on every read.
func marshalWorkflowGraphForStorage(graph workflowGraphDTO) ([]byte, error) {
	raw, err := json.Marshal(graph)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	nodes, _ := document["nodes"].([]any)
	for _, value := range nodes {
		node, ok := value.(map[string]any)
		if !ok {
			continue
		}
		schema, ok := node["outputSchema"].(map[string]any)
		if !ok || (schema["mode"] != "ENTITY_FIELDS" && schema["mode"] != "SCENARIO_FIELDS") {
			continue
		}
		fields, _ := schema["fields"].([]any)
		refs := []any{}
		for _, value := range fields {
			field, ok := value.(map[string]any)
			if ok {
				ref := map[string]any{"key": field["key"]}
				if enabled, exists := field["aiSuggestions"]; exists {
					ref["aiSuggestions"] = enabled
				}
				refs = append(refs, ref)
			}
		}
		schema["fields"] = refs
	}
	return json.Marshal(document)
}

func workflowRowResponse(row workflowRow) (workflowResponse, error) {
	if row.UsageCount != nil {
		row.CallCount = *row.UsageCount
	}
	graph := workflowGraphDTO{Nodes: []workflowNodeDTO{}, Edges: []workflowEdgeDTO{}}
	if len(row.Graph) > 0 {
		if err := json.Unmarshal(row.Graph, &graph); err != nil {
			return workflowResponse{}, err
		}
	}
	for _, node := range graph.Nodes {
		if node.OutputSchema != nil && (node.OutputSchema.Mode == "ENTITY_FIELDS" || node.OutputSchema.Mode == "SCENARIO_FIELDS") {
			if err := hydrateWorkflowBoundForm(node.OutputSchema); err != nil {
				return workflowResponse{}, err
			}
		}
	}
	owner := strings.TrimSpace(row.OwnerName.String)
	if owner == "" {
		owner = "未知用户"
	}
	return workflowResponse{
		ID: row.ID, Name: row.Name, Description: row.Description, ScopeType: row.ScopeType, BusinessLineID: row.BusinessLineID,
		Scene: row.Scene, Status: row.Status, Owner: owner, OwnerAvatarURL: strings.TrimSpace(row.OwnerAvatarURL.String), NodeCount: len(graph.Nodes),
		CallCount: row.CallCount, FavoriteCount: row.FavoriteCount,
		CurrentVersion: workflowVersionLabel(row.CurrentVersion), Binding: row.BindingSummary, Bindings: row.Bindings,
		IsOwned: row.IsOwned, IsFavorited: row.IsFavorited, Graph: graph,
		CreatedAt: row.CreatedAt.Format(time.RFC3339), UpdatedAt: row.UpdatedAt.Format(time.RFC3339),
	}, nil
}

func workflowVersionLabel(version int) string {
	if version <= 0 {
		return ""
	}
	return fmt.Sprintf("v1.0.%d", version-1)
}

type workflowPublicationVersion struct {
	WorkflowID string `gorm:"column:workflow_id"`
	Version    int    `gorm:"column:version"`
}

type workflowPublicationBinding struct {
	WorkflowID   string `gorm:"column:workflow_id"`
	TemplateID   string `gorm:"column:template_id"`
	TemplateName string `gorm:"column:template_name"`
	NodeID       string `gorm:"column:node_id"`
	NodeName     string `gorm:"column:node_name"`
	IsDefault    bool   `gorm:"column:is_default"`
}

type bindingDTO struct {
	TemplateID   string `json:"templateId"`
	TemplateName string `json:"templateName"`
	NodeID       string `json:"nodeId"`
	NodeName     string `json:"nodeName"`
	IsDefault    bool   `json:"isDefault"`
}

// DISTINCT collapses multiple task rules selecting the same Workflow in a node.
const workflowTemplateUsageSQL = `SELECT DISTINCT rule->>'workflowId' AS workflow_id,
 t.id AS template_id,t.name AS template_name,n.id AS node_id,n.title AS node_name,false AS is_default
 FROM public.requirement_templates t
 JOIN public.requirement_template_phases p ON p.template_id=t.id AND p.deleted_at IS NULL
 JOIN public.requirement_template_nodes n ON n.template_phase_id=p.id AND n.deleted_at IS NULL
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(n.default_task_rules)='array' THEN n.default_task_rules ELSE '[]'::jsonb END) rule
 WHERE t.deleted_at IS NULL AND rule->>'workflowId' IN ?
 ORDER BY workflow_id,template_name,template_id,node_name,node_id`

func hydrateWorkflowPublicationMetadata(db *gorm.DB, rows []workflowRow) error {
	if len(rows) == 0 {
		return nil
	}
	workflowIDs := make([]string, 0, len(rows))
	rowIndex := make(map[string]int, len(rows))
	for index := range rows {
		workflowIDs = append(workflowIDs, rows[index].ID)
		rowIndex[rows[index].ID] = index
	}
	var versions []workflowPublicationVersion
	if err := db.Table("workflow_publications").
		Select("workflow_id, MAX(version) AS version").
		Where("workflow_id IN ?", workflowIDs).
		Group("workflow_id").Scan(&versions).Error; err != nil {
		return err
	}
	for _, version := range versions {
		rows[rowIndex[version.WorkflowID]].CurrentVersion = version.Version
	}
	var bindings []workflowPublicationBinding
	// Derive usage from task configuration; legacy bindings are no longer authoritative.
	if err := db.Raw(workflowTemplateUsageSQL, workflowIDs).Scan(&bindings).Error; err != nil {
		return err
	}

	templateNodes := make(map[string]map[string][]string)
	templateOrder := make(map[string][]string)
	templateNames := make(map[string]map[string]string)
	for _, binding := range bindings {
		index := rowIndex[binding.WorkflowID]
		rows[index].Bindings = append(rows[index].Bindings, bindingDTO{TemplateID: binding.TemplateID, TemplateName: binding.TemplateName, NodeID: binding.NodeID, NodeName: binding.NodeName, IsDefault: binding.IsDefault})
		if templateNodes[binding.WorkflowID] == nil {
			templateNodes[binding.WorkflowID] = make(map[string][]string)
			templateNames[binding.WorkflowID] = make(map[string]string)
		}
		if _, exists := templateNodes[binding.WorkflowID][binding.TemplateID]; !exists {
			templateOrder[binding.WorkflowID] = append(templateOrder[binding.WorkflowID], binding.TemplateID)
		}
		templateNames[binding.WorkflowID][binding.TemplateID] = binding.TemplateName
		templateNodes[binding.WorkflowID][binding.TemplateID] = append(templateNodes[binding.WorkflowID][binding.TemplateID], binding.NodeName)
	}
	for workflowID, templateIDs := range templateOrder {
		summaries := make([]string, 0, len(templateIDs))
		for _, templateID := range templateIDs {
			summaries = append(summaries, templateNames[workflowID][templateID]+" → "+strings.Join(templateNodes[workflowID][templateID], "、"))
		}
		rows[rowIndex[workflowID]].BindingSummary = strings.Join(summaries, "；")
	}
	return nil
}

type workflowBindingTargetRow struct {
	TemplateID   string `gorm:"column:template_id"`
	TemplateName string `gorm:"column:template_name"`
	NodeID       string `gorm:"column:node_id"`
	NodeName     string `gorm:"column:node_name"`
}

type workflowBindingTargetNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type workflowBindingTarget struct {
	ID    string                      `json:"id"`
	Name  string                      `json:"name"`
	Nodes []workflowBindingTargetNode `json:"nodes"`
}

type workflowBindingTargetsResponse struct {
	List []workflowBindingTarget `json:"list"`
}

const workflowBindingTargetsSQL = `
SELECT t.id AS template_id, t.name AS template_name, n.id AS node_id, n.title AS node_name
FROM public.requirement_templates t
JOIN public.requirement_template_phases p ON p.template_id = t.id AND p.deleted_at IS NULL
JOIN public.requirement_template_nodes n ON n.template_phase_id = p.id AND n.deleted_at IS NULL
WHERE t.deleted_at IS NULL AND t.status = 'PUBLISHED' AND t.selectable = true`

func groupWorkflowBindingTargets(rows []workflowBindingTargetRow) []workflowBindingTarget {
	result := make([]workflowBindingTarget, 0)
	indices := make(map[string]int)
	for _, row := range rows {
		index, exists := indices[row.TemplateID]
		if !exists {
			indices[row.TemplateID] = len(result)
			result = append(result, workflowBindingTarget{ID: row.TemplateID, Name: row.TemplateName, Nodes: []workflowBindingTargetNode{}})
			index = len(result) - 1
		}
		result[index].Nodes = append(result[index].Nodes, workflowBindingTargetNode{ID: row.NodeID, Name: row.NodeName})
	}
	return result
}

func ListWorkflowBindingTargetsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWorkflowUserID(r) == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var rows []workflowBindingTargetRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(workflowBindingTargetsSQL + " ORDER BY t.name, p.phase_order, n.sort_order").Scan(&rows).Error; err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, workflowBindingTargetsResponse{List: groupWorkflowBindingTargets(rows)})
	}
}

type workflowPublishBindingRequest struct {
	TemplateID string   `json:"templateId"`
	NodeIDs    []string `json:"nodeIds"`
}

type workflowPublishRequest struct {
	Bindings         []workflowPublishBindingRequest `json:"bindings"`
	SetDefault       bool                            `json:"setDefault"`
	OverwriteDefault bool                            `json:"overwriteDefault,omitempty"`
}

func parseWorkflowPublishRequest(r *http.Request) (workflowPublishRequest, error) {
	var req workflowPublishRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return req, errors.New("invalid workflow publish payload")
	}
	// Accept legacy payload fields for older clients, but never maintain a
	// second binding source. Publication only freezes the Workflow graph.

	return req, nil
}

func validateWorkflowExecutionScope(graph workflowGraphDTO) error {
	incoming, outgoing := map[string]int{}, map[string]int{}
	for _, edge := range graph.Edges {
		incoming[edge.Target]++
		outgoing[edge.Source]++
	}
	for _, node := range graph.Nodes {
		if node.Type == "condition" || incoming[node.ID] > 1 || outgoing[node.ID] > 1 {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "edges", "本期仅支持串行流程，请将节点按顺序连接")
		}
		if node.Type == "human-check" && node.Reviewer != "CURRENT_OWNER" {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "reviewer", "人工检查仅支持当前任务负责人")
		}
	}
	return nil
}
func validateWorkflowPublishGraph(graph workflowGraphDTO) error {
	if err := validateWorkflowGraph(graph); err != nil {
		return err
	}
	if err := validateWorkflowConfiguration(graph, true); err != nil {
		return err
	}
	if err := validateWorkflowExecutionScope(graph); err != nil {
		return err
	}
	if len(graph.Nodes) == 0 {
		return newWorkflowValidationError(workflowValidationIncompleteNode, "", "nodes", "workflow must contain at least one node")
	}
	conditionBranches := make(map[string]map[string]struct{})
	incomingCount := make(map[string]int)
	for _, edge := range graph.Edges {
		incomingCount[edge.Target]++
		if edge.SourceHandle != "" {
			if conditionBranches[edge.Source] == nil {
				conditionBranches[edge.Source] = make(map[string]struct{}, 2)
			}
			conditionBranches[edge.Source][edge.SourceHandle] = struct{}{}
		}
	}
	rootCount := 0
	for _, node := range graph.Nodes {
		if incomingCount[node.ID] == 0 {
			rootCount++
		}
	}
	if rootCount != 1 {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "edges", "workflow must form one connected flow")
	}
	for _, node := range graph.Nodes {
		require := func(field, value string) error {
			if strings.TrimSpace(value) == "" {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, field, fmt.Sprintf("%s node must configure %s", node.Type, field))
			}
			return nil
		}
		switch node.Type {
		case "agent":
			if err := validateWorkflowOutputContract(node, true); err != nil {
				return err
			}
			for _, required := range []struct{ field, value string }{
				{field: "instruction", value: node.Instruction},
				{field: "inputMapping", value: node.InputMapping},
				{field: "outputName", value: node.OutputName},
			} {
				if graph.SchemaVersion == 2 && required.field == "instruction" {
					continue
				}
				if err := require(required.field, required.value); err != nil {
					return err
				}
			}
		case "condition":
			for _, required := range []struct{ field, value string }{
				{field: "conditionSource", value: node.ConditionSource},
				{field: "conditionInstruction", value: node.ConditionInstruction},
				{field: "missingBehavior", value: node.MissingBehavior},
			} {
				if err := require(required.field, required.value); err != nil {
					return err
				}
			}
			branches := conditionBranches[node.ID]
			if _, exists := branches["matched"]; !exists {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "matched", "condition node must connect matched branch")
			}
			if _, exists := branches["fallback"]; !exists {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, "fallback", "condition node must connect fallback branch")
			}
		case "human-check":
			for _, required := range []struct{ field, value string }{
				{field: "reviewer", value: node.Reviewer},
				{field: "checkInstruction", value: node.CheckInstruction},
				{field: "timeout", value: node.Timeout},
				{field: "timeoutAction", value: node.TimeoutAction},
			} {
				if err := require(required.field, required.value); err != nil {
					return err
				}
			}
			if node.Reviewer != "CURRENT_OWNER" && node.Reviewer != "WORKFLOW_STARTER" && node.Reviewer != "SPECIFIED_USER" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "reviewer", "human-check reviewer is invalid")
			}
			if node.Reviewer == "SPECIFIED_USER" {
				if err := require("reviewerUserId", node.ReviewerUserID); err != nil {
					return err
				}
				if _, err := uuid.Parse(strings.TrimSpace(node.ReviewerUserID)); err != nil {
					return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "reviewerUserId", "specified reviewer id is invalid")
				}
			}
		}
	}
	return nil
}

func validateWorkflowReviewers(ctx context.Context, db *gorm.DB, graph workflowGraphDTO) error {
	for _, node := range graph.Nodes {
		if node.Type != "human-check" || node.Reviewer != "SPECIFIED_USER" {
			continue
		}
		var count int64
		if err := db.WithContext(ctx).Table("users").Where("id = ? AND status = ? AND deleted_at IS NULL", strings.TrimSpace(node.ReviewerUserID), "ACTIVE").Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "reviewerUserId", "specified reviewer is unavailable")
		}
	}
	return nil
}

type workflowAgentDependencyRow struct {
	ID          string         `gorm:"column:id"`
	ScopeType   string         `gorm:"column:scope_type"`
	OwnerUserID sql.NullString `gorm:"column:owner_user_id"`
	Version     string         `gorm:"column:version"`
}

type workflowSkillDependencyRow struct {
	ID         string         `gorm:"column:id"`
	Visibility sql.NullString `gorm:"column:visibility"`
	CreatedBy  sql.NullString `gorm:"column:created_by"`
	Status     string         `gorm:"column:status"`
}

func validateWorkflowDependencies(ctx context.Context, db *gorm.DB, isAdmin bool, userID string, graph workflowGraphDTO) error {
	refs, err := workflowConfigurationReferences(graph)
	if err != nil {
		return err
	}
	if len(refs.AgentIDs) > 0 {
		var rows []workflowAgentDependencyRow
		if err := db.WithContext(ctx).Table("agents").Select("id, scope_type, owner_user_id, version").Where("id IN ? AND deleted_at IS NULL", refs.AgentIDs).Find(&rows).Error; err != nil {
			return err
		}
		available := make(map[string]workflowAgentDependencyRow, len(rows))
		for _, row := range rows {
			available[row.ID] = row
		}
		for _, agentID := range refs.AgentIDs {
			row, exists := available[agentID]
			for _, ref := range refs.Agents[agentID] {
				owned := row.OwnerUserID.Valid && strings.TrimSpace(row.OwnerUserID.String) == userID
				public := strings.EqualFold(strings.TrimSpace(row.ScopeType), "PUBLIC")
				if !exists || (!isAdmin && !public && !owned) {
					return newWorkflowValidationError(workflowValidationUnavailableAgent, ref.NodeID, ref.Field, "Agent is unavailable")
				}
				requestedVersion := strings.TrimPrefix(strings.TrimSpace(ref.Version), "v")
				availableVersion := strings.TrimPrefix(strings.TrimSpace(row.Version), "v")
				if ref.CurrentVersion && requestedVersion != "" && requestedVersion != availableVersion {
					return newWorkflowValidationError(workflowValidationUnavailableAgent, ref.NodeID, "agentVersion", "Agent version is unavailable")
				}
			}
		}
	}
	if len(refs.SkillIDs) > 0 {
		var rows []workflowSkillDependencyRow
		if err := db.WithContext(ctx).Table("skills").Select("id, visibility, created_by, status").Where("id IN ? AND deleted_at IS NULL", refs.SkillIDs).Find(&rows).Error; err != nil {
			return err
		}
		available := make(map[string]workflowSkillDependencyRow, len(rows))
		for _, row := range rows {
			available[row.ID] = row
		}
		for _, skillID := range refs.SkillIDs {
			row, exists := available[skillID]
			for _, ref := range refs.Skills[skillID] {
				active := strings.EqualFold(row.Status, "ACTIVE") || strings.EqualFold(row.Status, "ENABLED")
				visibility := strings.ToUpper(strings.TrimSpace(row.Visibility.String))
				public := visibility == "" || visibility == "PUBLIC"
				owned := row.CreatedBy.Valid && strings.TrimSpace(row.CreatedBy.String) == userID
				if !exists || !active || (!isAdmin && !public && !owned) {
					return newWorkflowValidationError(workflowValidationUnavailableSkill, ref.NodeID, ref.Field, "Skill is unavailable")
				}
			}
		}
	}
	return nil
}

func workflowRequestIsAdmin(r *http.Request) bool {
	permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	for _, key := range []string{"is_system_admin", "is_super_admin", "is_space_admin"} {
		if allowed, _ := permissionData[key].(bool); allowed {
			return true
		}
	}
	return false
}

func workflowRequestIsGlobalAdmin(r *http.Request) bool {
	permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	for _, key := range []string{"is_system_admin", "is_super_admin"} {
		if allowed, _ := permissionData[key].(bool); allowed {
			return true
		}
	}
	return false
}

type workflowBusinessLineOption struct {
	ID       string                       `json:"id"`
	Name     string                       `json:"name"`
	Children []workflowBusinessLineOption `json:"children,omitempty"`
}

type workflowBusinessLineRow struct {
	ID       string         `gorm:"column:id"`
	Name     string         `gorm:"column:name"`
	ParentID sql.NullString `gorm:"column:parent_id"`
}

func workflowAuthorizedBusinessIDs(r *http.Request) []string {
	permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	values, _ := permissionData["authorized_business_ids"].([]string)
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func workflowVisibilitySQL(r *http.Request, userID string) (string, []any) {
	if workflowRequestIsGlobalAdmin(r) {
		return "TRUE", nil
	}
	return "(w.owner_user_id = ? OR w.scope_type = ?)", []any{userID, workflowScopeOrganization}
}

func validateWorkflowBusinessLineSelection(db *gorm.DB, r *http.Request, businessLineID string) error {
	ids := workflowAuthorizedBusinessIDs(r)
	if len(ids) == 0 && !workflowRequestIsGlobalAdmin(r) {
		return errors.New("business line is unavailable")
	}
	condition := `b.id = ? AND b.status = 'ACTIVE' AND b.deleted_at IS NULL
AND (b.parent_id IS NULL OR EXISTS (
    SELECT 1 FROM public.business parent
    WHERE parent.id = b.parent_id AND parent.parent_id IS NULL AND parent.status = 'ACTIVE' AND parent.deleted_at IS NULL
))`
	args := []any{businessLineID}
	if len(ids) > 0 {
		condition += ` AND b.id IN ?`
		args = append(args, ids)
	}
	var count int64
	err := db.WithContext(r.Context()).Table("public.business AS b").Where(condition, args...).Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New("business line is unavailable")
	}
	return nil
}

var errWorkflowOrganizationAdminRequired = errors.New("only system administrators can publish organization workflows")

func PublishWorkflowHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		_, err := parseWorkflowPublishRequest(r)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		workflowID := strings.TrimSpace(pathvar.Vars(r)["id"])
		var published workflowRow
		err = svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			workflowQuery := tx.Clauses(clause.Locking{Strength: "UPDATE"})
			if workflowRequestIsGlobalAdmin(r) {
				visibilitySQL, visibilityArgs := workflowVisibilitySQL(r, userID)
				workflowQuery = workflowQuery.Table("public.workflows AS w").Where("w.id = ? AND w.deleted_at IS NULL AND "+visibilitySQL, append([]any{workflowID}, visibilityArgs...)...)
			} else {
				workflowQuery = workflowQuery.Where("id = ? AND owner_user_id = ?", workflowID, userID)
			}
			if err := workflowQuery.First(&published).Error; err != nil {
				return err
			}
			if published.ScopeType == workflowScopeOrganization && !workflowRequestIsGlobalAdmin(r) {
				return errWorkflowOrganizationAdminRequired
			}
			graph := workflowGraphDTO{}
			if err := json.Unmarshal(published.Graph, &graph); err != nil {
				var configErr *workflowoutput.ConfigurationDecodeError
				if errors.As(err, &configErr) {
					return newWorkflowValidationError(workflowValidationInvalidGraph, "", "outputs", configErr.Error())
				}
				return err
			}
			if err := validateWorkflowPublishGraph(graph); err != nil {
				return err
			}
			if err := validateWorkflowReviewers(r.Context(), tx, graph); err != nil {
				return err
			}
			if err := validateWorkflowDependencies(r.Context(), tx, workflowRequestIsAdmin(r), userID, graph); err != nil {
				return err
			}
			now := time.Now().UTC()
			var currentVersion int
			if err := tx.Table("workflow_publications").Where("workflow_id = ?", workflowID).Select("COALESCE(MAX(version), 0)").Scan(&currentVersion).Error; err != nil {
				return err
			}
			version := currentVersion + 1
			publicationGraph, err := marshalWorkflowGraphForStorage(graph)
			if err != nil {
				return err
			}
			if err := tx.Exec("INSERT INTO public.workflow_publications (id, workflow_id, version, graph, created_by, created_at) VALUES (?, ?, ?, ?::jsonb, ?, ?)", uuid.NewString(), workflowID, version, string(publicationGraph), userID, now).Error; err != nil {
				return err
			}
			published.Status = workflowStatusPublished
			published.CurrentVersion = version
			published.UpdatedAt = now
			return tx.Exec("UPDATE public.workflows SET status = ?, updated_at = ? WHERE id = ? AND owner_user_id = ?", published.Status, now, workflowID, published.OwnerUserID).Error
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
			return
		}
		if errors.Is(err, errWorkflowOrganizationAdminRequired) {
			writeLifecycleCause(r, w, http.StatusForbidden, err)
			return
		}
		if err != nil {
			var validationErr *workflowValidationError
			if errors.As(err, &validationErr) || strings.Contains(err.Error(), "invalid or unavailable") {
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
				return
			}
			writeLifecycleInternalError(r, w, err)
			return
		}
		response, err := workflowRowResponse(published)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

func CreateWorkflowHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		req, err := parseWorkflowWriteRequest(r, workflowRequestIsAdmin(r), true)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		graph, err := marshalWorkflowGraphForStorage(req.Graph)
		if err != nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, err.Error())
			return
		}
		now := time.Now().UTC()
		row := workflowRow{
			ID: uuid.NewString(), Name: req.Name, Description: req.Description, ScopeType: req.ScopeType,
			BusinessLineID: req.BusinessLineID,
			Scene:          req.Scene, Status: workflowStatusDraft, OwnerUserID: userID, Graph: graph,
			CreatedAt: now, UpdatedAt: now,
		}
		var result *gorm.DB
		if row.BusinessLineID == "" {
			result = svcCtx.DefaultDB.WithContext(r.Context()).Exec(
				"INSERT INTO public.workflows (id, name, description, scope_type, scene, status, owner_user_id, graph, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?)",
				row.ID, row.Name, row.Description, row.ScopeType, row.Scene, row.Status, row.OwnerUserID, string(row.Graph), row.CreatedAt, row.UpdatedAt,
			)
		} else {
			result = svcCtx.DefaultDB.WithContext(r.Context()).Exec(
				"INSERT INTO public.workflows (id, name, description, scope_type, scope_business_id, scene, status, owner_user_id, graph, created_at, updated_at) VALUES (?, ?, ?, ?, NULLIF(?, '')::uuid, ?, ?, ?, ?::jsonb, ?, ?)",
				row.ID, row.Name, row.Description, row.ScopeType, row.BusinessLineID, row.Scene, row.Status, row.OwnerUserID, string(row.Graph), row.CreatedAt, row.UpdatedAt,
			)
		}
		if result.Error != nil {
			writeLifecycleInternalError(r, w, result.Error)
			return
		}
		response, _ := workflowRowResponse(row)
		response.IsOwned = true
		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

func ListWorkflowBusinessLinesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWorkflowUserID(r) == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		ids := workflowAuthorizedBusinessIDs(r)
		options := make([]workflowBusinessLineOption, 0)
		if len(ids) == 0 && !workflowRequestIsGlobalAdmin(r) {
			writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"list": options})
			return
		}
		query := `
SELECT b.id, b.name, b.parent_id
FROM public.business b
LEFT JOIN public.business parent ON parent.id = b.parent_id
WHERE b.status = 'ACTIVE' AND b.deleted_at IS NULL
  AND (b.parent_id IS NULL OR (parent.parent_id IS NULL AND parent.status = 'ACTIVE' AND parent.deleted_at IS NULL))`
		args := make([]any, 0, 3)
		if len(ids) > 0 {
			query += ` AND b.id IN ?`
			args = append(args, ids)
		}
		query += " ORDER BY b.name ASC"
		var rows []workflowBusinessLineRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(query, args...).Scan(&rows).Error; err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		parentIndexes := make(map[string]int)
		for _, row := range rows {
			if row.ParentID.Valid {
				continue
			}
			parentIndexes[row.ID] = len(options)
			options = append(options, workflowBusinessLineOption{ID: row.ID, Name: row.Name})
		}
		for _, row := range rows {
			if !row.ParentID.Valid {
				continue
			}
			child := workflowBusinessLineOption{ID: row.ID, Name: row.Name}
			if parentIndex, ok := parentIndexes[row.ParentID.String]; ok {
				options[parentIndex].Children = append(options[parentIndex].Children, child)
				continue
			}
			options = append(options, child)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"list": options})
	}
}

func ListWorkflowsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		options, err := parseWorkflowListOptions(r)
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, err.Error())
			return
		}
		rows, total, page, err := queryWorkflowList(svcCtx.DefaultDB.WithContext(r.Context()), r, userID, options)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		for index := range rows {
			rows[index].IsOwned = rows[index].OwnerUserID == userID
		}
		if err := hydrateWorkflowPublicationMetadata(svcCtx.DefaultDB.WithContext(r.Context()), rows); err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		list := make([]workflowResponse, 0, len(rows))
		for _, row := range rows {
			item, err := workflowRowResponse(row)
			if err != nil {
				writeLifecycleInternalError(r, w, err)
				return
			}
			list = append(list, item)
		}
		response := workflowListResponse{List: list}
		if options.Paged {
			response.Total = &total
			response.Page = page
			response.PageSize = options.PageSize
		}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

type workflowFavoriteResponse struct {
	WorkflowID    string `json:"workflowId"`
	IsFavorited   bool   `json:"isFavorited"`
	FavoriteCount int64  `json:"favoriteCount"`
}

func SetWorkflowFavoriteHandler(svcCtx *svc.ServiceContext, favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		workflowID := strings.TrimSpace(pathvar.Vars(r)["workflowId"])
		var exists int64
		visibilitySQL, visibilityArgs := workflowVisibilitySQL(r, userID)
		queryArgs := append([]any{workflowID}, visibilityArgs...)
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw("SELECT COUNT(*) FROM public.workflows w WHERE w.id = ? AND w.deleted_at IS NULL AND "+visibilitySQL, queryArgs...).Scan(&exists).Error; err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		if exists == 0 {
			writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
			return
		}
		var count int64
		err := svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			var result *gorm.DB
			if favorite {
				result = tx.Exec("INSERT INTO public.workflow_favorites (workflow_id, user_id) VALUES (?, ?) ON CONFLICT (user_id, workflow_id) DO NOTHING", workflowID, userID)
			} else {
				result = tx.Exec("DELETE FROM public.workflow_favorites WHERE user_id = ? AND workflow_id = ?", userID, workflowID)
			}
			if result.Error != nil {
				return result.Error
			}
			return tx.Table("workflow_favorites").Where("workflow_id = ?", workflowID).Count(&count).Error
		})
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, workflowFavoriteResponse{WorkflowID: workflowID, IsFavorited: favorite, FavoriteCount: count})
	}
}

func GetWorkflowHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var row workflowRow
		visibilitySQL, visibilityArgs := workflowVisibilitySQL(r, userID)
		queryArgs := append([]any{pathvar.Vars(r)["id"]}, visibilityArgs...)
		err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(fmt.Sprintf(`
SELECT w.*, u.username AS owner_name, u.avatar_url AS owner_avatar_url, `+workflowUsageCountSQL+` AS usage_count FROM public.workflows w
LEFT JOIN public.users u ON u.id = w.owner_user_id AND u.deleted_at IS NULL
WHERE w.id = ? AND w.deleted_at IS NULL AND %s`, visibilitySQL), queryArgs...).Scan(&row).Error
		if err == nil && strings.TrimSpace(row.ID) == "" {
			err = gorm.ErrRecordNotFound
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
			return
		}
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		metadataRows := []workflowRow{row}
		if err := hydrateWorkflowPublicationMetadata(svcCtx.DefaultDB.WithContext(r.Context()), metadataRows); err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		row = metadataRows[0]
		row.IsOwned = row.OwnerUserID == userID
		response, err := workflowRowResponse(row)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

func DeleteWorkflowHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		workflowID := strings.TrimSpace(pathvar.Vars(r)["id"])
		if workflowID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "workflow id is required")
			return
		}
		now := time.Now().UTC()
		err := svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			var result *gorm.DB
			if workflowRequestIsGlobalAdmin(r) {
				result = tx.Exec("UPDATE public.workflows SET deleted_at = ?, updated_at = ? WHERE id = ?", now, now, workflowID)
			} else {
				result = tx.Exec("UPDATE public.workflows SET deleted_at = ?, updated_at = ? WHERE id = ? AND owner_user_id = ? AND scope_type = 'PERSONAL'", now, now, workflowID, userID)
			}
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			if err := tx.Exec("DELETE FROM public.workflow_node_bindings WHERE workflow_id = ?", workflowID).Error; err != nil {
				return err
			}
			return tx.Exec("DELETE FROM public.workflow_favorites WHERE workflow_id = ?", workflowID).Error
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
			return
		}
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"id": workflowID})
	}
}

const workflowUpdateSQL = "UPDATE public.workflows SET name = ?, description = ?, scope_type = ?, scene = ?, graph = ?::jsonb, updated_at = ?, status = CASE WHEN graph IS DISTINCT FROM ?::jsonb THEN 'DRAFT' ELSE status END, scope_business_id = NULL WHERE id = ? AND owner_user_id = ? AND deleted_at IS NULL"

func PutWorkflowHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentWorkflowUserID(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		req, err := parseWorkflowWriteRequest(r, workflowRequestIsGlobalAdmin(r), false)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		graph, err := marshalWorkflowGraphForStorage(req.Graph)
		if err != nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, err.Error())
			return
		}
		now := time.Now().UTC()
		workflowID := strings.TrimSpace(pathvar.Vars(r)["id"])
		ownerUserID := userID
		var ownerName sql.NullString
		if workflowRequestIsGlobalAdmin(r) {
			visibilitySQL, visibilityArgs := workflowVisibilitySQL(r, userID)
			var existing workflowRow
			queryArgs := append([]any{workflowID}, visibilityArgs...)
			err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(fmt.Sprintf(`SELECT w.owner_user_id, u.username AS owner_name FROM public.workflows w LEFT JOIN public.users u ON u.id = w.owner_user_id AND u.deleted_at IS NULL WHERE w.id = ? AND w.deleted_at IS NULL AND %s`, visibilitySQL), queryArgs...).Scan(&existing).Error
			if err != nil {
				writeLifecycleInternalError(r, w, err)
				return
			}
			if existing.OwnerUserID == "" {
				writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
				return
			}
			ownerUserID, ownerName = existing.OwnerUserID, existing.OwnerName
		}
		ownerScopeFilter := ""
		if !workflowRequestIsGlobalAdmin(r) {
			ownerScopeFilter = " AND scope_type = 'PERSONAL'"
		}
		updateFilter := ownerScopeFilter
		if req.Graph.SchemaVersion != 2 {
			// Check the stored graph in the UPDATE itself, not in a racy pre-read.
			updateFilter += " AND COALESCE(graph->>'schemaVersion', '1') <> '2'"
		}
		var row workflowRow
		// Compare against the previous graph atomically; metadata edits do not need a release.
		// Published snapshots and node bindings are only changed by the publish endpoint.
		result := svcCtx.DefaultDB.WithContext(r.Context()).Raw(
			workflowUpdateSQL+updateFilter+" RETURNING *",
			req.Name, req.Description, req.ScopeType, req.Scene, string(graph), now, string(graph), workflowID, ownerUserID,
		).Scan(&row)
		if result.Error != nil {
			writeLifecycleInternalError(r, w, result.Error)
			return
		}
		if result.RowsAffected == 0 {
			if req.Graph.SchemaVersion != 2 {
				var existing struct {
					SchemaVersion string `gorm:"column:schema_version"`
				}
				lookup := svcCtx.DefaultDB.WithContext(r.Context()).Raw("SELECT graph->>'schemaVersion' AS schema_version FROM public.workflows WHERE id = ? AND owner_user_id = ? AND deleted_at IS NULL"+ownerScopeFilter, workflowID, ownerUserID).Scan(&existing)
				if lookup.Error != nil {
					writeLifecycleInternalError(r, w, lookup.Error)
					return
				}
				if existing.SchemaVersion == "2" {
					writeLifecycleError(r, w, http.StatusBadRequest, "workflow schemaVersion cannot be downgraded from 2")
					return
				}
			}
			writeLifecycleError(r, w, http.StatusNotFound, "workflow not found")
			return
		}
		row.OwnerName = ownerName
		row.IsOwned = ownerUserID == userID
		response, _ := workflowRowResponse(row)
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}
