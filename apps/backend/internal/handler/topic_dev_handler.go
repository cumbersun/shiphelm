package handler

import (
	"net/http"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/svc"
)

// ───────────────────────── DevSession（开发会话） ─────────────────────────
// 云端只存元数据；git/worktree/file 实时操作在本机 bridge（前端直连）。

func GetTopicDevSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		ds, err := s.GetDevSession(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func EnsureTopicDevSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Mode string `json:"mode"`
		}
		_ = decodeBody(r, &body)
		ds, err := s.EnsureDevSession(r.Context(), topicUserID(r), topicParam(r, "topicId"), body.Mode)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func AddTopicDevUnitHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			RepoPath  string `json:"repoPath"`
			RepoLabel string `json:"repoLabel"`
			Mode      string `json:"mode"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		ds, err := s.AddDevUnit(r.Context(), topicUserID(r), topicParam(r, "topicId"), body.RepoPath, body.RepoLabel, body.Mode)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func UpsertTopicDevUnitHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var unit mtopic.DevWorkUnit
		if err := decodeBody(r, &unit); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if unit.UnitID == "" {
			unit.UnitID = topicParam(r, "unitId")
		}
		ds, err := s.UpsertDevUnit(r.Context(), topicUserID(r), topicParam(r, "devSessionId"), unit)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func SwitchTopicDevUnitModeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Mode string `json:"mode"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		ds, err := s.SwitchDevUnitMode(r.Context(), topicUserID(r), topicParam(r, "devSessionId"), topicParam(r, "unitId"), body.Mode)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func SetTopicDevUnitStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Status string `json:"status"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		ds, err := s.SetDevUnitStatus(r.Context(), topicUserID(r), topicParam(r, "devSessionId"), topicParam(r, "unitId"), body.Status)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}

func RemoveTopicDevUnitHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		ds, err := s.RemoveDevUnit(r.Context(), topicUserID(r), topicParam(r, "devSessionId"), topicParam(r, "unitId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, ds)
	}
}
