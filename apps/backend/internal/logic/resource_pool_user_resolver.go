package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/google/uuid"
)

// ResourcePoolLarkUserLookup resolves existing local users by account key or username.
type ResourcePoolLarkUserLookup interface {
	FindByUserKeys(context.Context, []string) ([]*model.Users, error)
}

// ResolveResourcePoolLarkUser links a Lark identity to an existing local user.
// user_key is preferred over username; both are matched case-insensitively.
func ResolveResourcePoolLarkUser(ctx context.Context, users ResourcePoolLarkUserLookup, user LarkSnapshotUser) (uuid.UUID, error) {
	if users == nil {
		return uuid.Nil, errors.New("resource pool user lookup is nil")
	}
	key := strings.TrimSpace(user.UserID)
	if key == "" {
		key = strings.TrimSpace(user.OpenID)
	}
	if key == "" {
		return uuid.Nil, errors.New("lark user identity is empty")
	}

	rows, err := users.FindByUserKeys(ctx, []string{key})
	if err != nil {
		return uuid.Nil, fmt.Errorf("resolve lark user %q by case-insensitive key or username: %w", key, err)
	}
	var userKeyMatches, usernameMatches []*model.Users
	for _, candidate := range rows {
		if candidate == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(candidate.UserKey), key) {
			userKeyMatches = append(userKeyMatches, candidate)
		} else if strings.EqualFold(strings.TrimSpace(candidate.Username), key) {
			usernameMatches = append(usernameMatches, candidate)
		}
	}

	var row *model.Users
	if len(userKeyMatches) > 1 {
		return uuid.Nil, fmt.Errorf("resolve lark user %q: ambiguous case-insensitive user_key matches (%d)", key, len(userKeyMatches))
	}
	if len(userKeyMatches) == 1 {
		row = userKeyMatches[0]
	} else if len(usernameMatches) > 1 {
		return uuid.Nil, fmt.Errorf("resolve lark user %q: ambiguous case-insensitive username matches (%d)", key, len(usernameMatches))
	} else if len(usernameMatches) == 1 {
		row = usernameMatches[0]
	} else {
		return uuid.Nil, nil
	}

	if row == nil {
		return uuid.Nil, fmt.Errorf("resolve lark user %q returned an empty user", key)
	}
	resolvedID, err := uuid.Parse(row.Id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid users.id for lark user %q: %w", key, err)
	}
	return resolvedID, nil
}
