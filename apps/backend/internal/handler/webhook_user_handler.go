package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// 个人推送（REQ-3732）的 HTTP 入口。
//
// 全部挂在 outer 路由组上，走平台既有的登录态与权限中间件；
// 范围永远由 logic 层从 ctx 取当前用户，路由上**不接受**任何 scope 参数。
//
// 错误映射统一在 writeUserWebhookError：logic 层返回的是人话错误，
// 这里只负责给它配一个合适的 HTTP 状态码。

func okUserWebhook(w http.ResponseWriter, r *http.Request, data any) {
	httpx.OkJsonCtx(r.Context(), w, map[string]any{"code": http.StatusOK, "message": "success", "data": data})
}

// writeUserWebhookError 按错误前缀给状态码。
// logic 层的错误文案本身就是给用户看的，这里不再改写，免得两处各说一套。
func writeUserWebhookError(r *http.Request, w http.ResponseWriter, err error) {
	message := err.Error()
	switch {
	case strings.HasPrefix(message, "FEATURE_DISABLED"):
		writeLifecycleError(r, w, http.StatusServiceUnavailable, message)
	case strings.HasPrefix(message, "LIMIT_REACHED"):
		writeLifecycleError(r, w, http.StatusConflict, message)
	case strings.HasPrefix(message, "permission_denied"):
		writeLifecycleError(r, w, http.StatusForbidden, message)
	case strings.HasPrefix(message, "not_found") || strings.Contains(message, "record not found"):
		writeLifecycleError(r, w, http.StatusNotFound, "没有这条推送")
	default:
		// 其余一律当成入参问题：这一组接口的错误绝大多数是"地址不对、没勾事件、
		// 名字为空"，回 400 比回 500 更贴近真相，也让前端能直接把 message 显示出来。
		writeLifecycleError(r, w, http.StatusBadRequest, message)
	}
}

// userWebhookIDFromPath 从 /api/user-webhooks/{id}[/...] 里取 id。
// 顺带支持 ":resume" 这种冒号动作后缀（与平台既有 Agent 路由风格一致）。
// userWebhookIDFromPath 从 /api/user-webhooks/<id>/... 里取出 id。
//
// 动作都在独立路径段上（/resume、/test、/rotate-secret），所以取到第一个 "/" 即可。
// 仍然顺手切掉冒号后缀：老路径形态（:id:test）在灰度窗口里可能还有在途请求，
// 切一下不会错，也省得有人照着老文档手工拼 URL 时拿到一个带后缀的 id。
func userWebhookIDFromPath(path string) string {
	rest := strings.TrimPrefix(path, "/api/user-webhooks/")
	rest = strings.TrimSuffix(rest, "/")
	if idx := strings.Index(rest, "/"); idx >= 0 {
		rest = rest[:idx]
	}
	if idx := strings.Index(rest, ":"); idx >= 0 {
		rest = rest[:idx]
	}
	return strings.TrimSpace(rest)
}

func decodeUserWebhookBody(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(target)
}

// ListUserWebhooksHandler GET /api/user-webhooks
func ListUserWebhooksHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).ListMyWebhooks()
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// CreateUserWebhookHandler POST /api/user-webhooks
func CreateUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateUserWebhookReq
		if err := decodeUserWebhookBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求内容解析失败")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).CreateMyWebhook(req)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// GetUserWebhookHandler GET /api/user-webhooks/:id
func GetUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).GetMyWebhook(id)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// PatchUserWebhookHandler PATCH /api/user-webhooks/:id
func PatchUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		var req types.PatchUserWebhookReq
		if err := decodeUserWebhookBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "请求内容解析失败")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).PatchMyWebhook(id, req)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// DeleteUserWebhookHandler DELETE /api/user-webhooks/:id
func DeleteUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		if err := logic.NewWebhookLogic(r.Context(), svcCtx).DeleteMyWebhook(id); err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, map[string]any{"deleted": true})
	}
}

// ResumeUserWebhookHandler POST /api/user-webhooks/:id:resume
func ResumeUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).ResumeMyWebhook(id)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// RotateUserWebhookSecretHandler POST /api/user-webhooks/:id:rotate-secret
// 返回体里那串密钥是**唯一一次**出现，之后任何接口都只给后 4 位。
func RotateUserWebhookSecretHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		secret, err := logic.NewWebhookLogic(r.Context(), svcCtx).RotateMyWebhookSecret(id)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, map[string]any{"secret": secret})
	}
}

// TestUserWebhookHandler POST /api/user-webhooks/:id:test —— "发一条试试"
func TestUserWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).TestMyWebhook(id)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// ListUserWebhookDeliveriesHandler GET /api/user-webhooks/:id/deliveries
func ListUserWebhookDeliveriesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		if id == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).ListMyWebhookDeliveries(id)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// userWebhookDeliveryIDFromPath 从 /api/user-webhooks/<id>/deliveries/<deliveryId>[/replay] 里取 deliveryId。
func userWebhookDeliveryIDFromPath(path, id string) string {
	deliveryID := strings.TrimPrefix(path, "/api/user-webhooks/"+id+"/deliveries/")
	if idx := strings.Index(deliveryID, "/"); idx >= 0 {
		deliveryID = deliveryID[:idx]
	}
	if idx := strings.Index(deliveryID, ":"); idx >= 0 {
		deliveryID = deliveryID[:idx]
	}
	return strings.TrimSpace(deliveryID)
}

// GetUserWebhookDeliveryHandler GET /api/user-webhooks/:id/deliveries/:deliveryId
// 单条投递的完整证据：我们发了什么、对方回了什么、每次尝试。
func GetUserWebhookDeliveryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		deliveryID := userWebhookDeliveryIDFromPath(r.URL.Path, id)
		if id == "" || deliveryID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id 或投递 id")
			return
		}
		resp, err := logic.NewWebhookLogic(r.Context(), svcCtx).GetMyWebhookDelivery(id, deliveryID)
		if err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, resp)
	}
}

// ReplayUserWebhookDeliveryHandler POST /api/user-webhooks/:id/deliveries/:deliveryId:replay
func ReplayUserWebhookDeliveryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := userWebhookIDFromPath(r.URL.Path)
		// 路径形如 /api/user-webhooks/<id>/deliveries/<deliveryId>/replay
		deliveryID := strings.TrimPrefix(r.URL.Path, "/api/user-webhooks/"+id+"/deliveries/")
		deliveryID = strings.TrimSuffix(deliveryID, "/replay")
		if idx := strings.Index(deliveryID, "/"); idx >= 0 {
			deliveryID = deliveryID[:idx]
		}
		if idx := strings.Index(deliveryID, ":"); idx >= 0 {
			deliveryID = deliveryID[:idx]
		}
		deliveryID = strings.TrimSpace(deliveryID)
		if id == "" || deliveryID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "缺少推送 id 或投递 id")
			return
		}
		if err := logic.NewWebhookLogic(r.Context(), svcCtx).ReplayMyWebhookDelivery(id, deliveryID); err != nil {
			writeUserWebhookError(r, w, err)
			return
		}
		okUserWebhook(w, r, map[string]any{"replayed": true})
	}
}

// GetUserWebhookCatalogHandler GET /api/user-webhooks/catalog
// 用途分组与事件人话表由后端下发，前端不写死任何事件字符串。
func GetUserWebhookCatalogHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		okUserWebhook(w, r, logic.NewWebhookLogic(r.Context(), svcCtx).UserWebhookCatalog())
	}
}
