package handler

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

const cosignalDownloadPath = "/api/cosignal/releases/download"
const cosignalInnerLatestPath = "/internal/v1/cosignal/releases/latest"
const cosignalInnerDownloadPath = "/internal/v1/cosignal/releases/download"

// Desktop downloads are public on Inner, independent of OAuth/session/service-signature setup.
// GitLab credentials remain server-side; never wrap installer streams in response-body auditing.
func registerCosignalReleaseInner(server *rest.Server, cfg config.CosignalConf) {
	server.AddRoutes(withRouteMetrics("inner", []rest.Route{
		{Method: http.MethodGet, Path: cosignalInnerLatestPath, Handler: CosignalReleaseHandler(cfg, false)},
	}))
	server.AddRoutes(withRouteMetrics("inner", []rest.Route{
		{Method: http.MethodGet, Path: cosignalInnerDownloadPath, Handler: CosignalReleaseHandler(cfg, true)},
	}), rest.WithTimeout(0))
}

type cosignalReleaseSource struct {
	host, project, environment, token string
	identity                          cosignalAppConfig
}
type cosignalReleaseManifest struct {
	MinimumSupportedVersion string `json:"minimumSupportedVersion,omitempty"`
	Version                 string `json:"version"`
	Environment             string `json:"environment"`
	Platform                string `json:"platform"`
	Name                    string `json:"name"`
	Scheme                  string `json:"scheme"`
	FileName                string `json:"fileName"`
	SHA256                  string `json:"sha256"`
	URL                     string `json:"url"`
	ReleaseNotes            string `json:"releaseNotes"`
}

func readCosignalReleaseSource(cfg config.CosignalConf) (cosignalReleaseSource, error) {
	s := cosignalReleaseSource{host: strings.TrimRight(cfg.Release.GitLabHost, "/"), project: cfg.Release.GitLabProjectID, environment: cfg.Release.Env, token: cfg.Release.GitLabToken}
	u, err := url.Parse(s.host)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || s.project == "" || s.token == "" {
		return s, fmt.Errorf("下载源尚未配置")
	}
	switch s.environment {
	case "dev", "test", "pre", "prod":
	default:
		return s, fmt.Errorf("下载环境未配置")
	}
	s.identity, err = readCosignalAppConfig(cfg)
	return s, err
}
func (s cosignalReleaseSource) packageName() string {
	if s.environment == "prod" {
		return "cosignal-desktop"
	}
	return "cosignal-desktop-" + s.environment
}
func (s cosignalReleaseSource) api() string {
	return s.host + "/api/v4/projects/" + url.PathEscape(s.project) + "/packages"
}
func (s cosignalReleaseSource) file(version, name string) string {
	return s.api() + "/generic/" + s.packageName() + "/" + url.PathEscape(version) + "/" + url.PathEscape(name)
}
func (s cosignalReleaseSource) get(r *http.Request, client *http.Client, target string, download bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(r.Context(), "GET", target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("PRIVATE-TOKEN", s.token)
	if download {
		for _, key := range []string{"Range", "If-Range"} {
			if value := r.Header.Get(key); value != "" {
				req.Header.Set(key, value)
			}
		}
	}
	return client.Do(req)
}
func (s cosignalReleaseSource) latest(r *http.Request, client *http.Client) (cosignalReleaseManifest, error) {
	var empty cosignalReleaseManifest
	// GitLab orders package creation times; release.json is uploaded last and marks a complete release.
	for page := 1; page <= 100; page++ {
		query := url.Values{"package_type": {"generic"}, "package_name": {s.packageName()}, "order_by": {"created_at"}, "sort": {"desc"}, "per_page": {"100"}, "page": {fmt.Sprint(page)}}
		resp, err := s.get(r, client, s.api()+"?"+query.Encode(), false)
		if err != nil {
			return empty, err
		}
		var packages []struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&packages)
		resp.Body.Close()
		if resp.StatusCode != 200 || err != nil {
			return empty, fmt.Errorf("读取包列表失败")
		}
		for _, pkg := range packages {
			if pkg.Name != s.packageName() || !regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`).MatchString(pkg.Version) {
				continue
			}
			res, err := s.get(r, client, s.file(pkg.Version, "release.json"), false)
			if err != nil {
				return empty, err
			}
			if res.StatusCode == 404 {
				res.Body.Close()
				continue
			}
			var m cosignalReleaseManifest
			err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&m)
			res.Body.Close()
			if res.StatusCode != 200 || err != nil {
				return empty, fmt.Errorf("读取发布清单失败")
			}
			expected := "Cosignal-" + s.environment + "-" + pkg.Version + "-darwin-arm64.dmg"
			validFile := m.FileName == expected
			// Installer identity is independent of the configurable display name.
			// Keep legacy names while accepting the renamed test/pre releases.
			switch s.environment {
			case "test":
				validFile = validFile || m.FileName == "CoSignal-Experience-"+pkg.Version+"-darwin-arm64.dmg"
			case "pre":
				validFile = validFile || m.FileName == "CoSignal-Preview-"+pkg.Version+"-darwin-arm64.dmg"
			}
			if m.Version != pkg.Version || m.Environment != s.environment || m.Platform != "darwin-arm64" || m.Scheme != s.identity.Scheme || !validFile || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(m.SHA256) {
				return empty, fmt.Errorf("发布清单与部署环境不一致")
			}
			// Never use an upstream-controlled URL with our GitLab credential.
			m.URL = cosignalDownloadPath
			return m, nil
		}
		if len(packages) < 100 {
			break
		}
	}
	return empty, fmt.Errorf("暂无已完成的发布")
}
func CosignalReleaseHandler(cfg config.CosignalConf, download bool) http.HandlerFunc {
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return cosignalReleaseHandler(func() (cosignalReleaseSource, error) { return readCosignalReleaseSource(cfg) }, client, download)
}
func cosignalReleaseHandler(load func() (cosignalReleaseSource, error), client *http.Client, download bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		source, err := load()
		if err != nil {
			http.Error(w, "Cosignal 下载服务尚未配置", 503)
			return
		}
		if requested := r.URL.Query().Get("env"); requested != "" && requested != source.environment {
			http.Error(w, "下载环境不匹配", 400)
			return
		}
		m, err := source.latest(r, client)
		if err != nil {
			http.Error(w, "暂时无法获取当前环境的 Cosignal 安装包，请稍后重试", 503)
			return
		}
		if !download {
			if r.URL.Path == cosignalInnerLatestPath {
				m.URL = cosignalInnerDownloadPath
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(m)
			return
		}
		// Large installers may take longer than manifest requests; request cancellation still propagates.
		streamClient := *client
		streamClient.Timeout = 0
		resp, err := source.get(r, &streamClient, source.file(m.Version, m.FileName), true)
		if err != nil {
			http.Error(w, "安装包下载失败", 502)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == 416 {
			copyDesktopReleaseResponseHeader(w, resp, "Content-Range")
			w.WriteHeader(416)
			return
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			http.Error(w, "安装包暂不可用", 502)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", m.FileName))
		for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
			copyDesktopReleaseResponseHeader(w, resp, key)
		}
		w.WriteHeader(resp.StatusCode)
		started := time.Now()
		copied, side, copyErr := copyCosignalReleaseStream(w, resp.Body)
		if copyErr == nil && resp.ContentLength >= 0 && copied != resp.ContentLength {
			side, copyErr = "upstream_read", io.ErrUnexpectedEOF
		}
		if copyErr != nil {
			logx.WithContext(r.Context()).Errorf("[cosignal-release-download] stream_failed side=%s env=%q version=%q file=%q upstream_host=%q status=%d bytes_sent=%d expected_bytes=%d elapsed_ms=%d request_error=%v error=%v",
				side, source.environment, m.Version, m.FileName, source.host, resp.StatusCode, copied, resp.ContentLength, time.Since(started).Milliseconds(), r.Context().Err(), copyErr)
			return
		}
		logx.WithContext(r.Context()).Infof("[cosignal-release-download] stream_completed env=%q version=%q bytes_sent=%d expected_bytes=%d elapsed_ms=%d",
			source.environment, m.Version, copied, resp.ContentLength, time.Since(started).Milliseconds())
	}
}

// Wrap both ends so io.Copy fast paths cannot bypass error attribution.
// The side identifies where the error was observed, not necessarily its root cause:
// a cancelled downstream request can also interrupt an upstream read.
func copyCosignalReleaseStream(dst io.Writer, src io.Reader) (int64, string, error) {
	reader := &cosignalReleaseReader{source: src}
	writer := &cosignalReleaseWriter{destination: dst}
	n, err := io.Copy(writer, reader)
	side := ""
	if writer.err != nil {
		side = "downstream_write"
	} else if err != nil {
		side = "upstream_read"
	}
	return n, side, err
}

type cosignalReleaseReader struct{ source io.Reader }

func (r *cosignalReleaseReader) Read(p []byte) (int, error) { return r.source.Read(p) }

type cosignalReleaseWriter struct {
	destination io.Writer
	err         error
}

func (w *cosignalReleaseWriter) Write(p []byte) (int, error) {
	n, err := w.destination.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}
