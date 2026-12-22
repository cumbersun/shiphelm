package repo

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
)

type UserRoleScopeUserListParams struct {
	UserID   string
	Keyword  string
	Offset   int
	Limit    int
	SpaceIDs []string
}

type UserRoleScopeUserRow struct {
	UserID    string
	UserKey   string
	Username  string
	AvatarURL string
}

func ListUsersForRoleScope(ctx context.Context, usersModel model.UsersModel, p UserRoleScopeUserListParams) ([]UserRoleScopeUserRow, int64, error) {
	if usersModel == nil {
		return nil, 0, fmt.Errorf("users model not configured")
	}
	params := model.DirectoryUsersParams{
		UserID:   strings.TrimSpace(p.UserID),
		Keyword:  strings.TrimSpace(p.Keyword),
		Offset:   p.Offset,
		Limit:    p.Limit,
		SpaceIDs: p.SpaceIDs,
	}

	total, err := usersModel.CountDirectoryUsers(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []UserRoleScopeUserRow{}, 0, nil
	}

	rows, err := usersModel.FindDirectoryUsers(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	out := make([]UserRoleScopeUserRow, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		out = append(out, UserRoleScopeUserRow{
			UserID:    r.Id,
			UserKey:   r.UserKey,
			Username:  r.Username,
			AvatarURL: strings.TrimSpace(r.AvatarURL.String),
		})
	}
	return out, total, nil
}
