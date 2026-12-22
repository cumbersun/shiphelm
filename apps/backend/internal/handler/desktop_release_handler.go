package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

type desktopReleaseMetadata struct {
	Version            string `json:"version,omitempty"`
	Env                string `json:"env,omitempty"`
	Platform           string `json:"platform,omitempty"`
	FileName           string `json:"fileName,omitempty"`
	URL                string `json:"url,omitempty"`
	SHA256             string `json:"sha256,omitempty"`
	Commit             string `json:"commit,omitempty"`
	Force              bool   `json:"force,omitempty"`
	ReleaseNotes       string `json:"releaseNotes,omitempty"`
	ReleaseNotesFormat string `json:"releaseNotesFormat,omitempty"`
	ReleasedAt         string `json:"releasedAt,omitempty"`
}

// GetDesktopReleaseLatestHandler proxies the environment-specific desktop
// release manifest and rewrites the download URL to a backend-owned endpoint.
func GetDesktopReleaseLatestHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		metadata, _, err := fetchDesktopReleaseMetadata(r, svcCtx)
		if err != nil {
			writeDesktopReleaseError(w, err)
			return
		}

		metadata.URL = desktopReleaseDownloadURL(r, svcCtx, metadata)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(metadata)
	}
}

// DownloadDesktopReleaseHandler streams the latest installer through the
// backend so clients never receive the upstream package host URL.
func DownloadDesktopReleaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		metadata, source, err := fetchDesktopReleaseMetadata(r, svcCtx)
		if err != nil {
			writeDesktopReleaseError(w, err)
			return
		}
		if err := validateDesktopReleaseDownloadRequest(r, metadata); err != nil {
			writeDesktopReleaseError(w, err)
			return
		}
		if strings.TrimSpace(metadata.URL) == "" {
			writeDesktopReleaseError(w, &desktopReleaseError{status: http.StatusBadGateway, message: "desktop release download url is empty"})
			return
		}

		client := desktopReleaseDownloadHTTPClient(svcCtx.Conf().DesktopRelease)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, metadata.URL, nil)
		if err != nil {
			writeDesktopReleaseError(w, &desktopReleaseError{status: http.StatusBadGateway, message: err.Error()})
			return
		}
		if rangeHeader := strings.TrimSpace(r.Header.Get("Range")); rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		if ifRange := strings.TrimSpace(r.Header.Get("If-Range")); ifRange != "" {
			req.Header.Set("If-Range", ifRange)
		}
		applyDesktopReleaseAuth(req, source)

		resp, err := client.Do(req)
		if err != nil {
			writeDesktopReleaseError(w, &desktopReleaseError{status: http.StatusBadGateway, message: err.Error()})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			writeDesktopReleaseError(w, &desktopReleaseError{
				status:  http.StatusBadGateway,
				message: fmt.Sprintf("desktop release download returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
			})
			return
		}

		fileName := safeDesktopReleaseFileName(metadata.FileName)
		if fileName == "" {
			fileName = "Codriver.dmg"
		}
		contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
		if resp.ContentLength > 0 {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", resp.ContentLength))
		}
		copyDesktopReleaseResponseHeader(w, resp, "Accept-Ranges")
		copyDesktopReleaseResponseHeader(w, resp, "Content-Range")
		copyDesktopReleaseResponseHeader(w, resp, "ETag")
		copyDesktopReleaseResponseHeader(w, resp, "Last-Modified")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}
}

func fetchDesktopReleaseMetadata(r *http.Request, svcCtx *svc.ServiceContext) (desktopReleaseMetadata, config.DesktopReleaseSourceConf, error) {
	env := normalizeDesktopReleaseEnv(r.URL.Query().Get("env"))
	source, ok := svcCtx.Conf().DesktopRelease.Environments[env]
	if !svcCtx.Conf().DesktopRelease.Enabled || !ok || strings.TrimSpace(source.LatestURL) == "" {
		return desktopReleaseMetadata{}, source, &desktopReleaseError{
			status:  http.StatusServiceUnavailable,
			message: fmt.Sprintf("desktop release is not configured for env %q", env),
		}
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, strings.TrimSpace(source.LatestURL), nil)
	if err != nil {
		return desktopReleaseMetadata{}, source, &desktopReleaseError{status: http.StatusBadGateway, message: err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	applyDesktopReleaseAuth(req, source)

	resp, err := desktopReleaseManifestHTTPClient(svcCtx.Conf().DesktopRelease).Do(req)
	if err != nil {
		return desktopReleaseMetadata{}, source, &desktopReleaseError{status: http.StatusBadGateway, message: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return desktopReleaseMetadata{}, source, &desktopReleaseError{
			status:  http.StatusBadGateway,
			message: fmt.Sprintf("desktop release manifest returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
		}
	}

	var metadata desktopReleaseMetadata
	if err := json.NewDecoder(resp.Body).Decode(&metadata); err != nil {
		return desktopReleaseMetadata{}, source, &desktopReleaseError{status: http.StatusBadGateway, message: err.Error()}
	}
	if strings.TrimSpace(metadata.Version) == "" {
		return desktopReleaseMetadata{}, source, &desktopReleaseError{status: http.StatusBadGateway, message: "desktop release version is empty"}
	}
	if strings.TrimSpace(metadata.Env) == "" {
		metadata.Env = env
	}
	return metadata, source, nil
}

func validateDesktopReleaseDownloadRequest(r *http.Request, metadata desktopReleaseMetadata) error {
	query := r.URL.Query()
	version := strings.TrimSpace(query.Get("version"))
	if version == "" {
		return &desktopReleaseError{
			status:  http.StatusBadRequest,
			message: "desktop release version is required",
		}
	}
	if version != strings.TrimSpace(metadata.Version) {
		return &desktopReleaseError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("desktop release version changed: requested %q, latest %q", version, metadata.Version),
		}
	}
	return nil
}

func desktopReleaseDownloadURL(r *http.Request, svcCtx *svc.ServiceContext, metadata desktopReleaseMetadata) string {
	query := url.Values{}
	query.Set("env", normalizeDesktopReleaseEnv(r.URL.Query().Get("env")))
	if strings.TrimSpace(metadata.Version) != "" {
		query.Set("version", metadata.Version)
	}
	return strings.TrimRight(desktopReleasePublicBaseURL(r, svcCtx.Conf().DesktopRelease), "/") +
		"/api/desktop/releases/download?" + query.Encode()
}

func desktopReleasePublicBaseURL(r *http.Request, release config.DesktopReleaseConf) string {
	if baseURL := strings.TrimRight(strings.TrimSpace(release.PublicBaseURL), "/"); baseURL != "" {
		return baseURL
	}
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if proto == "" {
		proto = "https"
		if r.TLS == nil {
			proto = "http"
		}
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return proto + "://" + host
}

func desktopReleaseManifestHTTPClient(release config.DesktopReleaseConf) *http.Client {
	timeoutSeconds := release.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 15
	}
	return &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second}
}

func desktopReleaseDownloadHTTPClient(release config.DesktopReleaseConf) *http.Client {
	timeoutSeconds := release.DownloadTimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 1800
	}
	return &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second}
}

func copyDesktopReleaseResponseHeader(w http.ResponseWriter, resp *http.Response, name string) {
	if value := strings.TrimSpace(resp.Header.Get(name)); value != "" {
		w.Header().Set(name, value)
	}
}

func applyDesktopReleaseAuth(req *http.Request, source config.DesktopReleaseSourceConf) {
	token := strings.TrimSpace(source.Token)
	if token == "" {
		return
	}
	header := strings.TrimSpace(source.TokenHeader)
	if header == "" {
		header = "PRIVATE-TOKEN"
	}
	req.Header.Set(header, token)
}

func normalizeDesktopReleaseEnv(env string) string {
	switch strings.TrimSpace(strings.ToLower(env)) {
	case "production", "prod":
		return "production"
	case "local":
		return "local"
	default:
		return "test"
	}
}

func safeDesktopReleaseFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return ""
	}
	return filepath.Base(name)
}

type desktopReleaseError struct {
	status  int
	message string
}

func (e *desktopReleaseError) Error() string {
	return e.message
}

func writeDesktopReleaseError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := err.Error()
	if releaseErr, ok := err.(*desktopReleaseError); ok {
		status = releaseErr.status
		message = releaseErr.message
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    status,
		"message": message,
	})
}
