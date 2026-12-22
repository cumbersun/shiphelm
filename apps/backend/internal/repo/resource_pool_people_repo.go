package repo

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/rolecatalog"
	"gorm.io/gorm"
)

// ResourcePoolPeopleQuery describes the read-side filters for the resource pool.
// BusinessIDs are OR-ed: a person matches when they are bound to any selected
// business. NoBusiness and NoRole are explicit predicates and may be combined
// with their corresponding positive filters.
type ResourcePoolPeopleQuery struct {
	SpaceID     string
	Name        string
	BusinessIDs []string
	NoBusiness  bool
	Role        string
	NoRole      bool
	Group       bool
	GroupBy     []ResourcePoolGroupDimension
}

type ResourcePoolGroupDimension string

const (
	ResourcePoolGroupDimensionBusiness ResourcePoolGroupDimension = "business"
	ResourcePoolGroupDimensionRole     ResourcePoolGroupDimension = "role"
)

// ResourcePoolBusinessRef is a business binding returned on a person.
type ResourcePoolBusinessRef struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ParentID     string `json:"parentId,omitempty"`
	TopLevelID   string `json:"topLevelId,omitempty"`
	TopLevelName string `json:"topLevelName,omitempty"`
	IsOwner      bool   `json:"isOwner"`
}

// ResourcePoolModuleRef is a module assigned to a person.
type ResourcePoolModuleRef struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	BusinessID string `json:"businessId"`
}

// ResourcePoolPerson is the stable read model consumed by the people API.
// Role is the user's latest active role assignment from user_roles.
type ResourcePoolPerson struct {
	UserID          string                    `json:"userId"`
	UserKey         string                    `json:"userKey"`
	Name            string                    `json:"name"`
	AvatarURL       string                    `json:"avatarUrl,omitempty"`
	Businesses      []ResourcePoolBusinessRef `json:"businesses"`
	OwnerBusinesses []ResourcePoolBusinessRef `json:"ownerBusinesses"`
	Modules         []ResourcePoolModuleRef   `json:"modules"`
	Module          *ResourcePoolModuleRef    `json:"module,omitempty"`
	Role            *string                   `json:"role,omitempty"`
	IsOwner         bool                      `json:"isOwner"`
	Version         int64                     `json:"version"`
}

// ResourcePoolPeopleGroup is a maximum-two-level projection. The first level
// is a top-level business line and the second level is the effective role.
type ResourcePoolPeopleGroup struct {
	Key      string                    `json:"key"`
	Name     string                    `json:"name"`
	People   []ResourcePoolPerson      `json:"people,omitempty"`
	Children []ResourcePoolPeopleGroup `json:"children,omitempty"`
}

// ResourcePoolPeopleResult contains both the flat list and optional grouped
// projection. Returning the flat list keeps filtering/editing independent of
// presentation grouping.
type ResourcePoolPeopleResult struct {
	List   []ResourcePoolPerson      `json:"list"`
	Groups []ResourcePoolPeopleGroup `json:"groups,omitempty"`
}

type ResourcePoolBusinessOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ParentID  string `json:"parentId,omitempty"`
	SpaceID   string `json:"spaceId"`
	SpaceName string `json:"spaceName"`
}

type ResourcePoolModuleOption struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	BusinessID string `json:"businessId"`
	Status     string `json:"status"`
}

type ResourcePoolRoleOption struct {
	RoleID      string `json:"roleId"`
	RoleKey     string `json:"roleKey"`
	RoleName    string `json:"roleName"`
	Description string `json:"description"`
	Category    string `json:"category"`
	SortOrder   int64  `json:"sortOrder"`
}

type ResourcePoolOptions struct {
	Businesses []ResourcePoolBusinessOption `json:"businesses"`
	Modules    []ResourcePoolModuleOption   `json:"modules"`
	Roles      []ResourcePoolRoleOption     `json:"roles"`
}

type ResourcePoolPeopleRepository interface {
	ListPeople(ctx context.Context, query ResourcePoolPeopleQuery) (ResourcePoolPeopleResult, error)
	Options(ctx context.Context, excludeTestSpace bool) (ResourcePoolOptions, error)
}

type resourcePoolPeopleRepository struct{ db *gorm.DB }

func NewResourcePoolPeopleRepository(db *gorm.DB) ResourcePoolPeopleRepository {
	if db == nil {
		return nil
	}
	return &resourcePoolPeopleRepository{db: db}
}

type resourcePoolPersonRow struct {
	UserID                string `gorm:"column:user_id"`
	UserKey               string `gorm:"column:user_key"`
	Name                  string `gorm:"column:name"`
	AvatarURL             string `gorm:"column:avatar_url"`
	BusinessID            string `gorm:"column:business_id"`
	BusinessName          string `gorm:"column:business_name"`
	BusinessParentID      string `gorm:"column:business_parent_id"`
	BusinessTopID         string `gorm:"column:business_top_id"`
	BusinessTopName       string `gorm:"column:business_top_name"`
	ModuleID              string `gorm:"column:module_id"`
	ModuleName            string `gorm:"column:module_name"`
	ModuleBusinessID      string `gorm:"column:module_business_id"`
	Role                  string `gorm:"column:effective_role"`
	HasRole               bool   `gorm:"column:has_role"`
	BusinessIsOwner       bool   `gorm:"column:business_is_owner"`
	OwnerBusinessID       string `gorm:"column:owner_business_id"`
	OwnerBusinessName     string `gorm:"column:owner_business_name"`
	OwnerBusinessParentID string `gorm:"column:owner_business_parent_id"`
	OwnerBusinessIsOwner  bool   `gorm:"column:owner_business_is_owner"`
	Version               int64  `gorm:"column:version"`
}

func (r *resourcePoolPeopleRepository) ListPeople(ctx context.Context, query ResourcePoolPeopleQuery) (ResourcePoolPeopleResult, error) {
	if r == nil || r.db == nil {
		return ResourcePoolPeopleResult{}, ErrResourcePoolRepositoryNotConfigured
	}
	businessIDs := cleanStringIDs(query.BusinessIDs)
	conditions := []string{
		"u.deleted_at IS NULL",
		"p.in_sync_scope = TRUE",
		"p.employment_status = 'ACTIVE'",
	}
	args := make([]any, 0, len(businessIDs)+3)
	if name := strings.TrimSpace(query.Name); name != "" {
		conditions = append(conditions, "(u.username ILIKE ? OR u.user_key ILIKE ?)")
		pattern := "%" + escapeResourcePoolLike(name) + "%"
		args = append(args, pattern, pattern)
	}
	if len(businessIDs) > 0 || query.NoBusiness {
		parts := make([]string, 0, 2)
		if len(businessIDs) > 0 {
			// Selecting every active second-level line under a top-level line also
			// matches people bound directly to that top-level line.
			parts = append(parts, "EXISTS (SELECT 1 FROM resource_pool_businesses rb_filter WHERE rb_filter.user_id = p.user_id AND (rb_filter.business_id IN ? OR rb_filter.business_id IN (SELECT parent.id FROM business parent WHERE parent.deleted_at IS NULL AND parent.status = 'ACTIVE' AND parent.parent_id IS NULL AND EXISTS (SELECT 1 FROM business selected_child WHERE selected_child.parent_id = parent.id AND selected_child.deleted_at IS NULL AND selected_child.status = 'ACTIVE' AND selected_child.id IN ?) AND NOT EXISTS (SELECT 1 FROM business unselected_child WHERE unselected_child.parent_id = parent.id AND unselected_child.deleted_at IS NULL AND unselected_child.status = 'ACTIVE' AND unselected_child.id NOT IN ?))))")
			args = append(args, businessIDs, businessIDs, businessIDs)
		}
		if query.NoBusiness {
			parts = append(parts, "NOT EXISTS (SELECT 1 FROM resource_pool_businesses rb_none WHERE rb_none.user_id = p.user_id)")
		}
		conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
	}
	effectiveRole := "active_user_role.role_key"
	if strings.TrimSpace(query.Role) != "" || query.NoRole {
		parts := make([]string, 0, 2)
		if role := strings.TrimSpace(query.Role); role != "" {
			if canonical, ok := rolecatalog.CanonicalKey(role); ok {
				role = canonical
			}
			// Legacy role rows can carry non-canonical casing (DESIGN vs Design).
			parts = append(parts, "UPPER(TRIM("+effectiveRole+")) = UPPER(TRIM(?))")
			args = append(args, role)
		}
		if query.NoRole {
			parts = append(parts, effectiveRole+" IS NULL")
		}
		conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
	}
	businessJoin := "LEFT JOIN resource_pool_businesses rb ON rb.user_id = p.user_id"
	if spaceID := strings.TrimSpace(query.SpaceID); spaceID != "" {
		businessJoin += " AND rb.space_id = ?"
		args = append([]any{spaceID}, args...)
		conditions = append(conditions, "rb.business_id IN ?", "LOWER(u.status) = 'active'")
		args = append(args, businessIDs)
	}
	where := strings.Join(conditions, " AND ")
	statement := `WITH RECURSIVE business_ancestors AS (
		SELECT b.id AS source_business_id, b.id AS ancestor_business_id, b.parent_id,
			ARRAY[b.id]::UUID[] AS path
		FROM business b WHERE b.deleted_at IS NULL
		UNION ALL
		SELECT ancestors.source_business_id, parent.id, parent.parent_id,
			ancestors.path || parent.id
		FROM business_ancestors ancestors
		JOIN business parent ON parent.id = ancestors.parent_id AND parent.deleted_at IS NULL
		WHERE NOT parent.id = ANY(ancestors.path)
	), business_roots AS (
		SELECT DISTINCT ON (source_business_id) source_business_id, ancestor_business_id AS root_business_id
		FROM business_ancestors ancestors
		WHERE ancestors.parent_id IS NULL
			OR NOT EXISTS (
				SELECT 1 FROM business parent
				WHERE parent.id = ancestors.parent_id AND parent.deleted_at IS NULL
			)
		ORDER BY source_business_id, cardinality(path) DESC
	)
	SELECT p.user_id::text AS user_id,
		COALESCE(u.user_key, '') AS user_key, COALESCE(u.username, '') AS name,
		COALESCE(u.avatar_url, '') AS avatar_url,
		COALESCE(rb.business_id::text, '') AS business_id,
		COALESCE(b.name, '') AS business_name,
		COALESCE(b.parent_id::text, '') AS business_parent_id,
		COALESCE(root_business.id::text, b.id::text) AS business_top_id,
		COALESCE(root_business.name, b.name) AS business_top_name,
		COALESCE(rpm.module_id::text, '') AS module_id,
		COALESCE(m.name, '') AS module_name,
		COALESCE(m.business_id::text, '') AS module_business_id,
		COALESCE(` + effectiveRole + `, '') AS effective_role,
		(` + effectiveRole + ` IS NOT NULL) AS has_role,
		EXISTS (
			SELECT 1 FROM resource_pool_business_owners owner_binding
			WHERE owner_binding.user_id = p.user_id
				AND owner_binding.business_id = b.id
		) AS business_is_owner,
		COALESCE(owner_business.id::text, '') AS owner_business_id,
		COALESCE(owner_business.name, '') AS owner_business_name,
		COALESCE(owner_business.parent_id::text, '') AS owner_business_parent_id,
		EXISTS (
			SELECT 1 FROM resource_pool_business_owners owner_binding
			WHERE owner_binding.user_id = p.user_id AND owner_binding.business_id = owner_business.id
		) AS owner_business_is_owner, p.version
	FROM resource_pool_profiles p
	JOIN users u ON u.id = p.user_id
	` + businessJoin + `
	LEFT JOIN business b ON b.id = rb.business_id AND b.deleted_at IS NULL
	LEFT JOIN business_roots roots ON roots.source_business_id = b.id
	LEFT JOIN business root_business ON root_business.id = roots.root_business_id AND root_business.deleted_at IS NULL
	LEFT JOIN business_ancestors owner_ancestor ON owner_ancestor.source_business_id = b.id
		AND (owner_ancestor.ancestor_business_id = roots.root_business_id OR owner_ancestor.parent_id = roots.root_business_id)
	LEFT JOIN business owner_business ON owner_business.id = owner_ancestor.ancestor_business_id AND owner_business.deleted_at IS NULL
	LEFT JOIN resource_pool_profile_modules rpm ON rpm.user_id = p.user_id
	LEFT JOIN business_modules m ON m.id = rpm.module_id AND m.deleted_at IS NULL
	LEFT JOIN LATERAL (
		SELECT r.role_key
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = p.user_id
		  AND ur.deleted_at IS NULL
		  AND r.deleted_at IS NULL
		  AND r.status = 'ACTIVE'
		ORDER BY ur.created_at DESC NULLS LAST, ur.id DESC
		LIMIT 1
	) active_user_role ON TRUE
	WHERE ` + where + `
	ORDER BY u.username ASC, p.user_id ASC, b.name ASC, b.id ASC, rpm.position ASC, rpm.module_id ASC`
	var rows []resourcePoolPersonRow
	if err := r.db.WithContext(ctx).Raw(statement, args...).Scan(&rows).Error; err != nil {
		return ResourcePoolPeopleResult{}, err
	}
	people := aggregateResourcePoolPeople(rows)
	result := ResourcePoolPeopleResult{List: people}
	if query.Group || len(query.GroupBy) > 0 {
		result.Groups = GroupResourcePoolPeople(people, query.GroupBy...)
	}
	return result, nil
}

func (r *resourcePoolPeopleRepository) Options(ctx context.Context, excludeTestSpace bool) (ResourcePoolOptions, error) {
	if r == nil || r.db == nil {
		return ResourcePoolOptions{}, ErrResourcePoolRepositoryNotConfigured
	}
	var businesses []ResourcePoolBusinessOption
	businessQuery := `SELECT b.id::text AS id, b.name, COALESCE(b.parent_id::text, '') AS parent_id,
		COALESCE(s.id::text, '') AS space_id, COALESCE(s.name, '') AS space_name
		FROM business b
		LEFT JOIN space_business sb ON sb.business_id = b.id AND sb.deleted_at IS NULL
		LEFT JOIN spaces s ON s.id = sb.space_id AND s.deleted_at IS NULL AND s.status = 'ACTIVE'
		WHERE b.deleted_at IS NULL AND b.status = 'ACTIVE'`
	if excludeTestSpace {
		businessQuery += `
		  AND (s.id IS NULL OR (BTRIM(s.name) <> '测试空间' AND s.id::text <> '96db050c-e893-4e76-89d2-41554ed2da69'))`
	}
	businessQuery += `
		ORDER BY s.name ASC NULLS LAST, s.id ASC NULLS LAST, b.name ASC, b.id ASC`
	if err := r.db.WithContext(ctx).Raw(businessQuery).Scan(&businesses).Error; err != nil {
		return ResourcePoolOptions{}, err
	}
	var modules []ResourcePoolModuleOption
	if err := r.db.WithContext(ctx).Raw(`SELECT m.id::text AS id, m.name, m.business_id::text AS business_id, m.status
		FROM business_modules m WHERE m.deleted_at IS NULL AND m.status = 'ACTIVE'
		ORDER BY m.name ASC, m.id ASC`).Scan(&modules).Error; err != nil {
		return ResourcePoolOptions{}, err
	}
	definitions := rolecatalog.Definitions()
	roleKeys := rolecatalog.Keys()
	placeholders := make([]string, len(roleKeys))
	roleArgs := make([]any, len(roleKeys))
	for i, roleKey := range roleKeys {
		placeholders[i] = "?"
		roleArgs[i] = strings.ToUpper(strings.TrimSpace(roleKey))
	}
	var roleRows []ResourcePoolRoleOption
	roleQuery := `SELECT r.id::text AS role_id, r.role_key,
		COALESCE(NULLIF(TRIM(r.category), ''), 'OTHER') AS category, r.sort_order
		FROM public.roles r
		WHERE r.deleted_at IS NULL AND r.status = 'ACTIVE' AND UPPER(TRIM(r.role_key)) IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY r.sort_order ASC, r.created_at DESC, r.id ASC`
	if err := r.db.WithContext(ctx).Raw(roleQuery, roleArgs...).Scan(&roleRows).Error; err != nil {
		return ResourcePoolOptions{}, err
	}
	canonicalRoleKeys := make(map[string]string, len(definitions))
	for _, definition := range definitions {
		canonicalRoleKeys[strings.ToUpper(strings.TrimSpace(definition.Key))] = definition.Key
	}
	roleRowsByKey := make(map[string]ResourcePoolRoleOption, len(roleRows))
	for _, role := range roleRows {
		normalizedKey := strings.ToUpper(strings.TrimSpace(role.RoleKey))
		canonicalKey, ok := canonicalRoleKeys[normalizedKey]
		if !ok {
			continue
		}
		current, exists := roleRowsByKey[normalizedKey]
		// Legacy records can differ only by case (for example DESIGN vs Design).
		// Prefer an exact canonical row when both forms exist, so the role ID is
		// stable and does not depend on database sort order.
		if !exists || (role.RoleKey == canonicalKey && current.RoleKey != canonicalKey) {
			roleRowsByKey[normalizedKey] = role
		}
	}
	roles := make([]ResourcePoolRoleOption, 0, len(definitions))
	for i, definition := range definitions {
		role, ok := roleRowsByKey[strings.ToUpper(strings.TrimSpace(definition.Key))]
		if !ok {
			return ResourcePoolOptions{}, fmt.Errorf("resource pool role catalog missing active role %q", definition.Key)
		}
		role.RoleKey = definition.Key
		role.RoleName = definition.Key
		role.Description = definition.Description
		role.SortOrder = int64(i + 1)
		role.Category = strings.ToUpper(strings.TrimSpace(role.Category))
		roles = append(roles, role)
	}
	if businesses == nil {
		businesses = []ResourcePoolBusinessOption{}
	}
	if modules == nil {
		modules = []ResourcePoolModuleOption{}
	}
	return ResourcePoolOptions{Businesses: businesses, Modules: modules, Roles: roles}, nil
}

func aggregateResourcePoolPeople(rows []resourcePoolPersonRow) []ResourcePoolPerson {
	byID := make(map[string]*ResourcePoolPerson, len(rows))
	order := make([]string, 0, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row.UserID)
		if id == "" {
			continue
		}
		person := byID[id]
		if person == nil {
			name := strings.TrimSpace(firstNonEmpty(row.Name, row.UserKey, "未命名用户"))
			person = &ResourcePoolPerson{UserID: id, UserKey: row.UserKey, Name: name, AvatarURL: row.AvatarURL, Businesses: []ResourcePoolBusinessRef{}, OwnerBusinesses: []ResourcePoolBusinessRef{}, Modules: []ResourcePoolModuleRef{}, Version: row.Version}
			if row.HasRole {
				role := row.Role
				// Legacy roles rows can differ from the canonical key only by case
				// (DESIGN vs Design); the API always speaks canonical keys.
				if canonical, ok := rolecatalog.CanonicalKey(role); ok {
					role = canonical
				}
				person.Role = &role
			}
			byID[id] = person
			order = append(order, id)
		}
		if row.OwnerBusinessID != "" {
			person.IsOwner = person.IsOwner || row.OwnerBusinessIsOwner
			found := false
			for _, existing := range person.OwnerBusinesses {
				if existing.ID == row.OwnerBusinessID {
					found = true
					break
				}
			}
			if !found {
				person.OwnerBusinesses = append(person.OwnerBusinesses, ResourcePoolBusinessRef{
					ID: row.OwnerBusinessID, Name: row.OwnerBusinessName, ParentID: row.OwnerBusinessParentID,
					TopLevelID: row.BusinessTopID, TopLevelName: row.BusinessTopName, IsOwner: row.OwnerBusinessIsOwner,
				})
			}
		}
		if row.ModuleID != "" {
			module := ResourcePoolModuleRef{ID: row.ModuleID, Name: row.ModuleName, BusinessID: row.ModuleBusinessID}
			found := false
			for _, existing := range person.Modules {
				if existing.ID == module.ID {
					found = true
					break
				}
			}
			if !found {
				person.Modules = append(person.Modules, module)
				if person.Module == nil {
					person.Module = &module
				}
			}
		}
		if row.BusinessID != "" {
			person.IsOwner = person.IsOwner || row.BusinessIsOwner
			found := false
			for i := range person.Businesses {
				b := &person.Businesses[i]
				if b.ID == row.BusinessID {
					b.IsOwner = b.IsOwner || row.BusinessIsOwner
					found = true
					break
				}
			}
			if !found {
				person.Businesses = append(person.Businesses, ResourcePoolBusinessRef{ID: row.BusinessID, Name: row.BusinessName, ParentID: row.BusinessParentID, TopLevelID: row.BusinessTopID, TopLevelName: row.BusinessTopName, IsOwner: row.BusinessIsOwner})
			}
		}
	}
	result := make([]ResourcePoolPerson, 0, len(order))
	for _, id := range order {
		result = append(result, *byID[id])
	}
	return result
}

// GroupResourcePoolPeople accepts up to two grouping dimensions. Calling it
// without dimensions preserves the legacy business-then-role projection.
func GroupResourcePoolPeople(people []ResourcePoolPerson, dimensions ...ResourcePoolGroupDimension) []ResourcePoolPeopleGroup {
	if len(dimensions) == 0 {
		dimensions = []ResourcePoolGroupDimension{ResourcePoolGroupDimensionBusiness, ResourcePoolGroupDimensionRole}
	}
	dimensions = normalizeResourcePoolGroupDimensions(dimensions)
	if len(dimensions) == 0 {
		return nil
	}

	groups := make([]ResourcePoolPeopleGroup, 0)
	groupIndexes := make(map[string]int)
	childIndexes := make(map[string]map[string]int)
	for _, person := range people {
		for _, first := range resourcePoolGroupValues(person, dimensions[0]) {
			firstIndex, ok := groupIndexes[first.Key]
			if !ok {
				firstIndex = len(groups)
				groupIndexes[first.Key] = firstIndex
				groups = append(groups, ResourcePoolPeopleGroup{Key: first.Key, Name: first.Name})
			}
			if len(dimensions) == 1 {
				groups[firstIndex].People = append(groups[firstIndex].People, person)
				continue
			}

			childrenByKey := childIndexes[first.Key]
			if childrenByKey == nil {
				childrenByKey = make(map[string]int)
				childIndexes[first.Key] = childrenByKey
			}
			for _, second := range resourcePoolGroupValues(person, dimensions[1]) {
				childIndex, ok := childrenByKey[second.Key]
				if !ok {
					childIndex = len(groups[firstIndex].Children)
					childrenByKey[second.Key] = childIndex
					groups[firstIndex].Children = append(groups[firstIndex].Children, ResourcePoolPeopleGroup{Key: second.Key, Name: second.Name})
				}
				groups[firstIndex].Children[childIndex].People = append(groups[firstIndex].Children[childIndex].People, person)
			}
		}
	}
	for i := range groups {
		sort.SliceStable(groups[i].Children, func(a, b int) bool { return groups[i].Children[a].Name < groups[i].Children[b].Name })
	}
	return groups
}

func normalizeResourcePoolGroupDimensions(dimensions []ResourcePoolGroupDimension) []ResourcePoolGroupDimension {
	result := make([]ResourcePoolGroupDimension, 0, 2)
	seen := make(map[ResourcePoolGroupDimension]struct{}, 2)
	for _, dimension := range dimensions {
		if dimension != ResourcePoolGroupDimensionBusiness && dimension != ResourcePoolGroupDimensionRole {
			continue
		}
		if _, ok := seen[dimension]; ok {
			continue
		}
		seen[dimension] = struct{}{}
		result = append(result, dimension)
		if len(result) == 2 {
			break
		}
	}
	return result
}

func resourcePoolGroupValues(person ResourcePoolPerson, dimension ResourcePoolGroupDimension) []ResourcePoolPeopleGroup {
	if dimension == ResourcePoolGroupDimensionRole {
		if person.Role == nil || strings.TrimSpace(*person.Role) == "" {
			return []ResourcePoolPeopleGroup{{Key: "", Name: "无角色"}}
		}
		role := strings.TrimSpace(*person.Role)
		return []ResourcePoolPeopleGroup{{Key: role, Name: role}}
	}

	refs := person.Businesses
	if len(refs) == 0 {
		return []ResourcePoolPeopleGroup{{Key: "", Name: "无业务线"}}
	}
	values := make([]ResourcePoolPeopleGroup, 0, len(refs))
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		key, name := ref.TopLevelID, ref.TopLevelName
		if key == "" {
			key, name = ref.ID, ref.Name
		}
		if key == "" {
			name = "无业务线"
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		values = append(values, ResourcePoolPeopleGroup{Key: key, Name: name})
	}
	return values
}

func cleanStringIDs(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
func escapeResourcePoolLike(value string) string {
	value = strings.ReplaceAll(value, "!", "!!")
	value = strings.ReplaceAll(value, "%", "!%")
	value = strings.ReplaceAll(value, "_", "!_")
	return value
}

var _ ResourcePoolPeopleRepository = (*resourcePoolPeopleRepository)(nil)
