package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListArtifactsByWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		workItemID := strings.TrimSpace(q.Get("workItemId"))
		if workItemID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "workItemId is required")
			return
		}

		l := logic.NewArtifactLogic(r.Context(), svcCtx)
		data, err := l.ListByWorkItem(workItemID, strings.TrimSpace(q.Get("artifactType")))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		httpx.OkJsonCtx(r.Context(), w, map[string]any{"code": http.StatusOK, "message": "success", "data": data})
	}
}

func GetArtifactContentOuterHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		vars := r.URL.Path
		// Extract artifact_id from path /api/artifacts/:artifact_id/content
		parts := strings.Split(strings.TrimPrefix(vars, "/api/artifacts/"), "/")
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "artifact_id is required")
			return
		}
		artifactID := strings.TrimSpace(parts[0])

		l := logic.NewArtifactLogic(r.Context(), svcCtx)
		record, body, err := l.GetContent(artifactID)
		if err != nil {
			// 看不到 → 403，与平台其它人工接口一致；不要混进 500，
			// 否则前端只能提示"服务异常"，用户根本不知道是权限问题。
			if logic.IsArtifactVisibilityRejection(err) {
				writeLifecycleError(r, w, http.StatusForbidden, "您没有权限查看该产物")
				return
			}
			writeLifecycleInternalError(r, w, err)
			return
		}

		writeArtifactContent(w, record.ID, record.FileName, record.Format, record.MimeType, body)
	}
}
