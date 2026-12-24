package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrLocalCredentialNotFound          = errors.New("local credential not found")
	ErrLocalCredentialRepoNotConfigured = errors.New("local credential repository not configured")
)

// UserLocalCredentialRecord stores a salted bcrypt password hash for a local ShipHelm user.
type UserLocalCredentialRecord struct {
	ID           string    `gorm:"column:id;primaryKey"`
	UserID       string    `gorm:"column:user_id;not null"`
	Username     string    `gorm:"column:username;not null"`
	PasswordHash string    `gorm:"column:password_hash;not null"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (UserLocalCredentialRecord) TableName() string {
	return "user_local_credentials"
}

// LocalCredentialUser pairs a local credential record with its backing public.users record.
type LocalCredentialUser struct {
	CredentialID       string
	UserID             string
	UserKey            string
	Username           string
	CredentialUsername string
	PasswordHash       string
	Status             string
	Active             bool
}

// UpsertLocalCredentialInput configures idempotent creation/update of a local user credential.
type UpsertLocalCredentialInput struct {
	Username                string
	Password                string
	UpdatePasswordIfChanged bool
}

// BoundLocalUser describes the local user created or matched by UpsertLocalCredential.
type BoundLocalUser struct {
	UserID             string
	UserKey            string
	Username           string
	CredentialUsername string
	Status             string
	Created            bool
}

// UserLocalCredentialRepository manages public.user_local_credentials.
type UserLocalCredentialRepository interface {
	FindByUsername(ctx context.Context, username string) (*LocalCredentialUser, error)
	UpsertLocalCredential(ctx context.Context, input UpsertLocalCredentialInput) (*BoundLocalUser, error)
}

type gormUserLocalCredentialRepository struct {
	db *gorm.DB
}

// NewUserLocalCredentialRepository creates a GORM-backed UserLocalCredentialRepository.
func NewUserLocalCredentialRepository(db *gorm.DB) UserLocalCredentialRepository {
	if db == nil {
		return nil
	}
	return &gormUserLocalCredentialRepository{db: db}
}

// CanonicalLocalUserKey builds the normalized users.user_key (e.g. "local:admin").
func CanonicalLocalUserKey(username string) string {
	norm := aicpauth.NormalizeLocalUsername(username)
	if norm == "" {
		return ""
	}
	return UserKeyFromSSOUsername("local:" + norm)
}

func (r *gormUserLocalCredentialRepository) FindByUsername(ctx context.Context, username string) (*LocalCredentialUser, error) {
	if r == nil || r.db == nil {
		return nil, ErrLocalCredentialRepoNotConfigured
	}
	norm := aicpauth.NormalizeLocalUsername(username)
	if norm == "" {
		return nil, ErrLocalCredentialNotFound
	}
	var cred UserLocalCredentialRecord
	err := r.db.WithContext(ctx).
		Where("username = ?", norm).
		First(&cred).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrLocalCredentialNotFound
	}
	if err != nil {
		return nil, err
	}

	var user identityUserRow
	if err := r.db.WithContext(ctx).Where("id = ?", cred.UserID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrLocalCredentialNotFound
		}
		return nil, err
	}
	displayName := strings.TrimSpace(user.Username)
	if displayName == "" {
		displayName = cred.Username
	}
	return &LocalCredentialUser{
		CredentialID:       cred.ID,
		UserID:             user.ID,
		UserKey:            user.UserKey,
		Username:           displayName,
		CredentialUsername: cred.Username,
		PasswordHash:       cred.PasswordHash,
		Status:             user.Status,
		Active:             isActiveIdentityUser(&user),
	}, nil
}

func (r *gormUserLocalCredentialRepository) UpsertLocalCredential(ctx context.Context, input UpsertLocalCredentialInput) (*BoundLocalUser, error) {
	if r == nil || r.db == nil {
		return nil, ErrLocalCredentialRepoNotConfigured
	}
	normUsername, err := aicpauth.ValidateLocalUsername(input.Username)
	if err != nil {
		return nil, err
	}
	if err := aicpauth.ValidateLocalPasswordStrength(input.Password, normUsername); err != nil {
		return nil, err
	}

	var result *BoundLocalUser
	txErr := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()

		var existing UserLocalCredentialRecord
		err := tx.Where("username = ?", normUsername).First(&existing).Error
		if err == nil {
			var user identityUserRow
			if uErr := tx.Where("id = ?", existing.UserID).First(&user).Error; uErr != nil {
				return fmt.Errorf("load local credential user: %w", uErr)
			}
			if !isActiveIdentityUser(&user) {
				return ErrUserAccountInactive
			}
			if input.UpdatePasswordIfChanged && !aicpauth.VerifyPassword(existing.PasswordHash, input.Password) {
				newHash, hErr := aicpauth.HashPassword(input.Password)
				if hErr != nil {
					return hErr
				}
				if upErr := tx.Model(&UserLocalCredentialRecord{}).
					Where("id = ?", existing.ID).
					Updates(map[string]any{
						"password_hash": newHash,
						"updated_at":    now,
					}).Error; upErr != nil {
					return fmt.Errorf("update local password hash: %w", upErr)
				}
			}
			result = &BoundLocalUser{
				UserID:             user.ID,
				UserKey:            user.UserKey,
				Username:           user.Username,
				CredentialUsername: existing.Username,
				Status:             user.Status,
				Created:            false,
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("query local credential: %w", err)
		}

		userKey := CanonicalLocalUserKey(normUsername)
		var user identityUserRow
		created := false
		uErr := tx.Where("user_key = ?", userKey).First(&user).Error
		if errors.Is(uErr, gorm.ErrRecordNotFound) {
			displayUsername, nameErr := resolveUniqueIdentityUsername(tx, normUsername, userKey)
			if nameErr != nil {
				return nameErr
			}
			user = identityUserRow{
				ID:        uuid.New().String(),
				UserKey:   userKey,
				Username:  displayUsername,
				Status:    userStatusActive,
				CreatedAt: now,
				UpdatedAt: now,
				Extra:     "{}",
			}
			if cErr := tx.Create(&user).Error; cErr != nil {
				return fmt.Errorf("create local user: %w", cErr)
			}
			created = true
		} else if uErr != nil {
			return fmt.Errorf("lookup local user by user_key: %w", uErr)
		} else if !isActiveIdentityUser(&user) {
			return ErrUserAccountInactive
		}

		hash, hErr := aicpauth.HashPassword(input.Password)
		if hErr != nil {
			return hErr
		}
		rec := UserLocalCredentialRecord{
			ID:           uuid.New().String(),
			UserID:       user.ID,
			Username:     normUsername,
			PasswordHash: hash,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if cErr := tx.Create(&rec).Error; cErr != nil {
			return fmt.Errorf("create local credential: %w", cErr)
		}

		result = &BoundLocalUser{
			UserID:             user.ID,
			UserKey:            user.UserKey,
			Username:           user.Username,
			CredentialUsername: rec.Username,
			Status:             user.Status,
			Created:            created,
		}
		return nil
	})
	if txErr != nil {
		return nil, aicpauth.SanitizeError(txErr, input.Password)
	}
	return result, nil
}

// BootstrapLocalAdmin idempotently creates/updates the explicit bootstrap local admin account
// and grants the platform SYSTEM_ADMIN role.
func BootstrapLocalAdmin(
	ctx context.Context,
	credRepo UserLocalCredentialRepository,
	adminBootstrapper SystemAdminBootstrapper,
	username, password string,
) (*BoundLocalUser, bool, error) {
	if credRepo == nil {
		return nil, false, ErrLocalCredentialRepoNotConfigured
	}
	if adminBootstrapper == nil {
		return nil, false, ErrSystemAdminBootstrapperNotConfigured
	}
	bound, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username:                username,
		Password:                password,
		UpdatePasswordIfChanged: true,
	})
	if err != nil {
		return nil, false, aicpauth.SanitizeError(err, password)
	}
	granted, err := adminBootstrapper.EnsureSystemAdmin(ctx, bound.UserID)
	if err != nil {
		return nil, false, aicpauth.SanitizeError(err, password)
	}
	return bound, granted, nil
}
