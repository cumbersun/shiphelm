package logic

import (
	"gateai_aicp/apps/backend/internal/ctxkey"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

// Load only direct neighbors of the current page and apply the requirement
// visibility scope before handing their IDs to the title dictionary resolver.
func (l *SearchQueryLogic) loadRelatedRequirementColumn(req *QuerySearchRequest, items []map[string]any) error {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := extractRowID(item); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	resource := queryrequirement.RequirementResource
	state := newQueryBuildState(resource)
	// The view space limits the owner rows. The targets can live in other
	// spaces that the viewer is authorized to read.
	targetScope := QuerySearchRequest{Entity: "requirement", SpaceID: req.SpaceID, SpaceIDs: req.SpaceIDs}
	if IsSystemAdminFromCtx(l.ctx) {
		targetScope.SpaceID, targetScope.SpaceIDs = "", nil
	} else if access, ok := ctxkey.GetListScope(l.ctx); ok && access.SpaceIDs != nil {
		targetScope.SpaceIDs = mergeSpaceIDs("", access.SpaceIDs)
		if len(targetScope.SpaceIDs) == 0 {
			return nil
		}
		targetScope.SpaceID = ""
	}
	scope, scopeArgs, err := l.buildDefaultFilterSQL(&targetScope, resource, state)
	if err != nil {
		return err
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	links := db.Raw(`
		SELECT requirement_id AS owner_id, target_id AS related_id
		FROM requirement_relations WHERE requirement_id IN ? AND deleted_at IS NULL
		UNION
		SELECT target_id AS owner_id, requirement_id AS related_id
		FROM requirement_relations WHERE target_id IN ? AND deleted_at IS NULL
	`, ids, ids)
	query := db.Table("requirements r").
		Select("links.owner_id, links.related_id").
		Joins("JOIN (?) links ON links.related_id = r.id", links).
		Where("links.owner_id <> links.related_id").
		Order("links.owner_id, links.related_id")
	for _, join := range state.joinList() {
		query = query.Joins(join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On)
	}
	if scope != "" {
		query = query.Where(scope, scopeArgs...)
	}
	var rows []struct{ OwnerID, RelatedID string }
	if err := query.Scan(&rows).Error; err != nil {
		return err
	}
	byOwner := make(map[string][]string, len(ids))
	for _, row := range rows {
		byOwner[row.OwnerID] = append(byOwner[row.OwnerID], row.RelatedID)
	}
	for _, item := range items {
		if id, ok := extractRowID(item); ok {
			item["relatedRequirementIds"] = byOwner[id]
		}
	}
	return nil
}
