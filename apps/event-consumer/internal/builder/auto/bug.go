package auto

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/builder/helpers"
)

func init() {
	builder.Register("bug", buildBug)
}

// buildBug handles complex aggregations:
// - members and tags (linked records)
// - collaborationBusinessIds (bug_business table)
// - wiki ID resolution
// Space/user lookups are now handled by YAML.
func buildBug(ctx context.Context, bctx *builder.BuilderContext, resourceID, eventType string, base map[string]any) (map[string]any, error) {
	bugID, _ := base["id"].(string)
	if bugID == "" {
		return base, nil
	}

	if eventType != "bug.deleted" {
		if err := buildBugMembers(ctx, bctx, bugID, base); err != nil {
			return nil, err
		}
		if err := buildTicketTags(ctx, bctx, "bug", bugID, base); err != nil {
			return nil, err
		}
	}

	// bug_business only stores explicit collaboration businesses. The legacy
	// businessIds field is the complete searchable scope: primary + linked
	// requirement businesses + explicit collaborations.
	var collaborationBusinessIDs []string
	if err := bctx.DB.Table("bug_business").
		Select("business_id").
		Where("bug_id = ?", bugID).
		Order("created_at ASC").
		Pluck("business_id", &collaborationBusinessIDs).Error; err != nil {
		return nil, err
	}
	base["collaborationBusinessIds"] = cleanIDs(collaborationBusinessIDs)

	requirementID := stringValue(base["requirementId"])
	var requirementBusinessIDs []string
	if requirementID != "" {
		if err := bctx.DB.Table("requirement_business").
			Where("requirement_id = ?", requirementID).
			Order("created_at ASC").
			Pluck("business_id", &requirementBusinessIDs).Error; err != nil {
			return nil, err
		}
	}
	primaryBusinessID := stringValue(base["primaryBusinessId"])
	allBusinessIDs := append([]string{primaryBusinessID}, requirementBusinessIDs...)
	allBusinessIDs = append(allBusinessIDs, collaborationBusinessIDs...)
	base["businessId"] = primaryBusinessID
	base["businessLineId"] = primaryBusinessID
	base["businessIds"] = cleanIDs(allBusinessIDs)

	// Bugs without a project still inherit space scope from their primary
	// business line.
	if stringValue(base["spaceId"]) == "" && primaryBusinessID != "" {
		var space struct {
			ID   string
			Name string
		}
		if err := bctx.DB.Table("space_business sb").
			Select("s.id, s.name").
			Joins("LEFT JOIN spaces s ON s.id = sb.space_id AND s.deleted_at IS NULL").
			Where("sb.business_id = ? AND sb.deleted_at IS NULL", primaryBusinessID).
			Order("sb.created_at DESC").
			Limit(1).
			Scan(&space).Error; err != nil {
			return nil, err
		}
		base["spaceId"] = space.ID
		base["spaceName"] = space.Name
	}

	// Resolve wiki IDs.
	wikiID, nexusWikiID := helpers.ResolveWikiIDs(bctx, "bug", bugID)
	if wikiID != "" {
		base["wikiId"] = wikiID
	}
	if nexusWikiID != "" {
		base["nexusWikiId"] = nexusWikiID
	}
	return base, nil
}

func buildBugMembers(ctx context.Context, bctx *builder.BuilderContext, bugID string, base map[string]any) error {
	var roster []struct {
		CreatedBy      string
		Watchers       *string
		LegacyAssignee string
		UpdatedAt      *time.Time
		WorkItemID     string
		AssigneeUserID string
	}
	if err := bctx.DB.WithContext(ctx).Table("bugs AS b").
		Select("b.created_by, b.watchers, b.assignee_user_id AS legacy_assignee, b.updated_at, bwi.work_item_id, wi.assignee_user_id").
		Joins("LEFT JOIN bug_work_items AS bwi ON bwi.bug_id = b.id").
		Joins("LEFT JOIN work_items AS wi ON wi.id = bwi.work_item_id AND wi.deleted_at IS NULL").
		Where("b.id = ?", bugID).
		Order("CASE WHEN wi.assignee_user_id = b.assignee_user_id THEN 0 ELSE 1 END, wi.assignee_user_id").
		Scan(&roster).Error; err != nil {
		return fmt.Errorf("load Bug personnel: %w", err)
	}
	if len(roster) == 0 {
		return fmt.Errorf("Bug %s not found while loading personnel", bugID)
	}
	bug := roster[0]
	assignees := make([]string, 0, len(roster))
	for _, row := range roster {
		assignees = append(assignees, row.AssigneeUserID)
	}
	// Legacy Bugs without any Work Item links still use the scalar column.
	// A Bug with only soft-deleted links has an explicitly empty assignee set.
	if len(roster) == 1 && bug.WorkItemID == "" {
		assignees = append(assignees, bug.LegacyAssignee)
	}
	assignees = cleanIDs(assignees)

	var watchers []string
	if bug.Watchers != nil {
		if err := json.Unmarshal([]byte(*bug.Watchers), &watchers); err != nil {
			return fmt.Errorf("decode Bug watchers: %w", err)
		}
	}
	watchers = cleanIDs(watchers)
	creators := cleanIDs([]string{bug.CreatedBy})
	names := bctx.ResolveUserNames(slices.Concat(creators, assignees, watchers))

	type member struct {
		UserID   string `json:"userId"`
		Username string `json:"username,omitempty"`
	}
	type roleGroup struct {
		RoleKey string   `json:"roleKey"`
		Users   []member `json:"users"`
	}
	group := func(role string, ids []string) roleGroup {
		users := make([]member, 0, len(ids))
		for _, id := range ids {
			users = append(users, member{UserID: id, Username: names[id]})
		}
		return roleGroup{RoleKey: role, Users: users}
	}
	base["assigneeUserIds"] = assignees
	base["members"] = []roleGroup{group("creator", creators), group("assignee", assignees), group("watcher", watchers)}
	// Preserve the source version when two personnel edits land in one second.
	if bug.UpdatedAt != nil && !bug.UpdatedAt.IsZero() {
		base["sourceTimeMs"] = bug.UpdatedAt.UnixMilli()
	}
	return nil
}

func buildTicketTags(ctx context.Context, bctx *builder.BuilderContext, ticketType, ticketID string, base map[string]any) error {
	type tag struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Code string `json:"code,omitempty"`
		Kind string `json:"kind"`
	}
	tags := make([]tag, 0)
	if err := bctx.DB.WithContext(ctx).Table(ticketType+"_tags AS bt").
		Select("DISTINCT t.id, t.name, t.code, t.kind").
		Joins("JOIN tags AS t ON t.id = bt.tag_id AND t.deleted_at IS NULL").
		Where("bt."+ticketType+"_id = ? AND bt.deleted_at IS NULL", ticketID).
		Order("t.name, t.id").
		Scan(&tags).Error; err != nil {
		return fmt.Errorf("load %s tags: %w", ticketType, err)
	}
	base["tags"] = tags
	return nil
}
