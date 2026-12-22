package auto

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/builder/helpers"
)

func init() {
	builder.Register("project", buildProject)
}

type projectMemberRow struct {
	ID         string
	UserID     string
	RoleID     string
	RoleKey    string
	RoleName   string
	MemberType string
	UserKey    string
	Username   string
	AvatarURL  string
	Department string
	IsPrimary  bool
	JoinedAt   time.Time
}

type projectMemberUser struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	UserKey    string `json:"userKey"`
	Username   string `json:"username"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
	IsPrimary  bool   `json:"isPrimary"`
	JoinedAt   int64  `json:"joinedAt"`
}

type projectMemberGroup struct {
	RoleID     string              `json:"roleId"`
	RoleKey    string              `json:"roleKey"`
	RoleName   string              `json:"roleName"`
	MemberType string              `json:"memberType"`
	Users      []projectMemberUser `json:"users"`
}

type projectOwner struct {
	ID         string `json:"id"`
	UserKey    string `json:"userKey,omitempty"`
	Username   string `json:"username"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
}

type projectExtra struct {
	OwnerUserIDs    []string `json:"ownerUserIds"`
	KnowledgeBaseID string   `json:"knowledgeBaseId"`
	BusinessIDs     []string `json:"businessIds"`
}

func buildProject(
	_ context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	eventType string,
	base map[string]any,
) (map[string]any, error) {
	projectID := stringValue(base["id"])
	if projectID == "" {
		projectID = resourceID
	}
	if projectID == "" {
		return base, nil
	}

	var members []projectMemberRow
	if err := bctx.DB.Table("project_members pm").
		Select(`pm.id, pm.user_id, pm.role_id, r.role_key, r.name AS role_name,
			pm.member_type, u.user_key, u.username, u.avatar_url, u.department,
			pm.is_primary, pm.joined_at`).
		Joins("LEFT JOIN roles r ON r.id = pm.role_id AND r.deleted_at IS NULL").
		Joins("LEFT JOIN users u ON u.id = pm.user_id AND u.deleted_at IS NULL").
		Where("pm.project_id = ? AND pm.deleted_at IS NULL", projectID).
		Order("pm.joined_at ASC, pm.created_at ASC").
		Scan(&members).Error; err != nil {
		return nil, err
	}

	groups := make([]projectMemberGroup, 0)
	groupIndexes := make(map[string]int)
	for _, member := range members {
		memberType := strings.ToUpper(strings.TrimSpace(member.MemberType))
		groupKey := member.RoleID + "|" + memberType
		index, exists := groupIndexes[groupKey]
		if !exists {
			index = len(groups)
			groupIndexes[groupKey] = index
			groups = append(groups, projectMemberGroup{
				RoleID:     member.RoleID,
				RoleKey:    member.RoleKey,
				RoleName:   member.RoleName,
				MemberType: memberType,
				Users:      []projectMemberUser{},
			})
		}
		groups[index].Users = append(groups[index].Users, projectMemberUser{
			ID:         member.ID,
			UserID:     member.UserID,
			UserKey:    member.UserKey,
			Username:   member.Username,
			AvatarURL:  member.AvatarURL,
			Department: member.Department,
			IsPrimary:  member.IsPrimary,
			JoinedAt:   member.JoinedAt.UTC().Unix(),
		})
	}
	base["members"] = groups

	var extraRaw string
	if err := bctx.DB.Table("projects").
		Select("COALESCE(extra, '{}')").
		Where("id = ?", projectID).
		Row().Scan(&extraRaw); err != nil {
		return nil, err
	}
	var extra projectExtra
	_ = json.Unmarshal([]byte(extraRaw), &extra)

	allBusinessIDs := make([]string, 0)
	if err := bctx.DB.Table("project_business").
		Where("project_id = ?", projectID).
		Order("created_at ASC").
		Pluck("business_id", &allBusinessIDs).Error; err != nil {
		return nil, err
	}
	if len(allBusinessIDs) == 0 {
		allBusinessIDs = append(allBusinessIDs, extra.BusinessIDs...)
	}
	businessID := stringValue(base["businessId"])
	leadBusinessID := stringValue(base["leadBusinessId"])
	collaborationIDs := filterIDs(allBusinessIDs, businessID, leadBusinessID)
	base["businessIds"] = collaborationIDs
	base["collaborationBusinessIds"] = append([]string(nil), collaborationIDs...)
	base["businessLineId"] = businessID
	if _, exists := base["businessName"]; !exists {
		base["businessName"] = ""
	}

	ownerIDs := cleanIDs(extra.OwnerUserIDs)
	if len(ownerIDs) == 0 {
		ownerIDs = cleanIDs([]string{stringValue(base["ownerUserId"])})
	}
	base["ownerUserIds"] = ownerIDs
	base["owner_user_id"] = stringValue(base["ownerUserId"])

	var owners []projectOwner
	if len(ownerIDs) > 0 {
		if err := bctx.DB.Table("users").
			Select("id, user_key, username, avatar_url, department").
			Where("id IN ? AND deleted_at IS NULL", ownerIDs).
			Scan(&owners).Error; err != nil {
			return nil, err
		}
		order := make(map[string]int, len(ownerIDs))
		for i, id := range ownerIDs {
			order[id] = i
		}
		sorted := make([]projectOwner, len(owners))
		for _, owner := range owners {
			if index, ok := order[owner.ID]; ok {
				sorted[index] = owner
			}
		}
		owners = sorted
	}
	base["owners"] = owners
	if len(owners) > 0 {
		primaryID := stringValue(base["ownerUserId"])
		base["owner"] = owners[0]
		for _, owner := range owners {
			if owner.ID == primaryID {
				base["owner"] = owner
				break
			}
		}
	}

	if raw, ok := base["projectNo"]; ok {
		switch value := raw.(type) {
		case int64:
			base["projectNo"] = fmt.Sprintf("PRJ-%04d", value)
		case int:
			base["projectNo"] = fmt.Sprintf("PRJ-%04d", value)
		case float64:
			base["projectNo"] = fmt.Sprintf("PRJ-%04d", int64(value))
		}
	}
	base["status"] = normalizeProjectStatus(stringValue(base["status"]))
	base["projectClosed"] = hasValue(base["closedDate"])
	base["knowledgeBaseId"] = extra.KnowledgeBaseID

	wikiID, nexusWikiID := helpers.ResolveWikiIDs(bctx, "project", projectID)
	if wikiID != "" {
		base["wikiId"] = wikiID
	}
	if nexusWikiID != "" {
		base["nexusWikiId"] = nexusWikiID
	}
	if wikiID == "" && nexusWikiID != "" {
		base["wikiId"] = nexusWikiID
	}
	if nexusWikiID == "" && wikiID != "" {
		base["nexusWikiId"] = wikiID
	}
	if err := validateProjectEventPayload(eventType, base); err != nil {
		return nil, err
	}

	return base, nil
}

func validateProjectEventPayload(eventType string, payload map[string]any) error {
	if strings.TrimSpace(eventType) != "project.created" {
		return nil
	}
	wikiID := strings.TrimSpace(firstNonEmptyString(
		stringValue(payload["nexusWikiId"]),
		stringValue(payload["wikiId"]),
	))
	if wikiID == "" {
		return fmt.Errorf("project.created requires a committed Nexus wiki mapping")
	}
	return nil
}

func cleanIDs(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func filterIDs(values []string, excluded ...string) []string {
	excludedSet := make(map[string]struct{}, len(excluded))
	for _, value := range excluded {
		if value = strings.TrimSpace(value); value != "" {
			excludedSet[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(values))
	for _, value := range cleanIDs(values) {
		if _, skip := excludedSet[value]; !skip {
			result = append(result, value)
		}
	}
	return result
}

func normalizeProjectStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "todo", "planning", "design":
		return "planning"
	case "doing", "in_progress":
		return "in_progress"
	case "done", "completed":
		return "completed"
	default:
		return strings.TrimSpace(value)
	}
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []byte:
		return strings.TrimSpace(string(typed))
	default:
		return ""
	}
}

func hasValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case []byte:
		return strings.TrimSpace(string(typed)) != ""
	case time.Time:
		return !typed.IsZero()
	default:
		return true
	}
}
