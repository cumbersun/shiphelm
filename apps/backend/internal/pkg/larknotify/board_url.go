package larknotify

import (
	"fmt"
	"net/url"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
)

// RequirementBoardURL 根据 LarkNotify.BoardBaseURL 与路径模板拼出需求看板链接；未配置时返回空串。
// BoardPathFormat 默认 "/board/%s"，其中 %s 为 requirementID（UUID）。
func RequirementBoardURL(cfg *config.Config, requirementID string) string {
	if cfg == nil {
		return ""
	}
	id := strings.TrimSpace(requirementID)
	if id == "" {
		return ""
	}
	base := strings.TrimSuffix(strings.TrimSpace(cfg.LarkNotify.BoardBaseURL), "/")
	if base == "" {
		return ""
	}
	format := strings.TrimSpace(cfg.LarkNotify.BoardPathFormat)
	if format == "" {
		format = "/board/%s"
	}
	if !strings.Contains(format, "%s") {
		return ""
	}
	path := fmt.Sprintf(format, id)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	full := base + path
	if _, err := url.Parse(full); err != nil {
		return ""
	}
	return full
}
