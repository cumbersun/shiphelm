package repo

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/rolecatalog"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCollaborationBusinessNotFound = errors.New("collaboration business not found")

type CollaborationUser struct {
	UserID    string `json:"userId"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}
type CollaborationRole struct {
	RoleKey     string              `json:"roleKey"`
	Users       []string            `json:"users"`
	UserDetails []CollaborationUser `json:"userDetails,omitempty"`
}
type CollaborationBusiness struct {
	BusinessID           string              `json:"businessId"`
	BusinessNameSnapshot string              `json:"businessNameSnapshot,omitempty"`
	CanEdit              bool                `json:"canEdit"`
	Roles                []CollaborationRole `json:"roles"`
}
type ProjectCollaborationRepository struct{ db *gorm.DB }

func NewProjectCollaborationRepository(db *gorm.DB) *ProjectCollaborationRepository {
	return &ProjectCollaborationRepository{db: db}
}

type collaborationRow struct {
	BusinessID           string
	BusinessNameSnapshot string
	Roles                string
}

func decodeCollaborationRoles(value string) ([]CollaborationRole, error) {
	var roles []CollaborationRole
	if err := json.Unmarshal([]byte(value), &roles); err != nil {
		return nil, err
	}
	if roles == nil {
		roles = []CollaborationRole{}
	}
	for i := range roles {
		if roles[i].Users == nil {
			roles[i].Users = []string{}
		}
	}
	return roles, nil
}

func (r *ProjectCollaborationRepository) List(ctx context.Context, projectID string) ([]CollaborationBusiness, error) {
	var rows []collaborationRow
	if err := r.db.WithContext(ctx).Table("project_collaboration_businesses").Select("business_id, business_name_snapshot, roles").Where("project_id = ?", projectID).Order("created_at, business_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	lines := make([]CollaborationBusiness, 0, len(rows))
	userIDs := []string{}
	for _, row := range rows {
		roles, err := decodeCollaborationRoles(row.Roles)
		if err != nil {
			return nil, err
		}
		for _, role := range roles {
			userIDs = append(userIDs, role.Users...)
		}
		lines = append(lines, CollaborationBusiness{BusinessID: row.BusinessID, BusinessNameSnapshot: row.BusinessNameSnapshot, Roles: roles})
	}
	if len(userIDs) == 0 {
		return lines, nil
	}
	var users []struct{ ID, Name, AvatarURL string }
	if err := r.db.WithContext(ctx).Table("users").Select("id, COALESCE(username, '') AS name, COALESCE(avatar_url, '') AS avatar_url").Where("id IN ?", userIDs).Scan(&users).Error; err != nil {
		return nil, err
	}
	byID := map[string]CollaborationUser{}
	for _, user := range users {
		byID[user.ID] = CollaborationUser{UserID: user.ID, Name: user.Name, AvatarURL: user.AvatarURL}
	}
	for i := range lines {
		for j := range lines[i].Roles {
			for _, id := range lines[i].Roles[j].Users {
				if user, ok := byID[id]; ok {
					lines[i].Roles[j].UserDetails = append(lines[i].Roles[j].UserDetails, user)
				}
			}
		}
	}
	return lines, nil
}

func (r *ProjectCollaborationRepository) AddBusiness(ctx context.Context, projectID, businessID string, roles []CollaborationRole, businessName ...string) error {
	if roles == nil {
		roles = []CollaborationRole{}
	}
	for i := range roles {
		if roles[i].Users == nil {
			roles[i].Users = []string{}
		}
		roles[i].UserDetails = nil
	}
	data, err := json.Marshal(roles)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	snapshot := ""
	if len(businessName) > 0 {
		snapshot = strings.TrimSpace(businessName[0])
	}
	return r.db.WithContext(ctx).Table("project_collaboration_businesses").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{"project_id": projectID, "business_id": businessID, "business_name_snapshot": snapshot, "roles": string(data), "created_at": now, "updated_at": now}).Error
}

func (r *ProjectCollaborationRepository) changeRole(ctx context.Context, projectID, businessID, roleKey string, users []string, remove, additive bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row collaborationRow
		err := tx.Table("project_collaboration_businesses").Clauses(clause.Locking{Strength: "UPDATE"}).Select("business_id, roles").Where("project_id = ? AND business_id = ?", projectID, businessID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCollaborationBusinessNotFound
		}
		if err != nil {
			return err
		}
		roles, err := decodeCollaborationRoles(row.Roles)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		clean := []string{}
		for _, user := range users {
			user = strings.TrimSpace(user)
			if user != "" && !seen[user] {
				seen[user] = true
				clean = append(clean, user)
			}
		}
		index := -1
		for i := range roles {
			if strings.EqualFold(roles[i].RoleKey, roleKey) || (additive && rolecatalog.SameRole(roles[i].RoleKey, roleKey)) {
				index = i
				break
			}
		}
		if remove {
			if index < 0 {
				return nil
			}
			roles = append(roles[:index], roles[index+1:]...)
		} else if index < 0 {
			roles = append(roles, CollaborationRole{RoleKey: roleKey, Users: clean})
		} else {
			if additive {
				roleKey = roles[index].RoleKey
				merged := append([]string{}, roles[index].Users...)
				for _, id := range clean {
					if !slices.Contains(merged, id) {
						merged = append(merged, id)
					}
				}
				clean = merged
			}
			before := append([]string(nil), roles[index].Users...)
			after := append([]string(nil), clean...)
			sort.Strings(before)
			sort.Strings(after)
			same := len(before) == len(after)
			if same {
				for i := range before {
					if before[i] != after[i] {
						same = false
						break
					}
				}
			}
			if same && roles[index].RoleKey == roleKey {
				return nil
			}
			roles[index].RoleKey = roleKey
			roles[index].Users = clean
		}
		data, err := json.Marshal(roles)
		if err != nil {
			return err
		}
		return tx.Table("project_collaboration_businesses").Where("project_id = ? AND business_id = ?", projectID, businessID).Updates(map[string]any{"roles": string(data), "updated_at": time.Now().UTC()}).Error
	})
}

func (r *ProjectCollaborationRepository) AddRoleMembers(ctx context.Context, projectID, businessID, roleKey string, users []string) error {
	return r.changeRole(ctx, projectID, businessID, roleKey, users, false, true)
}

func (r *ProjectCollaborationRepository) ReplaceRole(ctx context.Context, projectID, businessID, roleKey string, users []string) error {
	return r.changeRole(ctx, projectID, businessID, roleKey, users, false, false)
}
func (r *ProjectCollaborationRepository) DeleteRole(ctx context.Context, projectID, businessID, roleKey string) error {
	return r.changeRole(ctx, projectID, businessID, roleKey, nil, true, false)
}
func (r *ProjectCollaborationRepository) DeleteBusiness(ctx context.Context, projectID, businessID string) error {
	return r.db.WithContext(ctx).Table("project_collaboration_businesses").Where("project_id = ? AND business_id = ?", projectID, businessID).Delete(nil).Error
}

// AddLinkedBusiness writes the member configuration and the project property in one transaction.
func (r *ProjectCollaborationRepository) AddLinkedBusiness(ctx context.Context, projectID, businessID string, roles []CollaborationRole, name string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := NewProjectCollaborationRepository(tx).AddBusiness(ctx, projectID, businessID, roles, name); err != nil {
			return err
		}
		return tx.Table("project_business").Clauses(clause.OnConflict{DoNothing: true}).
			Create(&projectBusinessRow{ProjectID: projectID, BusinessID: businessID, CreatedAt: time.Now().UTC()}).Error
	})
}

func (r *ProjectCollaborationRepository) DeleteLinkedBusiness(ctx context.Context, projectID, businessID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := NewProjectCollaborationRepository(tx).DeleteBusiness(ctx, projectID, businessID); err != nil {
			return err
		}
		return tx.Table("project_business").Where("project_id = ? AND business_id = ?", projectID, businessID).Delete(nil).Error
	})
}
