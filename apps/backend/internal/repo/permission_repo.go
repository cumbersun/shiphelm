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
	ErrPermissionGroupNotFound      = errors.New("permission group not found")
	ErrPermissionGroupAlreadyExists = errors.New("permission group already exists")
	ErrPermissionItemNotFound       = errors.New("permission item not found")
	ErrPermissionItemAlreadyExists  = errors.New("permission item already exists")
	ErrPermissionGroupItemNotFound  = errors.New("permission group item not found")
	ErrPermissionRepositoryNotConfigured = errors.New("permission repository is not configured")
)

// PermissionRepository 权限仓库接口
type PermissionRepository interface {
	// 权限组管理
	ListPermissionGroups(ctx context.Context, filter PermissionGroupListFilter) ([]PermissionGroupRecord, int64, error)
	CreatePermissionGroup(ctx context.Context, input CreatePermissionGroupInput) (PermissionGroupRecord, error)
	GetPermissionGroup(ctx context.Context, id string) (PermissionGroupRecord, error)
	UpdatePermissionGroup(ctx context.Context, input UpdatePermissionGroupInput) (PermissionGroupRecord, error)
	DeletePermissionGroup(ctx context.Context, id string) error
	GetPermissionItemCount(ctx context.Context, groupID string) (int64, error)
	ListPermissionGroupItems(ctx context.Context, groupID string) ([]PermissionGroupItemRecord, error)
	
	// 权限项管理
	ListPermissionItems(ctx context.Context, filter PermissionItemListFilter) ([]PermissionItemRecord, int64, error)
	GetPermissionItem(ctx context.Context, id string) (PermissionItemRecord, error)
	
	// 权限组与权限项关联
	AddPermissionItemToGroup(ctx context.Context, groupID, permissionItemID string) error
	RemovePermissionItemFromGroup(ctx context.Context, groupID, permissionItemID string) error
}

// PermissionGroupListFilter 权限组列表过滤条件
type PermissionGroupListFilter struct {
	GroupType     string
	Category      string
	OperationType string
	Offset        int
	Limit         int
}

// PermissionItemListFilter 权限项列表过滤条件
type PermissionItemListFilter struct {
	ResourceType  string
	OperationType string
	Offset        int
	Limit         int
}

// CreatePermissionGroupInput 创建权限组输入
type CreatePermissionGroupInput struct {
	GroupKey      string
	Name          string
	GroupType     string
	Category      string
	OperationType string
	Description   string
	CreatedBy     string
}

// UpdatePermissionGroupInput 更新权限组输入
type UpdatePermissionGroupInput struct {
	ID          string
	Name        string
	Description string
	UpdatedBy   string
}

// PermissionGroupRecord 权限组记录
type PermissionGroupRecord struct {
	ID            string
	GroupKey      string
	Name          string
	GroupType     string
	Category      sql.NullString
	OperationType sql.NullString
	Description   string
	CreatedBy     string
	UpdatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     sql.NullTime
}

// PermissionItemRecord 权限项记录
type PermissionItemRecord struct {
	ID            string
	ItemKey       string
	Name          string
	APIPath       string
	HTTPMethod    string
	ResourceType  string
	OperationType string
	Description   string
	CreatedBy     string
	UpdatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     sql.NullTime
}

// PermissionGroupItemRecord 权限组与权限项关联记录
type PermissionGroupItemRecord struct {
	ID               string
	GroupID          string
	PermissionItemID string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// PermissionItemWithGroup 带权限组信息的权限项
type PermissionItemWithGroup struct {
	PermissionItemRecord
	GroupKey string
	GroupName string
}

type sqlPermissionRepository struct {
	db *gorm.DB
}

// NewPermissionRepository 创建权限仓库
func NewPermissionRepository(db *gorm.DB) PermissionRepository {
	if db == nil {
		return nil
	}
	return &sqlPermissionRepository{db: db}
}

func (r *sqlPermissionRepository) ListPermissionGroups(ctx context.Context, filter PermissionGroupListFilter) ([]PermissionGroupRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrPermissionRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("permission_groups").Where("deleted_at IS NULL")
	
	if groupType := strings.TrimSpace(filter.GroupType); groupType != "" {
		base = base.Where("group_type = ?", groupType)
	}
	if category := strings.TrimSpace(filter.Category); category != "" {
		base = base.Where("category = ?", category)
	}
	if operationType := strings.TrimSpace(filter.OperationType); operationType != "" {
		base = base.Where("operation_type = ?", operationType)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]permissionGroupRow, 0)
	query := base.Select("id, group_key, name, group_type, category, operation_type, description, created_by, updated_by, created_at, updated_at").
		Order("created_at DESC, id DESC")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]PermissionGroupRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlPermissionRepository) CreatePermissionGroup(ctx context.Context, input CreatePermissionGroupInput) (PermissionGroupRecord, error) {
	if r == nil || r.db == nil {
		return PermissionGroupRecord{}, ErrPermissionRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := permissionGroupRow{
		ID:            uuid.NewString(),
		GroupKey:      strings.TrimSpace(input.GroupKey),
		Name:          strings.TrimSpace(input.Name),
		GroupType:     strings.TrimSpace(input.GroupType),
		Category:      nullString(strings.TrimSpace(input.Category)),
		OperationType: nullString(strings.TrimSpace(input.OperationType)),
		Description:   strings.TrimSpace(input.Description),
		CreatedBy:     strings.TrimSpace(input.CreatedBy),
		UpdatedBy:     strings.TrimSpace(input.CreatedBy),
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := r.db.WithContext(ctx).Table("permission_groups").Create(&row).Error; err != nil {
		return PermissionGroupRecord{}, normalizePermissionGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlPermissionRepository) GetPermissionGroup(ctx context.Context, id string) (PermissionGroupRecord, error) {
	if r == nil || r.db == nil {
		return PermissionGroupRecord{}, ErrPermissionRepositoryNotConfigured
	}

	var row permissionGroupRow
	err := r.db.WithContext(ctx).
		Table("permission_groups").
		Select("id, group_key, name, group_type, category, operation_type, description, created_by, updated_by, created_at, updated_at").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return PermissionGroupRecord{}, normalizePermissionGroupRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlPermissionRepository) UpdatePermissionGroup(ctx context.Context, input UpdatePermissionGroupInput) (PermissionGroupRecord, error) {
	if r == nil || r.db == nil {
		return PermissionGroupRecord{}, ErrPermissionRepositoryNotConfigured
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

	err := r.db.WithContext(ctx).
		Table("permission_groups").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).
		Updates(updates).Error
	if err != nil {
		return PermissionGroupRecord{}, normalizePermissionGroupRepoError(err)
	}

	return r.GetPermissionGroup(ctx, input.ID)
}

func (r *sqlPermissionRepository) DeletePermissionGroup(ctx context.Context, id string) error {
	if r == nil || r.db == nil {
		return ErrPermissionRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).
		Table("permission_groups").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return normalizePermissionGroupRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrPermissionGroupNotFound
	}
	return nil
}

func (r *sqlPermissionRepository) GetPermissionItemCount(ctx context.Context, groupID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrPermissionRepositoryNotConfigured
	}

	var count int64
	err := r.db.WithContext(ctx).
		Table("permission_group_items").
		Where("group_id = ? AND deleted_at IS NULL", strings.TrimSpace(groupID)).
		Count(&count).Error
	return count, err
}

func (r *sqlPermissionRepository) ListPermissionGroupItems(ctx context.Context, groupID string) ([]PermissionGroupItemRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrPermissionRepositoryNotConfigured
	}

	rows := make([]permissionGroupItemRow, 0)
	err := r.db.WithContext(ctx).
		Table("permission_group_items").
		Select("id, group_id, permission_item_id, created_at, updated_at").
		Where("group_id = ? AND deleted_at IS NULL", strings.TrimSpace(groupID)).
		Order("created_at DESC, id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]PermissionGroupItemRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

func (r *sqlPermissionRepository) ListPermissionItems(ctx context.Context, filter PermissionItemListFilter) ([]PermissionItemRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrPermissionRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("permission_items").Where("deleted_at IS NULL")
	
	if resourceType := strings.TrimSpace(filter.ResourceType); resourceType != "" {
		base = base.Where("resource_type = ?", resourceType)
	}
	if operationType := strings.TrimSpace(filter.OperationType); operationType != "" {
		base = base.Where("operation_type = ?", operationType)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]permissionItemRow, 0)
	query := base.Select("id, item_key, name, api_path, http_method, resource_type, operation_type, description, created_by, updated_by, created_at, updated_at").
		Order("created_at DESC, id DESC")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]PermissionItemRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlPermissionRepository) GetPermissionItem(ctx context.Context, id string) (PermissionItemRecord, error) {
	if r == nil || r.db == nil {
		return PermissionItemRecord{}, ErrPermissionRepositoryNotConfigured
	}

	var row permissionItemRow
	err := r.db.WithContext(ctx).
		Table("permission_items").
		Select("id, item_key, name, api_path, http_method, resource_type, operation_type, description, created_by, updated_by, created_at, updated_at").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return PermissionItemRecord{}, normalizePermissionItemRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlPermissionRepository) AddPermissionItemToGroup(ctx context.Context, groupID, permissionItemID string) error {
	if r == nil || r.db == nil {
		return ErrPermissionRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := permissionGroupItemRow{
		ID:               uuid.NewString(),
		GroupID:          strings.TrimSpace(groupID),
		PermissionItemID: strings.TrimSpace(permissionItemID),
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := r.db.WithContext(ctx).Table("permission_group_items").Create(&row).Error; err != nil {
		return normalizePermissionGroupItemRepoError(err)
	}
	return nil
}

func (r *sqlPermissionRepository) RemovePermissionItemFromGroup(ctx context.Context, groupID, permissionItemID string) error {
	if r == nil || r.db == nil {
		return ErrPermissionRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).
		Table("permission_group_items").
		Where("group_id = ? AND permission_item_id = ? AND deleted_at IS NULL", 
			strings.TrimSpace(groupID), strings.TrimSpace(permissionItemID)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return normalizePermissionGroupItemRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrPermissionGroupItemNotFound
	}
	return nil
}

// Row types

type permissionGroupRow struct {
	ID            string         `gorm:"column:id"`
	GroupKey      string         `gorm:"column:group_key"`
	Name          string         `gorm:"column:name"`
	GroupType     string         `gorm:"column:group_type"`
	Category      sql.NullString `gorm:"column:category"`
	OperationType sql.NullString `gorm:"column:operation_type"`
	Description   string         `gorm:"column:description"`
	CreatedBy     string         `gorm:"column:created_by"`
	UpdatedBy     string         `gorm:"column:updated_by"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	DeletedAt     sql.NullTime   `gorm:"column:deleted_at"`
}

func (permissionGroupRow) TableName() string {
	return "permission_groups"
}

func (r permissionGroupRow) toRecord() PermissionGroupRecord {
	return PermissionGroupRecord{
		ID:            r.ID,
		GroupKey:      r.GroupKey,
		Name:          r.Name,
		GroupType:     r.GroupType,
		Category:      r.Category,
		OperationType: r.OperationType,
		Description:   r.Description,
		CreatedBy:     r.CreatedBy,
		UpdatedBy:     r.UpdatedBy,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
	}
}

type permissionItemRow struct {
	ID            string         `gorm:"column:id"`
	ItemKey       string         `gorm:"column:item_key"`
	Name          string         `gorm:"column:name"`
	APIPath       string         `gorm:"column:api_path"`
	HTTPMethod    string         `gorm:"column:http_method"`
	ResourceType  string         `gorm:"column:resource_type"`
	OperationType string         `gorm:"column:operation_type"`
	Description   string         `gorm:"column:description"`
	CreatedBy     string         `gorm:"column:created_by"`
	UpdatedBy     string         `gorm:"column:updated_by"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	DeletedAt     sql.NullTime   `gorm:"column:deleted_at"`
}

func (permissionItemRow) TableName() string {
	return "permission_items"
}

func (r permissionItemRow) toRecord() PermissionItemRecord {
	return PermissionItemRecord{
		ID:            r.ID,
		ItemKey:       r.ItemKey,
		Name:          r.Name,
		APIPath:       r.APIPath,
		HTTPMethod:    r.HTTPMethod,
		ResourceType:  r.ResourceType,
		OperationType: r.OperationType,
		Description:   r.Description,
		CreatedBy:     r.CreatedBy,
		UpdatedBy:     r.UpdatedBy,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
		DeletedAt:     r.DeletedAt,
	}
}

type permissionGroupItemRow struct {
	ID               string    `gorm:"column:id"`
	GroupID          string    `gorm:"column:group_id"`
	PermissionItemID string    `gorm:"column:permission_item_id"`
	CreatedAt        time.Time `gorm:"column:created_at"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
	DeletedAt        sql.NullTime `gorm:"column:deleted_at"`
}

func (permissionGroupItemRow) TableName() string {
	return "permission_group_items"
}

func (r permissionGroupItemRow) toRecord() PermissionGroupItemRecord {
	return PermissionGroupItemRecord{
		ID:               r.ID,
		GroupID:          r.GroupID,
		PermissionItemID: r.PermissionItemID,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

// Helper functions

func normalizePermissionGroupRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrPermissionGroupNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return ErrPermissionGroupAlreadyExists
		}
	}
	return err
}

func normalizePermissionItemRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrPermissionItemNotFound
	}
	return err
}

func normalizePermissionGroupItemRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrPermissionGroupItemNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return errors.New("permission item already exists in group")
		}
	}
	return err
}
