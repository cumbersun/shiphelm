package related

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

// Share existing leaf whitelists without allowing recursive relationship fields.
var requirementLeafKeys = []string{"title", "status", "priority", "user", "pd", "pmo", "qc", "ui", "dev", "requirement_creator", "created_at", "updated_at", "completed_at"}
var bugLeafKeys = []string{"title", "status", "severity", "assignee_user", "created_by", "bug_type", "client_type", "tags", "created_at", "updated_at"}
var projectLeafKeys = []string{"name", "status", "priority", "project_type", "health_status", "project_level", "approval_date", "planned_closed_date", "delivery_date", "created_at", "updated_at", "pmo", "pdo", "to", "qco"}

func feedbackDefinition(entity string) Definition {
	target, keys := queryrequirement.RequirementResource, requirementLeafKeys
	key, label, column, other, kind := "linked_requirements", "关联需求", "requirement_id", "bug_id", "suggestion"
	// Association validity follows feedback creation: requirement project space;
	// BUG own space first, falling back to its requirement space for legacy rows.
	sameSpace := `EXISTS (SELECT 1 FROM projects fp WHERE fp.id::text = r.project_id::text AND fp.deleted_at IS NULL AND fp.space_id::text = f.space_id::text)`
	if entity == "bug" {
		target, keys = querybug.BugResource, bugLeafKeys
		key, label, column, other, kind = "linked_bugs", "关联 BUG", "bug_id", "requirement_id", "issue"
		sameSpace = `COALESCE(NULLIF(b.space_id::text, ''), (SELECT fp.space_id::text FROM requirements fr JOIN projects fp ON fp.id::text = fr.project_id::text AND fp.deleted_at IS NULL WHERE fr.id::text = b.requirement_id::text AND fr.deleted_at IS NULL)) = f.space_id::text`
	}
	definition := newDefinition(key, label, "fl.feedback_id", target, keys)
	definition.Joins = []queryengine.Join{
		{Type: "INNER", Table: "feedback_links", Alias: "fl", On: fmt.Sprintf("fl.%s::text = %s.id::text AND fl.%s IS NULL AND fl.deleted_at IS NULL AND fl.source IN ('existing','created')", column, target.Alias, other)},
		{Type: "INNER", Table: "feedback_tickets", Alias: "f", On: "f.id::text = fl.feedback_id::text AND f.feedback_type = '" + kind + "' AND (" + sameSpace + ")"},
	}
	// Source feedback read scope is enforced by Search/Groups; target defaults
	// are independently applied by the common related compiler to all quantifiers.
	return definition
}

func sameEntityDefinition(entity string) Definition {
	target, keys := queryrequirement.RequirementResource, requirementLeafKeys
	key, label, table, ownerColumn := "related_requirements", "关联需求", "requirement_relations", "requirement_id"
	if entity == "project" {
		target, keys = queryproject.ProjectResource, projectLeafKeys
		key, label, table, ownerColumn = "related_projects", "关联项目", "project_relations", "project_id"
	}
	// The opposite endpoint is the owner. Correlation happens outside the derived
	// target query, so its alias can safely match the outer entity alias.
	owner := fmt.Sprintf("CASE WHEN rel.target_id::text = %s.id::text THEN rel.%s ELSE rel.target_id END", target.Alias, ownerColumn)
	definition := newDefinition(key, label, owner, target, keys)
	definition.Joins = []queryengine.Join{{Type: "INNER", Table: table, Alias: "rel", On: fmt.Sprintf("(rel.%s::text = %s.id::text OR rel.target_id::text = %s.id::text) AND rel.%s::text <> rel.target_id::text AND rel.deleted_at IS NULL", ownerColumn, target.Alias, target.Alias, ownerColumn)}}
	if entity == "requirement" {
		definition.Field.Capability.Columnable = true
		definition.Field.ColumnDisplay = &queryengine.ColumnDisplay{
			JsonPath: "$.relatedRequirementIds",
			DictKey:  key,
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeRequirement},
		}
	}
	return definition
}
