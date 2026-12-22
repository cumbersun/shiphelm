package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// GetMenusHandler 获取菜单列表
func GetMenusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		
		// 从 Context 获取用户角色信息（由中间件注入）
		permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
		if !ok {
			permissionData = make(map[string]interface{})
		}
		
		// 判断是否是管理员
		isAdmin := false
		if v, ok := permissionData["is_system_admin"].(bool); ok && v {
			isAdmin = true
		}
		if v, ok := permissionData["is_space_admin"].(bool); ok && v {
			isAdmin = true
		}
		
		// 根据角色返回不同菜单
		var menus []types.MenuItem
		if isAdmin {
			menus = types.GetAdminMenus()
		} else {
			menus = types.GetUserMenus()
		}
		
		// 返回结果
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]interface{}{
			"menus": menus,
		})
	}
}
