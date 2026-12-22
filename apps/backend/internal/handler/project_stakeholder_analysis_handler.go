package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/limenproxy"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ProjectStakeholderAnalysisHandler(svcCtx *svc.ServiceContext, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectCollaborationPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid project id")
			return
		}
		l := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
		var data any
		var err error
		successStatus := http.StatusOK
		switch action {
		case "analyze":
			token := limenproxy.ResolveCodriveToken(r, "", svcCtx.Conf().Auth.CookieName)
			if r.URL.Query().Get("async") == "1" {
				data, err = l.StartProjectStakeholderAnalysis(path.ID, token)
				successStatus = http.StatusAccepted
			} else {
				data, err = l.AnalyzeProjectStakeholders(path.ID, token)
			}
		case "latest":
			if runID := r.URL.Query().Get("runId"); runID != "" {
				w.Header().Set("Cache-Control", "no-store")
				data, err = l.ProjectStakeholderAnalysisRun(path.ID, runID)
			} else {
				data, err = l.LatestProjectStakeholderConclusion(path.ID)
			}
		case "apply":
			var input struct {
				Businesses []logic.ProjectStakeholderSuggestion `json:"businesses"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
			if err := decodeJSONBody(r, &input); err != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid analysis draft")
				return
			}
			err = l.ApplyProjectStakeholderBusinesses(path.ID, input.Businesses)
		}
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead), errors.Is(err, logic.ErrPermProjectMember):
				status = http.StatusForbidden
			case errors.Is(err, logic.ErrProjectStakeholderAnalysisRunning):
				status = http.StatusConflict
			case errors.Is(err, logic.ErrProjectStakeholderRunNotFound):
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrProjectStakeholderRunUnavailable):
				status = http.StatusServiceUnavailable
			}
			if action == "apply" {
				writeProjectStakeholderApplyError(r, w, status, err)
			} else {
				writeLifecycleCause(r, w, status, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, successStatus, data)
	}
}

func writeProjectStakeholderApplyError(r *http.Request, w http.ResponseWriter, status int, err error) {
	var sqlError interface{ SQLState() string }
	if errors.As(err, &sqlError) {
		switch sqlError.SQLState() {
		case "25006":
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "当前环境的项目数据库处于只读模式，无法保存协作成员。")
			return
		case "25P02":
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "项目数据库事务已中止，本次保存未生效。")
			return
		}
	}
	writeLifecycleCause(r, w, status, err)
}
