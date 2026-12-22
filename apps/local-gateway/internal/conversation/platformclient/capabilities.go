package platformclient

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
)

func (c *Client) RefreshCapabilities(ctx context.Context, target string) ([]protocol.ProviderCapability, error) {
	return c.refreshCapabilities(ctx, uuid.NewString(), target)
}
func (c *Client) refreshCapabilities(ctx context.Context, requestID, target string) ([]protocol.ProviderCapability, error) {
	if target != "" && target != "codex" && target != "cursor" && target != "claude" {
		return nil, errors.New("invalid provider")
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	c.activeMu.Lock()
	online := c.activeConn != nil
	c.activeMu.Unlock()
	if !online {
		return nil, errors.New("platform offline")
	}
	if c.config.ProbeCapabilities == nil {
		return nil, errors.New("capability probe unavailable")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	providers := c.config.ProbeCapabilities(probeCtx, target)
	if err := probeCtx.Err(); err != nil {
		return nil, err
	}
	c.activeMu.Lock()
	defer c.activeMu.Unlock()
	if c.activeConn == nil {
		return nil, errors.New("platform offline")
	}
	if target != "" {
		if len(providers) != 1 || providers[0].Provider != target {
			return nil, errors.New("invalid scoped capability result")
		}
		merged := append([]protocol.ProviderCapability(nil), c.config.Capabilities...)
		found := false
		for i := range merged {
			if merged[i].Provider == target {
				merged[i] = providers[0]
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, providers[0])
		}
		providers = merged
	}
	report := protocol.CapabilityReportPayload{Revision: time.Now().UnixNano(), ProbedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Providers: providers}
	if err := c.write(c.activeConn, c.gatewayEnvelope(protocol.TypeCapabilityReport, requestID, "", "", report)); err != nil {
		return nil, err
	}
	c.config.Capabilities = providers
	return providers, nil
}
