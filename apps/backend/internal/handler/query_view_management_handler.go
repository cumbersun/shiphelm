/*
 * @file internal/handler/query_view_management_handler.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package handler

import (
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

func QueryViewManagementHandler(svcCtx *svc.ServiceContext, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "view management storage is not configured")
			return
		}
		l := logic.NewQueryViewLogic(lifecycleAPIContext(r), svcCtx)
		var result any
		var err error
		path := queryViewPath{}
		if action != "catalog" && action != "create-folder" && action != "favorite" {
			if e := httpx.ParsePath(r, &path); e != nil || strings.TrimSpace(path.ID) == "" {
				writeLifecycleError(r, w, 400, "id is required")
				return
			}
		}
		switch action {
		case "catalog":
			result, err = l.ManagementCatalog(strings.TrimSpace(r.URL.Query().Get("spaceId")))
		case "create-folder":
			var f queryviews.Folder
			if err = decodeJSONBody(r, &f); err == nil {
				result, err = l.ManagementFolder("create", "", f)
			}
		case "rename-folder":
			var f queryviews.FolderUpdate
			if err = decodeJSONBody(r, &f); err == nil {
				result, err = l.UpdateManagementFolder(path.ID, f)
			}
		case "delete-folder":
			result, err = l.ManagementFolder("delete", path.ID, queryviews.Folder{})
		case "copy-folder":
			result, err = l.ManagementFolder("copy", path.ID, queryviews.Folder{})
		case "settings":
			var v queryviews.Settings
			if err = decodeJSONBody(r, &v); err == nil {
				result, err = l.SaveManagement(path.ID, v)
			}
		case "copy-view":
			result, err = l.CopyManagementView(path.ID)
		case "favorite":
			var f struct {
				Kind     string `json:"kind"`
				ID       string `json:"id"`
				Favorite bool   `json:"favorite"`
			}
			if err = decodeJSONBody(r, &f); err == nil {
				err = l.SetManagementFavorite(f.Kind, f.ID, f.Favorite)
			}
		}
		if err != nil {
			status := mapQueryViewErrorStatus(err)
			if errors.Is(err, queryviews.ErrForbidden) {
				status = 403
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				status = 404
			}
			if errors.Is(err, queryviews.ErrConflict) {
				status = 409
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		if result == nil {
			result = map[string]bool{"success": true}
		}
		writeLifecycleSuccess(r, w, http.StatusOK, result)
	}
}
