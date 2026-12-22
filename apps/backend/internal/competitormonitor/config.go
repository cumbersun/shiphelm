package competitormonitor

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

func (c Config) Validate() error {
	if !c.Enabled {
		return nil
	}
	if strings.TrimSpace(c.ServiceToken) == "" {
		return fmt.Errorf("CompetitorMonitor.ServiceToken is required")
	}
	if c.Lark != nil && (strings.TrimSpace(c.Lark.AppID) == "" || strings.TrimSpace(c.Lark.AppSecret) == "") {
		return fmt.Errorf("CompetitorMonitor.Lark requires both AppID and AppSecret")
	}
	if c.FrontendURL != "" && !validFrontendURL(c.FrontendURL) {
		return fmt.Errorf("CompetitorMonitor.FrontendURL must be HTTPS or loopback HTTP")
	}
	if err := validateAllowedHosts(c.AllowedHosts); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, m := range c.configuredMonitors() {
		if seen[m.ID] {
			return fmt.Errorf("CompetitorMonitor has duplicate monitor IDs")
		}
		seen[m.ID] = true
		if _, e := uuid.Parse(m.ID); e != nil {
			return fmt.Errorf("CompetitorMonitor monitor ID must be UUID")
		}
		if _, e := uuid.Parse(m.SpaceID); e != nil {
			return fmt.Errorf("CompetitorMonitor space ID must be UUID")
		}
		if (m.CompetitorID == "" && m.ID != c.MonitorID) || len(c.monitorAllowedHosts(m)) == 0 {
			return fmt.Errorf("CompetitorMonitor monitor identity and hosts are required")
		}
		if err := validateAllowedHosts(m.AllowedHosts); err != nil {
			return err
		}
		if len(m.BusinessRoutes) > 0 {
			if err := validateBusinessRoutes(m.BusinessRoutes); err != nil {
				return err
			}
		}
		if err := validateFallbackRoutes(m.FallbackRoutes); err != nil {
			return err
		}
		if m.ConfidenceFilter != "" && m.ConfidenceFilter != "high_and_medium" && m.ConfidenceFilter != "high_only" {
			return fmt.Errorf("invalid CompetitorMonitor confidence filter")
		}
		if m.StrategyFilter != "" && m.StrategyFilter != "direct_facts" && m.StrategyFilter != "direct_facts_and_explicit_strategy" && m.StrategyFilter != "include_hypotheses" {
			return fmt.Errorf("invalid CompetitorMonitor strategy filter")
		}
	}
	return nil
}

// A shared monitor accepts reports for any competitor in its authorized space.
func (c Config) configuredMonitors() []Monitor {
	if c.MonitorID == "" && c.SpaceID == "" && c.MappingVersion == "" {
		return c.Monitors
	}
	return append([]Monitor{{
		ID: c.MonitorID, SpaceID: c.SpaceID, MappingVersion: c.MappingVersion, Enabled: c.Enabled,
	}}, c.Monitors...)
}

func (m Monitor) acceptsCompetitor(competitorID string) bool {
	return m.CompetitorID == "" || m.CompetitorID == competitorID
}

// Legacy monitor allowlists remain authoritative for their monitor.
func (c Config) monitorAllowedHosts(m Monitor) []string {
	if len(m.AllowedHosts) > 0 {
		return m.AllowedHosts
	}
	return c.AllowedHosts
}

func validateAllowedHosts(hosts []string) error {
	for _, host := range hosts {
		u, err := url.Parse("https://" + host)
		if err != nil || host == "" || u.Hostname() != host || strings.ContainsAny(host, "*/@?#") {
			return fmt.Errorf("CompetitorMonitor hosts must be exact hostnames")
		}
	}
	return nil
}
