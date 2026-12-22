package handler

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type cosignalAppConfig struct {
	Name   string `json:"name"`
	Scheme string `json:"scheme"`
}

func (c cosignalAppConfig) LaunchURL(ticket string) string {
	return c.Scheme + "://workflow/open?ticket=" + url.QueryEscape(ticket)
}

// Codrive only needs the installed application's display name and URL scheme.
// Desktop addresses, bundle identity and environment selection remain desktop configuration.
func readCosignalAppConfig(cfg config.CosignalConf) (cosignalAppConfig, error) {
	c := cosignalAppConfig{
		Name:   strings.TrimSpace(cfg.AppName),
		Scheme: strings.TrimSpace(cfg.AppProtocol),
	}
	if c.Name == "" {
		return c, fmt.Errorf("Cosignal.AppName 未配置")
	}
	if c.Scheme == "" {
		return c, fmt.Errorf("Cosignal.AppProtocol 未配置")
	}
	if !regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,59}$`).MatchString(c.Name) {
		return c, fmt.Errorf("Cosignal.AppName 格式无效")
	}
	reserved := map[string]bool{"http": true, "https": true, "file": true, "javascript": true, "data": true, "mailto": true, "tel": true, "ftp": true, "ws": true, "wss": true, "chrome": true, "about": true}
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{2,63}$`).MatchString(c.Scheme) || reserved[c.Scheme] {
		return c, fmt.Errorf("Cosignal.AppProtocol 无效")
	}
	return c, nil
}
func CosignalAppConfigHandler(cfg config.CosignalConf) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		config, err := readCosignalAppConfig(cfg)
		if err != nil {
			writeLifecycleError(r, w, 503, err.Error())
			return
		}
		writeLifecycleSuccess(r, w, 200, config)
	}
}
