package workflowoutput

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// ResolveScenario selects an immutable catalog version. Missing historical
// versions resolve to legacyVersion, never the moving latestVersion.
func ResolveScenario(name string, version int) (json.RawMessage, []string, error) {
	var profiles map[string]struct {
		LegacyVersion int `json:"legacyVersion"`
		Versions      map[string]struct {
			Schema            json.RawMessage `json:"schema"`
			RequiredFieldKeys []string        `json:"requiredFieldKeys"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(ScenarioProfiles, &profiles); err != nil {
		return nil, nil, err
	}
	profile, ok := profiles[name]
	if !ok {
		return nil, nil, fmt.Errorf("unknown scenario field profile")
	}
	if version == 0 {
		version = profile.LegacyVersion
	}
	definition, ok := profile.Versions[strconv.Itoa(version)]
	if version < 1 || !ok {
		return nil, nil, fmt.Errorf("unknown scenario field profile version %d", version)
	}
	return definition.Schema, definition.RequiredFieldKeys, nil
}
