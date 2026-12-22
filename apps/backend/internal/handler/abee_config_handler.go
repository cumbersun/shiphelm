package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// GetAbeeConfigHandler 下发 Abee 前端运行时配置（当前只有 limen 助手 id）。
//
// 背景（hotfix/20260904-abee-assistant-isolation）：limen 按 metadata.assistant_id 隔离会话
// 历史，Abee 必须用 Codrive 自己的助手。此前助手 id 是 Vite 构建参数烤进 JS 包的——
// 改一次要重新构建前端镜像，三个环境实测从未正确配置过。改为读 Nacos 的 Limen.AssistantID，
// 与后端其它 limen 配置同源；改 Nacos 后重启 api 即生效。
//
// 未配置时仍返回 200 + 空串，不返回 5xx：这个接口挡在 Abee 整条对话链路前面，配置缺失
// 应该退化成"没有助手过滤"的旧行为并让前端打 error 日志，而不是把对话整个打死。
// 响应里不含任何 Secret（DebugToken 等永远不下发）。
func GetAbeeConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireAuthenticatedUser(w, r) {
			return
		}
		assistantID := ""
		legacy := []string{}
		if svcCtx != nil {
			limen := svcCtx.Conf().Limen
			if limen.Web != nil {
				limen.AssistantID = limen.Web.AssistantID
				limen.LegacyAssistantIDs = limen.Web.LegacyAssistantIDs
			}
			assistantID = strings.TrimSpace(limen.AssistantID)
			legacy = normalizeLegacyAssistantIDs(limen.LegacyAssistantIDs, assistantID)
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.AbeeConfigResponse{
			Limen: types.AbeeLimenConfig{AssistantID: assistantID, LegacyAssistantIDs: legacy},
		})
	}
}

// normalizeLegacyAssistantIDs 清洗 Nacos 配的旧助手 id：去首尾空白、丢空值、去重，并剔除
// 与当前 AssistantID 相同的项（配重了的话前端会对同一个 id 白拉一路请求）。
//
// 永远返回非 nil 切片：JSON 要序列化成 `[]` 而不是 `null`，前端拿到能直接 .map，
// 不必每个调用点各写一次判空。
func normalizeLegacyAssistantIDs(configured []string, current string) []string {
	result := make([]string, 0, len(configured))
	seen := map[string]struct{}{}
	if trimmed := strings.TrimSpace(current); trimmed != "" {
		seen[trimmed] = struct{}{}
	}
	for _, raw := range configured {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}
