package competitormonitor

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"

	"github.com/xeipuuv/gojsonschema"
)

var (
	ErrInvalid        = errors.New("invalid competitor monitor report")
	ErrForbidden      = errors.New("competitor monitor forbidden")
	ErrConflict       = errors.New("competitor monitor run conflicts with saved content")
	ErrUnavailable    = errors.New("competitor monitor unavailable")
	errMappingVersion = fmt.Errorf("%w: mapping version", ErrInvalid)
)

//go:embed report.schema.json
var schemaBytes []byte
var schemaOnce sync.Once
var compiled *gojsonschema.Schema
var schemaError error
var taxonomy = func() map[string]bool {
	// Read the same vocabulary used to validate requests, including for
	// fallback routes that arrive through configuration rather than the API.
	var schema struct {
		Defs struct {
			TaxonomyKey struct {
				Enum []string `json:"enum"`
			} `json:"taxonomyKey"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return nil // Fail closed. Decode reports an unavailable embedded Schema.
	}
	keys := make(map[string]bool)
	for _, key := range schema.Defs.TaxonomyKey.Enum {
		keys[key] = true
	}
	return keys
}()

func Decode(raw []byte, m Monitor) (Report, error) {
	r, err := decodeAuthorizedReport(raw, m)
	if err == nil && m.MappingVersion != "" && r.MappingVersion != m.MappingVersion {
		err = errMappingVersion
	}
	return r, err
}

// Accept can acknowledge an immutable older snapshot after checking current
// authorization. New runs and standalone contract validation use the current mapping.
func decodeAuthorizedReport(raw []byte, m Monitor) (Report, error) {
	var r Report
	if len(raw) > MaxBody {
		return r, fmt.Errorf("%w: body too large", ErrInvalid)
	}
	schemaOnce.Do(func() {
		var source map[string]any
		schemaError = json.Unmarshal(schemaBytes, &source)
		if schemaError != nil {
			return
		}
		// The v1 wire vocabulary is Draft-7-compatible; $defs references are
		// ordinary JSON Pointers. Do not fetch the remote meta-schema at runtime.
		delete(source, "$schema")
		loader := gojsonschema.NewSchemaLoader()
		loader.AutoDetect = false
		loader.Draft = gojsonschema.Draft7
		compiled, schemaError = loader.Compile(gojsonschema.NewGoLoader(source))
	})
	if schemaError != nil {
		return r, fmt.Errorf("%w: schema unavailable", ErrUnavailable)
	}
	result, e := compiled.Validate(gojsonschema.NewBytesLoader(raw))
	if e != nil || !result.Valid() {
		return r, fmt.Errorf("%w: schema validation failed", ErrInvalid)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if e = d.Decode(&r); e != nil {
		return r, ErrInvalid
	}
	var tail any
	if d.Decode(&tail) != io.EOF {
		return r, ErrInvalid
	}
	if r.MonitorID != m.ID || !m.acceptsCompetitor(r.CompetitorID) {
		return r, ErrForbidden
	}
	if r.RouteSnapshot != nil {
		if r.RouteSnapshot.SpaceID != "" && r.RouteSnapshot.SpaceID != m.SpaceID {
			return r, ErrForbidden
		}
		if err := validateBusinessRoutes(reportMonitor(m, r).BusinessRoutes); err != nil {
			return r, fmt.Errorf("%w: routing snapshot", ErrInvalid)
		}
	}
	seen := map[string]bool{}
	for _, item := range r.Items {
		if seen[item.ID] {
			return r, fmt.Errorf("%w: duplicate item", ErrInvalid)
		}
		seen[item.ID] = true
		if item.Taxonomy != nil && !taxonomy[*item.Taxonomy] {
			return r, fmt.Errorf("%w: taxonomy", ErrInvalid)
		}
		if !allowedURL(item.Source.URL, m.AllowedHosts) {
			return r, fmt.Errorf("%w: source URL", ErrInvalid)
		}
		for _, link := range item.Evidence {
			if !allowedURL(link.URL, m.AllowedHosts) {
				return r, fmt.Errorf("%w: evidence URL", ErrInvalid)
			}
		}
		// Original-mode unknowns are quoted from the human report. Missing
		// machine classifications are retained in the upstream finding.
		if r.MonitorTask == "release_monitor" && item.Original == nil {
			var f Feature
			_ = json.Unmarshal(item.Detail, &f)
			if (f.FunctionID == nil || f.Domain == "unknown" || len(f.Independence) == 0) && len(item.Unknowns) == 0 {
				return r, fmt.Errorf("%w: explain unknown fields", ErrInvalid)
			}
		}
	}
	if r.ReportURL != "" && !allowedURL(r.ReportURL, m.AllowedHosts) {
		return r, fmt.Errorf("%w: report URL", ErrInvalid)
	}
	return r, nil
}
func allowedURL(s string, hosts []string) bool {
	u, e := url.Parse(s)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	for k := range u.Query() {
		if strings.Contains(strings.ToLower(k), "token") || strings.HasPrefix(strings.ToLower(k), "x-amz-") {
			return false
		}
	}
	for _, host := range hosts {
		if strings.EqualFold(u.Hostname(), host) {
			return true
		}
	}
	return false
}
func Eligible(r Report, i Item, m Monitor) bool {
	if r.RunState != "reported" || i.Confidence == "low" {
		return false
	}
	if m.ConfidenceFilter == "high_only" && i.Confidence != "high" {
		return false
	}
	if r.MonitorTask == "release_monitor" {
		var f Feature
		if json.Unmarshal(i.Detail, &f) != nil {
			return false
		}
		if i.Comparison != "compared" || i.Change == "unknown" || f.Claim == "artifact" || f.Claim == "module" {
			return false
		}
		return m.ConfidenceFilter != "high_only" || f.Claim == "function" || f.Claim == "behavior"
	}
	var a Activity
	if json.Unmarshal(i.Detail, &a) != nil {
		return false
	}
	if m.StrategyFilter == "direct_facts" {
		return a.Claim == "direct_fact"
	}
	return m.StrategyFilter == "include_hypotheses" || a.Claim == "direct_fact" || a.Claim == "explicit_strategy"
}
