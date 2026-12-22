package related

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

// Definition is a server-owned relationship. Requests cannot supply tables or joins.
type Definition struct {
	Field           *queryengine.Field
	Target          queryengine.Resource
	OwnerExpression string
	OwnerScope      *queryengine.Resource
	Joins           []queryengine.Join
}

func Definitions(entity string) []Definition {
	var key, label, owner string
	var target queryengine.Resource
	var keys []string
	switch entity {
	case "requirement":
		key, label, owner = "related_bugs", "关联 BUG", "b.requirement_id"
		target = querybug.BugResource
		keys = bugLeafKeys
	case "feedback":
		return []Definition{feedbackDefinition("requirement"), feedbackDefinition("bug")}
	case "bug":
		return []Definition{taskDefinition("bug")}
	case "project":
		key, label, owner = "related_requirements", "下属需求", "r.project_id"
		target = queryrequirement.RequirementResource
		keys = requirementLeafKeys
	default:
		return nil
	}
	definitions := []Definition{newDefinition(key, label, owner, target, keys)}
	if entity == "requirement" {
		definitions = append(definitions, taskDefinition("requirement"), nodeDefinition(), sameEntityDefinition("requirement"))
	}
	if entity == "project" {
		definitions = append(definitions, sameEntityDefinition("project"))
	}
	return definitions
}

func newDefinition(key, label, owner string, target queryengine.Resource, keys []string) Definition {
	fields := []*queryengine.Field{}
	for _, field := range target.Fields {
		for _, allowed := range keys {
			if field.Key == allowed && field.Capability.Filterable {
				fields = append(fields, field)
				break
			}
		}
	}
	target.Fields = fields // Explicit leaf whitelist: no recursive relationship expansion.
	field := &queryengine.Field{Key: key, Label: label, DataType: fieldtype.FieldRelation,
		Related: &queryengine.RelatedField{Entity: target.Entity, Fields: fields},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: []operator.OperatorMeta{
			{Operator: "any", DisplayName: "存在一项满足", Predicate: "any(related, predicate)"},
			{Operator: "none", DisplayName: "不存在满足项", Predicate: "none(related, predicate)"},
			{Operator: "all", DisplayName: "每一项均满足", Predicate: "allNonempty(related, predicate)"},
			operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
		}},
	}
	return Definition{Field: field, Target: target, OwnerExpression: owner}
}

func WithFields(resource queryengine.Resource) queryengine.Resource {
	resource.Fields = append([]*queryengine.Field{}, resource.Fields...)
	for _, definition := range Definitions(resource.Entity) {
		resource.Fields = append(resource.Fields, definition.Field)
	}
	return resource
}
