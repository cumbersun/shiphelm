package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

// bindingsFromBusinessPermissions 从请求体解析绑定；返回 repo 绑定行及用于空间校验的去重 businessId 列表。
func bindingsFromBusinessPermissions(in []types.UserGroupBusinessPermission) ([]repo.UserGroupBusinessBinding, []string) {
	seen := make(map[string]struct{})
	bindings := make([]repo.UserGroupBusinessBinding, 0, len(in))
	ids := make([]string, 0, len(in))
	for _, p := range in {
		bid := strings.TrimSpace(p.BusinessID)
		if bid == "" {
			continue
		}
		if _, ok := seen[bid]; ok {
			continue
		}
		seen[bid] = struct{}{}
		ids = append(ids, bid)
		bindings = append(bindings, repo.UserGroupBusinessBinding{
			BusinessID:        bid,
			PermissionGroupID: strings.TrimSpace(p.PermissionGroupID),
		})
	}
	return bindings, ids
}

func userGroupBusinessPermissionsToTypes(rows []repo.UserGroupBusinessPermissionOut) []types.UserGroupBusinessPermission {
	out := make([]types.UserGroupBusinessPermission, 0, len(rows))
	for _, r := range rows {
		out = append(out, types.UserGroupBusinessPermission{
			BusinessID:          strings.TrimSpace(r.BusinessID),
			BusinessName:        strings.TrimSpace(r.BusinessName),
			ParentBusinessID:    strings.TrimSpace(r.ParentBusinessID),
			ParentBusinessName:  strings.TrimSpace(r.ParentBusinessName),
			PermissionGroupID:   strings.TrimSpace(r.PermissionGroupID),
			PermissionGroupName: strings.TrimSpace(r.PermissionGroupName),
		})
	}
	return out
}

func loadUserGroupBusinessPermissionsMap(ctx context.Context, svcCtx *svc.ServiceContext, userGroupIDs []string) (map[string][]repo.UserGroupBusinessPermissionOut, error) {
	if svcCtx == nil || svcCtx.BusinessUserGroupPermissionRepo == nil || svcCtx.DefaultDB == nil {
		return map[string][]repo.UserGroupBusinessPermissionOut{}, nil
	}
	return svcCtx.BusinessUserGroupPermissionRepo.ListWithDetailsByUserGroupIDs(ctx, svcCtx.DefaultDB, userGroupIDs)
}

func validateBusinessIDsInSpace(ctx context.Context, tx *gorm.DB, svcCtx *svc.ServiceContext, spaceID string, businessIDs []string) error {
	if len(businessIDs) == 0 {
		return nil
	}
	if strings.TrimSpace(spaceID) == "" {
		return fmt.Errorf("spaceId is required when binding business lines")
	}
	if svcCtx.BusinessUserGroupPermissionRepo == nil {
		return fmt.Errorf("business user group permission repository not configured")
	}
	n, err := svcCtx.BusinessUserGroupPermissionRepo.CountBusinessesInSpace(ctx, tx, spaceID, businessIDs)
	if err != nil {
		return fmt.Errorf("validate business in space: %w", err)
	}
	if int(n) != len(businessIDs) {
		return fmt.Errorf("one or more business ids are not configured for this space: expected %d, found %d", len(businessIDs), n)
	}
	leaves, err := svcCtx.BusinessUserGroupPermissionRepo.CountActiveLeafBusinessesInSpace(ctx, tx, spaceID, businessIDs)
	if err != nil {
		return fmt.Errorf("validate business leaf: %w", err)
	}
	if int(leaves) != len(dedupedBusinessIDs(businessIDs)) {
		return repo.ErrGroupBusinessNotLeaf
	}
	return nil
}

func dedupedBusinessIDs(businessIDs []string) []string {
	seen := make(map[string]struct{}, len(businessIDs))
	out := make([]string, 0, len(businessIDs))
	for _, id := range businessIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func buildUserGroupResponse(ctx context.Context, svcCtx *svc.ServiceContext, record repo.UserGroupRecord, createdByName, createdByAvatarURL string) (types.UserGroup, error) {
	ids := []string{record.ID}
	m, err := loadUserGroupBusinessPermissionsMap(ctx, svcCtx, ids)
	if err != nil {
		return types.UserGroup{}, err
	}
	item := types.UserGroup{
		ID:                 record.ID,
		SpaceID:            record.SpaceID.String,
		Name:               record.Name,
		Description:        record.Description,
		GroupType:          record.GroupType,
		CreatedBy:          record.CreatedBy,
		CreatedByName:      createdByName,
		CreatedByAvatarURL: createdByAvatarURL,
		CreatedAt:          record.CreatedAt.Unix(),
		UpdatedAt:          record.UpdatedAt.Unix(),
	}
	if rows := m[record.ID]; len(rows) > 0 {
		item.BusinessPermissions = userGroupBusinessPermissionsToTypes(rows)
	}
	return item, nil
}

// isSystemAdminFromRequest 判断当前请求用户是否是系统管理员
func isSystemAdminFromRequest(r *http.Request) bool {
	permissionData, ok := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
	return isSystemAdmin
}

// isSpaceAdminFromRequest 判断当前请求用户是否是空间管理员
func isSpaceAdminFromRequest(r *http.Request) bool {
	permissionData, ok := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isSpaceAdmin, _ := permissionData["is_space_admin"].(bool)
	return isSpaceAdmin
}

// hasSpaceAccess 校验当前用户是否有权限访问指定空间
func hasSpaceAccess(r *http.Request, spaceID string) bool {
	if spaceID == "" {
		return false // 未指定空间，无权访问
	}
	scope, hasScope := ctxkey.GetListScope(r.Context())
	if !hasScope {
		// 未注入 scope 信息，保守拒绝
		return false
	}
	for _, sid := range scope.SpaceIDs {
		if sid == spaceID {
			return true
		}
	}
	return false
}

// ListUserGroupsHandler 查询用户组列表
func ListUserGroupsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceID := r.URL.Query().Get("spaceId")

		// 权限校验：系统管理员直接放行；否则需指定 spaceId 且为空间成员
		if !isSystemAdminFromRequest(r) {
			if spaceID == "" || !hasSpaceAccess(r, spaceID) {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupSpace.Error())
				return
			}
		}
		groupType := r.URL.Query().Get("groupType")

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

		filter := repo.UserGroupListFilter{
			SpaceID:   spaceID,
			GroupType: groupType,
			Offset:    (page - 1) * pageSize,
			Limit:     pageSize,
		}

		records, total, err := svcCtx.UserGroupRepo.List(r.Context(), filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		groupIDs := make([]string, 0, len(records))
		for _, record := range records {
			groupIDs = append(groupIDs, record.ID)
		}
		bugpMap, err := loadUserGroupBusinessPermissionsMap(r.Context(), svcCtx, groupIDs)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		list := make([]types.UserGroup, 0, len(records))

		// 收集创建人 ID 用于批量查询
		createdByIDs := make([]string, 0, len(records))
		for _, record := range records {
			createdByIDs = append(createdByIDs, record.CreatedBy)
		}

		// 批量查询创建人信息
		type createdByInfo struct {
			Name      string
			AvatarURL string
		}
		createdByMap := make(map[string]createdByInfo)
		if len(createdByIDs) > 0 && svcCtx.UsersModel != nil {
			users, err := svcCtx.UsersModel.FindByIDs(r.Context(), createdByIDs)
			if err != nil {
				logx.WithContext(r.Context()).Errorf("[user_group_list] 批量查询创建人失败，err=%v", err)
			} else {
				for _, user := range users {
					name := user.Username
					if strings.TrimSpace(name) == "" {
						name = user.UserKey
					}
					if strings.TrimSpace(name) == "" {
						name = user.Id
					}
					createdByMap[user.Id] = createdByInfo{
						Name:      name,
						AvatarURL: strings.TrimSpace(user.AvatarURL.String),
					}
				}
			}
		}

		// 批量查询成员数
		memberCountMap := make(map[string]int64)
		for _, gid := range groupIDs {
			count, err := svcCtx.UserGroupRepo.GetMemberCount(r.Context(), gid)
			if err != nil {
				logx.WithContext(r.Context()).Errorf("[user_group_list] 查询成员数失败 groupId=%s err=%v", gid, err)
				count = 0
			}
			memberCountMap[gid] = count
		}

		for _, record := range records {
			item := types.UserGroup{
				ID:                 record.ID,
				SpaceID:            record.SpaceID.String,
				Name:               record.Name,
				Description:        record.Description,
				GroupType:          record.GroupType,
				MemberCount:        memberCountMap[record.ID],
				CreatedBy:          record.CreatedBy,
				CreatedByName:      createdByMap[record.CreatedBy].Name,
				CreatedByAvatarURL: createdByMap[record.CreatedBy].AvatarURL,
				CreatedAt:          record.CreatedAt.Unix(),
				UpdatedAt:          record.UpdatedAt.Unix(),
			}
			if rows := bugpMap[record.ID]; len(rows) > 0 {
				item.BusinessPermissions = userGroupBusinessPermissionsToTypes(rows)
			}
			list = append(list, item)
		}

		response := types.UserGroupListResponse{
			List:     list,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// CreateUserGroupHandler 创建用户组
func CreateUserGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateUserGroupRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		if req.Name == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "name is required")
			return
		}

		if req.GroupType == "" {
			req.GroupType = "NORMAL"
		}

		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		bindings, businessIDs := bindingsFromBusinessPermissions(req.BusinessPermissions)

		input := repo.CreateUserGroupInput{
			SpaceID:     req.SpaceID,
			Name:        req.Name,
			Description: req.Description,
			GroupType:   req.GroupType,
			CreatedBy:   userID,
		}

		if svcCtx.UserGroupRepo == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}

		var record repo.UserGroupRecord
		var err error

		if len(bindings) > 0 {
			if strings.TrimSpace(req.SpaceID) == "" {
				writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required when businessPermissions is not empty")
				return
			}
			if svcCtx.DefaultDB == nil || svcCtx.BusinessUserGroupPermissionRepo == nil {
				writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
				return
			}
			err = svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
				ug := repo.NewUserGroupRepository(tx)
				rec, e := ug.Create(r.Context(), input)
				if e != nil {
					return e
				}
				record = rec
				if e := validateBusinessIDsInSpace(r.Context(), tx, svcCtx, req.SpaceID, businessIDs); e != nil {
					return e
				}
				return svcCtx.BusinessUserGroupPermissionRepo.ReplaceBindings(
					r.Context(), tx, record.ID, bindings, userID)
			})
		} else {
			record, err = svcCtx.UserGroupRepo.Create(r.Context(), input)
		}

		if err != nil {
			status := http.StatusInternalServerError
			msg := err.Error()
			if errors.Is(err, repo.ErrUserGroupAlreadyExists) {
				status = http.StatusConflict
				msg = "user group name already exists in this space"
			} else if errors.Is(err, repo.ErrGroupBusinessNotLeaf) || strings.Contains(msg, "spaceId is required") || strings.Contains(msg, "not configured for this space") {
				status = http.StatusBadRequest
			}
			writeLifecycleError(r, w, status, msg)
			return
		}

		response, err := buildUserGroupResponse(r.Context(), svcCtx, record, userID, "")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

// GetUserGroupHandler 查询用户组详情
func GetUserGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		record, err := svcCtx.UserGroupRepo.Get(r.Context(), id)
		if err != nil {
			writeLifecycleError(r, w, http.StatusNotFound, "user group not found")
			return
		}

		// 权限校验：仅系统管理员或空间管理员可查询用户组详情
		if !isSystemAdminFromRequest(r) && !isSpaceAdminFromRequest(r) {
			writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupDetail.Error())
			return
		}
		// 空间管理员只能查看自己空间的用户组
		if !isSystemAdminFromRequest(r) {
			recordSpaceID := strings.TrimSpace(record.SpaceID.String)
			if recordSpaceID == "" || !hasSpaceAccess(r, recordSpaceID) {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupSpace.Error())
				return
			}
		}

		memberCount, _ := svcCtx.UserGroupRepo.GetMemberCount(r.Context(), id)

		response, err := buildUserGroupResponse(r.Context(), svcCtx, record, record.CreatedBy, "")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		response.MemberCount = memberCount

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// UpdateUserGroupHandler 更新用户组
func UpdateUserGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		var req types.UpdateUserGroupRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)

		prev, err := svcCtx.UserGroupRepo.Get(r.Context(), id)
		if err != nil {
			writeLifecycleError(r, w, http.StatusNotFound, "user group not found")
			return
		}

		input := repo.UpdateUserGroupInput{
			ID:          id,
			Name:        req.Name,
			Description: req.Description,
			GroupType:   req.GroupType,
			UpdatedBy:   userID,
		}

		var record repo.UserGroupRecord

		if req.BusinessPermissions != nil {
			if svcCtx.DefaultDB == nil || svcCtx.BusinessUserGroupPermissionRepo == nil {
				writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
				return
			}
			bindings, businessIDs := bindingsFromBusinessPermissions(req.BusinessPermissions)
			spaceID := strings.TrimSpace(prev.SpaceID.String)
			if len(bindings) > 0 && spaceID == "" {
				writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required on user group when binding business lines")
				return
			}
			err = svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
				ug := repo.NewUserGroupRepository(tx)
				rec, e := ug.Update(r.Context(), input)
				if e != nil {
					return e
				}
				record = rec
				if len(businessIDs) > 0 {
					if e := validateBusinessIDsInSpace(r.Context(), tx, svcCtx, spaceID, businessIDs); e != nil {
						return e
					}
				}
				return svcCtx.BusinessUserGroupPermissionRepo.ReplaceBindings(
					r.Context(), tx, id, bindings, userID)
			})
		} else {
			record, err = svcCtx.UserGroupRepo.Update(r.Context(), input)
		}

		if err != nil {
			status := http.StatusInternalServerError
			msg := err.Error()
			if errors.Is(err, repo.ErrUserGroupAlreadyExists) {
				status = http.StatusConflict
				msg = "user group name already exists in this space"
			} else if errors.Is(err, repo.ErrGroupBusinessNotLeaf) || strings.Contains(msg, "spaceId is required") || strings.Contains(msg, "not configured for this space") {
				status = http.StatusBadRequest
			}
			writeLifecycleError(r, w, status, msg)
			return
		}

		response, err := buildUserGroupResponse(r.Context(), svcCtx, record, userID, "")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// DeleteUserGroupHandler 删除用户组
func DeleteUserGroupHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		id := vars["id"]

		if err := svcCtx.UserGroupRepo.Delete(r.Context(), id); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		if svcCtx.BusinessUserGroupPermissionRepo != nil && svcCtx.DefaultDB != nil {
			_ = svcCtx.BusinessUserGroupPermissionRepo.SoftDeleteByUserGroupID(r.Context(), svcCtx.DefaultDB, id)
		}

		response := map[string]string{
			"id":      id,
			"message": "deleted successfully",
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// ListUserGroupMembersHandler 查询用户组成员列表
func ListUserGroupMembersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		userGroupID := vars["id"]

		// 权限校验：仅系统管理员或空间管理员可查询用户组成员
		if !isSystemAdminFromRequest(r) && !isSpaceAdminFromRequest(r) {
			writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupDetail.Error())
			return
		}
		// 空间管理员需校验用户组所属空间
		if !isSystemAdminFromRequest(r) {
			rec, err := svcCtx.UserGroupRepo.Get(r.Context(), userGroupID)
			if err != nil {
				writeLifecycleError(r, w, http.StatusNotFound, "user group not found")
				return
			}
			recordSpaceID := strings.TrimSpace(rec.SpaceID.String)
			if recordSpaceID == "" || !hasSpaceAccess(r, recordSpaceID) {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupSpace.Error())
				return
			}
		}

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

		filter := repo.MemberListFilter{
			Offset: (page - 1) * pageSize,
			Limit:  pageSize,
		}

		records, total, err := svcCtx.UserGroupRepo.ListMembers(r.Context(), userGroupID, filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		list := make([]types.UserGroupMember, 0, len(records))
		for _, record := range records {
			item := types.UserGroupMember{
				ID:           record.ID,
				UserGroupID:  record.UserGroupID,
				UserID:       record.UserID,
				UserKey:      record.UserKey,
				Username:     record.Username,
				AvatarURL:    record.AvatarURL,
				Department:   record.Department,
				JoinedBy:     record.JoinedBy,
				JoinedByName: record.JoinedByName,
				JoinedAt:     record.JoinedAt.Unix(),
			}
			list = append(list, item)
		}

		response := types.UserGroupMemberListResponse{
			List:     list,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		}

		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// AddUserGroupMemberHandler 添加用户组成员
func AddUserGroupMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		userGroupID := vars["id"]

		// 权限校验：仅系统管理员或空间管理员可添加用户组成员
		if !isSystemAdminFromRequest(r) && !isSpaceAdminFromRequest(r) {
			writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupDetail.Error())
			return
		}
		if !isSystemAdminFromRequest(r) {
			rec, err := svcCtx.UserGroupRepo.Get(r.Context(), userGroupID)
			if err != nil {
				writeLifecycleError(r, w, http.StatusNotFound, "user group not found")
				return
			}
			recordSpaceID := strings.TrimSpace(rec.SpaceID.String)
			if recordSpaceID == "" || !hasSpaceAccess(r, recordSpaceID) {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupSpace.Error())
				return
			}
		}

		var req types.AddUserGroupMemberRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		if req.UserID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "userId is required")
			return
		}

		operatorID, _ := r.Context().Value(ctxkey.UserIDKey).(string)

		input := repo.AddUserGroupMemberInput{
			UserGroupID: userGroupID,
			UserID:      req.UserID,
			JoinedBy:    operatorID,
		}

		record, err := svcCtx.UserGroupRepo.AddMember(r.Context(), input)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		response := map[string]any{
			"id":           record.ID,
			"userGroupId":  record.UserGroupID,
			"userId":       record.UserID,
			"joinedBy":     record.JoinedBy,
			"joinedByName": operatorID,
			"joinedAt":     record.JoinedAt.Unix(),
		}

		writeLifecycleSuccess(r, w, http.StatusCreated, response)
	}
}

// RemoveUserGroupMemberHandler 移除用户组成员
func RemoveUserGroupMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := pathvar.Vars(r)
		userGroupID := vars["id"]
		userID := vars["userId"]

		// 权限校验：仅系统管理员或空间管理员可移除用户组成员
		if !isSystemAdminFromRequest(r) && !isSpaceAdminFromRequest(r) {
			writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupDetail.Error())
			return
		}
		if !isSystemAdminFromRequest(r) {
			rec, err := svcCtx.UserGroupRepo.Get(r.Context(), userGroupID)
			if err != nil {
				writeLifecycleError(r, w, http.StatusNotFound, "user group not found")
				return
			}
			recordSpaceID := strings.TrimSpace(rec.SpaceID.String)
			if recordSpaceID == "" || !hasSpaceAccess(r, recordSpaceID) {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermUserGroupSpace.Error())
				return
			}
		}

		if err := svcCtx.UserGroupRepo.RemoveMember(r.Context(), userGroupID, userID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}
