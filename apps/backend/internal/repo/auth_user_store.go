package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/auth"

	"github.com/google/uuid"
)

const userStatusActive = "ACTIVE"
const maxUserKeyLen = 64

// AuthUserStore is backed by public.users；SSO 身份用 user_key（= ssoUsername 截断），username/department 默认空且登录流程不更新。
type AuthUserStore struct {
	users model.UsersModel
}

func NewAuthUserStore(users model.UsersModel) *AuthUserStore {
	return &AuthUserStore{users: users}
}

var _ auth.AuthUserStore = (*AuthUserStore)(nil)

// UserKeyFromSSOUsername 与 users.user_key 写入规则一致（trim，最长 64 字节）。
func UserKeyFromSSOUsername(ssoUsername string) string {
	s := strings.TrimSpace(ssoUsername)
	if len(s) <= maxUserKeyLen {
		return s
	}
	return s[:maxUserKeyLen]
}

func (s *AuthUserStore) FindBySSOUsername(ctx context.Context, ssoUsername string) (*auth.AuthUser, error) {
	key := UserKeyFromSSOUsername(ssoUsername)
	row, err := s.users.FindOneByUserKey(ctx, key)
	if err != nil {
		if model.IsNotFound(err) {
			return nil, auth.ErrUserNotFound
		}
		return nil, err
	}
	return rowToAuthUser(row), nil
}

func (s *AuthUserStore) Create(ctx context.Context, ssoUsername string) (*auth.AuthUser, error) {
	id := uuid.New().String()
	key := UserKeyFromSSOUsername(ssoUsername)
	row := &model.Users{
		Id:          id,
		UserKey:     key,
		Username:    "",
		Department:  sql.NullString{},
		Status:      userStatusActive,
		LastLoginAt: sql.NullTime{},
		Extra:       "{}",
	}
	if _, err := s.users.Insert(ctx, row); err != nil {
		return nil, err
	}
	return s.FindOne(ctx, id)
}

func (s *AuthUserStore) FindOne(ctx context.Context, userID string) (*auth.AuthUser, error) {
	row, err := s.users.FindOne(ctx, userID)
	if err != nil {
		if model.IsNotFound(err) {
			return nil, auth.ErrUserNotFound
		}
		return nil, err
	}
	return rowToAuthUser(row), nil
}

func (s *AuthUserStore) TouchLastAuthAt(ctx context.Context, userID string) error {
	row, err := s.users.FindOne(ctx, userID)
	if err != nil {
		return err
	}
	row.LastLoginAt = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	return s.users.Update(ctx, row)
}

func rowToAuthUser(row *model.Users) *auth.AuthUser {
	if row == nil {
		return nil
	}
	dept := ""
	if row.Department.Valid {
		dept = row.Department.String
	}
	// 业务展示用 SSO 名：username 未维护时用 user_key
	ssoName := row.Username
	if strings.TrimSpace(ssoName) == "" {
		ssoName = row.UserKey
	}
	status := row.Status
	if row.DeletedAt.Valid {
		status = "INACTIVE"
	}
	return &auth.AuthUser{
		ID:          row.Id,
		SSOUsername: ssoName,
		Department:  dept,
		Status:      status,
	}
}

// NormalizeSSOUsername trims spaces before lookup/insert.
func NormalizeSSOUsername(s string) string { return strings.TrimSpace(s) }
