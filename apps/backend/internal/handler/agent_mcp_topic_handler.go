package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strconv"
)

type agentTopicPath struct {
	RoomID  string `path:"roomId,optional"`
	TopicID string `path:"topicId,optional"`
	ID      string `path:"id,optional"`
}

func AgentTopicReadHandler(service *svc.ServiceContext, kind string, detail bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p agentTopicPath
		if httpx.ParsePath(r, &p) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		l := logic.NewAgentMCPLogic(r.Context(), service)
		var result map[string]any
		var e error
		if detail {
			id := p.ID
			if kind == "topics" {
				id = p.TopicID
			}
			result, e = l.GetAgentTopic(kind, id, r.URL.Query().Get("content_offset"), r.URL.Query().Get("content_limit"), r.URL.Query().Get("expected_version"))
		} else {
			limit := 0
			if raw := r.URL.Query().Get("limit"); raw != "" {
				limit, e = strconv.Atoi(raw)
				if e != nil {
					writeAgentMCPError(w, r, logic.ErrAgentValidation)
					return
				}
			}
			scope := p.TopicID
			if kind == "topics" {
				scope = p.RoomID
			}
			result, e = l.ListAgentTopics(kind, scope, r.URL.Query().Get("parent_message_id"), r.URL.Query().Get("cursor"), limit)
		}
		if e != nil {
			writeAgentMCPError(w, r, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func AgentTopicWriteHandler(service *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p agentTopicPath
		if httpx.ParsePath(r, &p) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var req types.AgentWriteRequest
		if decodeAgentMCPJSON(r, &req) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		scope := p.TopicID
		id := p.ID
		if kind == "topic" {
			if r.Method == http.MethodPost {
				scope = p.RoomID
			} else {
				id = p.TopicID
			}
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).SaveAgentTopic(kind, scope, id, &req)
		if e != nil {
			writeAgentMCPWriteError(w, r, service, req.MCPContext, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
