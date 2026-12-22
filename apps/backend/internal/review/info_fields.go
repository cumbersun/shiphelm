package review

import (
	"database/sql"

	"github.com/lib/pq"
)

// RequirementInfoFields keeps unset database values distinct from an explicit
// empty selection, so historical AI suggestions remain usable until edited.
type RequirementInfoFields struct {
	RequirementType *string  `bson:"requirementType" json:"requirementType"`
	Complexity      *string  `bson:"complexity" json:"complexity"`
	ClientTypes     []string `bson:"clientTypes" json:"clientTypes"`
}

type requirementInfoFieldsRow struct {
	RequirementType sql.NullString `gorm:"column:info_review_requirement_type"`
	Complexity      sql.NullString `gorm:"column:info_review_complexity"`
	ClientTypes     pq.StringArray `gorm:"column:info_review_client_types;type:text[]"`
}

func (row requirementInfoFieldsRow) values() *RequirementInfoFields {
	fields := &RequirementInfoFields{}
	if row.RequirementType.Valid {
		value := row.RequirementType.String
		fields.RequirementType = &value
	}
	if row.Complexity.Valid {
		value := row.Complexity.String
		fields.Complexity = &value
	}
	if row.ClientTypes != nil {
		fields.ClientTypes = append([]string{}, row.ClientTypes...)
	}
	return fields
}

func cloneRequirementInfoFields(fields *RequirementInfoFields) *RequirementInfoFields {
	if fields == nil {
		return nil
	}
	out := *fields
	if fields.RequirementType != nil {
		value := *fields.RequirementType
		out.RequirementType = &value
	}
	if fields.Complexity != nil {
		value := *fields.Complexity
		out.Complexity = &value
	}
	if fields.ClientTypes != nil {
		out.ClientTypes = append([]string{}, fields.ClientTypes...)
	}
	return &out
}

func infoFieldsUnset(fields *RequirementInfoFields) bool {
	return fields == nil || (fields.RequirementType == nil && fields.Complexity == nil && fields.ClientTypes == nil)
}

// Historical confirming requests have no saved baseline. Their source snapshot
// contains the pre-review values (empty fields represented historical NULLs).
// Derive from that immutable evidence, never from the latest requirement row.
func historicalRequirementInfoFieldsBaseline(snapshot ReviewSourceSnapshot) *RequirementInfoFields {
	fields := &RequirementInfoFields{}
	if value := snapshot.EditableFields.RequirementType; value != "" {
		fields.RequirementType = &value
	}
	if value := snapshot.EditableFields.Complexity; value != "" {
		fields.Complexity = &value
	}
	if len(snapshot.EditableFields.ClientTypes) > 0 {
		fields.ClientTypes = append([]string{}, snapshot.EditableFields.ClientTypes...)
	}
	return fields
}

func sameRequirementInfoFields(current, expected *RequirementInfoFields) bool {
	if current == nil || expected == nil {
		return current == expected
	}
	sameString := func(left, right *string) bool {
		return (left == nil && right == nil) || (left != nil && right != nil && *left == *right)
	}
	if !sameString(current.RequirementType, expected.RequirementType) ||
		!sameString(current.Complexity, expected.Complexity) ||
		(current.ClientTypes == nil) != (expected.ClientTypes == nil) {
		return false
	}
	currentSet := make(map[string]struct{}, len(current.ClientTypes))
	for _, value := range current.ClientTypes {
		currentSet[value] = struct{}{}
	}
	expectedSet := make(map[string]struct{}, len(expected.ClientTypes))
	for _, value := range expected.ClientTypes {
		expectedSet[value] = struct{}{}
	}
	if len(currentSet) != len(expectedSet) {
		return false
	}
	for value := range currentSet {
		if _, ok := expectedSet[value]; !ok {
			return false
		}
	}
	return true
}
