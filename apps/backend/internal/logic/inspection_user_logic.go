package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrInspectionUserNotFound     = errors.New("inspection user not found")
	ErrInspectionUserInvalid      = errors.New("invalid inspection user request")
	ErrInspectionUserConflict     = errors.New("inspection user is unavailable or conflicts with an existing user")
	ErrInspectionStoreUnavailable = errors.New("inspection user store unavailable")
	inspectionUserKeyPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
)

type inspectionUserRow struct {
	ID        string
	Username  string
	Status    string
	DeletedAt sql.NullTime
	Extra     string
}

// PutInspectionUser replaces the requested staff role without changing memberships. Issuing a token does
// not persist credentials; the caller stores them in MongoDB and synchronizes Redis.
func PutInspectionUser(ctx context.Context, db *gorm.DB, key string, req types.PutInspectionUserRequest) (*types.InspectionUserResult, error) {
	if err := ValidateInspectionUserRequest(key, req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.DisplayName)
	if db == nil {
		return nil, ErrInspectionStoreUnavailable
	}
	var token, hash string
	var err error
	rotate := req.UpdateToken == nil || *req.UpdateToken
	if rotate {
		token, hash, err = inspectionauth.GenerateToken()
		if err != nil {
			return nil, err
		}
	}
	result := &types.InspectionUserResult{Key: key, Token: token, TokenHash: hash}
	userKey := "inspection:" + key
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize same-key creation across Backend instances, including the
		// initial absence of a row. The users.user_key unique constraint remains authoritative.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", userKey).Error; err != nil {
			return err
		}
		var row inspectionUserRow
		err := tx.Table("users").Select("id, username, status, deleted_at, extra").Where("user_key = ?", userKey).Take(&row).Error
		if err == nil {
			var extra struct {
				AccountType string `json:"account_type"`
			}
			if json.Unmarshal([]byte(row.Extra), &extra) != nil || extra.AccountType != "inspection" || row.DeletedAt.Valid || row.Status != "ACTIVE" {
				return ErrInspectionUserConflict
			}
			if row.Username != name {
				if err := tx.Exec("UPDATE users SET username = ?, updated_at = now() WHERE id = ?", name, row.ID).Error; err != nil {
					return err
				}
			}
			result.UserID, result.DisplayName = row.ID, name
			return replaceInspectionRole(tx, row.ID, req.RoleKey)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if !rotate {
			return ErrInspectionUserNotFound
		}
		result.UserID, result.DisplayName, result.Created = uuid.NewString(), name, true
		if err := tx.Exec(`INSERT INTO users (id, user_key, username, status, extra)
            VALUES (?, ?, ?, 'ACTIVE', '{"account_type":"inspection"}'::jsonb)`, result.UserID, userKey, name).Error; err != nil {
			return err
		}
		return replaceInspectionRole(tx, result.UserID, req.RoleKey)
	})
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) && state.SQLState() == "23505" {
			return nil, ErrInspectionUserConflict
		}
		return nil, fmt.Errorf("initialize inspection user: %w", err)
	}
	return result, nil
}

func ValidateInspectionUserRequest(key string, req types.PutInspectionUserRequest) error {
	if req.RoleKey != nil {
		role := *req.RoleKey
		switch strings.ToUpper(strings.TrimSpace(role)) {
		case "", "OWNER", "ADMIN", "SYSTEM_ADMIN", "SPACE_ADMIN", "SUPER_ADMIN":
			return fmt.Errorf("%w: only ordinary staff roles are supported", ErrInspectionUserInvalid)
		}
		if role != strings.TrimSpace(role) || len(role) > 64 {
			return fmt.Errorf("%w: invalid role key", ErrInspectionUserInvalid)
		}
	}
	name := strings.TrimSpace(req.DisplayName)
	if !inspectionUserKeyPattern.MatchString(key) || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ErrInspectionUserInvalid
	}
	return nil
}
