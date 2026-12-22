package handler

import (
	"net/http"
	"strconv"

	topiclogic "gateai_aicp/apps/backend/internal/logic/topic"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/svc"
)

// ───────────────────────── Autopilot · 自治任务（Auto Mission） ─────────────────────────

// CreateTopicMissionHandler POST /api/topic/missions（?dryRun=true 仅估算不持久化）。
func CreateTopicMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CreateMissionInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		dryRun := r.URL.Query().Get("dryRun") == "true"
		res, err := s.CreateMission(r.Context(), topicUserID(r), in, dryRun)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res)
	}
}

// GetTopicMissionHandler GET /api/topic/missions/:missionId。
func GetTopicMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		m, err := s.GetMission(r.Context(), topicUserID(r), topicParam(r, "missionId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, m)
	}
}

// GetTopicMissionByTopicHandler GET /api/topic/topics/:topicId/mission（当前活跃任务）。
func GetTopicMissionByTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		m, err := s.GetActiveMissionByTopic(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, m)
	}
}

// ListTopicMissionsByTopicHandler GET /api/topic/topics/:topicId/missions（历史列表）。
func ListTopicMissionsByTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		items, err := s.ListMissions(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": items})
	}
}

// ListTopicMissionEventsHandler GET /api/topic/missions/:missionId/events?sinceSeq=&limit=。
func ListTopicMissionEventsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		sinceSeq, _ := strconv.ParseInt(r.URL.Query().Get("sinceSeq"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		events, err := s.ListMissionEvents(r.Context(), topicUserID(r), topicParam(r, "missionId"), sinceSeq, limit)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": events})
	}
}

// AppendTopicMissionEventsHandler POST /api/topic/missions/:missionId/events。
func AppendTopicMissionEventsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Events []mtopic.MissionEvent `json:"events"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		n, err := s.AppendMissionEvents(r.Context(), topicUserID(r), topicParam(r, "missionId"), body.Events)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"appended": n})
	}
}

// CheckpointTopicMissionHandler POST /api/topic/missions/:missionId/checkpoint。
func CheckpointTopicMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CheckpointInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		m, err := s.Checkpoint(r.Context(), topicUserID(r), topicParam(r, "missionId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, m)
	}
}

// FinishTopicMissionHandler POST /api/topic/missions/:missionId/finish。
func FinishTopicMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.FinishInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		m, err := s.FinishMission(r.Context(), topicUserID(r), topicParam(r, "missionId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, m)
	}
}

// KillTopicMissionHandler POST /api/topic/missions/:missionId/kill。
func KillTopicMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		m, err := s.KillMission(r.Context(), topicUserID(r), topicParam(r, "missionId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, m)
	}
}

// BuildTopicMissionTurnHandler POST /api/topic/missions/:missionId/turn（自治单 turn：mission 专用 prompt + workdir + 可选角色）。
func BuildTopicMissionTurnHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.MissionTurnInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		res, err := s.BuildMissionTurn(r.Context(), topicUserID(r), topicParam(r, "missionId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res)
	}
}

// GetTopicMissionReportHandler GET /api/topic/missions/:missionId/report。
func GetTopicMissionReportHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		report, err := s.MissionReportFor(r.Context(), topicUserID(r), topicParam(r, "missionId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, report)
	}
}
