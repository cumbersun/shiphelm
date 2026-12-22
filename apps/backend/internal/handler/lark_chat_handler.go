package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// 建群与绑定群（REQ-3933）。

// CreateLarkChatHandler POST /api/lark-chats 自动拉群
func CreateLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateLarkChatReq
		if !decodeLarkChatBody(r, w, &req) {
			return
		}
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Create(req)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetLarkChatHandler GET /api/lark-chats?objectType=&objectId=
func GetLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Get(
			strings.TrimSpace(query.Get("objectType")),
			strings.TrimSpace(query.Get("objectId")),
		)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetLarkChatInfoHandler GET /api/lark-chats/chat?chatId= 取群的实时名称与头像
func GetLarkChatInfoHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).ChatInfo(
			strings.TrimSpace(r.URL.Query().Get("chatId")),
		)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// BindLarkChatHandler POST /api/lark-chats/bind 绑定现有群
func BindLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.BindLarkChatReq
		if !decodeLarkChatBody(r, w, &req) {
			return
		}
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Bind(req)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// RebindLarkChatHandler PUT /api/lark-chats/bind 换绑
func RebindLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.BindLarkChatReq
		if !decodeLarkChatBody(r, w, &req) {
			return
		}
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Rebind(req)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UnbindLarkChatHandler DELETE /api/lark-chats?objectType=&objectId=
func UnbindLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Unbind(
			strings.TrimSpace(query.Get("objectType")),
			strings.TrimSpace(query.Get("objectId")),
		)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// SearchLarkChatHandler GET /api/lark-chats/search?keyword=&pageSize=
func SearchLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		pageSize, _ := strconv.Atoi(strings.TrimSpace(query.Get("pageSize")))
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Search(
			strings.TrimSpace(query.Get("keyword")), pageSize,
		)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// LarkChatObjectsHandler GET /api/lark-chats/objects?chatId= 反查群绑了哪些对象
func LarkChatObjectsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Objects(
			strings.TrimSpace(r.URL.Query().Get("chatId")),
		)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// SyncLarkChatMembersHandler POST /api/lark-chats/members 拉人进群
func SyncLarkChatMembersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.SyncLarkChatMembersReq
		if !decodeLarkChatBody(r, w, &req) {
			return
		}
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).SyncMembers(req)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// RepairLarkChatHandler POST /api/lark-chats/repair 单步重试（abee | tab）
func RepairLarkChatHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.RepairLarkChatReq
		if !decodeLarkChatBody(r, w, &req) {
			return
		}
		resp, err := logic.NewLarkChatLogic(lifecycleAPIContext(r), svcCtx).Repair(req)
		if err != nil {
			writeLarkChatError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func decodeLarkChatBody(r *http.Request, w http.ResponseWriter, out any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid body")
		return false
	}
	if len(raw) == 0 {
		return true
	}
	if err := json.Unmarshal(raw, out); err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid body")
		return false
	}
	return true
}

func writeLarkChatError(r *http.Request, w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, logic.ErrLarkChatObjectMissing), errors.Is(err, logic.ErrLarkChatNotBound):
		status = http.StatusNotFound
	case errors.Is(err, logic.ErrLarkChatDisabled):
		status = http.StatusServiceUnavailable
	case err.Error() == "database not configured":
		status = http.StatusInternalServerError
	}
	writeLifecycleCause(r, w, status, err)
}
