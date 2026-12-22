package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrRoleAssignmentNotFound      = errors.New("role assignment not found")
	ErrRoleAssignmentAlreadyExists = errors.New("role assignment already exists")
	ErrRoleAssignmentRepositoryNotConfigured = errors.New("role assignment repository is not configured")
)

// RoleAssignmentRepository 角色授权仓库接口
type RoleAssignmentRepository interface {
	List(ctx context.Context, filter RoleAssignmentListFilter) ([]RoleAssignmentWithUser, int64, error)
	Create(ctx context.Context, input CreateRoleAssignmentInput) (RoleAssignmentRecord, error)
	Delete(ctx context.Context, id string) error
	ListByUserID(ctx context.Context, userID string) ([]RoleAssignmentRecord, error)
}

// RoleAssignmentListFilter 角色授权列表过滤条件
type RoleAssignmentListFilter struct {
	UserID     string // 通过 user_group_members 间接过滤
	RoleType   string
	ResourceID string
	Offset     int
	Limit      int
}

// CreateRoleAssignmentInput 创建角色授权输入
type CreateRoleAssignmentInput struct {
	RoleType    string
	ResourceID  string
	UserGroupID string
	ExpiresAt   sql.NullTime
	GrantedBy   string
}

// RoleAssignmentRecord 角色授权记录（表无 user_id 字段）
type RoleAssignmentRecord struct {
	ID          string
	RoleType    string
	ResourceID  sql.NullString
	UserGroupID sql.NullString
	GrantedBy   string
	GrantedAt   time.Time
	ExpiresAt   sql.NullTime
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   sql.NullTime
}

// RoleAssignmentWithUser 带用户组信息的角色授权记录
type RoleAssignmentWithUser struct {
	RoleAssignmentRecord
	UserGroupName string
}

type sqlRoleAssignmentRepository struct {
	db *gorm.DB
}

// NewRoleAssignmentRepository 创建角色授权仓库
func NewRoleAssignmentRepository(db *gorm.DB) RoleAssignmentRepository {
	if db == nil {
		return nil
	}
	return &sqlRoleAssignmentRepository{db: db}
}

func (r *sqlRoleAssignmentRepository) List(ctx context.Context, filter RoleAssignmentListFilter) ([]RoleAssignmentWithUser, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrRoleAssignmentRepositoryNotConfigured
	}

	// 按用户 ID 过滤：通过 user_group_members 关联
	base := r.db.WithContext(ctx).Table("role_assignments ra").
		Joins("LEFT JOIN user_groups ug ON ug.id = ra.user_group_id AND ug.deleted_at IS NULL").
		Where("ra.deleted_at IS NULL")

	if userID := strings.TrimSpace(filter.UserID); userID != "" {
		base = base.Joins(
			`INNER JOIN user_group_members ugmf ON ugmf.user_group_id = ra.user_group_id AND ugmf.user_id = ? AND ugmf.deleted_at IS NULL`,
			userID,
		)
	}
	if roleType := strings.TrimSpace(filter.RoleType); roleType != "" {
		base = base.Where("ra.role_type = ?", roleType)
	}
	if resourceID := strings.TrimSpace(filter.ResourceID); resourceID != "" {
		base = base.Where("ra.resource_id = ?", resourceID)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]roleAssignmentListRow, 0)
	query := base.Select(`
		ra.id, ra.role_type, ra.resource_id, ra.user_group_id, ra.granted_by, ra.granted_at, ra.expires_at, ra.created_at, ra.updated_at,
		ug.name AS user_group_name
	`)
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Order("ra.granted_at DESC, ra.id DESC").Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]RoleAssignmentWithUser, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRoleAssignmentWithUser())
	}
	return result, total, nil
}

func (r *sqlRoleAssignmentRepository) Create(ctx context.Context, input CreateRoleAssignmentInput) (RoleAssignmentRecord, error) {
	if r == nil || r.db == nil {
		return RoleAssignmentRecord{}, ErrRoleAssignmentRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := roleAssignmentRecordRow{
		ID:          uuid.NewString(),
		RoleType:    strings.TrimSpace(input.RoleType),
		ResourceID:  nullString(strings.TrimSpace(input.ResourceID)),
		UserGroupID: nullString(strings.TrimSpace(input.UserGroupID)),
		GrantedBy:   strings.TrimSpace(input.GrantedBy),
		GrantedAt:   now,
		ExpiresAt:   input.ExpiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := r.db.WithContext(ctx).Table("role_assignments").Create(&row).Error; err != nil {
		return RoleAssignmentRecord{}, normalizeRoleAssignmentRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlRoleAssignmentRepository) Delete(ctx context.Context, id string) error {
	if r == nil || r.db == nil {
		return ErrRoleAssignmentRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).
		Table("role_assignments").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return normalizeRoleAssignmentRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRoleAssignmentNotFound
	}
	return nil
}

func (r *sqlRoleAssignmentRepository) ListByUserID(ctx context.Context, userID string) ([]RoleAssignmentRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrRoleAssignmentRepositoryNotConfigured
	}

	rows := make([]roleAssignmentRecordRow, 0)
	err := r.db.WithContext(ctx).
		Table("role_assignments ra").
		Joins(`INNER JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.user_id = ? AND ugm.deleted_at IS NULL`, strings.TrimSpace(userID)).
		Where("ra.deleted_at IS NULL").
		Select("ra.id, ra.role_type, ra.resource_id, ra.user_group_id, ra.granted_by, ra.granted_at, ra.expires_at, ra.created_at, ra.updated_at").
		Order("ra.granted_at DESC, ra.id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]RoleAssignmentRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

// Row types

type roleAssignmentRecordRow struct {
	ID          string         `gorm:"column:id"`
	RoleType    string         `gorm:"column:role_type"`
	ResourceID  sql.NullString `gorm:"column:resource_id"`
	UserGroupID sql.NullString `gorm:"column:user_group_id"`
	GrantedBy   string         `gorm:"column:granted_by"`
	GrantedAt   time.Time      `gorm:"column:granted_at"`
	ExpiresAt   sql.NullTime   `gorm:"column:expires_at"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
	DeletedAt   sql.NullTime   `gorm:"column:deleted_at"`
}

func (roleAssignmentRecordRow) TableName() string {
	return "role_assignments"
}

func (r roleAssignmentRecordRow) toRecord() RoleAssignmentRecord {
	return RoleAssignmentRecord{
		ID:          r.ID,
		RoleType:    r.RoleType,
		ResourceID:  r.ResourceID,
		UserGroupID: r.UserGroupID,
		GrantedBy:   r.GrantedBy,
		GrantedAt:   r.GrantedAt,
		ExpiresAt:   r.ExpiresAt,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		DeletedAt:   r.DeletedAt,
	}
}

type roleAssignmentListRow struct {
	ID            string         `gorm:"column:id"`
	RoleType      string         `gorm:"column:role_type"`
	ResourceID    sql.NullString `gorm:"column:resource_id"`
	UserGroupID   sql.NullString `gorm:"column:user_group_id"`
	GrantedBy     string         `gorm:"column:granted_by"`
	GrantedAt     time.Time      `gorm:"column:granted_at"`
	ExpiresAt     sql.NullTime   `gorm:"column:expires_at"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	UserGroupName string         `gorm:"column:user_group_name"`
}

func (r roleAssignmentListRow) toRoleAssignmentWithUser() RoleAssignmentWithUser {
	return RoleAssignmentWithUser{
		RoleAssignmentRecord: RoleAssignmentRecord{
			ID:          r.ID,
			RoleType:    r.RoleType,
			ResourceID:  r.ResourceID,
			UserGroupID: r.UserGroupID,
			GrantedBy:   r.GrantedBy,
			GrantedAt:   r.GrantedAt,
			ExpiresAt:   r.ExpiresAt,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
		},
		UserGroupName: r.UserGroupName,
	}
}

func normalizeRoleAssignmentRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrRoleAssignmentNotFound
	}
	return err
}
