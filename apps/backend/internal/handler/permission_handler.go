package handler

import (
	"net/http"
	"strconv"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// ListPermissionGroupsHandler 查询权限组列表
func ListPermissionGroupsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 解析查询参数
		groupType := r.URL.Query().Get("groupType")
		category := r.URL.Query().Get("category")
		operationType := r.URL.Query().Get("operationType")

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

		// 查询权限组列表
		filter := repo.PermissionGroupListFilter{
			GroupType:     groupType,
			Category:      category,
			OperationType: operationType,
			Offset:        (page - 1) * pageSize,
			Limit:         pageSize,
		}

		records, total, err := svcCtx.PermissionRepo.ListPermissionGroups(r.Context(), filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		// 转换为响应格式
		list := make([]types.PermissionGroup, 0, len(records))
		for _, record := range records {
			item := types.PermissionGroup{
				ID:            record.ID,
				GroupKey:      record.GroupKey,
				Name:          record.Name,
				GroupType:     record.GroupType,
				Category:      record.Category.String,
				OperationType: record.OperationType.String,
				Description:   record.Description,
				CreatedAt:     record.CreatedAt.Unix(),
				UpdatedAt:     record.UpdatedAt.Unix(),
			}
			list = append(list, item)
		}

		response := types.PermissionGroupListResponse{
			List:     list,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// CreatePermissionGroupHandler 创建权限组
func CreatePermissionGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreatePermissionGroupRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		// 参数校验
		if req.GroupKey == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "groupKey is required")
			return
		}
		if req.Name == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "name is required")
			return
		}
		if req.GroupType == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "groupType is required")
			return
		}

		// 获取当前用户 ID
		userID := r.Header.Get("x-user-id")

		// 创建权限组
		input := repo.CreatePermissionGroupInput{
			GroupKey:      req.GroupKey,
			Name:          req.Name,
			GroupType:     req.GroupType,
			Category:      req.Category,
			OperationType: req.OperationType,
			Description:   req.Description,
			CreatedBy:     userID,
		}

		record, err := svcCtx.PermissionRepo.CreatePermissionGroup(r.Context(), input)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		response := types.PermissionGroup{
			ID:            record.ID,
			GroupKey:      record.GroupKey,
			Name:          record.Name,
			GroupType:     record.GroupType,
			Category:      record.Category.String,
			OperationType: record.OperationType.String,
			Description:   record.Description,
			CreatedAt:     record.CreatedAt.Unix(),
			UpdatedAt:     record.UpdatedAt.Unix(),
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

// GetPermissionGroupHandler 查询权限组详情
func GetPermissionGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		record, err := svcCtx.PermissionRepo.GetPermissionGroup(r.Context(), id)
		if err != nil {
			writeLifecycleError(r, w, http.StatusNotFound, "permission group not found")
			return
		}

		// 查询权限项数量
		itemCount, _ := svcCtx.PermissionRepo.GetPermissionItemCount(r.Context(), id)

		// 查询权限项列表
		itemRecords, _ := svcCtx.PermissionRepo.ListPermissionGroupItems(r.Context(), id)
		permissionItems := make([]types.PermissionItem, 0, len(itemRecords))
		for _, itemRecord := range itemRecords {
			// 查询权限项详情
			permItem, err := svcCtx.PermissionRepo.GetPermissionItem(r.Context(), itemRecord.PermissionItemID)
			if err != nil {
				continue
			}

			item := types.PermissionItem{
				ID:            permItem.ID,
				ItemKey:       permItem.ItemKey,
				Name:          permItem.Name,
				APIPath:       permItem.APIPath,
				HTTPMethod:    permItem.HTTPMethod,
				ResourceType:  permItem.ResourceType,
				OperationType: permItem.OperationType,
				Description:   permItem.Description,
				CreatedAt:     permItem.CreatedAt.Unix(),
				UpdatedAt:     permItem.UpdatedAt.Unix(),
			}
			permissionItems = append(permissionItems, item)
		}

		response := types.PermissionGroup{
			ID:                  record.ID,
			GroupKey:            record.GroupKey,
			Name:                record.Name,
			GroupType:           record.GroupType,
			Category:            record.Category.String,
			OperationType:       record.OperationType.String,
			Description:         record.Description,
			PermissionItemCount: itemCount,
			PermissionItems:     permissionItems,
			CreatedAt:           record.CreatedAt.Unix(),
			UpdatedAt:           record.UpdatedAt.Unix(),
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// UpdatePermissionGroupHandler 更新权限组
func UpdatePermissionGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		var req types.UpdatePermissionGroupRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		// 获取当前用户 ID
		userID := r.Header.Get("x-user-id")

		input := repo.UpdatePermissionGroupInput{
			ID:          id,
			Name:        req.Name,
			Description: req.Description,
			UpdatedBy:   userID,
		}

		record, err := svcCtx.PermissionRepo.UpdatePermissionGroup(r.Context(), input)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		response := types.PermissionGroup{
			ID:            record.ID,
			GroupKey:      record.GroupKey,
			Name:          record.Name,
			GroupType:     record.GroupType,
			Category:      record.Category.String,
			OperationType: record.OperationType.String,
			Description:   record.Description,
			UpdatedAt:     record.UpdatedAt.Unix(),
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// DeletePermissionGroupHandler 删除权限组
func DeletePermissionGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		if err := svcCtx.PermissionRepo.DeletePermissionGroup(r.Context(), id); err != nil {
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

// ListPermissionItemsHandler 查询权限项列表
func ListPermissionItemsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 解析查询参数
		resourceType := r.URL.Query().Get("resourceType")
		operationType := r.URL.Query().Get("operationType")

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

		// 查询权限项列表
		filter := repo.PermissionItemListFilter{
			ResourceType:  resourceType,
			OperationType: operationType,
			Offset:        (page - 1) * pageSize,
			Limit:         pageSize,
		}

		records, total, err := svcCtx.PermissionRepo.ListPermissionItems(r.Context(), filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		// 转换为响应格式
		list := make([]types.PermissionItem, 0, len(records))
		for _, record := range records {
			item := types.PermissionItem{
				ID:            record.ID,
				ItemKey:       record.ItemKey,
				Name:          record.Name,
				APIPath:       record.APIPath,
				HTTPMethod:    record.HTTPMethod,
				ResourceType:  record.ResourceType,
				OperationType: record.OperationType,
				Description:   record.Description,
				CreatedAt:     record.CreatedAt.Unix(),
				UpdatedAt:     record.UpdatedAt.Unix(),
			}
			list = append(list, item)
		}

		response := types.PermissionItemListResponse{
			List:     list,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// AddPermissionItemToGroupHandler 添加权限项到权限组
func AddPermissionItemToGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		groupID := vars["id"]

		var req types.AddPermissionItemToGroupRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		if req.PermissionItemID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "permissionItemId is required")
			return
		}

		if err := svcCtx.PermissionRepo.AddPermissionItemToGroup(r.Context(), groupID, req.PermissionItemID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		response := map[string]string{
			"groupId":          groupID,
			"permissionItemId": req.PermissionItemID,
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

// RemovePermissionItemFromGroupHandler 从权限组移除权限项
func RemovePermissionItemFromGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		groupID := vars["id"]
		permissionItemID := vars["permissionItemId"]

		if err := svcCtx.PermissionRepo.RemovePermissionItemFromGroup(r.Context(), groupID, permissionItemID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}
