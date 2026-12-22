package logic

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

type IntegrationProvider string

const MulticaProvider IntegrationProvider = "multica"

type CredentialStatus string

const (
	MulticaCredentialValid          CredentialStatus = "valid"
	MulticaCredentialInvalid        CredentialStatus = "invalid"
	MulticaCredentialReauthRequired CredentialStatus = "reauth_required"
	MulticaCredentialRevoked        CredentialStatus = "revoked"
)

type BindingState string

const (
	MulticaBindingCreating BindingState = "creating"
	MulticaBindingBound    BindingState = "bound"
	MulticaBindingFailed   BindingState = "failed"
)

type IssueInitialStatus string

const (
	MulticaIssueBacklog IssueInitialStatus = "backlog"
	MulticaIssueTodo    IssueInitialStatus = "todo"
)

type MulticaAssigneeType string

const MulticaAssigneeAgent MulticaAssigneeType = "agent"

type MulticaOriginType string

const MulticaOriginCodrive MulticaOriginType = "codrive"

type MulticaResourceSnapshot struct {
	ID   string `json:"id"`
	Slug string `json:"slug,omitempty"`
	Name string `json:"name"`
}

type MulticaBindingMetadata struct {
	Version   int                      `json:"version"`
	Workspace MulticaResourceSnapshot  `json:"workspace"`
	Project   *MulticaResourceSnapshot `json:"project"`
	Agent     MulticaResourceSnapshot  `json:"agent"`
}

func (m MulticaBindingMetadata) Value() (driver.Value, error) {
	return json.Marshal(m)
}

func (m *MulticaBindingMetadata) Scan(value any) error {
	if m == nil {
		return errors.New("scan multica binding metadata into nil receiver")
	}
	var raw []byte
	switch typed := value.(type) {
	case nil:
		*m = MulticaBindingMetadata{}
		return nil
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		return fmt.Errorf("unsupported multica binding metadata type %T", value)
	}
	if len(raw) == 0 {
		*m = MulticaBindingMetadata{}
		return nil
	}
	return json.Unmarshal(raw, m)
}

type MulticaCreateIssueRequest struct {
	WorkspaceID      string
	WorkspaceSlug    string
	AgentID          string
	ProjectID        *string
	StartImmediately bool
}
