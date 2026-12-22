package protocol

import (
	"errors"
	"strings"
)

// WorkflowMCPConfig is constructed exclusively from the Gateway BackendURL and
// an authenticated run-scoped token response, never from browser or model input.
// It follows the configured backend transport (HTTP or HTTPS); Nexus retains
// its independent HTTPS policy. Shared URL and header safety checks still apply.
type WorkflowMCPConfig NexusMCPConfig

func (c *WorkflowMCPConfig) Validate() error {
	if err := (*NexusMCPConfig)(c).validate(true); err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), "Nexus", "Workflow 登记工具"))
	}
	return nil
}
