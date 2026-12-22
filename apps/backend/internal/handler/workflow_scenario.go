package handler

import (
	"encoding/json"
	"fmt"

	"gateai_aicp/apps/backend/internal/workflowoutput"
)

// Zero represents an omitted version in historical records. Explicit JSON zero,
// null, fractional or nonnumeric values are never accepted as legacy aliases.
type workflowScenarioProfileVersion int

func (version *workflowScenarioProfileVersion) UnmarshalJSON(raw []byte) error {
	var value int
	if err := json.Unmarshal(raw, &value); err != nil || value <= 0 {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "outputSchema.profileVersion", "scenario profileVersion must be a positive integer")
	}
	*version = workflowScenarioProfileVersion(value)
	return nil
}

type workflowScenarioVersion struct {
	Schema            workflowOutputSchemaDTO `json:"schema"`
	RequiredFieldKeys []string                `json:"requiredFieldKeys"`
}

func scenarioProfileVersion(name string, version workflowScenarioProfileVersion) (*workflowScenarioVersion, error) {
	raw, required, err := workflowoutput.ResolveScenario(name, int(version))
	if err != nil {
		return nil, err
	}
	result := &workflowScenarioVersion{RequiredFieldKeys: required}
	if err := json.Unmarshal(raw, &result.Schema); err != nil {
		return nil, err
	}
	return result, nil
}

// scenarioProfile preserves the historical v1 fixture/preset contract. New
// configuration chooses an explicit directory version instead of latest on read.
func scenarioProfile(name string) (*workflowOutputSchemaDTO, error) {
	version, err := scenarioProfileVersion(name, 0)
	if err != nil {
		return nil, err
	}
	return &version.Schema, nil
}

func hydrateScenarioForm(schema *workflowOutputSchemaDTO) error {
	version, err := scenarioProfileVersion(schema.Profile, schema.ProfileVersion)
	if err != nil {
		return err
	}
	defs := map[string]workflowFormFieldDTO{}
	for _, field := range version.Schema.Fields {
		defs[field.Key] = field
	}
	for i, field := range schema.Fields {
		definition, ok := defs[field.Key]
		if !ok {
			return fmt.Errorf("unknown scenario field %s for profile version", field.Key)
		}
		definition.AISuggestions = field.AISuggestions
		schema.Fields[i] = definition
	}
	return nil
}

func validateScenarioForm(schema *workflowOutputSchemaDTO) error {
	version, err := scenarioProfileVersion(schema.Profile, schema.ProfileVersion)
	if err != nil {
		return err
	}
	if schema.TargetType != version.Schema.TargetType || schema.SubmitMode != "USER_CONFIRM" {
		return fmt.Errorf("scenario form must retain its complete field profile and user confirmation")
	}
	seen := map[string]bool{}
	for _, field := range schema.Fields {
		if seen[field.Key] {
			return fmt.Errorf("duplicate scenario field")
		}
		seen[field.Key] = true
	}
	for _, key := range version.RequiredFieldKeys {
		if !seen[key] {
			return fmt.Errorf("scenario form must retain its complete field profile: required field %s is missing", key)
		}
	}
	if err := hydrateScenarioForm(schema); err != nil {
		return err
	}
	for _, field := range schema.Fields {
		if field.AISuggestions != nil && *field.AISuggestions && field.AIReview != nil && !*field.AIReview {
			return fmt.Errorf("scenario field %s does not support AI suggestions", field.Key)
		}
	}
	return nil
}
