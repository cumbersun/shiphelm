package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func resolveBusinessTableNameForJoin(db *gorm.DB) string {
	return "business"
}

var (
	ErrBusinessUserGroupPermissionRepoNotConfigured = errors.New("business user group permission repository is not configured")
	ErrGroupBusinessNotLeaf                         = errors.New("请绑定当前空间内启用中的最后一级业务线")
)

// UserGroupBusinessPermissionOut 用户组与业务线绑定（读模型，用于 API 组装）

type UserGroupBusinessPermissionOut struct {
	BusinessID          string
	BusinessName        string
	ParentBusinessID    string
	ParentBusinessName  string
	PermissionGroupID   string
	PermissionGroupName string
}

// UserGroupBusinessBinding 写入 business_user_group_permissions 的一行（每条业务线可单独指定权限组）
type UserGroupBusinessBinding struct {
	BusinessID        string
	PermissionGroupID string // 空则 permission_group_id 写 NULL（需库列可空）
}

// BusinessUserGroupPermissionRepository 业务线 × 用户组 × 权限组（business_user_group_permissions）写读
type BusinessUserGroupPermissionRepository interface {
	// ReplaceBindings 软删该用户组下未删除的旧行后按 bindings 插入；bindings 为空则仅清空绑定。
	ReplaceBindings(ctx context.Context, tx *gorm.DB, userGroupID string, bindings []UserGroupBusinessBinding, grantedBy string) error
	// SoftDeleteByUserGroupID 软删指定用户组下所有绑定（用户组被删除时调用）
	SoftDeleteByUserGroupID(ctx context.Context, db *gorm.DB, userGroupID string) error
	// ListWithDetailsByUserGroupIDs 批量查询绑定并 JOIN 业务线名、权限组名
	ListWithDetailsByUserGroupIDs(ctx context.Context, db *gorm.DB, userGroupIDs []string) (map[string][]UserGroupBusinessPermissionOut, error)
	// CountBusinessesInSpace 校验 businessIDs 均属于 space_business 中该 space
	CountBusinessesInSpace(ctx context.Context, db *gorm.DB, spaceID string, businessIDs []string) (int64, error)
	// CountActiveLeafBusinessesInSpace 统计其中属于该空间、启用、且没有启用子级的业务线数量。
	CountActiveLeafBusinessesInSpace(ctx context.Context, db *gorm.DB, spaceID string, businessIDs []string) (int64, error)
}

type sqlBusinessUserGroupPermissionRepository struct {
	db *gorm.DB
}

// NewBusinessUserGroupPermissionRepository 使用与 UserGroupRepo 相同的 GORM 连接，便于同事务
func NewBusinessUserGroupPermissionRepository(db *gorm.DB) BusinessUserGroupPermissionRepository {
	if db == nil {
		return nil
	}
	return &sqlBusinessUserGroupPermissionRepository{db: db}
}

func (r *sqlBusinessUserGroupPermissionRepository) dbOr(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return r.db
}

func nullStringSQL(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func dedupeNonEmptyUUIDStrings(ids []string) []string {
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

func (r *sqlBusinessUserGroupPermissionRepository) ReplaceBindings(ctx context.Context, tx *gorm.DB, userGroupID string, bindings []UserGroupBusinessBinding, grantedBy string) error {
	if r == nil || r.db == nil {
		return ErrBusinessUserGroupPermissionRepoNotConfigured
	}
	db := r.dbOr(tx)
	ugID := strings.TrimSpace(userGroupID)
	if ugID == "" {
		return fmt.Errorf("user group id is required")
	}
	// 按 business_id 去重，保留首次出现的权限组。
	desired := make(map[string]string, len(bindings))
	order := make([]string, 0, len(bindings))
	for _, b := range bindings {
		bid := strings.TrimSpace(b.BusinessID)
		if bid == "" {
			continue
		}
		if _, ok := desired[bid]; ok {
			continue
		}
		desired[bid] = strings.TrimSpace(b.PermissionGroupID)
		order = append(order, bid)
	}

	var existing []bugpActiveBindingRow
	if err := db.WithContext(ctx).Table("business_user_group_permissions").
		Select("id, business_id, permission_group_id").
		Where("user_group_id = ? AND deleted_at IS NULL", ugID).
		Order("created_at ASC, id ASC").
		Scan(&existing).Error; err != nil {
		return fmt.Errorf("load active business bindings: %w", err)
	}
	deleteIDs, insertBindings := diffBusinessBindings(existing, desired, order)
	now := time.Now().UTC()
	if len(deleteIDs) > 0 {
		if err := db.WithContext(ctx).Table("business_user_group_permissions").
			Where("id IN ?", deleteIDs).
			Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
			return fmt.Errorf("soft delete changed business bindings: %w", err)
		}
	}

	grantBy := strings.TrimSpace(grantedBy)
	for _, b := range insertBindings {
		var pgNull sql.NullString
		if b.PermissionGroupID != "" {
			pgNull = sql.NullString{String: b.PermissionGroupID, Valid: true}
		}
		row := bugpInsertRow{
			ID:                uuid.NewString(),
			BusinessID:        b.BusinessID,
			UserGroupID:       ugID,
			PermissionGroupID: pgNull,
			GrantedBy:         nullStringSQL(grantBy),
			GrantedAt:         now,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		if err := db.WithContext(ctx).Create(&row).Error; err != nil {
			return fmt.Errorf("insert business_user_group_permissions: %w", err)
		}
	}
	return nil
}

type bugpActiveBindingRow struct {
	ID                string
	BusinessID        string
	PermissionGroupID sql.NullString
}

func diffBusinessBindings(existing []bugpActiveBindingRow, desired map[string]string, order []string) ([]string, []UserGroupBusinessBinding) {
	deleteIDs := make([]string, 0)
	satisfied := make(map[string]bool, len(desired))
	for _, row := range existing {
		businessID := strings.TrimSpace(row.BusinessID)
		permissionGroupID := ""
		if row.PermissionGroupID.Valid {
			permissionGroupID = strings.TrimSpace(row.PermissionGroupID.String)
		}
		desiredPermissionGroupID, wanted := desired[businessID]
		if wanted && !satisfied[businessID] && permissionGroupID == desiredPermissionGroupID {
			satisfied[businessID] = true
			continue
		}
		deleteIDs = append(deleteIDs, row.ID)
	}
	insertBindings := make([]UserGroupBusinessBinding, 0)
	for _, businessID := range order {
		if satisfied[businessID] {
			continue
		}
		insertBindings = append(insertBindings, UserGroupBusinessBinding{
			BusinessID: businessID, PermissionGroupID: desired[businessID],
		})
	}
	return deleteIDs, insertBindings
}

type bugpInsertRow struct {
	ID                string         `gorm:"column:id"`
	BusinessID        string         `gorm:"column:business_id"`
	UserGroupID       string         `gorm:"column:user_group_id"`
	PermissionGroupID sql.NullString `gorm:"column:permission_group_id"`
	GrantedBy         sql.NullString `gorm:"column:granted_by"`
	GrantedAt         time.Time      `gorm:"column:granted_at"`
	CreatedAt         time.Time      `gorm:"column:created_at"`
	UpdatedAt         time.Time      `gorm:"column:updated_at"`
}

func (bugpInsertRow) TableName() string {
	return "business_user_group_permissions"
}

func (r *sqlBusinessUserGroupPermissionRepository) softDeleteActiveByUserGroupID(ctx context.Context, db *gorm.DB, userGroupID string) error {
	res := db.WithContext(ctx).
		Table("business_user_group_permissions").
		Where("user_group_id = ? AND deleted_at IS NULL", userGroupID).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
		})
	return res.Error
}

func (r *sqlBusinessUserGroupPermissionRepository) SoftDeleteByUserGroupID(ctx context.Context, db *gorm.DB, userGroupID string) error {
	if r == nil || r.db == nil {
		return ErrBusinessUserGroupPermissionRepoNotConfigured
	}
	d := db
	if d == nil {
		d = r.db
	}
	return r.softDeleteActiveByUserGroupID(ctx, d, strings.TrimSpace(userGroupID))
}

func (r *sqlBusinessUserGroupPermissionRepository) CountBusinessesInSpace(ctx context.Context, db *gorm.DB, spaceID string, businessIDs []string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrBusinessUserGroupPermissionRepoNotConfigured
	}
	d := r.dbOr(db)
	sid := strings.TrimSpace(spaceID)
	ids := dedupeNonEmptyUUIDStrings(businessIDs)
	if sid == "" || len(ids) == 0 {
		return 0, nil
	}
	var n int64
	err := d.WithContext(ctx).
		Table("space_business").
		Where("space_id = ? AND business_id IN ? AND deleted_at IS NULL", sid, ids).
		Count(&n).Error
	return n, err
}

func (r *sqlBusinessUserGroupPermissionRepository) CountActiveLeafBusinessesInSpace(ctx context.Context, db *gorm.DB, spaceID string, businessIDs []string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrBusinessUserGroupPermissionRepoNotConfigured
	}
	d := r.dbOr(db)
	sid := strings.TrimSpace(spaceID)
	ids := dedupeNonEmptyUUIDStrings(businessIDs)
	if sid == "" || len(ids) == 0 {
		return 0, nil
	}
	var n int64
	err := d.WithContext(ctx).
		Table("business AS b").
		Joins("JOIN space_business AS sb ON sb.business_id = b.id AND sb.deleted_at IS NULL AND sb.space_id = ?", sid).
		Where("b.id IN ? AND b.deleted_at IS NULL AND b.status = ?", ids, "ACTIVE").
		Where(`NOT EXISTS (
			SELECT 1 FROM business AS child
			WHERE child.parent_id = b.id AND child.deleted_at IS NULL AND child.status = ?
		)`, "ACTIVE").
		Distinct("b.id").
		Count(&n).Error
	return n, err
}

type bugpDetailScan struct {
	UserGroupID         string         `gorm:"column:user_group_id"`
	BusinessID          string         `gorm:"column:business_id"`
	BusinessName        string         `gorm:"column:business_name"`
	ParentBusinessID    sql.NullString `gorm:"column:parent_business_id"`
	ParentBusinessName  sql.NullString `gorm:"column:parent_business_name"`
	PermissionGroupID   sql.NullString `gorm:"column:permission_group_id"`
	PermissionGroupName sql.NullString `gorm:"column:permission_group_name"`
}

func (r *sqlBusinessUserGroupPermissionRepository) ListWithDetailsByUserGroupIDs(ctx context.Context, db *gorm.DB, userGroupIDs []string) (map[string][]UserGroupBusinessPermissionOut, error) {
	out := make(map[string][]UserGroupBusinessPermissionOut)
	if r == nil || r.db == nil {
		return nil, ErrBusinessUserGroupPermissionRepoNotConfigured
	}
	d := r.dbOr(db)
	ids := dedupeNonEmptyUUIDStrings(userGroupIDs)
	for _, id := range ids {
		out[id] = nil
	}
	if len(ids) == 0 {
		return out, nil
	}

	businessTable := resolveBusinessTableNameForJoin(d)
	var rows []bugpDetailScan
	err := d.WithContext(ctx).Table("business_user_group_permissions bugp").
		Select(`bugp.user_group_id, bugp.business_id, b.name AS business_name,
			parent.id AS parent_business_id, parent.name AS parent_business_name,
			bugp.permission_group_id, pg.name AS permission_group_name`).
		Joins(fmt.Sprintf("JOIN %s b ON b.id = bugp.business_id AND b.deleted_at IS NULL", businessTable)).
		Joins(fmt.Sprintf("LEFT JOIN %s parent ON parent.id = b.parent_id AND parent.deleted_at IS NULL", businessTable)).
		Joins("LEFT JOIN permission_groups pg ON pg.id = bugp.permission_group_id AND pg.deleted_at IS NULL").
		Where("bugp.user_group_id IN ? AND bugp.deleted_at IS NULL", ids).
		Order("bugp.business_id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		ug := strings.TrimSpace(row.UserGroupID)
		if ug == "" {
			continue
		}
		item := UserGroupBusinessPermissionOut{
			BusinessID:   strings.TrimSpace(row.BusinessID),
			BusinessName: strings.TrimSpace(row.BusinessName),
		}
		if row.ParentBusinessID.Valid {
			item.ParentBusinessID = strings.TrimSpace(row.ParentBusinessID.String)
		}
		if row.ParentBusinessName.Valid {
			item.ParentBusinessName = strings.TrimSpace(row.ParentBusinessName.String)
		}
		if row.PermissionGroupID.Valid {
			item.PermissionGroupID = strings.TrimSpace(row.PermissionGroupID.String)
		}
		if row.PermissionGroupName.Valid {
			item.PermissionGroupName = strings.TrimSpace(row.PermissionGroupName.String)
		}
		out[ug] = append(out[ug], item)
	}
	return out, nil
}
