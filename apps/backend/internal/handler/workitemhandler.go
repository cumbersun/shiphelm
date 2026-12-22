package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// firstNonEmptyQuery 从多个 key 中返回第一个非空的查询参数值
func firstNonEmptyQuery(q url.Values, keys ...string) string {
	for _, key := range keys {
		if v := q.Get(key); v != "" {
			return v
		}
	}
	return ""
}

type workItemPath struct {
	ID string `path:"id"`
}

// CreateWorkItemHandler 创建工作项
func CreateWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateWorkItemRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.Create(&req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// GetWorkItemHandler 获取工作项详情
func GetWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid work item id")
			return
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.Get(path.ID)
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "work item not found" {
				code = http.StatusNotFound
			}
			if code == http.StatusInternalServerError {
				writeLifecycleInternalError(r, w, err)
			} else {
				writeLifecycleCause(r, w, code, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetWorkItemContextHandler 获取工作项上下文
func GetWorkItemContextHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.GetContext(path.ID)
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "work item not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetWorkItemSkillsHandler 获取工作项关联技能
func GetWorkItemSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.GetSkills(path.ID, types.WorkItemSkillQuery{
			Q:          q.Get("q"),
			Offset:     offset,
			Limit:      limit,
			ExcludeIDs: q["exclude_id"],
		})
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "work item not found" {
				code = http.StatusNotFound
			} else if err.Error() == "forbidden" {
				code = http.StatusForbidden
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// ListWorkItemsHandler 工作项列表
func ListWorkItemsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		mine, _ := strconv.ParseBool(q.Get("mine"))

		// 兼容 camelCase 和 snake_case 两种命名
		req := &types.ListWorkItemsRequest{
			RequirementId:     firstNonEmptyQuery(q, "requirementId", "requirement_id"),
			RequirementNodeId: firstNonEmptyQuery(q, "requirementNodeId", "requirement_node_id"),
			BugId:             firstNonEmptyQuery(q, "bugId", "bug_id"),
			WorkItemType:      firstNonEmptyQuery(q, "workItemType", "work_item_type"),
			AssigneeUserId:    firstNonEmptyQuery(q, "assigneeUserId", "assignee_user_id"),
			Status:            q.Get("status"),
			Title:             q.Get("title"),
			SortBy:            firstNonEmptyQuery(q, "sortBy", "sort_by"),
			SortOrder:         firstNonEmptyQuery(q, "sortOrder", "sort_order"),
			Mine:              mine,
			Offset:            offset,
			Limit:             limit,
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.List(req)
		if err != nil {
			if errors.Is(err, logic.ErrWorkItemRequirementNotFound) {
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			} else {
				writeLifecycleInternalError(r, w, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// PatchWorkItemHandler 更新工作项
func PatchWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid work item id")
			return
		}

		var req types.PatchWorkItemRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		resp, err := svc.Patch(path.ID, &req)
		if err != nil {
			writeWorkItemMutationError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func writeWorkItemMutationError(r *http.Request, w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case err.Error() == "work item not found":
		code = http.StatusNotFound
	case errors.Is(err, logic.ErrWorkItemMutationForbidden), errors.Is(err, logic.ErrWorkItemFollowupForbidden):
		code = http.StatusForbidden
	case errors.Is(err, logic.ErrWorkItemTitleTooLong):
		code = http.StatusBadRequest
	case errors.Is(err, logic.ErrWorkItemMutationInvalidVersion):
		code = http.StatusUnprocessableEntity
	case errors.Is(err, logic.ErrWorkItemWorkflowCompletion), errors.Is(err, logic.ErrWorkItemWorkflowReopen), errors.Is(err, logic.ErrWorkItemFollowupNotCurrent), errors.Is(err, logic.ErrWorkItemFollowupUnassigned),
		errors.Is(err, logic.ErrWorkItemMutationConflict), errors.Is(err, logic.ErrWorkItemRequirementCompleted),
		errors.Is(err, logic.ErrAcceptanceReportRequiredForCompletion), errors.Is(err, logic.ErrRequirementCompleted), errors.Is(err, logic.ErrRequirementTerminated),
		errors.Is(err, logic.ErrRequirementSuspended), errors.Is(err, logic.ErrRegionalTaskRule):
		code = http.StatusConflict
	}
	if code == http.StatusInternalServerError {
		writeLifecycleInternalError(r, w, err)
		return
	}
	writeLifecycleCause(r, w, code, err)
}

// DeleteWorkItemHandler 删除工作项
func DeleteWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		svc := logic.NewWorkItemService(r.Context(), svcCtx)
		if err := svc.Delete(path.ID); err != nil {
			if errors.Is(err, logic.ErrWorkItemMutationConflict) {
				writeWorkItemMutationError(r, w, err)
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

// RunWorkItemMigrationHandler 运行工作项迁移
func RunWorkItemMigrationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.MigrationRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}

		migrator := logic.NewWorkItemMigration(r.Context(), svcCtx)
		resp, err := migrator.Run(req.DryRun, req.RequirementIds)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CheckWorkItemMigrationHandler 检查迁移状态
func CheckWorkItemMigrationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		requirementIds := q["requirementIds"]

		migrator := logic.NewWorkItemMigration(r.Context(), svcCtx)
		resp, err := migrator.CheckStatus(requirementIds)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
