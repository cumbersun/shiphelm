package cosignalauth

import (
	"context"
	"database/sql"
	"strings"
)

// UserProfile adds display-only claims; authentication remains based on issuer and subject.
type UserProfile struct {
	Identity
	Name    string `json:"name,omitempty"`
	Picture string `json:"picture,omitempty"`
}

func (s *Service) UserInfo(ctx context.Context, token string) (UserProfile, error) {
	identity, err := s.Authenticate(ctx, token, "openid")
	if err != nil {
		return UserProfile{}, err
	}
	var user struct {
		Username  string
		AvatarURL sql.NullString
	}
	if err = s.DB.WithContext(ctx).Table("users").Select("username, avatar_url").Where("id = ? AND deleted_at IS NULL", identity.UserID).Take(&user).Error; err != nil {
		return UserProfile{}, err
	}
	return UserProfile{Identity: identity, Name: strings.TrimSpace(user.Username), Picture: strings.TrimSpace(user.AvatarURL.String)}, nil
}
