// Package fieldwriter audits ordinary entity PATCH fields independently of query editability.
package fieldwriter

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	bug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	mission "gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	requirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	workitem "gateai_aicp/apps/backend/internal/queryengine/sources/workitem"
)

type Writer struct {
	OptionsSource   string              `json:"optionsSource,omitempty"`
	ExclusiveOption string              `json:"exclusiveOption,omitempty"`
	EntityType      string              `json:"entityType"`
	FieldKey        string              `json:"fieldKey"`
	Label           string              `json:"label"`
	DataType        fieldtype.FieldType `json:"dataType"`
	UpdateKey       string              `json:"updateKey"`
	Required        bool                `json:"required"`
	Options         []enums.EnumOption  `json:"options,omitempty"`
	FormType        string              `json:"formType"`
}

type mapping struct {
	key, updateKey string
	required       bool
}

// Only audited ordinary PATCH fields. Relationships and state-machine fields are deliberately absent.
var mappings = map[string][]mapping{
	"requirement": {{"title", "title", true}, {"description", "description", true}, {"summary", "summary", false}, {"priority", "priority", true}, {"expected_release_at", "expectedGoLive", false}, {"requires_translation", "requiresTranslation", false}},
	"bug":         {{"title", "title", true}, {"description", "description", true}, {"severity", "severity", true}, {"bug_type", "bugType", false}, {"discovery_method", "discoveryMethod", false}, {"discovery_phase", "discoveryPhase", false}, {"reproducible", "reproducible", false}, {"expected_result", "expectedResult", false}, {"actual_result", "actualResult", false}},
	"work_item":   {{"title", "title", true}, {"description", "description", false}, {"estimate_days", "estimate_days", false}, {"work_item_planned_start_at", "planned_start_at", false}, {"work_item_planned_end_at", "planned_end_at", false}},
	"mission":     {{"title", "title", true}, {"description", "description", false}, {"priority", "priority", true}, {"estimate_days", "estimateDays", false}, {"planned_start_at", "plannedStartAt", false}, {"planned_end_at", "plannedEndAt", false}},
}

func Resource(entity string) (queryengine.Resource, bool) {
	switch entity {
	case "requirement":
		return requirement.RequirementResource, true
	case "bug":
		return bug.BugResource, true
	case "work_item":
		return workitem.WorkItemResource, true
	case "mission":
		return mission.MissionResource, true
	}
	return queryengine.Resource{}, false
}

func Catalog(entity string) []Writer {
	result := []Writer{}
	resource, ok := Resource(entity)
	if !ok {
		return result
	}
	for _, m := range mappings[entity] {
		for _, f := range resource.Fields {
			if f.Key != m.key {
				continue
			}
			w := Writer{EntityType: entity, FieldKey: f.Key, Label: f.Label, DataType: f.DataType, UpdateKey: m.updateKey, Required: m.required}
			switch f.DataType {
			case fieldtype.FieldText:
				w.FormType = "TEXT"
				if f.Key == "description" || strings.HasSuffix(f.Key, "_result") {
					w.FormType = "TEXTAREA"
				}
			case fieldtype.FieldEnum:
				w.FormType = "SINGLE_SELECT"
				opts, exists := enums.GetStaticFieldOptions(entity, f.Key)
				if !exists {
					continue
				}
				w.Options = append([]enums.EnumOption(nil), opts...)
			case fieldtype.FieldDate, fieldtype.FieldTimestamptz:
				w.FormType = "DATE"
			case fieldtype.FieldNumber:
				w.FormType = "NUMBER"
			case fieldtype.FieldBoolean:
				w.FormType = "BOOLEAN"
			default:
				continue
			}
			result = append(result, w)
		}
	}
	return result
}
func Lookup(entity, key string) (Writer, bool) {
	for _, w := range Catalog(entity) {
		if w.FieldKey == key {
			return w, true
		}
	}
	return Writer{}, false
}
func ValidateValue(w Writer, value any) error {
	invalid := func() error { return fmt.Errorf("invalid value for %s.%s", w.EntityType, w.FieldKey) }
	if value == nil {
		return invalid()
	}
	switch w.FormType {
	case "MULTI_SELECT":
		return validateSelections(w, value)
	case "NUMBER":
		n, ok := value.(float64)
		if !ok {
			if j, yes := value.(json.Number); yes {
				var err error
				n, err = j.Float64()
				ok = err == nil
			}
		}
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return invalid()
		}
	case "BOOLEAN":
		if _, ok := value.(bool); !ok {
			return invalid()
		}
	default:
		s, ok := value.(string)
		if !ok {
			return invalid()
		}
		if w.Required && strings.TrimSpace(s) == "" {
			return invalid()
		}
		if w.FormType == "DATE" && s != "" {
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return invalid()
			}
		}
		if w.FormType == "SINGLE_SELECT" {
			if w.OptionsSource != "" {
				if s == "" && !w.Required {
					return nil
				}
				_, err := uuid.Parse(s)
				return err
			}
			for _, o := range w.Options {
				if o.Value == s {
					return nil
				}
			}
			return invalid()
		}
		if w.EntityType == "bug" && s == "" {
			return invalid()
		} // Bug Update treats empty strings as no-op.
		if w.FieldKey == "summary" && len([]rune(s)) > 100 {
			return invalid()
		}
	}
	return nil
}
