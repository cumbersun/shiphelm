// Package workflowoutput matches declared node outputs with structured results.
// It validates values only; execution, artifact storage and business writes belong to callers.
package workflowoutput

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"strings"
)

type Declaration struct {
	Usage         string          `json:"usage,omitempty"`
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Name          string          `json:"name"`
	Required      bool            `json:"required"`
	Instructions  string          `json:"instructions,omitempty"`
	JSONSchema    json.RawMessage `json:"jsonSchema,omitempty"`
	Delivery      string          `json:"delivery,omitempty"`
	Presentation  string          `json:"presentation,omitempty"`
	ContextConfig *ContextConfig  `json:"contextConfig,omitempty"`
	ReviewConfig  *ReviewConfig   `json:"reviewConfig,omitempty"`
	FileConfig    *FileConfig     `json:"fileConfig,omitempty"`
	LinkConfig    *LinkConfig     `json:"linkConfig,omitempty"`
}

func (row *Declaration) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range []string{"fileConfig", "linkConfig"} {
		if config, exists := fields[key]; exists {
			var values map[string]json.RawMessage
			if err := json.Unmarshal(config, &values); err != nil || values == nil {
				return &ConfigurationDecodeError{Field: key, Cause: fmt.Errorf("must be an object")}
			}
			for field, value := range values {
				if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
					return &ConfigurationDecodeError{Field: key + "." + field, Cause: fmt.Errorf("cannot be null")}
				}
			}
			var target any = &FileConfig{}
			if key == "linkConfig" {
				target = &LinkConfig{}
			}
			configDecoder := json.NewDecoder(bytes.NewReader(config))
			configDecoder.DisallowUnknownFields()
			if err := configDecoder.Decode(target); err != nil {
				return &ConfigurationDecodeError{Field: key, Cause: err}
			}
		}
	}
	// Ignore the retired standalone display setting in existing drafts.
	if _, exists := fields["jsonDisplay"]; exists {
		delete(fields, "jsonDisplay")
		raw, _ = json.Marshal(fields)
	}
	type plainDeclaration Declaration
	var parsed plainDeclaration
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return err
	}
	*row = Declaration(parsed)
	return nil
}

type Result struct {
	MaterialDetails
	OutputID  string          `json:"outputId"`
	Type      string          `json:"type"`
	Content   *string         `json:"content,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Materials []Material      `json:"materials,omitempty"`
	File      *FileReference  `json:"file,omitempty"`
	URL       *string         `json:"url,omitempty"`
}

func (result *Result) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range []string{"file", "url"} {
		if value, exists := fields[key]; exists && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("%s result cannot be null", key)
		}
	}
	type plainResult Result
	var parsed plainResult
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return err
	}
	*result = Result(parsed)
	return nil
}

// Preserve an explicit empty material collection across response round trips.
func (result Result) MarshalJSON() ([]byte, error) {
	type plainResult Result
	var materials *[]Material
	if result.Materials != nil {
		materials = &result.Materials
	}
	return json.Marshal(struct {
		plainResult
		Materials *[]Material `json:"materials,omitempty"`
	}{plainResult(result), materials})
}

// Schema is a bounded JSON Schema subset; unsupported keywords are rejected, not ignored.
type Schema struct {
	Type                 string            `json:"type"`
	Properties           map[string]Schema `json:"properties,omitempty"`
	Required             []string          `json:"required,omitempty"`
	Items                *Schema           `json:"items,omitempty"`
	Enum                 []any             `json:"enum,omitempty"`
	AdditionalProperties *bool             `json:"additionalProperties,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func (schema *Schema) UnmarshalJSON(raw []byte) error {
	var keywords map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keywords); err != nil {
		return err
	}
	if keywords == nil {
		return fmt.Errorf("schema must be an object")
	}
	for key, value := range keywords {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("schema keyword %s cannot be null", key)
		}
	}
	type plainSchema Schema
	var parsed plainSchema
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return err
	}
	if parsed.Enum != nil && len(parsed.Enum) == 0 {
		return fmt.Errorf("enum cannot be empty")
	}
	*schema = Schema(parsed)
	return nil
}

func ValidType(value string) bool {
	return value == "TEXT" || value == "MARKDOWN" || value == "JSON" || value == "HTML" || value == "FORM" || value == "FILE" || value == "LINK"
}
func ParseSchema(raw json.RawMessage) (Schema, error) {
	var schema Schema
	if len(raw) > 65536 {
		return schema, fmt.Errorf("JSON schema exceeds 64 KiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&schema); err != nil {
		return schema, fmt.Errorf("invalid JSON schema: %w", err)
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return schema, fmt.Errorf("JSON schema must contain one object")
	}
	if schema.Type != "object" {
		return schema, fmt.Errorf("JSON output schema root must be object")
	}
	return schema, validateSchema(schema, 0)
}
func validateSchema(schema Schema, depth int) error {
	if depth > 8 {
		return fmt.Errorf("JSON schema nesting exceeds 8")
	}
	switch schema.Type {
	case "object", "array", "string", "number", "integer", "boolean", "null":
	default:
		return fmt.Errorf("unsupported schema type %q", schema.Type)
	}
	if schema.Type != "object" && (schema.Properties != nil || schema.Required != nil || schema.AdditionalProperties != nil) {
		return fmt.Errorf("object keywords require object type")
	}
	if schema.Type != "array" && schema.Items != nil {
		return fmt.Errorf("items requires array type")
	}
	if len(schema.Properties) > 100 || len(schema.Enum) > 100 {
		return fmt.Errorf("schema has too many properties or enum values")
	}
	for key, child := range schema.Properties {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("schema property name is empty")
		}
		if err := validateSchema(child, depth+1); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	seen := map[string]bool{}
	for _, key := range schema.Required {
		if _, ok := schema.Properties[key]; !ok || seen[key] {
			return fmt.Errorf("invalid required property %q", key)
		}
		seen[key] = true
	}
	if schema.Type == "array" {
		if schema.Items == nil {
			return fmt.Errorf("array schema requires items")
		}
		if err := validateSchema(*schema.Items, depth+1); err != nil {
			return err
		}
	}
	withoutEnum := schema
	withoutEnum.Enum = nil
	for _, value := range schema.Enum {
		if err := ValidateValue(withoutEnum, value, "enum"); err != nil {
			return err
		}
	}
	return nil
}
func ValidateDeclarations(rows []Declaration, complete bool) error {
	if len(rows) == 0 || len(rows) > 30 {
		return fmt.Errorf("declare between 1 and 30 outputs")
	}
	ids, types := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		// The research integration reserves evidence-images as a stable FILE output ID.
		validID := idPattern.MatchString(row.ID) || (row.ID == "evidence-images" && row.Type == "FILE")
		if !validID || ids[row.ID] || !ValidType(row.Type) || (row.Type == "FORM" && types[row.Type]) {
			return fmt.Errorf("invalid or duplicate output id/type %q", row.ID)
		}
		if row.Usage != "" && row.Usage != "REFERENCE" && row.Usage != "DELIVERABLE" {
			return fmt.Errorf("invalid output usage")
		}
		ids[row.ID] = true
		types[row.Type] = true
		if err := validatePresentation(row); err != nil {
			return err
		}
		if len([]rune(row.Name)) > 80 || len([]rune(row.Instructions)) > 4000 {
			return fmt.Errorf("output name or instructions too long")
		}
		if complete && strings.TrimSpace(row.Name) == "" {
			return fmt.Errorf("output %s requires name", row.ID)
		}
		if row.Type == "JSON" && DeliveryOf(row) == "INLINE" {
			if len(row.JSONSchema) == 0 {
				if complete {
					return fmt.Errorf("JSON output %s requires schema", row.ID)
				}
			} else if _, err := ParseSchema(row.JSONSchema); err != nil {
				return fmt.Errorf("output %s: %w", row.ID, err)
			}
		} else if len(row.JSONSchema) > 0 {
			return fmt.Errorf("only inline JSON output may configure jsonSchema")
		}
	}
	return nil
}
func ValidateValue(schema Schema, value any, path string) error {
	valid := false
	switch schema.Type {
	case "object":
		object, ok := value.(map[string]any)
		valid = ok
		if ok {
			for _, key := range schema.Required {
				if _, exists := object[key]; !exists {
					return fmt.Errorf("%s.%s is required", path, key)
				}
			}
			for key, v := range object {
				if child, exists := schema.Properties[key]; exists {
					if err := ValidateValue(child, v, path+"."+key); err != nil {
						return err
					}
				} else if schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
					return fmt.Errorf("%s.%s is not allowed", path, key)
				}
			}
		}
	case "array":
		array, ok := value.([]any)
		valid = ok
		if ok && schema.Items != nil {
			for i, v := range array {
				if err := ValidateValue(*schema.Items, v, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case "string":
		_, valid = value.(string)
	case "boolean":
		_, valid = value.(bool)
	case "null":
		valid = value == nil
	case "number", "integer":
		n, ok := value.(float64)
		valid = ok && !math.IsNaN(n) && !math.IsInf(n, 0) && (schema.Type != "integer" || math.Trunc(n) == n)
	}
	if !valid {
		return fmt.Errorf("%s must be %s", path, schema.Type)
	}
	if len(schema.Enum) > 0 {
		for _, candidate := range schema.Enum {
			if reflect.DeepEqual(value, candidate) {
				return nil
			}
		}
		return fmt.Errorf("%s is outside enum", path)
	}
	return nil
}
func ValidateResults(declarations []Declaration, results []Result, validateForm func(map[string]any) error) ([]Result, error) {
	if err := ValidateDeclarations(declarations, true); err != nil {
		return nil, err
	}
	if len(results) > len(declarations) {
		return nil, fmt.Errorf("too many output results")
	}
	byID := map[string]Declaration{}
	for _, row := range declarations {
		byID[row.ID] = row
	}
	supplied := map[string]Result{}
	for _, row := range results {
		declaration, ok := byID[row.OutputID]
		if !ok {
			return nil, fmt.Errorf("unknown outputId %q", row.OutputID)
		}
		if _, exists := supplied[row.OutputID]; exists {
			return nil, fmt.Errorf("duplicate outputId %q", row.OutputID)
		}
		if row.Type != declaration.Type {
			return nil, fmt.Errorf("output %s type mismatch", row.OutputID)
		}
		if row.Type == "FILE" || row.Type == "LINK" {
			if err := ValidateMaterialDetails(row.MaterialDetails); err != nil {
				return nil, err
			}
			if err := validateFileLinkResult(declaration, row); err != nil {
				return nil, err
			}
			supplied[row.OutputID] = row
			continue
		}
		if row.Metadata != nil || row.Display != nil {
			return nil, fmt.Errorf("metadata/display is only supported for file and link result entries")
		}
		if row.File != nil || row.URL != nil {
			return nil, fmt.Errorf("only FILE or LINK output may return file or url")
		}
		if DeliveryOf(declaration) == "MATERIALS" {
			if row.Content != nil || len(row.Data) > 0 {
				return nil, fmt.Errorf("output %s requires materials only", row.OutputID)
			}
			if err := validateMaterials(declaration, row.Materials); err != nil {
				return nil, err
			}
			supplied[row.OutputID] = row
			continue
		}
		if row.Materials != nil {
			return nil, fmt.Errorf("inline output cannot return materials")
		}
		if row.Type == "JSON" || row.Type == "FORM" {
			if row.Content != nil || len(row.Data) == 0 {
				return nil, fmt.Errorf("output %s requires data only", row.OutputID)
			}
			var value any
			if err := json.Unmarshal(row.Data, &value); err != nil {
				return nil, fmt.Errorf("invalid output data")
			}
			if row.Type == "JSON" {
				schema, err := ParseSchema(declaration.JSONSchema)
				if err != nil {
					return nil, err
				}
				if err := ValidateValue(schema, value, row.OutputID); err != nil {
					return nil, err
				}
			} else {
				object, ok := value.(map[string]any)
				if !ok || validateForm == nil {
					return nil, fmt.Errorf("form requires object data and field validator")
				}
				if err := validateForm(object); err != nil {
					return nil, err
				}
			}
		} else if row.Content == nil || len(row.Data) > 0 || strings.TrimSpace(*row.Content) == "" {
			return nil, fmt.Errorf("output %s requires nonempty content only", row.OutputID)
		}
		supplied[row.OutputID] = row
	}
	matched := []Result{}
	for _, declaration := range declarations {
		row, ok := supplied[declaration.ID]
		if !ok {
			if declaration.Required {
				return nil, fmt.Errorf("missing required output %s", declaration.ID)
			}
		} else {
			matched = append(matched, row)
		}
	}
	return matched, nil
}
