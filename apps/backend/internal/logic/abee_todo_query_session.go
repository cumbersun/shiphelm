package logic

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	"sort"
	"strings"
	"time"
)

var ErrAbeeTodoQueryForbidden = errors.New("verified current Lark TODO query scope required")
var ErrAbeeTodoQueryCursorInvalid = errors.New("Lark TODO continuation is invalid or expired")

// AbeeTodoQueryResult explicitly reports incomplete remote checks. An empty
// page with HasMore or UnverifiedCount is never evidence of no remaining TODOs.
type AbeeTodoQueryResult struct {
	Items           []AbeeTodoQueryItem `json:"items"`
	HasMore         bool                `json:"has_more"`
	NextCursor      string              `json:"next_cursor,omitempty"`
	UnverifiedCount int                 `json:"unverified_count"`
	CheckedAt       time.Time           `json:"checked_at"`
}

type abeeTodoQueryCursor struct {
	Scope  string                    `json:"s"`
	Cutoff time.Time                 `json:"c"`
	After  repo.AbeeTodoStatusCursor `json:"a"`
}

func abeeTodoQueryScopeDigest(scope abeeTodoQueryScope) string {
	groups := make([]string, 0, len(scope.groups))
	for _, g := range scope.groups {
		groups = append(groups, fmt.Sprintf("%s:%d", g.ChatID, g.Generation))
	}
	sort.Strings(groups)
	raw, _ := json.Marshal([]any{"abee-todo-query-v2", scope.environment, scope.appID, scope.actor, scope.messageID, scope.assignee, groups, scope.createdSince, scope.newestFirst})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func encodeAbeeTodoQueryCursor(scope abeeTodoQueryScope, after repo.AbeeTodoStatusCursor, key []byte) (string, error) {
	if len(key) < 16 || scope.cutoff.IsZero() || after.RecognizedAt.IsZero() || !after.RecognizedAt.Before(scope.cutoff) {
		return "", fmt.Errorf("invalid Abee TODO cursor state")
	}
	if _, err := uuid.Parse(after.ID); err != nil {
		return "", fmt.Errorf("invalid Abee TODO cursor row")
	}
	raw, err := json.Marshal(abeeTodoQueryCursor{Scope: abeeTodoQueryScopeDigest(scope), Cutoff: scope.cutoff, After: after})
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func decodeAbeeTodoQueryCursor(token string, scope abeeTodoQueryScope, key []byte, now time.Time) (repo.AbeeTodoStatusCursor, time.Time, error) {
	denied := func() (repo.AbeeTodoStatusCursor, time.Time, error) {
		return repo.AbeeTodoStatusCursor{}, time.Time{}, ErrAbeeTodoQueryCursorInvalid
	}
	if len(key) < 16 || len(token) > 2048 || now.IsZero() {
		return denied()
	}
	body, signature, ok := strings.Cut(token, ".")
	if !ok {
		return denied()
	}
	raw, e1 := base64.RawURLEncoding.DecodeString(body)
	sig, e2 := base64.RawURLEncoding.DecodeString(signature)
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	if e1 != nil || e2 != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return denied()
	}
	var cursor abeeTodoQueryCursor
	if json.Unmarshal(raw, &cursor) != nil || cursor.Scope != abeeTodoQueryScopeDigest(scope) || cursor.Cutoff.IsZero() || now.Sub(cursor.Cutoff) > 30*time.Minute || cursor.Cutoff.After(now.Add(2*time.Minute)) || cursor.After.RecognizedAt.IsZero() || !cursor.After.RecognizedAt.Before(cursor.Cutoff) {
		return denied()
	}
	if _, err := uuid.Parse(cursor.After.ID); err != nil {
		return denied()
	}
	return cursor.After, cursor.Cutoff, nil
}

// The resolver authenticates message sender and live group membership on both
// sides of the bounded remote reads. A cursor freezes time, never authorization.
func runAbeeTodoQuerySession(ctx context.Context, resolve func(context.Context) (abeeTodoQueryScope, error), reader abeeTodoQueryReader, getter abeeTodoTaskGetter, cursor string, limit int, key []byte, now time.Time, profiles ...larkabee.LarkUserProfileLookup) (AbeeTodoQueryResult, error) {
	empty := AbeeTodoQueryResult{}
	if resolve == nil || len(key) < 16 {
		return empty, ErrAbeeTodoQueryForbidden
	}
	scope, err := resolve(ctx)
	if err != nil {
		return empty, err
	}
	after := repo.AbeeTodoStatusCursor{}
	if cursor != "" {
		after, scope.cutoff, err = decodeAbeeTodoQueryCursor(cursor, scope, key, now)
		if err != nil {
			return empty, err
		}
	}
	page, err := readAbeeTodoQueryPage(ctx, scope, reader, getter, after, limit, now)
	if err != nil {
		return empty, err
	}
	// Display names are optional presentation facts, resolved only for owners
	// verified on this page. Authorization is checked again after these reads.
	if len(profiles) > 0 && profiles[0] != nil {
		nameCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		enrichAbeeTodoQueryNames(nameCtx, page.Items, profiles[0])
		cancel()
		if err := ctx.Err(); err != nil {
			return empty, err
		}
	}
	current, err := resolve(ctx)
	if err != nil {
		return empty, err
	}
	if abeeTodoQueryScopeDigest(current) != abeeTodoQueryScopeDigest(scope) {
		return empty, ErrAbeeTodoQueryForbidden
	}
	out := AbeeTodoQueryResult{Items: page.Items, HasMore: page.HasMore, UnverifiedCount: page.UnverifiedCount, CheckedAt: time.Now().UTC()}
	if page.HasMore {
		out.NextCursor, err = encodeAbeeTodoQueryCursor(scope, page.Next, key)
		if err != nil {
			return empty, err
		}
	}
	return out, nil
}

func enrichAbeeTodoQueryNames(ctx context.Context, items []AbeeTodoQueryItem, profiles larkabee.LarkUserProfileLookup) {
	cache := map[string]string{}
	for i := range items {
		item := &items[i]
		if !item.AssigneesVerified || item.Status == "unverified" {
			continue
		}
		ids := item.AssigneeOpenIDs
		if len(ids) == 0 && item.AssigneeOpenID != "" {
			ids = []string{item.AssigneeOpenID}
		}
		for _, id := range ids {
			if id == "" {
				continue
			}
			name, seen := cache[id]
			if !seen {
				if len(cache) >= 20 || ctx.Err() != nil {
					continue
				}
				cache[id] = ""
				profile, err := profiles.GetUserProfile(ctx, id)
				if err == nil {
					name = strings.TrimSpace(profile.Name)
					cache[id] = name
				}
			}
			if name != "" {
				if item.AssigneeNames == nil {
					item.AssigneeNames = map[string]string{}
				}
				item.AssigneeNames[id] = name
			}
		}
	}
}
