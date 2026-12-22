package workflowexecution

import (
	"bytes"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Suggestion struct {
	Value  any    `json:"value"`
	Reason string `json:"reason,omitempty"`
}

func AIEnabled(schema Schema) map[string]bool {
	enabled := map[string]bool{}
	for _, f := range schema.Fields {
		on := schema.AISuggestions
		if f.AISuggestions != nil {
			on = *f.AISuggestions
		}
		enabled[f.Key] = on && (f.AIReview == nil || *f.AIReview)
	}
	return enabled
}

var resultFence = regexp.MustCompile("(?m)^```workflow-result[ \\t]*\\r?\\n([\\s\\S]*?)^```[ \\t]*\\r?$")

// Interpret only the declared result block; ordinary replies are not errors.
func ParseFORMResult(text, instance, step string, revision int64, output string, snapshot Snapshot) (map[string]Suggestion, string) {
	suggestions, status, _ := parseFORMResult(text, instance, step, revision, output, snapshot)
	return suggestions, status
}

func parseFORMResult(text, instance, step string, revision int64, output string, snapshot Snapshot) (map[string]Suggestion, string, string) {
	matches := resultFence.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		if strings.Contains(text, "```workflow-result") {
			return nil, "FAILED", ""
		}
		return nil, "NO_OUTPUT", ""
	}
	if len(matches) != 1 || strings.Count(text, "```workflow-result") != 1 || len(matches[0][1]) > 256*1024 {
		return nil, "FAILED", ""
	}
	var envelope struct {
		SchemaVersion int    `json:"schemaVersion"`
		InstanceID    string `json:"instanceId"`
		StepID        string `json:"stepId"`
		InputRevision int64  `json:"inputRevision"`
		Outputs       []struct {
			OutputID    string                `json:"outputId"`
			Type        string                `json:"type"`
			Suggestions map[string]Suggestion `json:"suggestions"`
		} `json:"outputs"`
	}
	decoder := json.NewDecoder(bytes.NewBufferString(matches[0][1]))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || decoder.Decode(new(any)) != io.EOF || envelope.SchemaVersion != 1 || envelope.InstanceID != instance || envelope.StepID != step || envelope.InputRevision != revision || len(envelope.Outputs) != 1 {
		return nil, "FAILED", ""
	}
	item := envelope.Outputs[0]
	if item.OutputID != output || item.Type != "FORM" || item.Suggestions == nil {
		return nil, "FAILED", ""
	}
	fields := map[string]fieldwriter.Writer{}
	for _, f := range snapshot.ResolvedFormSchema {
		fields[f.FieldKey] = f
	}
	for key, s := range item.Suggestions {
		f, ok := fields[key]
		if !ok || !snapshot.AIEnabled[key] || utf8.RuneCountInString(s.Reason) > 2000 {
			return nil, "FAILED", ""
		}
		// Uncertain required values are not proposals to clear saved fields.
		// Final save/confirmation still uses the strict field validator.
		if f.EntityType == "requirement" && f.Required && emptyRequiredSuggestion(f, s.Value) {
			delete(item.Suggestions, key)
			continue
		}
		if validateFieldValue(f, s.Value) != nil {
			return nil, "FAILED", "AI 建议中的“" + f.Label + "”不符合字段类型或可选值要求；请继续对话后重试"
		}
	}
	return item.Suggestions, "SUCCEEDED", ""
}

func emptyRequiredSuggestion(f fieldwriter.Writer, value any) bool {
	if value == nil {
		return true
	}
	if f.FormType == "MULTI_SELECT" {
		values, ok := value.([]any)
		return ok && len(values) == 0
	}
	switch f.FormType {
	case "TEXT", "TEXTAREA", "SINGLE_SELECT", "DATE":
		v, ok := value.(string)
		return ok && strings.TrimSpace(v) == ""
	}
	return false
}

// AIInput shares initialization and versions with the manual form transaction.
func (r *Runtime) AIInput(instanceID, stepID string, revision, version int64) (Node, Snapshot, Values, error) {
	i, s, n, err := r.load(instanceID, stepID, true)
	if err != nil {
		return n, Snapshot{}, nil, err
	}
	if r.CheckWritable != nil {
		if err = r.CheckWritable(); err != nil {
			return n, Snapshot{}, nil, err
		}
	}
	if err = writable(i, s, revision); err != nil {
		return n, Snapshot{}, nil, err
	}
	if s.StateVersion != version {
		return n, Snapshot{}, nil, fail(409, "STATE_VERSION_CONFLICT", "步骤状态已变化，请刷新")
	}
	if _, err = r.Init(instanceID, stepID, revision); err != nil {
		return n, Snapshot{}, nil, err
	}
	_, s, _, err = r.load(instanceID, stepID, true)
	if err != nil {
		return n, Snapshot{}, nil, err
	}
	if IsForm(n) {
		out, err := r.readFormOutput(n.OutputSchema, stepID)
		if err != nil {
			return n, s.InputSnapshot, nil, err
		}
		current, e := r.readFormValues(n.OutputSchema)
		if e != nil {
			return n, s.InputSnapshot, nil, e
		}
		if e = validateSavedForm(out, current); e != nil {
			return n, s.InputSnapshot, nil, e
		}
	}
	values, err := r.ReadValues()
	if err == nil && isCollaboration(n.OutputSchema) {
		collaboration, e := r.readFormValues(n.OutputSchema)
		if e != nil {
			return n, s.InputSnapshot, nil, e
		}
		for key, value := range collaboration {
			values[key] = value
		}
	}
	if err == nil && r.ReadAIContext != nil {
		extra, e := r.ReadAIContext()
		if e != nil {
			return n, s.InputSnapshot, nil, e
		}
		for k, v := range extra {
			values[k] = v
		}
	}
	return n, r.formSnapshot(n.OutputSchema, s.InputSnapshot), values, err
}
