package handler

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// ListRoleAssignmentsHandler 查询角色授权列表
func ListRoleAssignmentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 解析查询参数
		userID := r.URL.Query().Get("userId")
		roleType := r.URL.Query().Get("roleType")
		resourceID := r.URL.Query().Get("resourceId")

		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page <= 0 {
			page = 1
		}

		pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		if pageSize <= 0 {
			pageSize = 20
		}
		if pageSize > 100 {
			pageSize = 100
		}

		// 查询角色授权列表
		filter := repo.RoleAssignmentListFilter{
			UserID:     userID,
			RoleType:   roleType,
			ResourceID: resourceID,
			Offset:     (page - 1) * pageSize,
			Limit:      pageSize,
		}

		records, total, err := svcCtx.RoleAssignmentRepo.List(r.Context(), filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		// 转换为响应格式
		list := make([]types.RoleAssignment, 0, len(records))
		for _, record := range records {
			var expiresAt *int64
			if record.ExpiresAt.Valid {
				ts := record.ExpiresAt.Time.Unix()
				expiresAt = &ts
			}

			item := types.RoleAssignment{
				ID:            record.ID,
				RoleType:      record.RoleType,
				ResourceID:    record.ResourceID.String,
				UserGroupID:   record.UserGroupID.String,
				UserGroupName: record.UserGroupName,
				GrantedBy:     record.GrantedBy,
				GrantedByName: record.GrantedBy, // TODO: 需要查询用户名
				GrantedAt:     record.GrantedAt.Unix(),
				ExpiresAt:     expiresAt,
			}
			list = append(list, item)
		}

		response := types.RoleAssignmentListResponse{
			List:     list,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// CreateRoleAssignmentHandler 添加角色授权
func CreateRoleAssignmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateRoleAssignmentRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		// 参数校验
		if req.UserGroupID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "userGroupId is required")
			return
		}
		if req.RoleType == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "roleType is required")
			return
		}
		if req.RoleType == "SPACE_ADMIN" && req.ResourceID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "resourceId is required for SPACE_ADMIN")
			return
		}

		// 获取当前用户 ID（授权人）
		grantedBy := r.Header.Get("x-user-id")

		// 转换 ExpiresAt
		var expiresAt sql.NullTime
		if req.ExpiresAt != nil {
			expiresAt = sql.NullTime{
				Time:  time.Unix(*req.ExpiresAt, 0),
				Valid: true,
			}
		}

		// 创建角色授权
		input := repo.CreateRoleAssignmentInput{
			RoleType:    req.RoleType,
			ResourceID:  req.ResourceID,
			UserGroupID: req.UserGroupID,
			ExpiresAt:   expiresAt,
			GrantedBy:   grantedBy,
		}

		record, err := svcCtx.RoleAssignmentRepo.Create(r.Context(), input)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		var expiresAtResp *int64
		if record.ExpiresAt.Valid {
			ts := record.ExpiresAt.Time.Unix()
			expiresAtResp = &ts
		}

		response := types.RoleAssignment{
			ID:            record.ID,
			RoleType:      record.RoleType,
			ResourceID:    record.ResourceID.String,
			UserGroupID:   record.UserGroupID.String,
			UserGroupName: "", // 需要额外 JOIN user_groups 才能拿到
			GrantedBy:     record.GrantedBy,
			GrantedByName: grantedBy, // TODO: 需要查询用户名
			GrantedAt:     record.GrantedAt.Unix(),
			ExpiresAt:     expiresAtResp,
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

// DeleteRoleAssignmentHandler 移除角色授权
func DeleteRoleAssignmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		if err := svcCtx.RoleAssignmentRepo.Delete(r.Context(), id); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		response := map[string]string{
			"id":      id,
			"message": "deleted successfully",
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// ListUserRoleAssignmentsHandler 查询用户的角色授权
func ListUserRoleAssignmentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		userID := vars["id"]

		records, err := svcCtx.RoleAssignmentRepo.ListByUserID(r.Context(), userID)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		// 转换为响应格式
		list := make([]types.UserRole, 0, len(records))
		for _, record := range records {
			var expiresAt *int64
			if record.ExpiresAt.Valid {
				ts := record.ExpiresAt.Time.Unix()
				expiresAt = &ts
			}

			item := types.UserRole{
				ID:          record.ID,
				RoleType:    record.RoleType,
				ResourceID:  record.ResourceID.String,
				UserGroupID: record.UserGroupID.String,
				GrantedAt:   record.GrantedAt.Unix(),
				ExpiresAt:   expiresAt,
			}
			list = append(list, item)
		}

		response := types.UserRoleListResponse{
			List: list,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}
