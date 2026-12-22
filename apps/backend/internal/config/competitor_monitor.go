package config

import (
	"strings"

	lark "github.com/larksuite/oapi-sdk-go/v3"
)

// CompetitorMonitorLark selects the startup credentials for both sending and card callbacks.
func (c Config) CompetitorMonitorLark() LarkOpenAPIConf {
	app := c.CompetitorMonitor.Lark
	if app == nil {
		return c.LarkOpenAPI
	}
	base := strings.TrimSpace(app.BaseURL)
	if base == "" {
		base = lark.LarkBaseUrl
	}
	return LarkOpenAPIConf{
		Enabled:   true,
		BaseURL:   base,
		AppID:     strings.TrimSpace(app.AppID),
		AppSecret: strings.TrimSpace(app.AppSecret),
	}
}
