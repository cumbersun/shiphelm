package logic

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/rolecatalog"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Project member suggestions use independent Owner assignments even when the
// person's resource pool membership belongs to a different business line.
func (l *LifecycleAPILogic) collaborationResourcePoolPeople(db *gorm.DB) (repo.ResourcePoolPeopleResult, error) {
	people, err := l.svcCtx.ResourcePoolPeopleRepo.ListPeople(l.ctx, repo.ResourcePoolPeopleQuery{})
	if err != nil || len(people.List) == 0 {
		return people, err
	}
	return people, loadCollaborationOwnerBindings(db.WithContext(l.ctx), people.List)
}

func loadCollaborationOwnerBindings(db *gorm.DB, people []repo.ResourcePoolPerson) error {
	var rows []struct {
		ID       string
		ParentID *string
		UserID   *string
	}
	if err := collaborationAvailableBusinesses(db).
		Select("b.id, b.parent_id, o.user_id").
		Joins("LEFT JOIN resource_pool_business_owners o ON o.business_id = b.id").
		Scan(&rows).Error; err != nil {
		return err
	}
	roots := map[string]bool{}
	children := map[string]int{}
	active := map[string]bool{}
	for _, row := range rows {
		if row.ParentID == nil {
			roots[row.ID] = true
		} else if !active[row.ID] {
			children[*row.ParentID]++
		}
		active[row.ID] = true
	}
	byUser := map[string][]repo.ResourcePoolBusinessRef{}
	for _, row := range rows {
		if row.UserID == nil {
			continue
		}
		ref := repo.ResourcePoolBusinessRef{ID: row.ID, IsOwner: true}
		if row.ParentID != nil && roots[*row.ParentID] {
			ref.TopLevelID = *row.ParentID
		}
		byUser[*row.UserID] = append(byUser[*row.UserID], ref)
	}
	for i := range people {
		people[i].Businesses = slices.DeleteFunc(people[i].Businesses, func(ref repo.ResourcePoolBusinessRef) bool { return !active[ref.ID] })
		refs := byUser[people[i].UserID]
		coverage := map[string]int{}
		for _, ref := range refs {
			if ref.TopLevelID != "" {
				coverage[ref.TopLevelID]++
			}
		}
		for parent, count := range coverage {
			if count == children[parent] {
				refs = append(refs, repo.ResourcePoolBusinessRef{ID: parent, IsOwner: true})
			}
		}
		people[i].OwnerBusinesses = refs
	}
	return nil
}

// A top-level project line uses the same membership scope as its resource pool group.
func collaborationMembership(businessID string, person repo.ResourcePoolPerson) (belongs, directOwner, childOwner bool) {
	for _, ref := range person.Businesses {
		if ref.ID == businessID || ref.TopLevelID == businessID {
			belongs = true
		}
	}
	for _, ref := range person.OwnerBusinesses {
		if !ref.IsOwner {
			continue
		}
		if ref.ID == businessID {
			directOwner = true
		} else if ref.TopLevelID == businessID {
			childOwner = true
		}
	}
	return belongs || directOwner || childOwner, directOwner, childOwner
}

func collaborationOwnerGroups(businessID string, people []repo.ResourcePoolPerson) []repo.CollaborationRole {
	byRole := map[string][]string{}
	type fallback struct {
		id       string
		coverage int
	}
	childOwners := map[string]fallback{}
	soleCandidate := map[string]string{}
	for _, person := range people {
		belongs, directOwner, childOwner := collaborationMembership(businessID, person)
		if !belongs || strings.TrimSpace(person.UserID) == "" || person.Role == nil {
			continue
		}
		role, err := canonicalCollaborationRoleKey(*person.Role)
		if err != nil {
			continue
		}
		role = strings.ToUpper(role)
		if _, exists := byRole[role]; !exists {
			byRole[role] = []string{}
			soleCandidate[role] = person.UserID
		} else if soleCandidate[role] != person.UserID {
			soleCandidate[role] = ""
		}
		if directOwner {
			byRole[role] = append(byRole[role], person.UserID)
		} else if childOwner {
			count := 0
			for _, ref := range person.OwnerBusinesses {
				if ref.IsOwner && ref.TopLevelID == businessID && ref.ID != businessID {
					count++
				}
			}
			best := childOwners[role]
			if count > best.coverage || (count == best.coverage && person.UserID < best.id) {
				childOwners[role] = fallback{person.UserID, count}
			}
		}
	}
	keys := make([]string, 0, len(byRole))
	for key := range byRole {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	groups := make([]repo.CollaborationRole, 0, len(keys))
	for _, key := range keys {
		owners := byRole[key]
		if len(owners) == 0 {
			if id := soleCandidate[key]; id != "" {
				owners = append(owners, id)
			} else if best, ok := childOwners[key]; ok {
				owners = append(owners, best.id)
			}
		}
		groups = append(groups, repo.CollaborationRole{RoleKey: key, Users: owners})
	}
	return groups
}

func collaborationCandidateMatches(businessID, roleKey string, person repo.ResourcePoolPerson) bool {
	role, err := canonicalCollaborationRoleKey(roleKey)
	if err != nil || person.Role == nil {
		return false
	}
	personRole, valid := rolecatalog.CanonicalKey(*person.Role)
	if !valid || !strings.EqualFold(personRole, role) {
		return false
	}
	belongs, _, _ := collaborationMembership(businessID, person)
	return belongs
}

type CollaborationCandidates struct {
	Roles  []CollaborationCandidateRole   `json:"roles"`
	People []CollaborationCandidatePerson `json:"people"`
}
type CollaborationCandidateRole struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}
type CollaborationCandidatePerson struct {
	UserID    string `json:"userId"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	RoleKey   string `json:"roleKey"`
}

func (l *LifecycleAPILogic) ProjectCollaborationCandidates(projectID, businessID string) (*CollaborationCandidates, error) {
	if err := l.checkProjectCollaborationAccess(projectID, true, businessID); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(businessID); err != nil {
		return nil, fmt.Errorf("invalid business id")
	}
	var count int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("project_collaboration_businesses").Where("project_id = ? AND business_id = ?", projectID, businessID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, repo.ErrCollaborationBusinessNotFound
	}
	if l.svcCtx.ResourcePoolPeopleRepo == nil {
		return nil, fmt.Errorf("resource pool not configured")
	}
	people, err := l.collaborationResourcePoolPeople(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, err
	}
	result := &CollaborationCandidates{Roles: []CollaborationCandidateRole{}, People: []CollaborationCandidatePerson{}}
	for _, key := range collaborationRoleKeys() {
		result.Roles = append(result.Roles, CollaborationCandidateRole{Key: strings.ToUpper(key), Label: key})
	}
	result.People = collaborationPeopleForBusiness(businessID, people.List)
	return result, nil
}

func collaborationPeopleForBusiness(businessID string, people []repo.ResourcePoolPerson) []CollaborationCandidatePerson {
	result := []CollaborationCandidatePerson{}
	for _, person := range people {
		if person.Role == nil || strings.TrimSpace(person.UserID) == "" {
			continue
		}
		role, ok := rolecatalog.CanonicalKey(*person.Role)
		if ok && collaborationCandidateMatches(businessID, role, person) {
			result = append(result, CollaborationCandidatePerson{UserID: person.UserID, Name: person.Name, AvatarURL: person.AvatarURL, RoleKey: strings.ToUpper(role)})
		}
	}
	return result
}

func (l *LifecycleAPILogic) checkProjectCollaborationAccess(projectID string, write bool, businessID string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.ProjectRepo == nil {
		return fmt.Errorf("database not configured")
	}
	if _, err := uuid.Parse(projectID); err != nil {
		return fmt.Errorf("invalid project id")
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	if !callerMayReadSpace(l.ctx, project.SpaceID) {
		return ErrPermSpaceRead
	}
	if write && !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return err
		}
		var count int64
		err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("project_members AS pm").Joins("JOIN roles AS r ON r.id = pm.role_id AND r.deleted_at IS NULL").Where("pm.project_id = ? AND pm.user_id = ? AND pm.deleted_at IS NULL AND UPPER(r.role_key) IN ? AND pm.member_type = ?", projectID, userID, []string{"PMO", "PM"}, "OWNER").Count(&count).Error
		if err != nil {
			return err
		}
		if count == 0 && businessID != "" {
			lines, err := repo.NewProjectCollaborationRepository(l.svcCtx.DefaultDB).List(l.ctx, projectID)
			if err != nil {
				return err
			}
			for _, line := range lines {
				if line.BusinessID != businessID {
					continue
				}
				for _, role := range line.Roles {
					key, ok := rolecatalog.CanonicalKey(role.RoleKey)
					if !ok || !strings.EqualFold(key, "PMO") {
						continue
					}
					for _, member := range role.Users {
						if member == userID {
							return nil
						}
					}
				}
			}
		}
		if count == 0 {
			return ErrPermProjectMember
		}
	}
	return nil
}

type ProjectCollaborationResponse struct {
	Businesses             []repo.CollaborationBusiness  `json:"businesses"`
	AvailableBusinesses    []CollaborationBusinessOption `json:"availableBusinesses"`
	CanManageBusinesses    bool                          `json:"canManageBusinesses"`
	CanAnalyzeStakeholders bool                          `json:"canAnalyzeStakeholders"`
}

type CollaborationBusinessOption struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Level          int    `json:"level"`
	SpaceName      string `json:"spaceName,omitempty"`
	parentID       string
	inProjectSpace bool
	spaceNames     []string
}

func collaborationAvailableBusinesses(db *gorm.DB) *gorm.DB {
	return db.Table("business AS b").Where("b.deleted_at IS NULL AND b.status = ?", "ACTIVE")
}

func (l *LifecycleAPILogic) ListProjectCollaboration(projectID string) (*ProjectCollaborationResponse, error) {
	if err := l.checkProjectCollaborationAccess(projectID, false, ""); err != nil {
		return nil, err
	}
	lines, err := repo.NewProjectCollaborationRepository(l.svcCtx.DefaultDB).List(l.ctx, projectID)
	if err != nil {
		return nil, err
	}
	options, err := collaborationBusinessCatalog(l.svcCtx.DefaultDB.WithContext(l.ctx), "")
	if err != nil {
		return nil, err
	}
	for i := range lines {
		lines[i].CanEdit = l.checkProjectCollaborationAccess(projectID, true, lines[i].BusinessID) == nil
	}
	return &ProjectCollaborationResponse{Businesses: lines, AvailableBusinesses: options, CanManageBusinesses: l.checkProjectCollaborationAccess(projectID, true, "") == nil, CanAnalyzeStakeholders: l.checkProjectStakeholderAccess(projectID) == nil}, nil
}

func collaborationBusinessCatalog(db *gorm.DB, projectSpaceID string) ([]CollaborationBusinessOption, error) {
	options := []CollaborationBusinessOption{}
	if err := collaborationAvailableBusinesses(db).Distinct("b.id, b.name").Order("b.name, b.id").Scan(&options).Error; err != nil {
		return nil, err
	}
	var hierarchy []struct {
		ID       string
		Name     string
		ParentID *string
	}
	if err := db.Table("business").Select("id, name, parent_id").Where("deleted_at IS NULL").Scan(&hierarchy).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]int, len(hierarchy))
	for i, item := range hierarchy {
		byID[item.ID] = i
	}
	for i := range options {
		parts := []string{}
		seen := map[string]bool{}
		id := options[i].ID
		complete := true
		for id != "" {
			index, ok := byID[id]
			if !ok || seen[id] {
				complete = false
				break
			}
			seen[id] = true
			item := hierarchy[index]
			parts = append([]string{item.Name}, parts...)
			if item.ParentID == nil {
				break
			}
			id = *item.ParentID
		}
		options[i].Path = strings.Join(parts, "/")
		if complete {
			options[i].Level = len(parts)
			if len(parts) == 2 {
				options[i].parentID = id
			}
		}
	}
	var businessSpaces []struct {
		BusinessID string
		SpaceID    string
		SpaceName  string
	}
	if err := db.Table("space_business AS sb").
		Select("sb.business_id, sb.space_id, s.name AS space_name").
		Joins("JOIN spaces AS s ON s.id = sb.space_id").
		Where("sb.deleted_at IS NULL").
		Order("sb.business_id, s.name").
		Scan(&businessSpaces).Error; err != nil {
		return nil, err
	}
	indexByID := make(map[string]int, len(options))
	for i := range options {
		indexByID[options[i].ID] = i
	}
	for _, item := range businessSpaces {
		i, ok := indexByID[item.BusinessID]
		if !ok {
			continue
		}
		option := &options[i]
		option.spaceNames = append(option.spaceNames, item.SpaceName)
		local := projectSpaceID != "" && item.SpaceID == projectSpaceID
		if option.SpaceName == "" || local {
			option.SpaceName = item.SpaceName
		}
		option.inProjectSpace = option.inProjectSpace || local
	}
	return options, nil
}

func (l *LifecycleAPILogic) AddProjectCollaborationBusiness(projectID, businessID string) error {
	if err := l.checkProjectCollaborationAccess(projectID, true, ""); err != nil {
		return err
	}
	if _, err := uuid.Parse(businessID); err != nil {
		return fmt.Errorf("invalid business id")
	}
	var count int64
	if err := collaborationAvailableBusinesses(l.svcCtx.DefaultDB.WithContext(l.ctx)).Where("b.id = ?", businessID).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("business is not available")
	}
	var business struct{ Name string }
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business").Select("name").Where("id = ?", businessID).Take(&business).Error; err != nil {
		return err
	}
	if l.svcCtx.ResourcePoolPeopleRepo == nil {
		return fmt.Errorf("resource pool not configured")
	}
	people, err := l.collaborationResourcePoolPeople(l.svcCtx.DefaultDB)
	if err != nil {
		return err
	}
	return l.withProjectCollaborationWrite(projectID, func(tx *gorm.DB, project repo.ProjectRecord) error {
		if businessID == project.BusinessID || businessID == project.LeadBusinessID {
			return fmt.Errorf("business is not available")
		}
		return repo.NewProjectCollaborationRepository(tx).AddLinkedBusiness(l.ctx, projectID, businessID, collaborationOwnerGroups(businessID, people.List), business.Name)
	})
}

func (l *LifecycleAPILogic) DeleteProjectCollaborationBusiness(projectID, businessID string) error {
	if err := l.checkProjectCollaborationAccess(projectID, true, ""); err != nil {
		return err
	}
	if _, err := uuid.Parse(businessID); err != nil {
		return fmt.Errorf("invalid business id")
	}
	return l.withProjectCollaborationWrite(projectID, func(tx *gorm.DB, project repo.ProjectRecord) error {
		store := repo.NewProjectCollaborationRepository(tx)
		if businessID == project.BusinessID || businessID == project.LeadBusinessID {
			return store.DeleteBusiness(l.ctx, projectID, businessID)
		}
		return store.DeleteLinkedBusiness(l.ctx, projectID, businessID)
	})
}

func collaborationRoleKeys() []string {
	var keys []string
	for _, definition := range rolecatalog.Definitions() {
		if _, err := canonicalCollaborationRoleKey(definition.Key); err == nil {
			keys = append(keys, definition.Key)
		}
	}
	return keys
}

func canonicalCollaborationRoleKey(roleKey string) (string, error) {
	canonical, ok := rolecatalog.CanonicalKey(roleKey)
	if !ok || canonical == "HR" || canonical == "TS" || canonical == "OTHER" {
		return "", fmt.Errorf("invalid project collaboration role")
	}
	return canonical, nil
}

func (l *LifecycleAPILogic) ChangeProjectCollaborationRole(projectID, businessID, roleKey string, users []string, remove bool) error {
	if err := l.checkProjectCollaborationAccess(projectID, true, businessID); err != nil {
		return err
	}
	if _, err := uuid.Parse(businessID); err != nil {
		return fmt.Errorf("invalid business id")
	}
	roleKey = strings.ToUpper(strings.TrimSpace(roleKey))
	if roleKey == "" || len(roleKey) > 64 {
		return fmt.Errorf("invalid role key")
	}
	for _, user := range users {
		if _, err := uuid.Parse(user); err != nil {
			return fmt.Errorf("invalid user id")
		}
	}
	r := repo.NewProjectCollaborationRepository(l.svcCtx.DefaultDB)
	if remove {
		return r.DeleteRole(l.ctx, projectID, businessID, roleKey)
	}
	canonicalRoleKey, err := canonicalCollaborationRoleKey(roleKey)
	if err != nil {
		return err
	}
	roleKey = canonicalRoleKey
	lines, err := r.List(l.ctx, projectID)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, line := range lines {
		if line.BusinessID == businessID {
			for _, group := range line.Roles {
				if strings.EqualFold(group.RoleKey, roleKey) {
					for _, user := range group.Users {
						existing[user] = true
					}
				}
			}
		}
	}
	newUsers := []string{}
	for _, user := range users {
		if !existing[user] {
			newUsers = append(newUsers, user)
		}
	}
	if len(newUsers) > 0 {
		candidates, err := l.ProjectCollaborationCandidates(projectID, businessID)
		if err != nil {
			return err
		}
		canonical, _ := rolecatalog.CanonicalKey(roleKey)
		allowed := map[string]bool{}
		for _, person := range candidates.People {
			if strings.EqualFold(person.RoleKey, canonical) {
				allowed[person.UserID] = true
			}
		}
		for _, user := range newUsers {
			if !allowed[user] {
				return fmt.Errorf("user is not in the selected business and role")
			}
		}
	}
	return r.ReplaceRole(l.ctx, projectID, businessID, roleKey, users)
}

// Lock the project row before changing either representation of its collaborators.
func (l *LifecycleAPILogic) withProjectCollaborationWrite(projectID string, write func(*gorm.DB, repo.ProjectRecord) error) error {
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		var project repo.ProjectRecord
		err := tx.Table("projects").Select("business_id, lead_business_id").
			Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", projectID).Take(&project).Error
		if err != nil {
			return err
		}
		return write(tx, project)
	})
}

func (l *LifecycleAPILogic) syncProjectCollaborationLinks(tx *gorm.DB, projectID string, linkedIDs, collaborativeIDs []string) error {
	store := repo.NewProjectCollaborationRepository(tx)
	existing := []string{}
	if err := tx.Table("project_collaboration_businesses").Where("project_id = ?", projectID).Pluck("business_id", &existing).Error; err != nil {
		return err
	}
	desired := make(map[string]bool, len(collaborativeIDs))
	for _, businessID := range collaborativeIDs {
		desired[businessID] = true
	}
	links := repo.NewBusinessLinkRepository(tx)
	previous, err := links.GetProjectBusinessIDs(l.ctx, projectID)
	if err != nil {
		return err
	}
	linkedBefore := make(map[string]bool, len(previous))
	for _, businessID := range previous {
		linkedBefore[businessID] = true
	}
	linkedAfter := make(map[string]bool, len(linkedIDs))
	for _, businessID := range linkedIDs {
		linkedAfter[businessID] = true
	}
	present := make(map[string]bool, len(existing))
	for _, businessID := range existing {
		present[businessID] = true
		if !desired[businessID] {
			// A legacy member-only line could not have been seen or removed in the sidebar.
			if !linkedBefore[businessID] && !linkedAfter[businessID] {
				linkedIDs = append(linkedIDs, businessID)
				continue
			}
			if err := store.DeleteBusiness(l.ctx, projectID, businessID); err != nil {
				return err
			}
		}
	}
	var people []repo.ResourcePoolPerson
	for _, businessID := range collaborativeIDs {
		if present[businessID] {
			continue
		}
		if people == nil && l.svcCtx.ResourcePoolPeopleRepo != nil {
			result, err := l.collaborationResourcePoolPeople(tx)
			if err != nil {
				return err
			}
			people = append([]repo.ResourcePoolPerson{}, result.List...)
		}
		var business struct{ Name string }
		if err := tx.Table("business").Select("name").Where("id = ?", businessID).Take(&business).Error; err != nil {
			return err
		}
		if err := store.AddBusiness(l.ctx, projectID, businessID, collaborationOwnerGroups(businessID, people), business.Name); err != nil {
			return err
		}
	}
	return links.ReplaceProjectBusinesses(l.ctx, projectID, linkedIDs)
}
