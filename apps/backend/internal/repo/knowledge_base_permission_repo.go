package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	knowledgeBaseGrantTypeBusiness = "BUSINESS"
	knowledgeBaseGrantTypeUser     = "USER"
	knowledgeBasePermissionWrite   = "WRITE"
)

type GrantKnowledgeBaseWriterInput struct {
	KnowledgeBaseID string
	BusinessID      string
	UserIDs         []string
	GrantedBy       string
}

type RevokeKnowledgeBaseWriterInput struct {
	KnowledgeBaseID string
	UserIDs         []string
	RevokedBy       string
}

// RevokeKnowledgeBaseBusinessGrantInput 对称回收单个 BUSINESS grant。
// Idempotent：重复调用或无匹配行返回 (0, nil)。
type RevokeKnowledgeBaseBusinessGrantInput struct {
	KnowledgeBaseID string
	BusinessID      string
	RevokedBy       string
}

type KnowledgeBasePermissionRepository interface {
	GrantWriters(ctx context.Context, input GrantKnowledgeBaseWriterInput) error
	RevokeWriters(ctx context.Context, input RevokeKnowledgeBaseWriterInput) error

	// RevokeBusinessGrant 软删单条 BUSINESS grant；返回受影响行数。
	// 不影响同 (kb, business) 之外的其它记录，也不影响 USER grant。
	RevokeBusinessGrant(ctx context.Context, input RevokeKnowledgeBaseBusinessGrantInput) (int, error)

	// ListGrantedBusinessIDs 返回当前 active 的 BUSINESS grant 业务线 id 集合
	// （用于在 GrantKnowledgeBaseBusinessLines 等接口中做 desired vs current 的 diff）。
	ListGrantedBusinessIDs(ctx context.Context, knowledgeBaseID string) ([]string, error)
}

type KnowledgeBasePermissionIdentityRepository interface {
	ListUserEmails(ctx context.Context, userIDs []string) ([]string, error)
	ListBusinessUserEmails(ctx context.Context, businessID string) ([]string, error)
	GetUserEmailsByUserID(ctx context.Context, userIDs []string) (map[string]string, error)
}

type knowledgeBasePermissionRow struct {
	ID              string         `gorm:"column:id"`
	KnowledgeBaseID string         `gorm:"column:knowledge_base_id"`
	GrantType       string         `gorm:"column:grant_type"`
	BusinessID      sql.NullString `gorm:"column:business_id"`
	UserID          sql.NullString `gorm:"column:user_id"`
	Permission      string         `gorm:"column:permission"`
	CreatedAt       time.Time      `gorm:"column:created_at"`
	UpdatedAt       time.Time      `gorm:"column:updated_at"`
	CreatedBy       sql.NullString `gorm:"column:created_by"`
	UpdatedBy       sql.NullString `gorm:"column:updated_by"`
	DeletedAt       *time.Time     `gorm:"column:deleted_at"`
}

type sqlKnowledgeBasePermissionRepository struct {
	db *gorm.DB
}

func NewKnowledgeBasePermissionRepository(db *gorm.DB) KnowledgeBasePermissionRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeBasePermissionRepository{db: db}
}

func NewKnowledgeBasePermissionIdentityRepository(db *gorm.DB) KnowledgeBasePermissionIdentityRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeBasePermissionRepository{db: db}
}

func (r *sqlKnowledgeBasePermissionRepository) GrantWriters(ctx context.Context, input GrantKnowledgeBaseWriterInput) error {
	if r == nil || r.db == nil || strings.TrimSpace(input.KnowledgeBaseID) == "" {
		return nil
	}
	now := time.Now().UTC()
	actor := strings.TrimSpace(input.GrantedBy)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if businessID := strings.TrimSpace(input.BusinessID); businessID != "" {
			if err := grantKnowledgeBasePermission(ctx, tx, knowledgeBasePermissionRow{
				ID:              uuid.NewString(),
				KnowledgeBaseID: strings.TrimSpace(input.KnowledgeBaseID),
				GrantType:       knowledgeBaseGrantTypeBusiness,
				BusinessID:      sql.NullString{String: businessID, Valid: true},
				Permission:      knowledgeBasePermissionWrite,
				CreatedAt:       now,
				UpdatedAt:       now,
				CreatedBy:       nullablePermissionActor(actor),
				UpdatedBy:       nullablePermissionActor(actor),
			}); err != nil {
				return err
			}
		}
		for _, rawUserID := range dedupeNonEmptyUUIDStrings(input.UserIDs) {
			if err := grantKnowledgeBasePermission(ctx, tx, knowledgeBasePermissionRow{
				ID:              uuid.NewString(),
				KnowledgeBaseID: strings.TrimSpace(input.KnowledgeBaseID),
				GrantType:       knowledgeBaseGrantTypeUser,
				UserID:          sql.NullString{String: rawUserID, Valid: true},
				Permission:      knowledgeBasePermissionWrite,
				CreatedAt:       now,
				UpdatedAt:       now,
				CreatedBy:       nullablePermissionActor(actor),
				UpdatedBy:       nullablePermissionActor(actor),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *sqlKnowledgeBasePermissionRepository) RevokeWriters(ctx context.Context, input RevokeKnowledgeBaseWriterInput) error {
	if r == nil || r.db == nil || strings.TrimSpace(input.KnowledgeBaseID) == "" {
		return nil
	}
	ids := dedupeNonEmptyUUIDStrings(input.UserIDs)
	if len(ids) == 0 {
		return nil
	}
	now := time.Now().UTC()
	actor := nullablePermissionActor(input.RevokedBy)
	// 只 soft-delete grant_type=USER 的行；BUSINESS grant 永不被动（业务线下其他人不受影响）。
	return r.db.WithContext(ctx).Table("knowledge_base_permissions").
		Where("knowledge_base_id = ? AND grant_type = ? AND user_id IN ? AND deleted_at IS NULL",
			strings.TrimSpace(input.KnowledgeBaseID), knowledgeBaseGrantTypeUser, ids).
		Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": actor,
		}).Error
}

// RevokeBusinessGrant 软删一条 BUSINESS grant；idempotent。
// 返回 (rowsAffected, error)。rowsAffected=0 表示原本就没有 active 行，不视为错误。
func (r *sqlKnowledgeBasePermissionRepository) RevokeBusinessGrant(ctx context.Context, input RevokeKnowledgeBaseBusinessGrantInput) (int, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	kbID := strings.TrimSpace(input.KnowledgeBaseID)
	bizID := strings.TrimSpace(input.BusinessID)
	if kbID == "" || bizID == "" {
		return 0, nil
	}
	now := time.Now().UTC()
	actor := nullablePermissionActor(input.RevokedBy)
	res := r.db.WithContext(ctx).Table("knowledge_base_permissions").
		Where("knowledge_base_id = ? AND grant_type = ? AND business_id = ? AND deleted_at IS NULL",
			kbID, knowledgeBaseGrantTypeBusiness, bizID).
		Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": actor,
		})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

// ListGrantedBusinessIDs 返回当前 active 的 BUSINESS grant 业务线 id 集合。
// 入参空 kbID 时返回空切片；返回值会去重、按 DB 顺序返回。
func (r *sqlKnowledgeBasePermissionRepository) ListGrantedBusinessIDs(ctx context.Context, knowledgeBaseID string) ([]string, error) {
	if r == nil || r.db == nil {
		return []string{}, nil
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	if kbID == "" {
		return []string{}, nil
	}
	var rows []struct {
		BusinessID string `gorm:"column:business_id"`
	}
	if err := r.db.WithContext(ctx).
		Table("knowledge_base_permissions").
		Select("business_id").
		Where("knowledge_base_id = ? AND grant_type = ? AND deleted_at IS NULL",
			kbID, knowledgeBaseGrantTypeBusiness).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row.BusinessID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func (r *sqlKnowledgeBasePermissionRepository) GetUserEmailsByUserID(ctx context.Context, userIDs []string) (map[string]string, error) {
	if r == nil || r.db == nil {
		return map[string]string{}, nil
	}
	ids := dedupeNonEmptyUUIDStrings(userIDs)
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	type row struct {
		ID      string `gorm:"column:id"`
		UserKey string `gorm:"column:user_key"`
	}
	var rows []row
	if err := r.db.WithContext(ctx).Table("users").
		Select("id, user_key").
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.ID] = emailFromUserKey(r.UserKey)
	}
	return out, nil
}

func (r *sqlKnowledgeBasePermissionRepository) ListUserEmails(ctx context.Context, userIDs []string) ([]string, error) {
	if r == nil || r.db == nil {
		return []string{}, nil
	}
	ids := dedupeNonEmptyUUIDStrings(userIDs)
	if len(ids) == 0 {
		return []string{}, nil
	}
	var rows []struct {
		UserKey string `gorm:"column:user_key"`
	}
	if err := r.db.WithContext(ctx).
		Table("users").
		Select("user_key").
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	emails := make([]string, 0, len(rows))
	for _, row := range rows {
		emails = append(emails, emailFromUserKey(row.UserKey))
	}
	return dedupeEmailStrings(emails), nil
}

func (r *sqlKnowledgeBasePermissionRepository) ListBusinessUserEmails(ctx context.Context, businessID string) ([]string, error) {
	if r == nil || r.db == nil {
		return []string{}, nil
	}
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return []string{}, nil
	}
	var rows []struct {
		UserKey string `gorm:"column:user_key"`
	}
	businessTable := resolveBusinessTableNameForJoin(r.db)
	if err := r.db.WithContext(ctx).
		Table("business_user_group_permissions AS bugp").
		Select("u.user_key").
		Joins(fmt.Sprintf("JOIN %s AS b ON b.id = ? AND b.deleted_at IS NULL", businessTable), businessID).
		Joins("JOIN user_group_members AS ugm ON ugm.user_group_id = bugp.user_group_id AND ugm.deleted_at IS NULL").
		Joins("JOIN users AS u ON u.id = ugm.user_id AND u.deleted_at IS NULL").
		Where("bugp.deleted_at IS NULL").
		Where("(bugp.business_id = b.id OR bugp.business_id = b.parent_id)").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	emails := make([]string, 0, len(rows))
	for _, row := range rows {
		emails = append(emails, emailFromUserKey(row.UserKey))
	}
	return dedupeEmailStrings(emails), nil
}

func nullablePermissionActor(actor string) sql.NullString {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: actor, Valid: true}
}

func grantKnowledgeBasePermission(ctx context.Context, tx *gorm.DB, row knowledgeBasePermissionRow) error {
	query := tx.WithContext(ctx).Table("knowledge_base_permissions").
		Where("knowledge_base_id = ? AND grant_type = ? AND permission = ? AND deleted_at IS NULL", row.KnowledgeBaseID, row.GrantType, row.Permission)
	if row.BusinessID.Valid && strings.TrimSpace(row.BusinessID.String) != "" {
		query = query.Where("business_id = ?", row.BusinessID.String)
	} else {
		query = query.Where("business_id IS NULL")
	}
	if row.UserID.Valid && strings.TrimSpace(row.UserID.String) != "" {
		query = query.Where("user_id = ?", row.UserID.String)
	} else {
		query = query.Where("user_id IS NULL")
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return tx.WithContext(ctx).Table("knowledge_base_permissions").Create(&row).Error
}

func emailFromUserKey(userKey string) string {
	userKey = strings.ToLower(strings.TrimSpace(userKey))
	if userKey == "" {
		return ""
	}
	if strings.Contains(userKey, "@") {
		return userKey
	}
	return userKey + "@gate.me"
}

func dedupeEmailStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		email := strings.ToLower(strings.TrimSpace(item))
		if email == "" {
			continue
		}
		if _, ok := seen[email]; ok {
			continue
		}
		seen[email] = struct{}{}
		out = append(out, email)
	}
	return out
}
