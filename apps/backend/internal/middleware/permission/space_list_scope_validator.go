package permission

import (
	"context"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// SpaceListScopeValidator 校验空间列表查询参数是否落在当前用户可查看空间内。
// 只作用于 GET /api/projects、GET /api/businesses、GET /api/businesses-tree。
// 必须排在 BusinessIsolationValidator 之后，此时 authorized_space_ids 已经算完。
type SpaceListScopeValidator struct{}

func NewSpaceListScopeValidator() *SpaceListScopeValidator {
	return &SpaceListScopeValidator{}
}

func (v *SpaceListScopeValidator) Name() string {
	return "space_list_scope"
}

func (v *SpaceListScopeValidator) ShouldSkip(_ context.Context, r *http.Request, vc *ValidatorContext) bool {
	if isSystemAdmin(vc) {
		return true
	}
	return !isSpaceScopedListRequest(r)
}

func (v *SpaceListScopeValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	if !isSpaceScopedListRequest(r) || isSystemAdmin(vc) {
		return true, nil
	}
	requested := requestedSpaceIDs(r)
	if len(requested) == 0 {
		return true, nil
	}
	authorized, ok := vc.Data["authorized_space_ids"].([]string)
	if !ok {
		logx.WithContext(ctx).Errorf("[space_list_scope] missing authorized spaces, user=%s, path=%s", userID, r.URL.Path)
		return false, nil
	}
	allowed := make(map[string]struct{}, len(authorized))
	for _, spaceID := range authorized {
		spaceID = strings.TrimSpace(spaceID)
		if spaceID != "" {
			allowed[spaceID] = struct{}{}
		}
	}
	for _, spaceID := range requested {
		if _, exists := allowed[spaceID]; !exists {
			logx.WithContext(ctx).Errorf("[space_list_scope] space access denied, user=%s, path=%s, space_id=%s", userID, r.URL.Path, spaceID)
			return false, nil
		}
	}
	return true, nil
}

func isSystemAdmin(vc *ValidatorContext) bool {
	if vc == nil {
		return false
	}
	isAdmin, _ := vc.Data["is_system_admin"].(bool)
	return isAdmin
}

func isSpaceScopedListRequest(r *http.Request) bool {
	if r == nil || r.URL == nil || r.Method != http.MethodGet {
		return false
	}
	switch r.URL.Path {
	case "/api/projects", "/api/businesses", "/api/businesses-tree":
		return true
	default:
		return false
	}
}

func requestedSpaceIDs(r *http.Request) []string {
	if r == nil || r.URL == nil {
		return nil
	}
	query := r.URL.Query()
	ids := make([]string, 0, 1)
	for _, key := range []string{"spaceId", "space_id", "spaceID"} {
		for _, value := range query[key] {
			value = strings.TrimSpace(value)
			if value != "" {
				ids = append(ids, value)
			}
		}
	}
	return ids
}
