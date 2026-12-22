package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/repo"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

const (
	spaceAdminUserGroupType = "SPACE_ADMIN"
	spaceAdminRoleType      = "SPACE_ADMIN"
)

// normalizeSpaceAdminUserIDs 去重、去空白。
func normalizeSpaceAdminUserIDs(ids []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func spaceAdminUserGroupDisplayName(spaceDisplayName string) string {
	const suffix = " · 空间管理员"
	base := strings.TrimSpace(spaceDisplayName)
	if base == "" {
		base = "空间"
	}
	maxBase := 200 - utf8.RuneCountInString(suffix)
	if maxBase < 1 {
		maxBase = 1
	}
	runes := []rune(base)
	if len(runes) > maxBase {
		base = string(runes[:maxBase])
	}
	return base + suffix
}

func createSpaceWithAdminsInTx(ctx context.Context, tx *gorm.DB, spaceIn repo.CreateSpaceInput, rawAdminUserIDs []string, grantedBy string) (repo.SpaceRecord, error) {
	spaceRepo := repo.NewSpaceRepository(tx)
	ugRepo := repo.NewUserGroupRepository(tx)
	raRepo := repo.NewRoleAssignmentRepository(tx)

	row, err := spaceRepo.Create(ctx, spaceIn)
	if err != nil {
		return repo.SpaceRecord{}, err
	}
	spaceID := strings.TrimSpace(row.ID)
	if spaceID == "" {
		return repo.SpaceRecord{}, fmt.Errorf("space id missing after create")
	}
	adminIDs := normalizeSpaceAdminUserIDs(rawAdminUserIDs)
	if err := createSpaceAdminGroupRoleAndMembers(ctx, ugRepo, raRepo, spaceID, row.Name, adminIDs, grantedBy); err != nil {
		return repo.SpaceRecord{}, err
	}
	return row, nil
}

func createSpaceAdminGroupRoleAndMembers(ctx context.Context, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, spaceID, spaceDisplayName string, adminUserIDs []string, grantedBy string) error {
	grp, err := ugRepo.Create(ctx, repo.CreateUserGroupInput{
		SpaceID:     spaceID,
		Name:        spaceAdminUserGroupDisplayName(spaceDisplayName),
		Description: "系统自动创建的空间管理员用户组",
		GroupType:   spaceAdminUserGroupType,
		CreatedBy:   grantedBy,
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("[space_admin_tx] 创建空间管理员组失败 spaceId=%s err=%v", spaceID, err)
		return fmt.Errorf("create space admin user group: %w", err)
	}
	_, err = raRepo.Create(ctx, repo.CreateRoleAssignmentInput{
		RoleType:    spaceAdminRoleType,
		ResourceID:  spaceID,
		UserGroupID: grp.ID,
		ExpiresAt:   sql.NullTime{},
		GrantedBy:   grantedBy,
	})
	if err != nil {
		logx.WithContext(ctx).Errorf("[space_admin_tx] 创建空间管理员授权失败 spaceId=%s err=%v", spaceID, err)
		return fmt.Errorf("create space admin role assignment: %w", err)
	}
	for _, uid := range adminUserIDs {
		_, err = ugRepo.AddMember(ctx, repo.AddUserGroupMemberInput{
			UserGroupID: grp.ID,
			UserID:      uid,
			JoinedBy:    grantedBy,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[space_admin_tx] 添加空间管理员成员失败 spaceId=%s userId=%s err=%v", spaceID, uid, err)
			return fmt.Errorf("add space admin member %s: %w", uid, err)
		}
	}
	return nil
}

func removeUserGroupMemberIfPresent(ctx context.Context, ugRepo repo.UserGroupRepository, groupID, userID string) error {
	err := ugRepo.RemoveMember(ctx, groupID, userID)
	if err == nil {
		return nil
	}
	if errors.Is(err, repo.ErrUserGroupMemberNotFound) {
		return nil
	}
	return err
}

func syncSpaceAdminMembersInTx(ctx context.Context, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, spaceID, spaceDisplayName string, desired []string, actor string) error {
	grp, err := ugRepo.GetSpaceAdminUserGroup(ctx, spaceID)
	if err != nil && !errors.Is(err, repo.ErrUserGroupNotFound) {
		logx.WithContext(ctx).Errorf("[space_admin_tx] 查询空间管理员组失败 spaceId=%s err=%v", spaceID, err)
		return fmt.Errorf("get space admin user group: %w", err)
	}
	if errors.Is(err, repo.ErrUserGroupNotFound) {
		if len(desired) == 0 {
			return nil
		}
		return createSpaceAdminGroupRoleAndMembers(ctx, ugRepo, raRepo, spaceID, spaceDisplayName, desired, actor)
	}
	groupID := grp.ID
	members, _, err := ugRepo.ListMembers(ctx, groupID, repo.MemberListFilter{Offset: 0, Limit: 0})
	if err != nil {
		logx.WithContext(ctx).Errorf("[space_admin_tx] 列出空间管理员成员失败 spaceId=%s err=%v", spaceID, err)
		return fmt.Errorf("list space admin members: %w", err)
	}
	current := make(map[string]struct{}, len(members))
	for _, m := range members {
		uid := strings.TrimSpace(m.UserID)
		if uid != "" {
			current[uid] = struct{}{}
		}
	}
	want := make(map[string]struct{}, len(desired))
	for _, uid := range desired {
		want[uid] = struct{}{}
	}
	for uid := range current {
		if _, ok := want[uid]; ok {
			continue
		}
		if err := removeUserGroupMemberIfPresent(ctx, ugRepo, groupID, uid); err != nil {
			logx.WithContext(ctx).Errorf("[space_admin_tx] 移除空间管理员成员失败 spaceId=%s userId=%s err=%v", spaceID, uid, err)
			return fmt.Errorf("remove space admin member %s: %w", uid, err)
		}
	}
	for uid := range want {
		if _, ok := current[uid]; ok {
			continue
		}
		_, err := ugRepo.AddMember(ctx, repo.AddUserGroupMemberInput{
			UserGroupID: groupID,
			UserID:      uid,
			JoinedBy:    actor,
		})
		if err != nil {
			logx.WithContext(ctx).Errorf("[space_admin_tx] 添加空间管理员成员失败 spaceId=%s userId=%s err=%v", spaceID, uid, err)
			return fmt.Errorf("add space admin member %s: %w", uid, err)
		}
	}
	return nil
}

func patchSpaceAndAdminsInTx(ctx context.Context, db *gorm.DB, update repo.UpdateSpaceInput, replaceSpaceAdmins bool, rawAdminUserIDs []string, actor string) (repo.SpaceRecord, error) {
	var out repo.SpaceRecord
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		spaceRepo := repo.NewSpaceRepository(tx)
		row, err := spaceRepo.Update(ctx, update)
		if err != nil {
			return err
		}
		out = row
		if replaceSpaceAdmins {
			ugRepo := repo.NewUserGroupRepository(tx)
			raRepo := repo.NewRoleAssignmentRepository(tx)
			desired := normalizeSpaceAdminUserIDs(rawAdminUserIDs)
			if err := syncSpaceAdminMembersInTx(ctx, ugRepo, raRepo, update.ID, row.Name, desired, actor); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
