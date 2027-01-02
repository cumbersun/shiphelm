package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// GetAbeeConfigHandler 下发 Abee 前端运行时配置（limen 启用状态与助手 id）。
//
// 背景（hotfix/20260904-abee-assistant-isolation）：limen 按 metadata.assistant_id 隔离会话
// 历史，Abee 必须用 Codrive 自己的助手。此前助手 id 是 Vite 构建参数烤进 JS 包的——
// 改一次要重新构建前端镜像，三个环境实测从未正确配置过。改为读当前生效的 Limen 配置，
// 与后端代理共用同一份有效配置判定，部署 reload 或重启后与 /api/abee/limen/* 保持一致。
//
// 未配置、无效或不完整时仍返回 200（limen.enabled=false + 既有字段），不返回 5xx，
// 也不向上游 Limen 发起任何健康探测。响应里不含任何上游地址或 Secret（Token/DebugToken 永远不下发）。
func GetAbeeConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireAuthenticatedUser(w, r) {
			return
		}
		effective := effectiveLimenProxyConfig{
			legacyAssistantIDs: []string{},
		}
		if svcCtx != nil {
			effective = resolveEffectiveLimenProxyConfig(svcCtx.Conf().Limen)
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.AbeeConfigResponse{
			Limen: types.AbeeLimenConfig{
				Enabled:            effective.enabled,
				AssistantID:        effective.assistantID,
				LegacyAssistantIDs: effective.legacyAssistantIDs,
			},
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
