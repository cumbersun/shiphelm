package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrUserGroupNotFound                = errors.New("user group not found")
	ErrUserGroupAlreadyExists           = errors.New("user group already exists")
	ErrUserGroupMemberNotFound          = errors.New("user group member not found")
	ErrUserGroupMemberAlreadyExists     = errors.New("user group member already exists")
	ErrUserGroupRepositoryNotConfigured = errors.New("user group repository is not configured")
)

// UserGroupRepository 用户组仓库接口
type UserGroupRepository interface {
	List(ctx context.Context, filter UserGroupListFilter) ([]UserGroupRecord, int64, error)
	Create(ctx context.Context, input CreateUserGroupInput) (UserGroupRecord, error)
	Get(ctx context.Context, id string) (UserGroupRecord, error)
	Update(ctx context.Context, input UpdateUserGroupInput) (UserGroupRecord, error)
	Delete(ctx context.Context, id string) error
	GetMemberCount(ctx context.Context, id string) (int64, error)

	// 成员管理
	ListMembers(ctx context.Context, userGroupID string, filter MemberListFilter) ([]UserGroupMemberWithUser, int64, error)
	AddMember(ctx context.Context, input AddUserGroupMemberInput) (UserGroupMemberRecord, error)
	RemoveMember(ctx context.Context, userGroupID, userID string) error
	GetMember(ctx context.Context, userGroupID, userID string) (UserGroupMemberRecord, error)

	// GetSpaceAdminUserGroup 返回某空间下最早创建的 SPACE_ADMIN 用户组（若存在多个则取最早一条）。
	GetSpaceAdminUserGroup(ctx context.Context, spaceID string) (UserGroupRecord, error)
	// GetSystemAdminUserGroup 返回系统级最早创建的 SYSTEM_ADMIN 用户组（space_id 为 NULL；若存在多个则取最早一条）。
	GetSystemAdminUserGroup(ctx context.Context) (UserGroupRecord, error)
	// ListSpaceAdminMembersBySpaceIDs 批量查询多个空间的空间管理员成员；key 为 space_id，无组或无成员时返回空切片。
	ListSpaceAdminMembersBySpaceIDs(ctx context.Context, spaceIDs []string) (map[string][]UserGroupMemberWithUser, error)
}

// UserGroupListFilter 用户组列表过滤条件
type UserGroupListFilter struct {
	SpaceID   string
	GroupType string
	Offset    int
	Limit     int
}

// MemberListFilter 成员列表过滤条件
type MemberListFilter struct {
	Offset int
	Limit  int
}

// CreateUserGroupInput 创建用户组输入
type CreateUserGroupInput struct {
	SpaceID     string
	Name        string
	Description string
	GroupType   string
	CreatedBy   string
}

// UpdateUserGroupInput 更新用户组输入
type UpdateUserGroupInput struct {
	ID          string
	Name        string
	Description string
	GroupType   string
	UpdatedBy   string
}

// AddUserGroupMemberInput 添加成员输入
type AddUserGroupMemberInput struct {
	UserGroupID string
	UserID      string
	JoinedBy    string
}

// UserGroupRecord 用户组记录
type UserGroupRecord struct {
	ID          string
	SpaceID     sql.NullString
	Name        string
	Description string
	GroupType   string
	CreatedBy   string
	UpdatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   sql.NullTime
}

// UserGroupMemberRecord 用户组成员记录
type UserGroupMemberRecord struct {
	ID          string
	UserGroupID string
	UserID      string
	JoinedBy    string
	JoinedAt    time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   sql.NullTime
}

// UserGroupMemberWithUser 带用户信息的成员记录
type UserGroupMemberWithUser struct {
	UserGroupMemberRecord
	UserKey      string
	Username     string
	AvatarURL    string
	Department   string
	JoinedByName string
}

type sqlUserGroupRepository struct {
	db *gorm.DB
}

// NewUserGroupRepository 创建用户组仓库
func NewUserGroupRepository(db *gorm.DB) UserGroupRepository {
	if db == nil {
		return nil
	}
	return &sqlUserGroupRepository{db: db}
}

func (r *sqlUserGroupRepository) GetSpaceAdminUserGroup(ctx context.Context, spaceID string) (UserGroupRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupRecord{}, ErrUserGroupRepositoryNotConfigured
	}
	sid := strings.TrimSpace(spaceID)
	if sid == "" {
		return UserGroupRecord{}, ErrUserGroupNotFound
	}
	var row userGroupRow
	err := r.db.WithContext(ctx).
		Table("user_groups").
		Select("id, space_id, name, description, group_type, created_by, updated_by, created_at, updated_at").
		Where("space_id = ? AND group_type = ? AND deleted_at IS NULL", sid, "SPACE_ADMIN").
		Order("created_at ASC, id ASC").
		Take(&row).Error
	if err != nil {
		return UserGroupRecord{}, normalizeUserGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlUserGroupRepository) GetSystemAdminUserGroup(ctx context.Context) (UserGroupRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupRecord{}, ErrUserGroupRepositoryNotConfigured
	}
	var row userGroupRow
	err := r.db.WithContext(ctx).
		Table("user_groups").
		Select("id, space_id, name, description, group_type, created_by, updated_by, created_at, updated_at").
		Where("space_id IS NULL AND group_type = ? AND deleted_at IS NULL", "SYSTEM_ADMIN").
		Order("created_at ASC, id ASC").
		Take(&row).Error
	if err != nil {
		return UserGroupRecord{}, normalizeUserGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlUserGroupRepository) ListSpaceAdminMembersBySpaceIDs(ctx context.Context, spaceIDs []string) (map[string][]UserGroupMemberWithUser, error) {
	out := make(map[string][]UserGroupMemberWithUser)
	if r == nil || r.db == nil {
		return nil, ErrUserGroupRepositoryNotConfigured
	}
	seen := make(map[string]struct{})
	norm := make([]string, 0, len(spaceIDs))
	for _, id := range spaceIDs {
		s := strings.TrimSpace(id)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		norm = append(norm, s)
		out[s] = nil
	}
	if len(norm) == 0 {
		return out, nil
	}

	type groupPick struct {
		ID        string `gorm:"column:id"`
		SpaceID   string `gorm:"column:space_id"`
		CreatedAt time.Time
	}
	var groupRows []groupPick
	err := r.db.WithContext(ctx).
		Table("user_groups").
		Select("id, space_id, created_at").
		Where("deleted_at IS NULL AND group_type = ? AND space_id IN ?", "SPACE_ADMIN", norm).
		Order("space_id ASC, created_at ASC, id ASC").
		Scan(&groupRows).Error
	if err != nil {
		return nil, err
	}
	spaceToGroup := make(map[string]string)
	for _, g := range groupRows {
		sid := strings.TrimSpace(g.SpaceID)
		if sid == "" {
			continue
		}
		if _, ok := spaceToGroup[sid]; !ok {
			spaceToGroup[sid] = g.ID
		}
	}
	if len(spaceToGroup) == 0 {
		for _, sid := range norm {
			out[sid] = []UserGroupMemberWithUser{}
		}
		return out, nil
	}
	groupIDs := make([]string, 0, len(spaceToGroup))
	for _, gid := range spaceToGroup {
		groupIDs = append(groupIDs, gid)
	}

	type batchMemberScan struct {
		SpaceID     string         `gorm:"column:space_id"`
		ID          string         `gorm:"column:id"`
		UserGroupID string         `gorm:"column:user_group_id"`
		UserID      string         `gorm:"column:user_id"`
		JoinedBy    string         `gorm:"column:joined_by"`
		JoinedAt    time.Time      `gorm:"column:joined_at"`
		CreatedAt   time.Time      `gorm:"column:created_at"`
		UpdatedAt   time.Time      `gorm:"column:updated_at"`
		UserKey     string         `gorm:"column:user_key"`
		Username    string         `gorm:"column:username"`
		AvatarURL   sql.NullString `gorm:"column:avatar_url"`
		Department  string         `gorm:"column:department"`
	}
	var rows []batchMemberScan
	q := r.db.WithContext(ctx).Table("user_group_members ugm").
		Joins("JOIN users u ON u.id = ugm.user_id").
		Joins("JOIN user_groups ug ON ug.id = ugm.user_group_id AND ug.deleted_at IS NULL").
		Where("ugm.user_group_id IN ? AND ugm.deleted_at IS NULL AND u.deleted_at IS NULL", groupIDs).
		Select("ug.space_id, ugm.id, ugm.user_group_id, ugm.user_id, ugm.joined_by, ugm.joined_at, ugm.created_at, ugm.updated_at, u.user_key, u.username, u.avatar_url, u.department").
		Order("ug.space_id ASC, ugm.joined_at DESC, ugm.id DESC")
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, sid := range norm {
		out[sid] = []UserGroupMemberWithUser{}
	}
	for _, row := range rows {
		sid := strings.TrimSpace(row.SpaceID)
		if sid == "" {
			continue
		}
		out[sid] = append(out[sid], UserGroupMemberWithUser{
			UserGroupMemberRecord: UserGroupMemberRecord{
				ID:          row.ID,
				UserGroupID: row.UserGroupID,
				UserID:      row.UserID,
				JoinedBy:    row.JoinedBy,
				JoinedAt:    row.JoinedAt,
				CreatedAt:   row.CreatedAt,
				UpdatedAt:   row.UpdatedAt,
			},
			UserKey:    row.UserKey,
			Username:   row.Username,
			AvatarURL:  strings.TrimSpace(row.AvatarURL.String),
			Department: row.Department,
		})
	}
	return out, nil
}

func (r *sqlUserGroupRepository) List(ctx context.Context, filter UserGroupListFilter) ([]UserGroupRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrUserGroupRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("user_groups").Where("deleted_at IS NULL")

	if spaceID := strings.TrimSpace(filter.SpaceID); spaceID != "" {
		base = base.Where("space_id = ?", spaceID)
	}
	if groupType := strings.TrimSpace(filter.GroupType); groupType != "" {
		base = base.Where("group_type = ?", groupType)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]userGroupRow, 0)
	query := base.Select("id, space_id, name, description, group_type, created_by, updated_by, created_at, updated_at").
		Order("created_at DESC, id DESC")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]UserGroupRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlUserGroupRepository) Create(ctx context.Context, input CreateUserGroupInput) (UserGroupRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupRecord{}, ErrUserGroupRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := userGroupRow{
		ID:          uuid.NewString(),
		SpaceID:     nullString(strings.TrimSpace(input.SpaceID)),
		Name:        strings.TrimSpace(input.Name),
		Description: strings.TrimSpace(input.Description),
		GroupType:   strings.TrimSpace(input.GroupType),
		CreatedBy:   strings.TrimSpace(input.CreatedBy),
		UpdatedBy:   strings.TrimSpace(input.CreatedBy),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := r.db.WithContext(ctx).Table("user_groups").Create(&row).Error; err != nil {
		return UserGroupRecord{}, normalizeUserGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlUserGroupRepository) Get(ctx context.Context, id string) (UserGroupRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupRecord{}, ErrUserGroupRepositoryNotConfigured
	}

	var row userGroupRow
	err := r.db.WithContext(ctx).
		Table("user_groups").
		Select("id, space_id, name, description, group_type, created_by, updated_by, created_at, updated_at").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return UserGroupRecord{}, normalizeUserGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlUserGroupRepository) Update(ctx context.Context, input UpdateUserGroupInput) (UserGroupRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupRecord{}, ErrUserGroupRepositoryNotConfigured
	}

	now := time.Now().UTC()
	updates := map[string]any{
		"updated_at": now,
		"updated_by": strings.TrimSpace(input.UpdatedBy),
	}

	if input.Name != "" {
		updates["name"] = strings.TrimSpace(input.Name)
	}
	if input.Description != "" {
		updates["description"] = strings.TrimSpace(input.Description)
	}
	if input.GroupType != "" {
		updates["group_type"] = strings.TrimSpace(input.GroupType)
	}

	err := r.db.WithContext(ctx).
		Table("user_groups").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).
		Updates(updates).Error
	if err != nil {
		return UserGroupRecord{}, normalizeUserGroupRepoError(err)
	}

	return r.Get(ctx, input.ID)
}

func (r *sqlUserGroupRepository) Delete(ctx context.Context, id string) error {
	if r == nil || r.db == nil {
		return ErrUserGroupRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).
		Table("user_groups").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return normalizeUserGroupRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrUserGroupNotFound
	}
	return nil
}

func (r *sqlUserGroupRepository) GetMemberCount(ctx context.Context, id string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrUserGroupRepositoryNotConfigured
	}

	var count int64
	err := r.db.WithContext(ctx).
		Table("user_group_members").
		Where("user_group_id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Count(&count).Error
	return count, err
}

func (r *sqlUserGroupRepository) ListMembers(ctx context.Context, userGroupID string, filter MemberListFilter) ([]UserGroupMemberWithUser, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrUserGroupRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("user_group_members ugm").
		Joins("JOIN users u ON u.id = ugm.user_id").
		Where("ugm.user_group_id = ? AND ugm.deleted_at IS NULL AND u.deleted_at IS NULL", strings.TrimSpace(userGroupID))

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]userGroupMemberWithUserRow, 0)
	query := base.Select("ugm.id, ugm.user_group_id, ugm.user_id, ugm.joined_by, ugm.joined_at, ugm.created_at, ugm.updated_at, u.user_key, u.username, u.avatar_url, u.department")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Order("ugm.joined_at DESC, ugm.id DESC").Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]UserGroupMemberWithUser, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

// purgeGhostSoftDeletedUserGroupMembers 在同对 (user_group_id, user_id) 已有有效成员时，物理删除残留的软删行。
// 解决：历史上曾出现多条同组同用户 Member 记录时，“有效行已存在→AddMember 早退”，你看到的另一条 deleted_at 仍非空看起来像“没变”。
func (r *sqlUserGroupRepository) purgeGhostSoftDeletedUserGroupMembers(ctx context.Context, groupID, userID string) error {
	if r == nil || r.db == nil {
		return ErrUserGroupRepositoryNotConfigured
	}
	res := r.db.WithContext(ctx).Exec(
		`DELETE FROM user_group_members WHERE user_group_id = ? AND user_id = ? AND deleted_at IS NOT NULL`,
		strings.TrimSpace(groupID), strings.TrimSpace(userID),
	)
	if res.Error != nil {
		return normalizeUserGroupMemberRepoError(res.Error)
	}
	return nil
}

// restoreSoftDeletedUserGroupMember 复活一条软删成员（deleted_at=NULL），再删掉同对内其余软删行。
// - 仅用一条复活：多条软删同一对时一次性 UPDATE 全开 NULL 会违反 uk_ugm_group_user（仅允许一条 deleted_at IS NULL）。
// - 使用 Exec 显式 SQL，避免 GORM Updates 对 NULL 的歧义。
func (r *sqlUserGroupRepository) restoreSoftDeletedUserGroupMember(ctx context.Context, groupID, userID, joinedBy string, now time.Time) (rowsAffected int64, err error) {
	if r == nil || r.db == nil {
		return 0, ErrUserGroupRepositoryNotConfigured
	}
	gid := strings.TrimSpace(groupID)
	uid := strings.TrimSpace(userID)
	jb := strings.TrimSpace(joinedBy)

	res := r.db.WithContext(ctx).Exec(`
UPDATE user_group_members AS ugm SET
	deleted_at = NULL,
	joined_by = ?,
	joined_at = ?,
	updated_at = ?
FROM (
	SELECT id FROM user_group_members
	WHERE user_group_id = ? AND user_id = ? AND deleted_at IS NOT NULL
	ORDER BY created_at ASC, id ASC
	LIMIT 1
) AS p
WHERE ugm.id = p.id
`, jb, now, now, gid, uid)
	if res.Error != nil {
		return 0, normalizeUserGroupMemberRepoError(res.Error)
	}
	if res.RowsAffected == 0 {
		return 0, nil
	}
	del := r.db.WithContext(ctx).Exec(`
DELETE FROM user_group_members
WHERE user_group_id = ? AND user_id = ? AND deleted_at IS NOT NULL
`, gid, uid)
	if del.Error != nil {
		return 0, normalizeUserGroupMemberRepoError(del.Error)
	}
	return res.RowsAffected, nil
}

func (r *sqlUserGroupRepository) AddMember(ctx context.Context, input AddUserGroupMemberInput) (UserGroupMemberRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupMemberRecord{}, ErrUserGroupRepositoryNotConfigured
	}

	groupID := strings.TrimSpace(input.UserGroupID)
	userID := strings.TrimSpace(input.UserID)
	joinedBy := strings.TrimSpace(input.JoinedBy)

	// 已存在有效成员则直接返回，避免再走插入分支触发 uk_ugm_group_user（含驱动未把 23505 解包为 pq.Error 的情况）。
	if rec, err := r.GetMember(ctx, groupID, userID); err == nil {
		if err := r.purgeGhostSoftDeletedUserGroupMembers(ctx, groupID, userID); err != nil {
			return UserGroupMemberRecord{}, err
		}
		return rec, nil
	} else if !errors.Is(err, ErrUserGroupMemberNotFound) {
		return UserGroupMemberRecord{}, err
	}

	now := time.Now().UTC()

	// 1) 优先“复活”软删记录：必须把 deleted_at 写成 SQL NULL，否则唯一约束/权限查询仍会视为非成员。
	n, err := r.restoreSoftDeletedUserGroupMember(ctx, groupID, userID, joinedBy, now)
	if err != nil {
		return UserGroupMemberRecord{}, err
	}
	if n > 0 {
		return r.GetMember(ctx, groupID, userID)
	}

	// 2) 无历史软删记录：插入新成员关系
	row := userGroupMemberRow{
		ID:          uuid.NewString(),
		UserGroupID: groupID,
		UserID:      userID,
		JoinedBy:    joinedBy,
		JoinedAt:    now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := r.db.WithContext(ctx).Table("user_group_members").Create(&row).Error; err != nil {
		norm := normalizeUserGroupMemberRepoError(err)
		// 并发情况下可能已存在（或已被复活）；兜底读取当前激活记录
		if errors.Is(norm, ErrUserGroupMemberAlreadyExists) {
			got, gerr := r.GetMember(ctx, groupID, userID)
			if gerr == nil {
				if err := r.purgeGhostSoftDeletedUserGroupMembers(ctx, groupID, userID); err != nil {
					return UserGroupMemberRecord{}, err
				}
				return got, nil
			}
			// 若激活记录不存在，再尝试复活一次（处理“存在软删 + 并发插入/复活”的竞态）
			rn, rerr := r.restoreSoftDeletedUserGroupMember(ctx, groupID, userID, joinedBy, now)
			if rerr != nil {
				return UserGroupMemberRecord{}, rerr
			}
			if rn > 0 {
				return r.GetMember(ctx, groupID, userID)
			}
		}
		return UserGroupMemberRecord{}, norm
	}
	return row.toRecord(), nil
}

func (r *sqlUserGroupRepository) RemoveMember(ctx context.Context, userGroupID, userID string) error {
	if r == nil || r.db == nil {
		return ErrUserGroupRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).
		Table("user_group_members").
		Where("user_group_id = ? AND user_id = ? AND deleted_at IS NULL",
			strings.TrimSpace(userGroupID), strings.TrimSpace(userID)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return normalizeUserGroupMemberRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrUserGroupMemberNotFound
	}
	return nil
}

func (r *sqlUserGroupRepository) GetMember(ctx context.Context, userGroupID, userID string) (UserGroupMemberRecord, error) {
	if r == nil || r.db == nil {
		return UserGroupMemberRecord{}, ErrUserGroupRepositoryNotConfigured
	}

	var row userGroupMemberRow
	err := r.db.WithContext(ctx).
		Table("user_group_members").
		Select("id, user_group_id, user_id, joined_by, joined_at, created_at, updated_at").
		Where("user_group_id = ? AND user_id = ? AND deleted_at IS NULL",
			strings.TrimSpace(userGroupID), strings.TrimSpace(userID)).
		Take(&row).Error
	if err != nil {
		return UserGroupMemberRecord{}, normalizeUserGroupMemberRepoError(err)
	}
	return row.toRecord(), nil
}

// Row types

type userGroupRow struct {
	ID          string         `gorm:"column:id"`
	SpaceID     sql.NullString `gorm:"column:space_id"`
	Name        string         `gorm:"column:name"`
	Description string         `gorm:"column:description"`
	GroupType   string         `gorm:"column:group_type"`
	CreatedBy   string         `gorm:"column:created_by"`
	UpdatedBy   string         `gorm:"column:updated_by"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
	DeletedAt   sql.NullTime   `gorm:"column:deleted_at"`
}

func (userGroupRow) TableName() string {
	return "user_groups"
}

func (r userGroupRow) toRecord() UserGroupRecord {
	return UserGroupRecord{
		ID:          r.ID,
		SpaceID:     r.SpaceID,
		Name:        r.Name,
		Description: r.Description,
		GroupType:   r.GroupType,
		CreatedBy:   r.CreatedBy,
		UpdatedBy:   r.UpdatedBy,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		DeletedAt:   r.DeletedAt,
	}
}

type userGroupMemberRow struct {
	ID          string       `gorm:"column:id"`
	UserGroupID string       `gorm:"column:user_group_id"`
	UserID      string       `gorm:"column:user_id"`
	JoinedBy    string       `gorm:"column:joined_by"`
	JoinedAt    time.Time    `gorm:"column:joined_at"`
	CreatedAt   time.Time    `gorm:"column:created_at"`
	UpdatedAt   time.Time    `gorm:"column:updated_at"`
	DeletedAt   sql.NullTime `gorm:"column:deleted_at"`
}

func (userGroupMemberRow) TableName() string {
	return "user_group_members"
}

func (r userGroupMemberRow) toRecord() UserGroupMemberRecord {
	return UserGroupMemberRecord{
		ID:          r.ID,
		UserGroupID: r.UserGroupID,
		UserID:      r.UserID,
		JoinedBy:    r.JoinedBy,
		JoinedAt:    r.JoinedAt,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		DeletedAt:   r.DeletedAt,
	}
}

type userGroupMemberWithUserRow struct {
	UserGroupMemberRow userGroupMemberRow `gorm:"embedded"`
	UserKey            string             `gorm:"column:user_key"`
	Username           string             `gorm:"column:username"`
	AvatarURL          sql.NullString     `gorm:"column:avatar_url"`
	Department         string             `gorm:"column:department"`
}

func (r userGroupMemberWithUserRow) toRecord() UserGroupMemberWithUser {
	return UserGroupMemberWithUser{
		UserGroupMemberRecord: r.UserGroupMemberRow.toRecord(),
		UserKey:               r.UserKey,
		Username:              r.Username,
		AvatarURL:             strings.TrimSpace(r.AvatarURL.String),
		Department:            r.Department,
	}
}

// Helper functions

func normalizeUserGroupRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrUserGroupNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return ErrUserGroupAlreadyExists
		}
	}
	// GORM + 部分驱动包装后 errors.As(*pq.Error) 可能失败，按 SQLSTATE / 约束名兜底
	if strings.Contains(err.Error(), "23505") && strings.Contains(err.Error(), "user_groups") {
		return ErrUserGroupAlreadyExists
	}
	return err
}

func normalizeUserGroupMemberRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrUserGroupMemberNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return ErrUserGroupMemberAlreadyExists
		}
	}
	// 部分驱动封装后 errors.As(*pq.Error) 失败，按 SQLSTATE / 约束名兜底
	msg := err.Error()
	if strings.Contains(msg, "23505") && (strings.Contains(msg, "user_group_members") || strings.Contains(msg, "uk_ugm_group_user")) {
		return ErrUserGroupMemberAlreadyExists
	}
	return err
}
