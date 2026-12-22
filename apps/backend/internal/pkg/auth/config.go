package auth

import (
	"gateai_aicp/apps/backend/internal/pkg/pathmatch"
)

type API struct {
	Path   string `json:"path"`
	Method string `json:"method"`
}

type WhiteList struct {
	m map[API]struct{}
}

type JWTConfig struct {
	HmacSecret string `json:",optional,omitempty"`
	Issuer     string `json:",optional,omitempty"`
}

// CoreConfig is the subset passed to NewAuthCenter (JWT, TTL, sessions, API whitelist).
type CoreConfig struct {
	MaxSessionCntPerUser int       `json:",optional,omitempty"`
	JWT                    JWTConfig `json:",optional,omitempty"`
	TTLSeconds             int       `json:",optional,omitempty"`
	APIWhiteList           []API     `json:",optional,omitempty"`
}

func NewWhiteList(apis []API) *WhiteList {
	wl := make(map[API]struct{})
	for _, api := range apis {
		wl[api] = struct{}{}
	}
	return &WhiteList{m: wl}
}

func (wl *WhiteList) Check(method, path string) bool {
	if wl == nil {
		return false
	}
	if _, ok := wl.m[API{Method: method, Path: path}]; ok {
		return true
	}
	for api := range wl.m {
		if api.Method != method {
			continue
		}
		if pathmatch.MatchPathWithParams(api.Path, path) {
			return true
		}
	}
	return false
}
