package handler

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// 用例管理平台 handlers（§7）。错误统一走 writeCaseError（§18/§19-13 信封）。

func writeCaseError(w http.ResponseWriter, r *http.Request, cerr *logic.CaseError) {
	if data := cerr.Envelope(); data != nil {
		lifecyclehttp.WriteErrorWithStringCodeData(w, r, cerr.Status, cerr.Code, cerr.Message, data)
		return
	}
	lifecyclehttp.WriteErrorWithStringCode(w, r, cerr.Status, cerr.Code, cerr.Message)
}

func caseParse[T any](w http.ResponseWriter, r *http.Request) (*T, bool) {
	var req T
	if err := httpx.Parse(r, &req); err != nil {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "CASE_INVALID_PARAM", err.Error())
		return nil, false
	}
	return &req, true
}

// ===== 模块树 =====

func CaseModuleListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseModuleListReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseModuleList(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseModuleCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseModuleCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseModuleCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseModulePatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseModulePatchReq](w, r)
		if !ok {
			return
		}
		node, cerr := logic.CaseModuleRename(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, node)
	}
}

func CaseModuleMoveHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseModuleMoveReq](w, r)
		if !ok {
			return
		}
		node, cerr := logic.CaseModuleMove(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, node)
	}
}

func CaseModuleDeleteCheckHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseModuleDeleteCheck(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseModuleDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseModuleDelete(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

// ===== 用例集 =====

func CaseSetListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetListReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetList(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseSetCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseSetGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseSetPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetPatchReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetPatch(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		item, cerr := logic.CaseSetGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseSetDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetDelete(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseSetMoveHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetMoveReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetMove(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseSetArchiveHandler(svcCtx *svc.ServiceContext, archive bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetArchive(r.Context(), svcCtx, req.ID, archive); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		item, cerr := logic.CaseSetGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseSetRestoreHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetRestore(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseSetUnblockHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetUnblockReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetUnblock(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseSetLinkRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseSetLinkRequirementReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetLinkRequirement(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseSetVersionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetVersions(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseSetChangesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseChangesReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetChanges(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseGraphHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseGraphReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseGraph(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseSetPublishHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CasePublishReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSetPublish(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== 草稿 =====

func caseIfMatchRev(r *http.Request) int64 {
	raw := strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`)
	if raw == "" {
		return 0
	}
	rev, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return -1 // 非法头 → 必然失配
	}
	return rev
}

func CaseDraftGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseDraftGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseDraftPutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseDraftPutReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseDraftPut(r.Context(), svcCtx, req, caseIfMatchRev(r))
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseDraftDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseDraftDelete(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseDraftMergeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseDraftMergeReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseDraftMerge(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseDraftCommitHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseDraftCommitReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseDraftCommit(r.Context(), svcCtx, req)
		if cerr != nil {
			// 冲突（FR09.6：整体未落库）已由 logic 以 409 CASE_DRAFT_CONFLICT / 422 CASE_FIELD_VALIDATION 错误信封返回。
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== 用例 =====

func CaseBatchGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseBatchGetReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseBatchGet(r.Context(), svcCtx, req.IDs)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseVersionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseVersions(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseRollbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseRollbackReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseRollback(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseRestoreHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseRestore(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseLifecycleHandler(svcCtx *svc.ServiceContext, target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseDeprecateReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseSetLifecycle(r.Context(), svcCtx, req.ID, target, req.Reason); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		item, cerr := logic.CaseGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseGroupDeleteCheckHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseGroupDeleteCheck(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseGroupPatchHandler PATCH /api/case-groups/{id}：既有分组改名（立即生效的结构操作）。
func CaseGroupPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseGroupPatchReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseGroupRename(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseGroupDeleteHandler DELETE /api/case-groups/{id}?mode=LIFT|RECYCLE：既有分组删除（立即生效的结构操作）。
func CaseGroupDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseGroupDeleteReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseGroupDelete(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== 回收站 / 转化 / 导入 =====

func CaseRecycleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseRecycleReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseRecycleList(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseConvertPreviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseConvertPreviewReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseConvertPreview(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseConvertCommitHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseConvertCommitReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseConvertCommit(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseImportCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseImportCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseImportCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseImportGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseImportGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseImportPreviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseImportPreview(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseImportConfirmHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseImportConfirmStart(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseImportRevertHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseImportRevert(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== 配置 =====

func CaseTagListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseTagListReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseTagList(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseTagCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseTagCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseTagCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseTagPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseTagPatchReq](w, r)
		if !ok {
			return
		}
		item, cerr := logic.CaseTagPatch(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseTagDisableHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		item, cerr := logic.CaseTagDisable(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseTagMergeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseTagMergeReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseTagMerge(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseTagApproveHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseTagApproveReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseTagApprove(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseFieldDefListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseFieldDefListReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseFieldDefList(r.Context(), svcCtx, req.BusinessID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseFieldDefCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseFieldDefCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseFieldDefCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseFieldDefPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseFieldDefPatchReq](w, r)
		if !ok {
			return
		}
		item, cerr := logic.CaseFieldDefPatch(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseFieldDefDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseFieldDefDelete(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

type caseBusinessSettingsPath struct {
	BusinessID string `path:"businessId"`
}

func CaseBusinessSettingsGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[caseBusinessSettingsPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseBusinessSettingsGet(r.Context(), svcCtx, req.BusinessID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseBusinessSettingsPutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseBusinessSettingsPutReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseBusinessSettingsPut(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

// ===== 提案（批次二 A） =====

func CaseProposalListHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseProposalList(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseProposalDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseProposalDetail(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseProposalAcceptHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseProposalDecideReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseProposalAccept(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseProposalRejectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseProposalDecideReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseProposalReject(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

type caseProposalItemPath struct {
	ID  string `path:"id"`
	Idx int    `path:"idx"`
}

func CaseProposalItemRevertHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[caseProposalItemPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseProposalItemRevert(r.Context(), svcCtx, req.ID, req.Idx)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== Agent 侧（§8） =====

func AgentCaseSetSaveHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.AgentCaseSaveReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseAgentSave(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func AgentCaseSetGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.AgentCaseGetReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseAgentGet(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

type agentCaseWriteRequestPath struct {
	RequestID string `path:"requestId"`
}

func AgentCaseWriteRequestGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[agentCaseWriteRequestPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseAgentWriteRequestGet(r.Context(), svcCtx, req.RequestID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func AgentCaseFieldRulesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.AgentCaseFieldRulesReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseAgentFieldRules(r.Context(), svcCtx, req.BusinessID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseHealthHandler /internal/v1/case-health 运维自检（§19-9，Inner server）。
func CaseHealthHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp := logic.CaseHealth(r.Context(), svcCtx)
		status := http.StatusOK
		if !resp.Healthy {
			status = http.StatusServiceUnavailable
		}
		lifecyclehttp.WriteSuccess(w, r, status, resp)
	}
}

// ===== 评审（批次二 A，§5.4） =====

func CaseReviewCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseReviewGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseReviewCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewCommentReq](w, r)
		if !ok {
			return
		}
		item, cerr := logic.CaseReviewComment(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseReviewMarkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewMarkReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseReviewMark(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseReviewCloseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewCloseReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewClose(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseReviewWithdrawHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseReviewWithdraw(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		item, cerr := logic.CaseReviewGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, item)
	}
}

func CaseReviewParticipantDoneHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewDonePath](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseReviewParticipantDone(r.Context(), svcCtx, req.ID, req.UserID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseReviewParticipantsPatchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewParticipantsPatchReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseReviewParticipantsPatch(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseReviewSummaryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewSummary(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== 导出（批次二 A） =====

func CaseExportCreateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[logic.CaseExportCreateReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseExportCreate(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseExportGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseExportGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

type caseHashMigratePath struct {
	SetID string `json:"set_id"`
}

// CaseHashMigrateHandler /internal/v1/case-hash-migrate 哈希惰性迁移演练（#92，Inner 运维口）。
func CaseHashMigrateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[caseHashMigratePath](w, r)
		if !ok {
			return
		}
		migrated, cerr := logic.CaseHashMigrate(r.Context(), svcCtx, req.SetID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"migrated": migrated})
	}
}

// CaseSyncStateHandler 同步状态只读口（批次三启用 worker；当前读表）。
func CaseSyncStateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseSyncState(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseMoveHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMoveReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseMove(r.Context(), svcCtx, req); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, nil)
	}
}

func CaseReviewListBySetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseIDPath](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewListBySet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"reviews": resp})
	}
}

func CaseReviewCommentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseReviewCommentListReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseReviewComments(r.Context(), svcCtx, req.ID, req.CaseID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// ===== md 真源集合（§21）：推送与原文下载 =====

// CaseMarkdownImportHandler POST /api/case-docs：按 qc-infra import 契约形状推送/导入 md
// （多余字段如 req_uid、dialect_meta 忽略），落为用例集的一个 md 版本。
func CaseMarkdownImportHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownImportReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownImport(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownOpsHandler POST /api/case-sets/{id}/markdown/ops：脑图编辑保存，整批操作落为一个新 md 版本。
func CaseMarkdownOpsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownOpsReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownApplyOps(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownRollbackHandler POST /api/case-sets/{id}/markdown/rollback：回滚到指定版本（追加新版本）。
func CaseMarkdownRollbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownRollbackReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownRollback(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownReviewHandler POST /api/case-sets/{id}/markdown/review：md 集合评审结论（通过 / 需修改），记下谁点的。
func CaseMarkdownReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownReviewReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownReview(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownReviewsHandler GET /api/case-sets/{id}/markdown/reviews：评审结论历史（最近 20 条）。
func CaseMarkdownReviewsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownContentReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownReviews(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownContentHandler GET /api/case-sets/{id}/markdown/content：某版本 md 全文（全文编辑初值）。
func CaseMarkdownContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownContentReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownContent(r.Context(), svcCtx, req.ID, req.Version)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownReplaceHandler PUT /api/case-sets/{id}/markdown/content：全文替换落新版本。
func CaseMarkdownReplaceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownReplaceReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownReplaceContent(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownDownloadXMindHandler GET /api/case-sets/{id}/markdown/xmind：XMind 文件直出。
func CaseMarkdownDownloadXMindHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownContentReq](w, r)
		if !ok {
			return
		}
		filename, data, cerr := logic.CaseMarkdownDownloadXMind(r.Context(), svcCtx, req.ID, req.Version)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.xmind.workbook")
		w.Header().Set("Content-Disposition", tool.BuildAttachmentContentDisposition(filename, "case-set.xmind"))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}

// CaseMarkdownDraftGetHandler / PutHandler / DeleteHandler：/api/case-sets/{id}/markdown/draft（按人一份）。
func CaseMarkdownDraftGetHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownContentReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownDraftGet(r.Context(), svcCtx, req.ID)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseMarkdownDraftPutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownDraftPutReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownDraftPut(r.Context(), svcCtx, req)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

func CaseMarkdownDraftDeleteHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownContentReq](w, r)
		if !ok {
			return
		}
		if cerr := logic.CaseMarkdownDraftDelete(r.Context(), svcCtx, req.ID); cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"dropped": true})
	}
}

// CaseMarkdownCasesHandler GET /api/case-docs/{id|docKey}/cases：对齐 qc-infra 的用例与模块树载荷。
func CaseMarkdownCasesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownDownloadReq](w, r)
		if !ok {
			return
		}
		resp, cerr := logic.CaseMarkdownCases(r.Context(), svcCtx, req.ID, req.Version)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, resp)
	}
}

// CaseMarkdownDownloadHandler GET /api/case-docs/{id|docKey}/download-markdown：text/markdown 直出
// （不走 JSON 信封），字节与推送时相同，供 tradeui 下载脚本与浏览器直接落盘。
func CaseMarkdownDownloadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := caseParse[types.CaseMarkdownDownloadReq](w, r)
		if !ok {
			return
		}
		filename, content, cerr := logic.CaseMarkdownDownload(r.Context(), svcCtx, req.ID, req.Version)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", tool.BuildAttachmentContentDisposition(filename, "case-set.md"))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, content)
	}
}
