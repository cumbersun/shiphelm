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
	"gorm.io/gorm/clause"
)

const (
	IdentityProviderGitHub = "github"
	maxUsernameLen         = 64
)

var (
	ErrUserIdentityNotFound            = errors.New("user identity not found")
	ErrUserIdentityRepoNotConfigured   = errors.New("user identity repository not configured")
	ErrUserAccountInactive             = errors.New("account unavailable")
	ErrInvalidUserIdentityBindingInput = errors.New("invalid user identity binding input")
)

// UserIdentityRecord maps an external OAuth provider identity to a local ShipHelm user.
type UserIdentityRecord struct {
	ID             string    `gorm:"column:id;primaryKey"`
	UserID         string    `gorm:"column:user_id;not null"`
	Provider       string    `gorm:"column:provider;not null"`
	ProviderUserID string    `gorm:"column:provider_user_id;not null"`
	ProviderLogin  string    `gorm:"column:provider_login;not null"`
	Email          string    `gorm:"column:email;not null"`
	AvatarURL      string    `gorm:"column:avatar_url;not null"`
	CreatedAt      time.Time `gorm:"column:created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at"`
}

func (UserIdentityRecord) TableName() string {
	return "user_identities"
}

// UpsertUserIdentityInput captures external identity claims used to look up or create a local user.
type UpsertUserIdentityInput struct {
	Provider       string
	ProviderUserID string
	ProviderLogin  string
	Email          string
	AvatarURL      string
}

// BoundUserIdentity is the resolved local user and identity mapping returned after binding.
type BoundUserIdentity struct {
	UserID   string
	UserKey  string
	Username string
	Status   string
	Created  bool
	Identity UserIdentityRecord
}

// UserIdentityRepository manages external identity bindings in public.user_identities.
type UserIdentityRepository interface {
	FindByProviderUserID(ctx context.Context, provider, providerUserID string) (*UserIdentityRecord, error)
	FindOrCreateUserByIdentity(ctx context.Context, input UpsertUserIdentityInput) (*BoundUserIdentity, error)
}

type gormUserIdentityRepository struct {
	db *gorm.DB
}

// NewUserIdentityRepository creates a GORM-backed UserIdentityRepository.
func NewUserIdentityRepository(db *gorm.DB) UserIdentityRepository {
	if db == nil {
		return nil
	}
	return &gormUserIdentityRepository{db: db}
}

// CanonicalIdentityUserKey builds the normalized users.user_key (e.g. "github:12345").
func CanonicalIdentityUserKey(provider, providerUserID string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	uid := strings.TrimSpace(providerUserID)
	if p == "" || uid == "" {
		return ""
	}
	return UserKeyFromSSOUsername(fmt.Sprintf("%s:%s", p, uid))
}

type identityUserRow struct {
	ID        string         `gorm:"column:id;primaryKey"`
	UserKey   string         `gorm:"column:user_key"`
	Username  string         `gorm:"column:username"`
	AvatarURL sql.NullString `gorm:"column:avatar_url"`
	Status    string         `gorm:"column:status"`
	DeletedAt sql.NullTime   `gorm:"column:deleted_at"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	Extra     string         `gorm:"column:extra"`
}

func (identityUserRow) TableName() string {
	return "users"
}

func (r *gormUserIdentityRepository) FindByProviderUserID(ctx context.Context, provider, providerUserID string) (*UserIdentityRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrUserIdentityRepoNotConfigured
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	pid := strings.TrimSpace(providerUserID)
	if p == "" || pid == "" {
		return nil, ErrInvalidUserIdentityBindingInput
	}
	var rec UserIdentityRecord
	err := r.db.WithContext(ctx).
		Where("provider = ? AND provider_user_id = ?", p, pid).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrUserIdentityNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *gormUserIdentityRepository) FindOrCreateUserByIdentity(ctx context.Context, input UpsertUserIdentityInput) (*BoundUserIdentity, error) {
	if r == nil || r.db == nil {
		return nil, ErrUserIdentityRepoNotConfigured
	}
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	providerUserID := strings.TrimSpace(input.ProviderUserID)
	if provider == "" || providerUserID == "" {
		return nil, ErrInvalidUserIdentityBindingInput
	}
	providerLogin := truncateUTF8Bytes(strings.TrimSpace(input.ProviderLogin), 128)
	email := truncateUTF8Bytes(strings.TrimSpace(input.Email), 255)
	avatarURL := strings.TrimSpace(input.AvatarURL)

	var result *BoundUserIdentity
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()

		// 1. Check existing identity mapping first.
		var existing UserIdentityRecord
		err := tx.Where("provider = ? AND provider_user_id = ?", provider, providerUserID).First(&existing).Error
		if err == nil {
			var user identityUserRow
			if uErr := tx.Where("id = ?", existing.UserID).First(&user).Error; uErr != nil {
				return fmt.Errorf("load mapped user: %w", uErr)
			}
			if !isActiveIdentityUser(&user) {
				return ErrUserAccountInactive
			}
			updates := map[string]any{
				"provider_login": providerLogin,
				"email":          email,
				"avatar_url":     avatarURL,
				"updated_at":     now,
			}
			if uErr := tx.Model(&UserIdentityRecord{}).Where("id = ?", existing.ID).Updates(updates).Error; uErr != nil {
				return fmt.Errorf("update user identity: %w", uErr)
			}
			if avatarURL != "" && (!user.AvatarURL.Valid || strings.TrimSpace(user.AvatarURL.String) != avatarURL) {
				if uErr := tx.Table("users").Where("id = ?", user.ID).Updates(map[string]any{
					"avatar_url": avatarURL,
					"updated_at": now,
				}).Error; uErr != nil {
					return fmt.Errorf("sync user avatar: %w", uErr)
				}
			}
			existing.ProviderLogin = providerLogin
			existing.Email = email
			existing.AvatarURL = avatarURL
			existing.UpdatedAt = now
			result = &BoundUserIdentity{
				UserID:   user.ID,
				UserKey:  user.UserKey,
				Username: user.Username,
				Status:   user.Status,
				Created:  false,
				Identity: existing,
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("query user identity: %w", err)
		}

		// 2. Identity does not exist yet: look up user by canonical user_key or create one.
		userKey := CanonicalIdentityUserKey(provider, providerUserID)
		var user identityUserRow
		created := false
		uErr := tx.Where("user_key = ?", userKey).First(&user).Error
		if errors.Is(uErr, gorm.ErrRecordNotFound) {
			username, nameErr := resolveUniqueIdentityUsername(tx, providerLogin, userKey)
			if nameErr != nil {
				return nameErr
			}
			user = identityUserRow{
				ID:        uuid.New().String(),
				UserKey:   userKey,
				Username:  username,
				AvatarURL: sql.NullString{String: avatarURL, Valid: avatarURL != ""},
				Status:    userStatusActive,
				CreatedAt: now,
				UpdatedAt: now,
				Extra:     "{}",
			}
			if cErr := tx.Create(&user).Error; cErr != nil {
				return fmt.Errorf("create user for identity: %w", cErr)
			}
			created = true
		} else if uErr != nil {
			return fmt.Errorf("lookup user by user_key: %w", uErr)
		} else {
			if !isActiveIdentityUser(&user) {
				return ErrUserAccountInactive
			}
			if avatarURL != "" && (!user.AvatarURL.Valid || strings.TrimSpace(user.AvatarURL.String) == "") {
				if upErr := tx.Table("users").Where("id = ?", user.ID).Updates(map[string]any{
					"avatar_url": avatarURL,
					"updated_at": now,
				}).Error; upErr != nil {
					return fmt.Errorf("update user avatar: %w", upErr)
				}
			}
		}

		rec := UserIdentityRecord{
			ID:             uuid.New().String(),
			UserID:         user.ID,
			Provider:       provider,
			ProviderUserID: providerUserID,
			ProviderLogin:  providerLogin,
			Email:          email,
			AvatarURL:      avatarURL,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if cErr := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "provider"}, {Name: "provider_user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"provider_login", "email", "avatar_url", "updated_at",
			}),
		}).Create(&rec).Error; cErr != nil {
			return fmt.Errorf("upsert user identity: %w", cErr)
		}
		// Reload canonical row in case of concurrent insert.
		var persisted UserIdentityRecord
		if qErr := tx.Where("provider = ? AND provider_user_id = ?", provider, providerUserID).First(&persisted).Error; qErr != nil {
			return fmt.Errorf("reload persisted user identity: %w", qErr)
		}

		result = &BoundUserIdentity{
			UserID:   user.ID,
			UserKey:  user.UserKey,
			Username: user.Username,
			Status:   user.Status,
			Created:  created,
			Identity: persisted,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func isActiveIdentityUser(u *identityUserRow) bool {
	return u != nil && !u.DeletedAt.Valid && u.Status == userStatusActive
}

func resolveUniqueIdentityUsername(tx *gorm.DB, preferred, fallback string) (string, error) {
	candidate := truncateUTF8Bytes(strings.TrimSpace(preferred), maxUsernameLen)
	if candidate != "" {
		var count int64
		if err := tx.Table("users").Where("username = ?", candidate).Count(&count).Error; err != nil {
			return "", fmt.Errorf("check username availability: %w", err)
		}
		if count == 0 {
			return candidate, nil
		}
	}
	fb := truncateUTF8Bytes(strings.TrimSpace(fallback), maxUsernameLen)
	if fb != "" {
		var count int64
		if err := tx.Table("users").Where("username = ?", fb).Count(&count).Error; err != nil {
			return "", fmt.Errorf("check fallback username availability: %w", err)
		}
		if count == 0 {
			return fb, nil
		}
	}
	return "", nil
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && (s[maxBytes]&0xc0) == 0x80 {
		maxBytes--
	}
	return s[:maxBytes]
}
