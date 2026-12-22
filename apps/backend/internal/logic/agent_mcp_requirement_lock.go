package logic

import (
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	agentRequirementCreateProjectLockQuery = `
select id, status, coalesce(space_id::text, '') as space_id, coalesce(business_id::text, '') as business_id
from projects
where id = ? and deleted_at is null
for share`
	agentRequirementCreateTemplateLockQuery = `
select id
from requirement_templates
where id = ? and deleted_at is null and status = 'PUBLISHED'
for share`
	agentRequirementCreateSpaceLockQuery = `
select id, status
from spaces
where id in ? and deleted_at is null
order by id
for share`
	agentRequirementCreateBusinessLockQuery = `
with recursive business_dependencies(id, parent_id) as (
    select b.id, b.parent_id
    from business b
    where b.id in ? and b.deleted_at is null
    union
    select parent.id, parent.parent_id
    from business parent
    join business_dependencies child on child.parent_id = parent.id
    where parent.deleted_at is null
)
select b.id, b.status, coalesce(b.parent_id::text, '') as parent_id
from business b
join business_dependencies dependency on dependency.id = b.id
order by b.id
for share of b`
	agentRequirementCreateSpaceBusinessLockQuery = `
select id, business_id, space_id
from space_business
where business_id in ? and deleted_at is null
order by business_id, created_at desc, id desc
for share`
	agentRequirementCreateUserLockQuery = `
select id, status
from users
where id in ? and deleted_at is null
order by id
for share`
	agentRequirementCreateRoleLockQuery = `
select id, role_key, status
from roles
where role_key in ? and deleted_at is null
order by role_key, id
for share`
)

type agentRequirementCreateProjectLock struct {
	ID         string `gorm:"column:id"`
	Status     string `gorm:"column:status"`
	SpaceID    string `gorm:"column:space_id"`
	BusinessID string `gorm:"column:business_id"`
}

type agentRequirementCreateRoleLock struct {
	ID      string `gorm:"column:id"`
	RoleKey string `gorm:"column:role_key"`
	Status  string `gorm:"column:status"`
}

type agentRequirementCreateDependencyLock struct {
	ID       string `gorm:"column:id"`
	Status   string `gorm:"column:status"`
	SpaceID  string `gorm:"column:space_id"`
	ParentID string `gorm:"column:parent_id"`
}

type agentRequirementCreateSpaceBusinessLock struct {
	ID         string `gorm:"column:id"`
	BusinessID string `gorm:"column:business_id"`
	SpaceID    string `gorm:"column:space_id"`
}

func agentRequirementCreateLockQueries() map[string]string {
	return map[string]string{
		"project":        agentRequirementCreateProjectLockQuery,
		"template":       agentRequirementCreateTemplateLockQuery,
		"space":          agentRequirementCreateSpaceLockQuery,
		"business":       agentRequirementCreateBusinessLockQuery,
		"space_business": agentRequirementCreateSpaceBusinessLockQuery,
		"user":           agentRequirementCreateUserLockQuery,
		"role":           agentRequirementCreateRoleLockQuery,
	}
}

func (l *AgentMCPLogic) prepareAgentRequirementCreateExecution(arguments types.AgentRequirementCreateArguments) error {
	return l.lockAgentRequirementCreateDependencies(arguments)
}

func (l *AgentMCPLogic) lockAgentRequirementCreateDependencies(arguments types.AgentRequirementCreateArguments) error {
	if l != nil && l.requirementCreateDependencyLocker != nil {
		return l.requirementCreateDependencyLocker(arguments)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)

	var projectRows []agentRequirementCreateProjectLock
	if result := db.Raw(agentRequirementCreateProjectLockQuery, strings.TrimSpace(arguments.ProjectID)).Scan(&projectRows); result.Error != nil {
		return result.Error
	}
	if len(projectRows) != 1 {
		return model.ErrNotFound
	}
	project := projectRows[0]
	if spaceID := strings.TrimSpace(arguments.SpaceID); spaceID != "" && strings.TrimSpace(project.SpaceID) != "" && spaceID != strings.TrimSpace(project.SpaceID) {
		return fmt.Errorf("%w: space_id does not match project", ErrAgentValidation)
	}

	// T66 修 T65 回归：template_id 自 T64/T65 起允许留空（留空由 createRequirementInTx 回落到
	// 平台默认模板，与手动创建同一条路径）。这里的模板锁原本无条件执行——留空时把 "" 绑进
	// `where id = ?`，而 requirement_templates.id 是 uuid 列，PostgreSQL 直接抛
	// `invalid input syntax for type uuid: ""`（22P02），表现为 Abee 建需求稳定失败、
	// 而手动创建正常（手动不走这个 agent 专属的依赖锁）。
	// 其余几把锁（space/business/user/role）本来就有 len(...) > 0 守卫，只有模板这把漏了。
	// 留空时不需要锁：此时没有调用方指定的模板可锁，默认模板在同一事务内解析并使用。
	if templateID := strings.TrimSpace(arguments.TemplateID); templateID != "" {
		var templateIDs []string
		if result := db.Raw(agentRequirementCreateTemplateLockQuery, templateID).Scan(&templateIDs); result.Error != nil {
			return result.Error
		}
		if !containsAllAgentCreateLockValues([]string{templateID}, templateIDs) {
			return model.ErrNotFound
		}
	}

	spaceIDs := sortedUniqueAgentCreateLockValues(arguments.SpaceID, project.SpaceID)
	if len(spaceIDs) > 0 {
		var lockedSpaces []agentRequirementCreateDependencyLock
		if result := db.Raw(agentRequirementCreateSpaceLockQuery, spaceIDs).Scan(&lockedSpaces); result.Error != nil {
			return result.Error
		}
		lockedSpaceIDs := make([]string, 0, len(lockedSpaces))
		for _, space := range lockedSpaces {
			lockedSpaceIDs = append(lockedSpaceIDs, space.ID)
		}
		if !containsAllAgentCreateLockValues(spaceIDs, lockedSpaceIDs) {
			return model.ErrNotFound
		}
	}

	businessRoots := sortedUniqueAgentCreateLockValues(append([]string{arguments.BusinessID, project.BusinessID}, arguments.CollaborationBusinessIDs...)...)
	if len(businessRoots) > 0 {
		var lockedBusinesses []agentRequirementCreateDependencyLock
		if result := db.Raw(agentRequirementCreateBusinessLockQuery, businessRoots).Scan(&lockedBusinesses); result.Error != nil {
			return result.Error
		}
		lockedBusinessIDs := make([]string, 0, len(lockedBusinesses))
		businessByID := make(map[string]agentRequirementCreateDependencyLock, len(lockedBusinesses))
		for _, business := range lockedBusinesses {
			lockedBusinessIDs = append(lockedBusinessIDs, business.ID)
			businessByID[business.ID] = business
		}
		lockedBusinessIDs = sortedUniqueAgentCreateLockValues(lockedBusinessIDs...)
		if !containsAllAgentCreateLockValues(businessRoots, lockedBusinessIDs) {
			return model.ErrNotFound
		}
		var lockedSpaceBusinesses []agentRequirementCreateSpaceBusinessLock
		if result := db.Raw(agentRequirementCreateSpaceBusinessLockQuery, lockedBusinessIDs).Scan(&lockedSpaceBusinesses); result.Error != nil {
			return result.Error
		}
		spaceByBusinessID := make(map[string]string, len(lockedSpaceBusinesses))
		for _, relation := range lockedSpaceBusinesses {
			businessID := strings.TrimSpace(relation.BusinessID)
			if _, exists := spaceByBusinessID[businessID]; !exists {
				spaceByBusinessID[businessID] = strings.TrimSpace(relation.SpaceID)
			}
		}
		for _, businessID := range businessRoots {
			business := businessByID[businessID]
			business.SpaceID = spaceByBusinessID[businessID]
			if business.SpaceID == "" {
				return model.ErrNotFound
			}
			businessByID[businessID] = business
		}
		if err := validateAgentRequirementCreateBusinessScope(arguments.BusinessID, project, businessByID); err != nil {
			return err
		}
	}

	assignmentUserIDs := make([]string, 0, len(arguments.Members)+1)
	assignmentUserIDs = append(assignmentUserIDs, arguments.OwnerUserID)
	roleKeys := make([]string, 0, len(arguments.Members))
	for _, member := range arguments.Members {
		assignmentUserIDs = append(assignmentUserIDs, member.Users...)
		roleKeys = append(roleKeys, member.RoleKey)
	}
	assignmentUserIDs = sortedUniqueAgentCreateLockValues(assignmentUserIDs...)
	userIDs := sortedUniqueAgentCreateLockValues(append([]string{actorID}, assignmentUserIDs...)...)
	var lockedUsers []agentRequirementCreateDependencyLock
	if result := db.Raw(agentRequirementCreateUserLockQuery, userIDs).Scan(&lockedUsers); result.Error != nil {
		return result.Error
	}
	lockedUserIDs := make([]string, 0, len(lockedUsers))
	for _, user := range lockedUsers {
		lockedUserIDs = append(lockedUserIDs, user.ID)
	}
	if !containsAllAgentCreateLockValues(userIDs, lockedUserIDs) {
		return model.ErrNotFound
	}

	roleKeys = sortedUniqueAgentCreateLockValues(roleKeys...)
	if len(roleKeys) > 0 {
		var lockedRoles []agentRequirementCreateRoleLock
		if result := db.Raw(agentRequirementCreateRoleLockQuery, roleKeys).Scan(&lockedRoles); result.Error != nil {
			return result.Error
		}
		lockedRoleKeys := make([]string, 0, len(lockedRoles))
		for _, role := range lockedRoles {
			lockedRoleKeys = append(lockedRoleKeys, role.RoleKey)
		}
		if !containsAllAgentCreateLockValues(roleKeys, lockedRoleKeys) {
			return model.ErrNotFound
		}
	}

	return nil
}

func validateAgentRequirementCreateBusinessScope(
	rawBusinessID string,
	project agentRequirementCreateProjectLock,
	businessByID map[string]agentRequirementCreateDependencyLock,
) error {
	businessID := strings.TrimSpace(rawBusinessID)
	projectBusinessID := strings.TrimSpace(project.BusinessID)
	if businessID == "" || projectBusinessID == "" || businessID == projectBusinessID {
		return nil
	}
	business, businessOK := businessByID[businessID]
	projectBusiness, projectBusinessOK := businessByID[projectBusinessID]
	if !businessOK || !projectBusinessOK {
		return model.ErrNotFound
	}
	projectSpaceID := strings.TrimSpace(project.SpaceID)
	if projectSpaceID != "" && strings.TrimSpace(business.SpaceID) != projectSpaceID {
		return fmt.Errorf("%w: business_id does not match project", ErrAgentValidation)
	}
	if strings.TrimSpace(business.ParentID) == projectBusinessID {
		return nil
	}
	if parentID := strings.TrimSpace(projectBusiness.ParentID); parentID != "" && parentID == strings.TrimSpace(business.ParentID) {
		return nil
	}
	for currentID := strings.TrimSpace(projectBusiness.ParentID); currentID != ""; {
		if currentID == businessID {
			return nil
		}
		current, ok := businessByID[currentID]
		if !ok {
			break
		}
		currentID = strings.TrimSpace(current.ParentID)
	}
	if projectSpaceID != "" && strings.TrimSpace(business.SpaceID) == projectSpaceID {
		return nil
	}
	return fmt.Errorf("%w: business_id does not match project", ErrAgentValidation)
}

func sortedUniqueAgentCreateLockValues(values ...string) []string {
	set := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value != "" {
			set[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func containsAllAgentCreateLockValues(expected, actual []string) bool {
	actualSet := make(map[string]struct{}, len(actual))
	for _, value := range actual {
		actualSet[strings.TrimSpace(value)] = struct{}{}
	}
	for _, value := range expected {
		if _, ok := actualSet[strings.TrimSpace(value)]; !ok {
			return false
		}
	}
	return true
}

// Resolve before checking visibility so a UUID and a REQ number for the same requirement
// produce a single link. Hold the target rows until the create transaction commits.
func (l *AgentMCPLogic) lockReadableRelatedRequirements(refs []string) ([]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		id, err := l.resolveAgentRequirementRef(ref)
		if err != nil {
			return nil, err
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid related requirement", ErrAgentValidation)
		}
		ids = append(ids, parsed.String())
	}
	ids = uniqueTrimmedStrings(ids)
	var locked []string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("select id from requirements where id in ? and deleted_at is null order by id for share", ids).Scan(&locked).Error; err != nil {
		return nil, err
	}
	if len(locked) != len(ids) {
		return nil, model.ErrNotFound
	}
	for _, id := range ids {
		if err := l.lifecycle.EnsureRequirementReadable(id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}
