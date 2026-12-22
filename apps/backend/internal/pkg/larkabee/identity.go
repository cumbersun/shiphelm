package larkabee

import (
	"context"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/model"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkcontact "github.com/larksuite/oapi-sdk-go/v3/service/contact/v3"
)

var ErrLarkUserNotMapped = errors.New("Lark user is not mapped to an AICP user")

type LarkUserProfile struct {
	Email string
	Name  string
}

type UserIdentity struct {
	UserID   string
	UserName string
	// UserKey 即 users.user_key（= SSO 用户名），签发委托会话时作为 ssoUserName。
	UserKey string
}

type UserIdentityResolver interface {
	Resolve(ctx context.Context, larkUserID string) (UserIdentity, error)
}

type LarkUserProfileLookup interface {
	GetUserProfile(ctx context.Context, larkUserID string) (LarkUserProfile, error)
}

type AICPUserKeyFinder interface {
	FindByUserKeys(ctx context.Context, keys []string) ([]*model.Users, error)
}

type userIdentityResolver struct {
	profiles LarkUserProfileLookup
	users    AICPUserKeyFinder
}

func NewUserIdentityResolver(profiles LarkUserProfileLookup, users AICPUserKeyFinder) UserIdentityResolver {
	return &userIdentityResolver{profiles: profiles, users: users}
}

func (r *userIdentityResolver) Resolve(ctx context.Context, larkUserID string) (UserIdentity, error) {
	if r == nil || r.profiles == nil || r.users == nil || strings.TrimSpace(larkUserID) == "" {
		return UserIdentity{}, ErrLarkUserNotMapped
	}
	profile, err := r.profiles.GetUserProfile(ctx, strings.TrimSpace(larkUserID))
	if err != nil {
		return UserIdentity{}, err
	}
	localPart, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(profile.Email)), "@")
	if !ok || strings.TrimSpace(localPart) == "" {
		return UserIdentity{}, ErrLarkUserNotMapped
	}
	rows, err := r.users.FindByUserKeys(ctx, []string{localPart})
	if err != nil {
		return UserIdentity{}, err
	}
	var matched *model.Users
	for _, row := range rows {
		if row == nil || !strings.EqualFold(strings.TrimSpace(row.UserKey), localPart) {
			continue
		}
		if matched != nil {
			return UserIdentity{}, ErrLarkUserNotMapped
		}
		matched = row
	}
	if matched == nil || strings.TrimSpace(matched.Id) == "" {
		return UserIdentity{}, ErrLarkUserNotMapped
	}
	name := strings.TrimSpace(matched.Username)
	if name == "" {
		name = strings.TrimSpace(profile.Name)
	}
	return UserIdentity{UserID: strings.TrimSpace(matched.Id), UserName: name, UserKey: strings.TrimSpace(matched.UserKey)}, nil
}

type contactUserGetter interface {
	Get(context.Context, *larkcontact.GetUserReq, ...larkcore.RequestOptionFunc) (*larkcontact.GetUserResp, error)
}

type sdkLarkUserProfileLookup struct {
	users contactUserGetter
}

func NewSDKLarkUserProfileLookup(client *lark.Client) LarkUserProfileLookup {
	if client == nil {
		return nil
	}
	return &sdkLarkUserProfileLookup{users: client.Contact.V3.User}
}

func NewLarkUserProfileLookup(config LarkChannelConfig) (LarkUserProfileLookup, error) {
	normalized, err := normalizeLarkChannelConfig(config)
	if err != nil {
		return nil, err
	}
	return NewSDKLarkUserProfileLookup(newLarkAPIClient(normalized)), nil
}

func (l *sdkLarkUserProfileLookup) GetUserProfile(ctx context.Context, larkUserID string) (LarkUserProfile, error) {
	req := larkcontact.NewGetUserReqBuilder().
		UserId(strings.TrimSpace(larkUserID)).
		UserIdType("open_id").
		Build()
	resp, err := l.users.Get(ctx, req)
	if err != nil {
		return LarkUserProfile{}, &dependencyError{operation: "get Lark user profile", cause: err}
	}
	if resp == nil || !resp.Success() || resp.Data == nil || resp.Data.User == nil {
		return LarkUserProfile{}, errors.New("get Lark user profile: invalid response")
	}
	user := resp.Data.User
	email := valueOrEmpty(user.Email)
	if email == "" {
		email = valueOrEmpty(user.EnterpriseEmail)
	}
	return LarkUserProfile{Email: email, Name: valueOrEmpty(user.Name)}, nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
