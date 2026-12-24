package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

var (
	ErrSystemAdminBootstrapperNotConfigured = errors.New("system admin bootstrapper not configured")
	ErrInvalidBootstrapAdminUserID          = errors.New("bootstrap admin user id is required")
)

// SystemAdminBootstrapper idempotently grants the platform SYSTEM_ADMIN role to an explicitly configured user.
type SystemAdminBootstrapper interface {
	EnsureSystemAdmin(ctx context.Context, userID string) (granted bool, err error)
}

type gormSystemAdminBootstrapper struct {
	db *gorm.DB
}

// NewSystemAdminBootstrapper creates a GORM-backed SystemAdminBootstrapper using the
// canonical user_groups + role_assignments + user_group_members authorization model.
func NewSystemAdminBootstrapper(db *gorm.DB) SystemAdminBootstrapper {
	if db == nil {
		return nil
	}
	return &gormSystemAdminBootstrapper{db: db}
}

func (b *gormSystemAdminBootstrapper) EnsureSystemAdmin(ctx context.Context, userID string) (bool, error) {
	if b == nil || b.db == nil {
		return false, ErrSystemAdminBootstrapperNotConfigured
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return false, ErrInvalidBootstrapAdminUserID
	}

	granted := false
	err := b.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existingCount int64
		if err := tx.Table("role_assignments ra").
			Joins("JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL").
			Where("ugm.user_id = ? AND ra.role_type = 'SYSTEM_ADMIN' AND ra.deleted_at IS NULL", uid).
			Count(&existingCount).Error; err != nil {
			return fmt.Errorf("check existing system admin role: %w", err)
		}
		if existingCount > 0 {
			return nil
		}

		ugRepo := NewUserGroupRepository(tx)
		raRepo := NewRoleAssignmentRepository(tx)

		grp, err := ugRepo.GetSystemAdminUserGroup(ctx)
		if errors.Is(err, ErrUserGroupNotFound) {
			grp, err = ugRepo.Create(ctx, CreateUserGroupInput{
				SpaceID:     "",
				Name:        "系统管理员组",
				Description: "系统自动创建的系统管理员用户组",
				GroupType:   "SYSTEM_ADMIN",
				CreatedBy:   uid,
			})
			if err != nil {
				return fmt.Errorf("create system admin group: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("load system admin group: %w", err)
		}

		var assignmentCount int64
		if err := tx.Table("role_assignments").
			Where("deleted_at IS NULL AND role_type = 'SYSTEM_ADMIN' AND user_group_id = ?", grp.ID).
			Count(&assignmentCount).Error; err != nil {
			return fmt.Errorf("check system admin role assignment: %w", err)
		}
		if assignmentCount == 0 {
			if _, err := raRepo.Create(ctx, CreateRoleAssignmentInput{
				RoleType:    "SYSTEM_ADMIN",
				ResourceID:  "",
				UserGroupID: grp.ID,
				ExpiresAt:   sql.NullTime{},
				GrantedBy:   uid,
			}); err != nil && !errors.Is(err, ErrRoleAssignmentAlreadyExists) {
				return fmt.Errorf("create system admin role assignment: %w", err)
			}
		}

		if _, err := ugRepo.AddMember(ctx, AddUserGroupMemberInput{
			UserGroupID: grp.ID,
			UserID:      uid,
			JoinedBy:    uid,
		}); err != nil && !errors.Is(err, ErrUserGroupMemberAlreadyExists) {
			return fmt.Errorf("add user to system admin group: %w", err)
		}

		granted = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return granted, nil
}
