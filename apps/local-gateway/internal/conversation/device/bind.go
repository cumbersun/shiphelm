/**
 * @file apps/local-gateway/internal/conversation/device/bind.go
 * @module local-gateway/conversation/device
 * @description 以一次性安装 Token 绑定设备，并仅在完整成功后把长期凭证写入 Keychain。
 * @owner Snow-Web3-BE
 */
package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"strings"
)

type BindClient struct {
	// Environment switching only reuses proof for the platform's current device.
	// A non-nil snapshot authorizes a fresh binding when the local ID differs.
	ExpectedGatewayID *string
	// Bootstrap legacy Keychain records from the existing local installation config.
	PreviousBackendURL string
	// Optional platform override for tests; defaults to runtime.GOOS.
	Platform string
	HTTP     *http.Client
	Store    CredentialStore
}

func (c BindClient) Bind(ctx context.Context, backendURL, installToken, deviceName, arch string) (Credentials, error) {
	if c.HTTP == nil || c.Store == nil {
		return Credentials{}, errors.New("bind client is not configured")
	}
	endpoint, err := bindURL(backendURL)
	if err != nil {
		return Credentials{}, err
	}
	platform := strings.TrimSpace(c.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	switch platform {
	case "linux", "windows", "darwin":
	default:
		return Credentials{}, fmt.Errorf("unsupported gateway platform %q", platform)
	}
	request := map[string]string{"install_token": installToken, "device_name": deviceName, "platform": platform, "arch": arch}
	previous, loadErr := c.Store.Load(ctx)
	if loadErr != nil && !errors.Is(loadErr, ErrCredentialsNotFound) {
		return Credentials{}, fmt.Errorf("无法读取当前环境的 Gateway 凭据，绑定未更改：%w", loadErr)
	}
	previousBackend := previous.BackendURL
	if previousBackend == "" {
		previousBackend = c.PreviousBackendURL
	}
	reusePrevious := c.ExpectedGatewayID == nil || (*c.ExpectedGatewayID != "" && previous.GatewayID == *c.ExpectedGatewayID)
	if previousEndpoint, err := bindURL(previousBackend); reusePrevious && err == nil && previousEndpoint == endpoint && previous.DeviceToken != "" {
		request["previous_device_token"] = previous.DeviceToken
	}
	body, _ := json.Marshal(request)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Credentials{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Credentials{}, err
	}
	defer resp.Body.Close()
	var envelope struct {
		Data Credentials `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return Credentials{}, err
	}
	if resp.StatusCode != http.StatusCreated || envelope.Data.GatewayID == "" || envelope.Data.DeviceToken == "" {
		if resp.StatusCode == http.StatusConflict {
			return Credentials{}, errors.New("本机原绑定凭据已失效或不属于当前账号；未保存新凭据，请确认绑定账号与环境")
		}
		return Credentials{}, fmt.Errorf("gateway bind failed with status %d", resp.StatusCode)
	}
	envelope.Data.BackendURL = strings.TrimRight(strings.TrimSpace(backendURL), "/")
	if err := c.Store.Save(ctx, envelope.Data); err != nil {
		return Credentials{}, err
	}
	return envelope.Data, nil
}

func bindURL(base string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("backend URL must use http or https")
	}
	parsed.Path = "/internal/v1/local-gateways/bind"
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}
