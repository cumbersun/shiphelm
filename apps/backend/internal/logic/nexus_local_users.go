package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/types"
)

type nexusLocalUserLookup interface {
	FindOne(ctx context.Context, id string) (*model.Users, error)
	FindOneByUserKey(ctx context.Context, userKey string) (*model.Users, error)
	FindDirectoryUsers(ctx context.Context, params model.DirectoryUsersParams) ([]*model.UserDirectoryRow, error)
}

func resolveNexusGrantRequest(ctx context.Context, users nexusLocalUserLookup, req *types.GrantNexusWikiUsersReq) (nexus.GrantWikiUserPermissionsRequest, error) {
	if users == nil {
		return nexus.GrantWikiUserPermissionsRequest{}, ErrNexusUsersModelMissing
	}
	out := nexus.GrantWikiUserPermissionsRequest{
		Permission: strings.TrimSpace(req.Permission),
	}
	if identity := strings.TrimSpace(req.Identity); identity != "" {
		email, err := resolveNexusPermissionEmail(ctx, users, identity)
		if err != nil {
			return nexus.GrantWikiUserPermissionsRequest{}, err
		}
		out.Identity = email
	}
	out.Users = make([]nexus.GrantWikiUserPermissionRequest, 0, len(req.Users))
	for _, user := range req.Users {
		identity := strings.TrimSpace(user.Identity)
		if identity == "" {
			continue
		}
		email, err := resolveNexusPermissionEmail(ctx, users, identity)
		if err != nil {
			return nexus.GrantWikiUserPermissionsRequest{}, err
		}
		out.Users = append(out.Users, nexus.GrantWikiUserPermissionRequest{
			Identity:   email,
			Permission: strings.TrimSpace(user.Permission),
		})
	}
	return out, nil
}

func resolveNexusPermissionEmail(ctx context.Context, users nexusLocalUserLookup, identity string) (string, error) {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return "", ErrNexusPermissionUsersRequired
	}
	if row, err := users.FindOne(ctx, identity); err == nil && row != nil {
		return nexusEmailFromUserKey(row.UserKey), nil
	}
	if row, err := users.FindOneByUserKey(ctx, identity); err == nil && row != nil {
		return nexusEmailFromUserKey(row.UserKey), nil
	}
	return nexusEmailFromUserKey(identity), nil
}

func searchLocalNexusUsers(ctx context.Context, users nexusLocalUserLookup, q string, limit int) (*types.NexusUserListData, error) {
	if users == nil {
		return nil, ErrNexusUsersModelMissing
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := users.FindDirectoryUsers(ctx, model.DirectoryUsersParams{
		Status:  "ACTIVE",
		Keyword: strings.TrimSpace(q),
		Limit:   limit,
	})
	if err != nil {
		return nil, err
	}
	out := &types.NexusUserListData{Items: []types.NexusUserData{}}
	for _, row := range rows {
		if row == nil {
			continue
		}
		userKey := strings.TrimSpace(row.UserKey)
		if userKey == "" {
			continue
		}
		name := strings.TrimSpace(row.Username)
		if name == "" {
			name = userKey
		}
		avatarURL := ""
		if row.AvatarURL.Valid {
			avatarURL = strings.TrimSpace(row.AvatarURL.String)
		}
		out.Items = append(out.Items, types.NexusUserData{
			ID:        strings.TrimSpace(row.Id),
			Name:      name,
			Email:     nexusEmailFromUserKey(userKey),
			Identity:  userKey,
			AvatarURL: avatarURL,
		})
	}
	return out, nil
}

func nexusEmailFromUserKey(userKey string) string {
	userKey = strings.TrimSpace(userKey)
	if userKey == "" {
		return ""
	}
	if strings.Contains(userKey, "@") {
		return strings.ToLower(userKey)
	}
	return strings.ToLower(userKey) + "@gate.me"
}
