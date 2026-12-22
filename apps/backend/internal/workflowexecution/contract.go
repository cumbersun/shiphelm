// Package workflowexecution implements the manual, serial FORM runtime. Workflow
// editing and publishing remain owned by the existing configuration service.
package workflowexecution

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/workflowoutput"
	"strings"
)

type Error struct {
	Conflicts []Conflict
	Status    int
	Code      string
	Message   string
}

func (e *Error) Error() string { return e.Message }
func fail(status int, code, message string) error {
	return &Error{Status: status, Code: code, Message: message}
}

type Field struct {
	Key           string `json:"key"`
	AIReview      *bool  `json:"aiReview,omitempty"`
	AISuggestions *bool  `json:"aiSuggestions,omitempty"`
}
type Schema struct {
	Profile        string  `json:"profile,omitempty"`
	ProfileVersion int     `json:"profileVersion,omitempty"`
	AISuggestions  bool    `json:"aiSuggestions,omitempty"`
	Mode           string  `json:"mode"`
	TargetType     string  `json:"targetType"`
	SubmitMode     string  `json:"submitMode"`
	Title          string  `json:"title"`
	Description    string  `json:"description"`
	Fields         []Field `json:"fields"`
}
type OutputDeclaration struct {
	Usage        string          `json:"usage,omitempty"`
	JSONSchema   json.RawMessage `json:"jsonSchema,omitempty"`
	Presentation string          `json:"presentation,omitempty"`
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Name         string          `json:"name"`
	Required     bool            `json:"required"`
	Instructions string          `json:"instructions,omitempty"`
	Delivery     string          `json:"delivery,omitempty"`
}
type Gate struct {
	ClassifyDocuments   *bool  `json:"classifyDocuments,omitempty"`
	AllowEmptyDocuments bool   `json:"allowEmptyDocuments,omitempty"`
	AffectDownstream    bool   `json:"affectDownstream,omitempty"`
	Mode                string `json:"mode"`
	Action              string `json:"action"`
	ActionLabel         string `json:"actionLabel"`
}
type SkillBinding struct {
	SkillID string `json:"skillId"`
}
type AgentConfig struct {
	SourceAgentID      string `json:"sourceAgentId,omitempty"`
	SourceAgentVersion string `json:"sourceAgentVersion,omitempty"`
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Instruction        string `json:"instruction"`
	Capabilities       struct {
		Skills []SkillBinding `json:"skills"`
	} `json:"capabilities"`
}
type Capabilities struct {
	Skills []SkillBinding `json:"skills"`
	Agents []AgentConfig  `json:"agents"`
}
type Node struct {
	Description         string              `json:"description,omitempty"`
	ConversationPolicy  *ConversationPolicy `json:"conversationPolicy,omitempty"`
	CheckInstruction    string              `json:"checkInstruction,omitempty"`
	Instruction         string              `json:"instruction"`
	AgentID             string              `json:"agentId,omitempty"`
	SkillIDs            []string            `json:"skillIds,omitempty"`
	Capabilities        *Capabilities       `json:"capabilities,omitempty"`
	ID                  string              `json:"id"`
	Name                string              `json:"name"`
	Type                string              `json:"type"`
	Outputs             []OutputDeclaration `json:"outputs"`
	OutputSchema        Schema              `json:"outputSchema"`
	StepGate            Gate                `json:"stepGate"`
	ConditionExpression string              `json:"conditionExpression"`
	Reviewer            string              `json:"reviewer"`
}
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []struct {
		Source    string `json:"source"`
		Target    string `json:"target"`
		Condition string `json:"condition"`
	} `json:"edges"`
}

// Graph order is defined by edges, never canvas position or array order. This
// first slice explicitly rejects non-FORM runtime behavior instead of skipping it.
func ParseGraph(raw json.RawMessage) ([]Node, error) {
	var g Graph
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, fail(422, "UNSUPPORTED_WORKFLOW", "Workflow 配置无法读取")
	}
	bad := func() ([]Node, error) {
		return nil, fail(422, "UNSUPPORTED_WORKFLOW", "仅支持串行表单、文档、JSON 和人工检查节点；请检查连线、产物配置与确认动作")
	}
	if len(g.Nodes) == 0 {
		return bad()
	}
	nodes := map[string]Node{}
	incoming := map[string]int{}
	next := map[string]string{}
	for _, n := range g.Nodes {
		if n.ID == "" {
			return bad()
		}
		if _, ok := nodes[n.ID]; ok {
			return bad()
		}
		nodes[n.ID] = n
		if n.Type == "start" || n.Type == "end" {
			continue
		}
		if (n.Type != "agent" && n.Type != "human-check" && n.Type != "competitive-research") || (n.Type == "agent" && len(n.Outputs) == 0) || (n.Type == "human-check" && len(n.Outputs) != 0) || n.ConditionExpression != "" {
			return bad()
		}
		if n.Type == "competitive-research" {
			if len(n.Outputs) != 2 || n.AgentID != "" || len(n.SkillIDs) != 0 || (n.StepGate.Action != "" && n.StepGate.Action != "CONFIRM_OUTPUTS") {
				return bad()
			}
			for _, output := range n.Outputs {
				if output.Type != "FILE" || (output.ID != "report" && output.ID != "evidence-images") {
					return bad()
				}
			}
		}
		if n.StepGate.Mode != "" && n.StepGate.Mode != "USER_CONFIRM" {
			return bad()
		}
		if n.Reviewer != "" && n.Reviewer != "CURRENT_OWNER" {
			return bad()
		}
		switch n.StepGate.Action {
		case "", "CONFIRM_OUTPUTS", "SAVE_BASIC_INFO", "COMPLETE_TASK":
		case "SUBMIT_REVIEW_MATERIALS":
			if !IsForm(n) || !isCollaboration(n.OutputSchema) {
				return bad()
			}
		default:
			return bad()
		}
		seenOutputs := map[string]bool{}
		for _, o := range n.Outputs {
			if o.ID == "" || len(o.ID) > 64 || seenOutputs[o.ID] || (o.Delivery != "" && o.Delivery != "INLINE" && o.Delivery != "MATERIALS") {
				return bad()
			}
			if o.Usage != "" && o.Usage != "REFERENCE" && o.Usage != "DELIVERABLE" {
				return bad()
			}
			seenOutputs[o.ID] = true
			if o.Type != "FORM" && o.Type != "TEXT" && o.Type != "MARKDOWN" && o.Type != "HTML" && o.Type != "FILE" && o.Type != "JSON" {
				return bad()
			}
			if o.Type == "JSON" {
				if o.Delivery == "MATERIALS" || (o.Presentation != "" && o.Presentation != "STRUCTURED") {
					return bad()
				}
				if _, err := workflowoutput.ParseSchema(o.JSONSchema); err != nil {
					return bad()
				}
			}
			if o.Type == "FORM" && (len(n.Outputs) != 1 || o.Delivery == "MATERIALS") {
				return bad()
			}
		}
		if IsForm(n) {
			if _, err := ResolveFields(n.OutputSchema); err != nil {
				return nil, err
			}
		} else if n.StepGate.Action == "SAVE_BASIC_INFO" {
			return bad()
		}
	}
	for _, e := range g.Edges {
		if _, ok := nodes[e.Source]; !ok {
			return bad()
		}
		if _, ok := nodes[e.Target]; !ok {
			return bad()
		}
		if e.Condition != "" || next[e.Source] != "" || incoming[e.Target] > 0 {
			return bad()
		}
		next[e.Source] = e.Target
		incoming[e.Target]++
	}
	root := ""
	for id := range nodes {
		if incoming[id] == 0 {
			if root != "" {
				return bad()
			}
			root = id
		}
	}
	if root == "" {
		return bad()
	}
	ordered := []Node{}
	visited := map[string]bool{}
	for id := root; id != ""; id = next[id] {
		if visited[id] {
			return bad()
		}
		visited[id] = true
		n := nodes[id]
		if n.Type == "start" {
			if id != root {
				return bad()
			}
		} else if n.Type == "end" {
			if next[id] != "" {
				return bad()
			}
		} else {
			ordered = append(ordered, n)
		}
	}
	if len(visited) != len(nodes) || len(ordered) == 0 {
		return bad()
	}
	for i, n := range ordered {
		if n.StepGate.Action == "COMPLETE_TASK" && i != len(ordered)-1 {
			return bad()
		}
	}
	return ordered, nil
}
func ResolveFields(s Schema) ([]fieldwriter.Writer, error) {
	if s.Mode == "SCENARIO_FIELDS" {
		return resolveScenarioFields(s)
	}
	if s.Mode != "ENTITY_FIELDS" || s.TargetType != "REQUIREMENT" || s.SubmitMode != "USER_CONFIRM" || len(s.Fields) == 0 {
		return nil, fail(422, "UNSUPPORTED_FORM", "本期支持需求对象的 ENTITY_FIELDS 人工表单")
	}
	result := []fieldwriter.Writer{}
	seen := map[string]bool{}
	for _, f := range s.Fields {
		w, ok := fieldwriter.WorkflowLookup("requirement", f.Key)
		if !ok || seen[f.Key] {
			return nil, fail(422, "UNSUPPORTED_FIELD", "不支持或重复的表单字段："+f.Key)
		}
		seen[f.Key] = true
		result = append(result, w)
	}
	return result, nil
}
func ValidateForm(fields []fieldwriter.Writer, values map[string]any) error {
	allowed := map[string]bool{}
	for _, f := range fields {
		allowed[f.FieldKey] = true
		v, ok := values[f.FieldKey]
		if !ok {
			return fail(422, "FORM_INVALID", "缺少字段："+f.Label)
		}
		if err := validateFieldValue(f, v); err != nil {
			return fail(422, "FORM_INVALID", fmt.Sprintf("请检查%s的格式或必填值", f.Label))
		}
		if f.FieldKey == "summary" && len([]rune(strings.TrimSpace(v.(string)))) > 100 {
			return fail(422, "FORM_INVALID", "摘要最多 100 字")
		}
	}
	for k := range values {
		if !allowed[k] {
			return fail(422, "FORM_INVALID", "包含未配置字段："+k)
		}
	}
	return nil
}

func IsForm(n Node) bool { return len(n.Outputs) == 1 && n.Outputs[0].Type == "FORM" }
