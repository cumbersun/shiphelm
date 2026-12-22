package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type acceptanceReportPath struct {
	WorkItemID string `path:"workItemId"`
}

type acceptanceReportRequirementPath struct {
	RequirementID string `path:"id"`
}

func GetAcceptanceReportHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseAcceptanceReportPath(r, w)
		if !ok {
			return
		}
		data, err := logic.NewAcceptanceReportLogic(r.Context(), svcCtx).Get(path.WorkItemID)
		writeAcceptanceReportResult(r, w, http.StatusOK, data, err)
	}
}

func SaveAcceptanceReportHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseAcceptanceReportPath(r, w)
		if !ok {
			return
		}
		var request acceptance.SaveReportRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "验收报告请求格式不正确")
			return
		}
		data, err := logic.NewAcceptanceReportLogic(r.Context(), svcCtx).Save(path.WorkItemID, request)
		writeAcceptanceReportResult(r, w, http.StatusOK, data, err)
	}
}

func ListRequirementAcceptanceReportsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path acceptanceReportRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.RequirementID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少需求 ID")
			return
		}
		data, err := logic.NewAcceptanceReportLogic(r.Context(), svcCtx).ListSubmittedForRequirement(path.RequirementID)
		writeAcceptanceReportResult(r, w, http.StatusOK, data, err)
	}
}

func parseAcceptanceReportPath(r *http.Request, w http.ResponseWriter) (acceptanceReportPath, bool) {
	var path acceptanceReportPath
	if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" {
		writeLifecycleError(r, w, http.StatusBadRequest, "缺少验收任务 ID")
		return path, false
	}
	return path, true
}

func writeAcceptanceReportResult(r *http.Request, w http.ResponseWriter, successStatus int, data any, err error) {
	if err == nil {
		writeLifecycleSuccess(r, w, successStatus, data)
		return
	}
	status, message := logicAcceptanceErrorDetails(err)
	writeLifecycleError(r, w, status, message)
}

func logicAcceptanceErrorDetails(err error) (int, string) {
	if typed, ok := err.(*logic.AcceptanceReportError); ok {
		return typed.Status, typed.Message
	}
	return http.StatusInternalServerError, "验收报告处理失败"
}
