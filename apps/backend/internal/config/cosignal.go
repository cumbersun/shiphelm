package config

import "fmt"

// CosignalConf is loaded from local YAML or Nacos with the same structure.
// OAuthIssuer left empty disables authorization routes. Changes require restart.
type CosignalConf struct {
	OAuthIssuer   string `json:"OAuthIssuer,optional"`
	AppName       string `json:"AppName,optional"`
	AppProtocol   string `json:"AppProtocol,optional"`
	ServiceSecret string `json:"ServiceSecret,optional"`
	// Optional legacy cap; omitted means Cosignal controls session lifetime.
	AuthSessionTTLSeconds *int64              `json:"AuthSessionTTLSeconds,optional"`
	Release               CosignalReleaseConf `json:"Release,optional"`
}
type CosignalReleaseConf struct {
	Env             string `json:"Env,optional"`
	GitLabHost      string `json:"GitLabHost,optional"`
	GitLabProjectID string `json:"GitLabProjectID,optional"`
	GitLabToken     string `json:"GitLabToken,optional"`
}

func (c CosignalConf) SessionTTLSeconds() (int64, error) {
	if c.AuthSessionTTLSeconds == nil {
		return 0, nil
	}
	ttl := *c.AuthSessionTTLSeconds
	if ttl < 0 || ttl > 9223372036 {
		return 0, fmt.Errorf("invalid Cosignal.AuthSessionTTLSeconds")
	}
	return ttl, nil
}
