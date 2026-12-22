package helpers

import (
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

// ResolveWikiIDs resolves the project-scoped Nexus wiki used by the legacy
// webhook payload. knowledge_source_mappings is the authoritative table in the
// current schema; wikiId and nexusWikiId intentionally carry the same value.
func ResolveWikiIDs(bctx *builder.BuilderContext, resourceType, resourceID string) (wikiID, nexusWikiID string) {
	resourceID = strings.TrimSpace(resourceID)
	if bctx == nil || bctx.DB == nil || resourceID == "" {
		return "", ""
	}
	projectID := ""
	switch resourceType {
	case "project":
		projectID = resourceID
	case "requirement":
		_ = bctx.DB.Table("requirements").
			Select("COALESCE(project_id::text, '')").
			Where("id = ?", resourceID).
			Row().Scan(&projectID)
	case "requirement_node":
		_ = bctx.DB.Table("requirement_nodes rn").
			Select("COALESCE(r.project_id::text, '')").
			Joins("LEFT JOIN requirements r ON r.id = rn.requirement_id").
			Where("rn.id = ?", resourceID).
			Row().Scan(&projectID)
	case "bug":
		_ = bctx.DB.Table("bugs").
			Select("COALESCE(project_id::text, '')").
			Where("id = ?", resourceID).
			Row().Scan(&projectID)
	default:
		return "", ""
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", ""
	}
	_ = bctx.DB.Table("knowledge_source_mappings").
		Select("wiki_id").
		Where("project_id = ? AND skill_id IS NULL AND enabled = TRUE", projectID).
		Order("updated_at DESC").
		Limit(1).
		Row().Scan(&wikiID)
	wikiID = strings.TrimSpace(wikiID)
	return wikiID, wikiID
}
