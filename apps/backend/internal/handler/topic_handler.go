package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	topiclogic "gateai_aicp/apps/backend/internal/logic/topic"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

// topicUserID 取当前登录用户 id。
func topicUserID(r *http.Request) string {
	uid, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	return uid
}

func topicParam(r *http.Request, key string) string {
	return pathvar.Vars(r)[key]
}

// topicReady 校验协作模块是否启用；未启用写 503 并返回 false。
func topicReady(svcCtx *svc.ServiceContext, w http.ResponseWriter, r *http.Request) (*topiclogic.Service, bool) {
	s := topiclogic.New(svcCtx)
	if !s.Enabled() {
		writeLifecycleError(r, w, http.StatusServiceUnavailable, "协作模块未启用（未配置 MongoDB）")
		return nil, false
	}
	return s, true
}

func decodeBody(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// topicWriteErr 将 logic/repo 错误映射为 HTTP。
func topicWriteErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, repo.ErrTopicNotFound):
		writeLifecycleError(r, w, http.StatusNotFound, "资源不存在")
	case errors.Is(err, topiclogic.ErrForbidden):
		writeLifecycleError(r, w, http.StatusForbidden, "无访问权限")
	case errors.Is(err, topiclogic.ErrTopicDisabled):
		writeLifecycleError(r, w, http.StatusServiceUnavailable, "协作模块未启用")
	case errors.Is(err, topiclogic.ErrRoundActive):
		writeLifecycleError(r, w, http.StatusConflict, "当前回合仍在进行或等待选择，请结束后再发送")
	default:
		var iie topiclogic.InvalidInputError
		if errors.As(err, &iie) {
			writeLifecycleError(r, w, http.StatusBadRequest, iie.Msg)
			return
		}
		writeLifecycleCause(r, w, http.StatusInternalServerError, err)
	}
}

// ───────────────────────── Rooms ─────────────────────────

func ListTopicRoomsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		rooms, err := s.ListRooms(r.Context(), topicUserID(r))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": rooms})
	}
}

func CreateTopicRoomHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CreateRoomInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		room, err := s.CreateRoom(r.Context(), topicUserID(r), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func GetTopicRoomHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		room, err := s.GetRoom(r.Context(), topicUserID(r), topicParam(r, "roomId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func PatchTopicRoomHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		room, err := s.PatchRoom(r.Context(), topicUserID(r), topicParam(r, "roomId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func DeleteTopicRoomHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteRoom(r.Context(), topicUserID(r), topicParam(r, "roomId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"deleted": true})
	}
}

func PinTopicRoomHandler(svcCtx *svc.ServiceContext, pinned bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.SetPinned(r.Context(), topicUserID(r), topicParam(r, "roomId"), pinned); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"pinned": pinned})
	}
}

func AddTopicMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var m mtopic.RoomMember
		if err := decodeBody(r, &m); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		room, err := s.AddMember(r.Context(), topicUserID(r), topicParam(r, "roomId"), m)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func PatchTopicMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		room, err := s.UpdateMember(r.Context(), topicUserID(r), topicParam(r, "roomId"), topicParam(r, "agentId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func DeleteTopicMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		room, err := s.RemoveMember(r.Context(), topicUserID(r), topicParam(r, "roomId"), topicParam(r, "agentId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

func AddTopicCollaboratorHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var c mtopic.Collaborator
		if err := decodeBody(r, &c); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		room, err := s.AddCollaborator(r.Context(), topicUserID(r), topicParam(r, "roomId"), c)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

// SearchTopicCollaboratorCandidatesHandler 站内搜索可邀请协作者（GET ?q=）。
func SearchTopicCollaboratorCandidatesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		items, err := s.SearchCollaboratorCandidates(r.Context(), topicUserID(r), topicParam(r, "roomId"), r.URL.Query().Get("q"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": items})
	}
}

func DeleteTopicCollaboratorHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		room, err := s.RemoveCollaborator(r.Context(), topicUserID(r), topicParam(r, "roomId"), topicParam(r, "userId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, room)
	}
}

// ───────────────────────── Threads ─────────────────────────

func ListTopicThreadsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		threads, err := s.ListThreads(r.Context(), topicUserID(r), topicParam(r, "roomId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": threads})
	}
}

func CreateTopicThreadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Title    string `json:"title"`
			Provider string `json:"provider"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		thread, err := s.CreateThread(r.Context(), topicUserID(r), topicParam(r, "roomId"), body.Title, body.Provider)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, thread)
	}
}

func GetTopicThreadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		thread, err := s.GetThread(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, thread)
	}
}

func PatchTopicThreadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		thread, err := s.PatchThread(r.Context(), topicUserID(r), topicParam(r, "topicId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, thread)
	}
}

func DeleteTopicThreadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteThread(r.Context(), topicUserID(r), topicParam(r, "topicId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// ───────────────────────── Messages ─────────────────────────

func ListTopicMessagesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		before := r.URL.Query().Get("before")
		msgs, err := s.ListMessages(r.Context(), topicUserID(r), topicParam(r, "topicId"), limit, before)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": msgs})
	}
}

func SendTopicMessageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.SendMessageInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		res, err := s.SendMessage(r.Context(), topicUserID(r), topicParam(r, "topicId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res)
	}
}

func AppendTopicSystemMessageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.AppendSystemMessageInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if strings.TrimSpace(in.Content) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "消息内容不能为空")
			return
		}
		msg, err := s.AppendSystemMessage(r.Context(), topicUserID(r), topicParam(r, "topicId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, msg)
	}
}

func ListTopicThreadRepliesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		parent, items, err := s.ListThreadReplies(r.Context(), topicUserID(r), topicParam(r, "messageId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"parent": parent, "items": items})
	}
}

func ToggleTopicReactionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			Emoji string `json:"emoji"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		reactions, err := s.ToggleReaction(r.Context(), topicUserID(r), topicParam(r, "messageId"), body.Emoji)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"reactions": reactions})
	}
}

func AbortTopicTurnHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.AbortTurn(r.Context(), topicUserID(r), topicParam(r, "topicId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}

// ───────────────────────── Ingest (Mode A 回灌) ─────────────────────────

func CreateTopicAgentPlaceholderHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			TopicID string                                 `json:"topicId"`
			In      topiclogic.CreateAgentPlaceholderInput `json:"-"`
		}
		var raw struct {
			TopicID          string `json:"topicId"`
			AgentID          string `json:"agentId"`
			AgentDisplayName string `json:"agentDisplayName"`
			SelectionReason  string `json:"selectionReason"`
			ParentMessageID  string `json:"parentMessageId"`
		}
		if err := decodeBody(r, &raw); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		body.TopicID = raw.TopicID
		body.In = topiclogic.CreateAgentPlaceholderInput{
			AgentID: raw.AgentID, AgentDisplayName: raw.AgentDisplayName,
			SelectionReason: raw.SelectionReason, ParentMessageID: raw.ParentMessageID,
		}
		messageID, err := s.CreateAgentPlaceholder(r.Context(), topicUserID(r), body.TopicID, topicParam(r, "roundId"), body.In)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"messageId": messageID})
	}
}

func IngestTopicEventsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			TopicID string                   `json:"topicId"`
			Events  []topiclogic.IngestEvent `json:"events"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if err := s.IngestEvents(r.Context(), topicUserID(r), body.TopicID, topicParam(r, "messageId"), body.Events); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}

func CompleteTopicRoundHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			TopicID string `json:"topicId"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if err := s.CompleteRound(r.Context(), topicUserID(r), body.TopicID, topicParam(r, "roundId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}

// NextTopicTurnsHandler free-discussion 反应裁决：根据上一波发言里的 @ 提及，返回下一批反应 turn（空表示收敛）。
func NextTopicTurnsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body topiclogic.NextTurnsInput
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		turns, err := s.NextTurns(r.Context(), topicUserID(r), topicParam(r, "roundId"), body)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		if turns == nil {
			turns = []topiclogic.TurnSpec{}
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"turns": turns})
	}
}

func PauseTopicRoundHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body topiclogic.PauseRoundInput
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if err := s.PauseRoundForChoice(r.Context(), topicUserID(r), topicParam(r, "roundId"), body); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}

func PublishTopicPlanHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var body struct {
			TopicID  string                       `json:"topicId"`
			Parallel bool                         `json:"parallel"`
			Turns    []topiclogic.PlanTurnSummary `json:"turns"`
		}
		if err := decodeBody(r, &body); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		if err := s.PublishPlan(r.Context(), topicUserID(r), body.TopicID, topicParam(r, "roundId"), body.Parallel, body.Turns); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}

// ───────────────────────── Documents ─────────────────────────

func ListTopicDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		docs, err := s.ListTopicDocuments(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": docs})
	}
}

func ListRoomDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		docs, err := s.ListRoomDocuments(r.Context(), topicUserID(r), topicParam(r, "roomId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": docs})
	}
}

func CreateTopicDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CreateDocInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		doc, err := s.CreateDocument(r.Context(), topicUserID(r), topicParam(r, "topicId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, doc)
	}
}

func PatchTopicDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		doc, err := s.UpdateDocument(r.Context(), topicUserID(r), topicParam(r, "docId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, doc)
	}
}

func DeleteTopicDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteDocument(r.Context(), topicUserID(r), topicParam(r, "docId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// ───────────────────────── Artifacts ─────────────────────────

func ListTopicArtifactsByTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		items, err := s.ListArtifactsByTopic(r.Context(), topicUserID(r), topicParam(r, "topicId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": items})
	}
}

func ListTopicArtifactsByRoomHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		items, err := s.ListArtifactsByRoom(r.Context(), topicUserID(r), topicParam(r, "roomId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": items})
	}
}

func GetTopicArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		a, err := s.GetArtifact(r.Context(), topicUserID(r), topicParam(r, "artifactId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, a)
	}
}

func GetTopicArtifactSourceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		html, err := s.GetArtifactSource(r.Context(), topicUserID(r), topicParam(r, "artifactId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"html": html})
	}
}

func ListTopicArtifactVersionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		items, err := s.ListArtifactVersions(r.Context(), topicUserID(r), topicParam(r, "artifactId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": items})
	}
}

func CreateTopicArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CreateArtifactInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		a, err := s.CreateArtifact(r.Context(), topicUserID(r), topicParam(r, "topicId"), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, a)
	}
}

func PatchTopicArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		a, err := s.UpdateArtifact(r.Context(), topicUserID(r), topicParam(r, "artifactId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, a)
	}
}

func DeleteTopicArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteArtifact(r.Context(), topicUserID(r), topicParam(r, "artifactId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// ───────────────────────── Roles ─────────────────────────

func ListTopicRolesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		roles, err := s.ListRoles(r.Context(), topicUserID(r))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": roles})
	}
}

func GetTopicRoleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		role, err := s.GetRole(r.Context(), topicUserID(r), topicParam(r, "roleDefId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, role)
	}
}

func CreateTopicRoleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.CreateRoleInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		role, err := s.CreateRole(r.Context(), topicUserID(r), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, role)
	}
}

func ForkTopicRoleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		role, err := s.ForkRole(r.Context(), topicUserID(r), topicParam(r, "roleDefId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, role)
	}
}

func PatchTopicRoleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var patch map[string]any
		if err := decodeBody(r, &patch); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		role, err := s.UpdateRole(r.Context(), topicUserID(r), topicParam(r, "roleDefId"), patch)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, role)
	}
}

func DeleteTopicRoleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteRole(r.Context(), topicUserID(r), topicParam(r, "roleDefId")); err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"deleted": true})
	}
}

// ───────────────────── 需求工作站联动（Requirement × Topic MVP） ─────────────────────

// EnsureRequirementWorkstationHandler 从需求卡片创建/复用工作站话题（M1/M2/M3/M6）。
func EnsureRequirementWorkstationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		var in topiclogic.RequirementWorkstationInput
		if err := decodeBody(r, &in); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求体无效")
			return
		}
		res, err := s.EnsureRequirementWorkstation(r.Context(), topicUserID(r), in)
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res)
	}
}

// GetRequirementWorkstationLinkHandler 查卡片是否已关联工作站话题（M3 回链）。
func GetRequirementWorkstationLinkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := topicReady(svcCtx, w, r)
		if !ok {
			return
		}
		res, err := s.GetRequirementWorkstationLink(r.Context(), topicUserID(r), topicParam(r, "nodeId"))
		if err != nil {
			topicWriteErr(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, res)
	}
}
