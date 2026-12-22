package handler

import "fmt"

// Workflow publish validation contract. Source:
// docs/specs/FEAT-3584-workflow-publish-integrity.spec.md
type workflowValidationCode string

const (
	workflowValidationInvalidGraph     workflowValidationCode = "INVALID_GRAPH"
	workflowValidationIncompleteNode   workflowValidationCode = "INCOMPLETE_NODE"
	workflowValidationUnavailableAgent workflowValidationCode = "UNAVAILABLE_AGENT"
	workflowValidationUnavailableSkill workflowValidationCode = "UNAVAILABLE_SKILL"
	workflowValidationInvalidBinding   workflowValidationCode = "INVALID_BINDING"
	workflowValidationDefaultConflict  workflowValidationCode = "DEFAULT_BINDING_CONFLICT"
)

type workflowValidationError struct {
	Code    workflowValidationCode
	NodeID  string
	Field   string
	Message string
}

func (e *workflowValidationError) Error() string {
	if e == nil {
		return ""
	}
	if e.NodeID != "" && e.Field != "" {
		return fmt.Sprintf("%s: node %q field %q", e.Message, e.NodeID, e.Field)
	}
	if e.NodeID != "" {
		return fmt.Sprintf("%s: node %q", e.Message, e.NodeID)
	}
	return e.Message
}

func newWorkflowValidationError(code workflowValidationCode, nodeID, field, message string) error {
	return &workflowValidationError{Code: code, NodeID: nodeID, Field: field, Message: message}
}
