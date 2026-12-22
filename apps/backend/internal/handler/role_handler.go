package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
)

type roleCatalogItem struct {
	RoleID    string `json:"roleId"`
	RoleKey   string `json:"roleKey"`
	RoleName  string `json:"roleName"`
	Category  string `json:"category"`
	SortOrder int64  `json:"sortOrder"`
}

type roleCatalogResponse struct {
	List []roleCatalogItem `json:"list"`
}

// ListRolesHandler returns active roles with category for frontend grouping.
func ListRolesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx == nil || svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "service unavailable")
			return
		}

		var rows []roleCatalogItem
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(`
select
	id as role_id,
	role_key,
	name as role_name,
	coalesce(nullif(trim(category), ''), 'OTHER') as category,
	sort_order
from public.roles
where deleted_at is null
  and status = 'ACTIVE'
order by sort_order asc, role_key asc
`).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		for i := range rows {
			rows[i].Category = strings.ToUpper(strings.TrimSpace(rows[i].Category))
		}

		// 白名单过滤（Nacos 配置），为空时不过滤。
		// 仓库 Tag 选择器需要完整的活动角色目录，由 includeAll 显式跳过白名单。
		whitelist := svcCtx.Conf().RoleWhitelist
		includeAll := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("includeAll")), "true")
		if len(whitelist) > 0 && !includeAll {
			filtered := make([]roleCatalogItem, 0, len(rows))
			whitelistSet := make(map[string]struct{}, len(whitelist))
			for _, w := range whitelist {
				whitelistSet[w] = struct{}{}
			}
			for _, r := range rows {
				if _, ok := whitelistSet[r.RoleKey]; ok {
					filtered = append(filtered, r)
				}
			}
			rows = filtered
		}

		writeLifecycleSuccess(r, w, http.StatusOK, roleCatalogResponse{List: rows})
	}
}
