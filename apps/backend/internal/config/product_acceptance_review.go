package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/acceptanceschedule"
	"github.com/google/uuid"
)

// BusinessScopeConf distinguishes inherited first-level rules from exact second-level rules.
type BusinessScopeConf struct {
	Level1IDs []string `json:"Level1IDs,optional"`
	Level2IDs []string `json:"Level2IDs,optional"`
}

func (c BusinessScopeConf) snapshot(field string) (BusinessScopeConf, error) {
	normalize := func(values []string, level string) ([]string, error) {
		out := []string{}
		seen := map[string]bool{}
		for _, raw := range values {
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil || id == uuid.Nil {
				return nil, fmt.Errorf("ProductAcceptanceReview.%s.%s contains invalid business ID %q", field, level, raw)
			}
			canonical := id.String()
			if !seen[canonical] {
				seen[canonical] = true
				out = append(out, canonical)
			}
		}
		sort.Strings(out)
		return out, nil
	}
	first, err := normalize(c.Level1IDs, "Level1IDs")
	if err != nil {
		return BusinessScopeConf{}, err
	}
	second, err := normalize(c.Level2IDs, "Level2IDs")
	return BusinessScopeConf{Level1IDs: first, Level2IDs: second}, err
}

// ProductAcceptanceReviewConf is immutable once published through live config.
// User and business existence checks belong to batch creation, not Nacos polling.
type ProductAcceptanceReviewConf struct {
	TemplateKeys         []string          `json:"TemplateKeys,optional"`
	ExcludedBusinesses   BusinessScopeConf `json:"ExcludedBusinesses,optional"`
	SkipLeaderBusinesses BusinessScopeConf `json:"SkipLeaderBusinesses,optional"`
	// TestBenchEnabled opens the test bench to authenticated users. It defaults to false.
	TestBenchEnabled      bool     `json:"TestBenchEnabled,optional,omitempty"`
	SpaceIDs              []string `json:"SpaceIDs,optional"`
	InitialWeekStart      string   `json:"InitialWeekStart,optional"`
	PMOUserID             string   `json:"-"` // Deprecated: ignored; PMOs come from requirement participants.
	AlertRecipientUserKey string   `json:"AlertRecipientUserKey,optional"`
	Enabled               bool     `json:"Enabled,optional"`
	// Schedule is a single weekly five-field Cron; legacy HH:mm means Friday.
	Schedule string `json:"Schedule,optional"`
	// LeaderBusinesses maps user_key to level-1/level-2 IDs; level-2 takes precedence.
	LeaderBusinesses map[string][]string `json:"LeaderBusinesses,optional"`
}

func (c ProductAcceptanceReviewConf) Validate() error { _, err := c.Snapshot(); return err }

// AlertRecipientKey is independent of batch validity so configuration and
// scheduling exceptions can still be routed to the configured operator.
func (c ProductAcceptanceReviewConf) AlertRecipientKey() string {
	if key := strings.TrimSpace(c.AlertRecipientUserKey); key != "" {
		return key
	}
	return "Hankin-BE"
}

// Snapshot normalizes and deeply copies all mutable values for a single batch.
func (c ProductAcceptanceReviewConf) Snapshot() (ProductAcceptanceReviewConf, error) {
	out := ProductAcceptanceReviewConf{TestBenchEnabled: c.TestBenchEnabled, Enabled: c.Enabled, Schedule: c.Schedule, LeaderBusinesses: map[string][]string{}}
	out.TemplateKeys = []string{}
	seenTemplates := map[string]bool{}
	for _, raw := range c.TemplateKeys {
		key := strings.TrimSpace(raw)
		if key == "" {
			return out, fmt.Errorf("ProductAcceptanceReview.TemplateKeys contains empty template key")
		}
		if !seenTemplates[key] {
			out.TemplateKeys = append(out.TemplateKeys, key)
			seenTemplates[key] = true
		}
	}
	sort.Strings(out.TemplateKeys)
	var err error
	out.ExcludedBusinesses, err = c.ExcludedBusinesses.snapshot("ExcludedBusinesses")
	if err != nil {
		return out, err
	}
	out.SkipLeaderBusinesses, err = c.SkipLeaderBusinesses.snapshot("SkipLeaderBusinesses")
	if err != nil {
		return out, err
	}
	out.AlertRecipientUserKey = c.AlertRecipientKey()
	out.SpaceIDs = []string{}
	spaces := map[string]bool{}
	for _, raw := range c.SpaceIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || id == uuid.Nil {
			return out, fmt.Errorf("ProductAcceptanceReview.SpaceIDs contains invalid space ID %q", raw)
		}
		canonical := id.String()
		if !spaces[canonical] {
			spaces[canonical] = true
			out.SpaceIDs = append(out.SpaceIDs, canonical)
		}
	}
	sort.Strings(out.SpaceIDs)

	if c.InitialWeekStart != "" {
		date, err := time.Parse("2006-01-02", c.InitialWeekStart)
		if err != nil || date.Format("2006-01-02") != c.InitialWeekStart || date.Weekday() != time.Monday {
			return out, fmt.Errorf("ProductAcceptanceReview.InitialWeekStart must be a Monday in YYYY-MM-DD format")
		}
		out.InitialWeekStart = c.InitialWeekStart
	}
	if out.Schedule == "" {
		out.Schedule = "17:00"
	}
	if _, err := acceptanceschedule.Parse(out.Schedule); err != nil {
		return out, fmt.Errorf("ProductAcceptanceReview.Schedule: %w", err)
	}
	owners := map[string]string{}
	for key, ids := range c.LeaderBusinesses {
		normalized := strings.TrimSpace(key)
		if normalized == "" {
			return out, fmt.Errorf("ProductAcceptanceReview.LeaderBusinesses contains empty user_key")
		}
		if _, ok := out.LeaderBusinesses[normalized]; ok {
			return out, fmt.Errorf("ProductAcceptanceReview.LeaderBusinesses duplicate normalized user_key %q", normalized)
		}
		out.LeaderBusinesses[normalized] = []string{}
		unique := map[string]bool{}
		for _, id := range ids {
			parsed, err := uuid.Parse(strings.TrimSpace(id))
			if err != nil || parsed == uuid.Nil {
				return out, fmt.Errorf("ProductAcceptanceReview.LeaderBusinesses invalid business ID %q", id)
			}
			canonical := parsed.String()
			if prior, ok := owners[canonical]; ok && prior != normalized {
				return out, fmt.Errorf("ProductAcceptanceReview.LeaderBusinesses business %s assigned to multiple leaders", canonical)
			}
			owners[canonical] = normalized
			if !unique[canonical] {
				out.LeaderBusinesses[normalized] = append(out.LeaderBusinesses[normalized], canonical)
				unique[canonical] = true
			}
		}
		sort.Strings(out.LeaderBusinesses[normalized])
	}
	return out, nil
}

// Fingerprint identifies the complete normalized configuration, not just timing.
func (c ProductAcceptanceReviewConf) Fingerprint() (string, error) {
	snapshot, err := c.Snapshot()
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// Environment identifies batch scope only; it does not control console access.
func (c *Config) AcceptanceTestBenchEnvironment() string {
	if c == nil {
		return ""
	}
	return NormalizeUploadEnvSegment(c.Mode)
}
