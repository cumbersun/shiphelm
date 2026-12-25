package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/mcptoken"

	"gorm.io/gorm"
)

var (
	ErrMCPTokenNotFound          = errors.New("mcp personal token not found")
	ErrMCPTokenRepoNotConfigured = errors.New("mcp personal token repository not configured")
	ErrMCPTokenNotRotatable      = errors.New("mcp personal token cannot be rotated")
	ErrMCPTokenLimitReached      = errors.New("active mcp personal token limit reached")
)

type MCPPersonalTokenRecord struct {
	ID            string
	UserID        string
	Name          string
	TokenHash     string
	TokenPrefix   string
	SpaceIDs      []string
	Status        string
	RotatedFromID string
	ExpiresAt     *time.Time
	RevokedAt     *time.Time
	LastUsedAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type MCPPersonalTokenAuthRecord struct {
	Token      MCPPersonalTokenRecord
	UserActive bool
}

type MCPPersonalTokenRepository interface {
	Create(ctx context.Context, rec *MCPPersonalTokenRecord) error
	ListByUser(ctx context.Context, userID string) ([]MCPPersonalTokenRecord, error)
	FindByIDForUser(ctx context.Context, userID, tokenID string) (*MCPPersonalTokenRecord, error)
	FindAuthByID(ctx context.Context, tokenID string) (*MCPPersonalTokenAuthRecord, error)
	Rotate(ctx context.Context, userID, oldTokenID string, newRec *MCPPersonalTokenRecord, now time.Time) (*MCPPersonalTokenRecord, error)
	Revoke(ctx context.Context, userID, tokenID string, revokedAt time.Time) (*MCPPersonalTokenRecord, error)
	TouchLastUsed(ctx context.Context, tokenID string, usedAt time.Time) error
}

type mcpPersonalTokenRow struct {
	ID            string         `gorm:"column:id"`
	UserID        string         `gorm:"column:user_id"`
	Name          string         `gorm:"column:name"`
	TokenHash     string         `gorm:"column:token_hash"`
	TokenPrefix   string         `gorm:"column:token_prefix"`
	SpaceIDsRaw   []byte         `gorm:"column:space_ids"`
	Status        string         `gorm:"column:status"`
	RotatedFromID sql.NullString `gorm:"column:rotated_from_id"`
	ExpiresAt     sql.NullTime   `gorm:"column:expires_at"`
	RevokedAt     sql.NullTime   `gorm:"column:revoked_at"`
	LastUsedAt    sql.NullTime   `gorm:"column:last_used_at"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
}

type mcpPersonalTokenAuthRow struct {
	ID            string         `gorm:"column:id"`
	UserID        string         `gorm:"column:user_id"`
	Name          string         `gorm:"column:name"`
	TokenHash     string         `gorm:"column:token_hash"`
	TokenPrefix   string         `gorm:"column:token_prefix"`
	SpaceIDsRaw   []byte         `gorm:"column:space_ids"`
	Status        string         `gorm:"column:status"`
	RotatedFromID sql.NullString `gorm:"column:rotated_from_id"`
	ExpiresAt     sql.NullTime   `gorm:"column:expires_at"`
	RevokedAt     sql.NullTime   `gorm:"column:revoked_at"`
	LastUsedAt    sql.NullTime   `gorm:"column:last_used_at"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	UserStatus    sql.NullString `gorm:"column:user_status"`
	UserDeletedAt sql.NullTime   `gorm:"column:user_deleted_at"`
}

type gormMCPPersonalTokenRepository struct {
	db *gorm.DB
}

func NewMCPPersonalTokenRepository(db *gorm.DB) MCPPersonalTokenRepository {
	if db == nil {
		return nil
	}
	return &gormMCPPersonalTokenRepository{db: db}
}

func (r *gormMCPPersonalTokenRepository) Create(ctx context.Context, rec *MCPPersonalTokenRecord) error {
	if r == nil || r.db == nil {
		return ErrMCPTokenRepoNotConfigured
	}
	if rec == nil {
		return fmt.Errorf("mcp token record is required")
	}
	spaceJSON, err := marshalSpaceIDs(rec.SpaceIDs)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var activeCount int64
		if err := tx.Table("mcp_personal_tokens").
			Where("user_id = ? AND status = ? AND revoked_at IS NULL", rec.UserID, mcptoken.StatusActive).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount >= mcptoken.MaxActivePerUser {
			return ErrMCPTokenLimitReached
		}
		var rotatedFrom any
		if strings.TrimSpace(rec.RotatedFromID) != "" {
			rotatedFrom = strings.TrimSpace(rec.RotatedFromID)
		}
		return tx.Exec(`
			INSERT INTO mcp_personal_tokens (
				id, user_id, name, token_hash, token_prefix, space_ids,
				status, rotated_from_id, expires_at, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, CAST(? AS jsonb), ?, ?, ?, ?, ?)
		`,
			rec.ID,
			rec.UserID,
			rec.Name,
			rec.TokenHash,
			rec.TokenPrefix,
			string(spaceJSON),
			mcptoken.StatusActive,
			rotatedFrom,
			rec.ExpiresAt,
			rec.CreatedAt,
			rec.UpdatedAt,
		).Error
	})
}

func (r *gormMCPPersonalTokenRepository) ListByUser(ctx context.Context, userID string) ([]MCPPersonalTokenRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrMCPTokenRepoNotConfigured
	}
	var rows []mcpPersonalTokenRow
	err := r.db.WithContext(ctx).
		Table("mcp_personal_tokens").
		Select("id, user_id, name, token_hash, token_prefix, space_ids, status, rotated_from_id, expires_at, revoked_at, last_used_at, created_at, updated_at").
		Where("user_id = ?", strings.TrimSpace(userID)).
		Order("created_at DESC").
		Limit(100).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]MCPPersonalTokenRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMCPPersonalTokenRecord(row))
	}
	return out, nil
}

func (r *gormMCPPersonalTokenRepository) FindByIDForUser(ctx context.Context, userID, tokenID string) (*MCPPersonalTokenRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrMCPTokenRepoNotConfigured
	}
	var row mcpPersonalTokenRow
	err := r.db.WithContext(ctx).
		Table("mcp_personal_tokens").
		Select("id, user_id, name, token_hash, token_prefix, space_ids, status, rotated_from_id, expires_at, revoked_at, last_used_at, created_at, updated_at").
		Where("id = ? AND user_id = ?", strings.TrimSpace(tokenID), strings.TrimSpace(userID)).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMCPTokenNotFound
	}
	if err != nil {
		return nil, err
	}
	rec := toMCPPersonalTokenRecord(row)
	return &rec, nil
}

func (r *gormMCPPersonalTokenRepository) FindAuthByID(ctx context.Context, tokenID string) (*MCPPersonalTokenAuthRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrMCPTokenRepoNotConfigured
	}
	var row mcpPersonalTokenAuthRow
	err := r.db.WithContext(ctx).
		Table("mcp_personal_tokens AS t").
		Select("t.id, t.user_id, t.name, t.token_hash, t.token_prefix, t.space_ids, t.status, t.rotated_from_id, t.expires_at, t.revoked_at, t.last_used_at, t.created_at, t.updated_at, u.status AS user_status, u.deleted_at AS user_deleted_at").
		Joins("JOIN users u ON u.id = t.user_id").
		Where("t.id = ?", strings.TrimSpace(tokenID)).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMCPTokenNotFound
	}
	if err != nil {
		return nil, err
	}
	userActive := row.UserStatus.Valid && strings.EqualFold(strings.TrimSpace(row.UserStatus.String), userStatusActive) && !row.UserDeletedAt.Valid
	return &MCPPersonalTokenAuthRecord{
		Token: toMCPPersonalTokenRecord(mcpPersonalTokenRow{
			ID:            row.ID,
			UserID:        row.UserID,
			Name:          row.Name,
			TokenHash:     row.TokenHash,
			TokenPrefix:   row.TokenPrefix,
			SpaceIDsRaw:   row.SpaceIDsRaw,
			Status:        row.Status,
			RotatedFromID: row.RotatedFromID,
			ExpiresAt:     row.ExpiresAt,
			RevokedAt:     row.RevokedAt,
			LastUsedAt:    row.LastUsedAt,
			CreatedAt:     row.CreatedAt,
			UpdatedAt:     row.UpdatedAt,
		}),
		UserActive: userActive,
	}, nil
}

func (r *gormMCPPersonalTokenRepository) Rotate(ctx context.Context, userID, oldTokenID string, newRec *MCPPersonalTokenRecord, now time.Time) (*MCPPersonalTokenRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrMCPTokenRepoNotConfigured
	}
	if newRec == nil {
		return nil, fmt.Errorf("new mcp token record is required")
	}
	var created *MCPPersonalTokenRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var oldRow mcpPersonalTokenRow
		err := tx.Table("mcp_personal_tokens").
			Select("id, user_id, name, token_hash, token_prefix, space_ids, status, rotated_from_id, expires_at, revoked_at, last_used_at, created_at, updated_at").
			Where("id = ? AND user_id = ?", strings.TrimSpace(oldTokenID), strings.TrimSpace(userID)).
			Take(&oldRow).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrMCPTokenNotFound
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(oldRow.Status) != mcptoken.StatusActive || oldRow.RevokedAt.Valid {
			return ErrMCPTokenNotRotatable
		}
		if oldRow.ExpiresAt.Valid && !oldRow.ExpiresAt.Time.After(now) {
			return ErrMCPTokenNotRotatable
		}

		res := tx.Table("mcp_personal_tokens").
			Where("id = ? AND user_id = ? AND status = ? AND revoked_at IS NULL", oldRow.ID, strings.TrimSpace(userID), mcptoken.StatusActive).
			Updates(map[string]any{
				"status":     mcptoken.StatusRevoked,
				"revoked_at": now,
				"updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrMCPTokenNotRotatable
		}

		oldRec := toMCPPersonalTokenRecord(oldRow)
		if strings.TrimSpace(newRec.Name) == "" {
			newRec.Name = oldRec.Name
		}
		if newRec.SpaceIDs == nil {
			newRec.SpaceIDs = oldRec.SpaceIDs
		}
		if newRec.ExpiresAt == nil && oldRec.ExpiresAt != nil {
			exp := *oldRec.ExpiresAt
			newRec.ExpiresAt = &exp
		}
		newRec.UserID = oldRec.UserID
		newRec.RotatedFromID = oldRec.ID
		newRec.Status = mcptoken.StatusActive
		newRec.CreatedAt = now
		newRec.UpdatedAt = now

		spaceJSON, mErr := marshalSpaceIDs(newRec.SpaceIDs)
		if mErr != nil {
			return mErr
		}
		if err := tx.Exec(`
			INSERT INTO mcp_personal_tokens (
				id, user_id, name, token_hash, token_prefix, space_ids,
				status, rotated_from_id, expires_at, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, CAST(? AS jsonb), ?, ?, ?, ?, ?)
		`,
			newRec.ID,
			newRec.UserID,
			newRec.Name,
			newRec.TokenHash,
			newRec.TokenPrefix,
			string(spaceJSON),
			mcptoken.StatusActive,
			newRec.RotatedFromID,
			newRec.ExpiresAt,
			newRec.CreatedAt,
			newRec.UpdatedAt,
		).Error; err != nil {
			return err
		}
		copyRec := *newRec
		created = &copyRec
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (r *gormMCPPersonalTokenRepository) Revoke(ctx context.Context, userID, tokenID string, revokedAt time.Time) (*MCPPersonalTokenRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrMCPTokenRepoNotConfigured
	}
	res := r.db.WithContext(ctx).Table("mcp_personal_tokens").
		Where("id = ? AND user_id = ?", strings.TrimSpace(tokenID), strings.TrimSpace(userID)).
		Updates(map[string]any{
			"status":     mcptoken.StatusRevoked,
			"revoked_at": revokedAt,
			"updated_at": revokedAt,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrMCPTokenNotFound
	}
	return r.FindByIDForUser(ctx, userID, tokenID)
}

func (r *gormMCPPersonalTokenRepository) TouchLastUsed(ctx context.Context, tokenID string, usedAt time.Time) error {
	if r == nil || r.db == nil {
		return ErrMCPTokenRepoNotConfigured
	}
	return r.db.WithContext(ctx).Table("mcp_personal_tokens").
		Where("id = ?", strings.TrimSpace(tokenID)).
		Updates(map[string]any{
			"last_used_at": usedAt,
			"updated_at":   usedAt,
		}).Error
}

func toMCPPersonalTokenRecord(row mcpPersonalTokenRow) MCPPersonalTokenRecord {
	var spaces []string
	if len(row.SpaceIDsRaw) > 0 {
		_ = json.Unmarshal(row.SpaceIDsRaw, &spaces)
	}
	if spaces == nil {
		spaces = []string{}
	}
	rec := MCPPersonalTokenRecord{
		ID:            strings.TrimSpace(row.ID),
		UserID:        strings.TrimSpace(row.UserID),
		Name:          strings.TrimSpace(row.Name),
		TokenHash:     strings.TrimSpace(row.TokenHash),
		TokenPrefix:   strings.TrimSpace(row.TokenPrefix),
		SpaceIDs:      spaces,
		Status:        strings.TrimSpace(row.Status),
		RotatedFromID: strings.TrimSpace(row.RotatedFromID.String),
		CreatedAt:     row.CreatedAt.UTC(),
		UpdatedAt:     row.UpdatedAt.UTC(),
	}
	if row.ExpiresAt.Valid {
		t := row.ExpiresAt.Time.UTC()
		rec.ExpiresAt = &t
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time.UTC()
		rec.RevokedAt = &t
	}
	if row.LastUsedAt.Valid {
		t := row.LastUsedAt.Time.UTC()
		rec.LastUsedAt = &t
	}
	return rec
}

func marshalSpaceIDs(spaceIDs []string) ([]byte, error) {
	if spaceIDs == nil {
		spaceIDs = []string{}
	}
	return json.Marshal(spaceIDs)
}
