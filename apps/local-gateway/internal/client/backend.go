package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/pkg/version"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// BackendClient calls the backend AICP API.
type BackendClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewBackendClient creates a new client.
func NewBackendClient(baseURL string, timeout time.Duration) *BackendClient {
	return &BackendClient{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				// Force direct connections; ignore http_proxy/HTTPS_PROXY env vars.
				Proxy: nil,
			},
		},
	}
}

// BaseURL returns the backend URL used by this client.
func (c *BackendClient) BaseURL() string {
	if c == nil {
		return ""
	}
	return c.baseURL
}

// VersionInfo returned from GET /api/gateway/version/latest.
type VersionInfo struct {
	LatestVersion  string `json:"latest_version"`
	WarnVersion    string `json:"warn_version"`
	FatalVersion   string `json:"fatal_version"`
	WarnMessageZH  string `json:"warn_message_zh"`
	FatalMessageZH string `json:"fatal_message_zh"`
	DownloadDir    string `json:"download_dir,omitempty"`
	AutoUpgrade    bool   `json:"auto_upgrade"` // 默认 false，只有明确开启时才自动升级
}

// GetLatestVersion fetches the latest gateway version info from the backend.
func (c *BackendClient) GetLatestVersion(ctx context.Context) (*VersionInfo, error) {
	// 创建独立的超时 context，不受请求方 context 取消的影响
	reqCtx, cancel := context.WithTimeout(context.Background(), c.httpClient.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/internal/v1/gateway/version/latest", nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var body struct {
		Code    int         `json:"code"`
		Message string      `json:"message"`
		Data    VersionInfo `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if body.Code != http.StatusOK {
		return nil, fmt.Errorf("api error: %s", body.Message)
	}

	return &body.Data, nil
}

// GatewayConfig returned from GET /api/gateway/config.
type GatewayConfig struct {
	Environment      *protocol.GatewayEnvironment `json:"environment"`
	GatewayURL       string                       `json:"gateway_url"`
	InstallCommand   string                       `json:"install_command"`
	UninstallCommand string                       `json:"uninstall_command"`
	DownloadDir      string                       `json:"download_dir,omitempty"`
}

// GetGatewayConfig fetches gateway configuration from the backend.
func (c *BackendClient) GetGatewayConfig(ctx context.Context) (*GatewayConfig, error) {
	reqCtx, cancel := context.WithTimeout(context.Background(), c.httpClient.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/internal/v1/gateway/config", nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var body struct {
		Code    int           `json:"code"`
		Message string        `json:"message"`
		Data    GatewayConfig `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if body.Code != http.StatusOK {
		return nil, fmt.Errorf("api error: %s", body.Message)
	}

	return &body.Data, nil
}

// ExecCommand runs a shell command and returns the combined stdout+stderr output.
func ExecCommand(command string) (string, error) {
	cmd := exec.Command("bash", "-c", command)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// ---- Task Components ----

// SkillComponent represents a skill needed for task execution.
type SkillComponent struct {
	ID          string `json:"id"`
	SkillKey    string `json:"skill_key"`
	Name        string `json:"name"`
	Checksum    string `json:"checksum"`
	DownloadURL string `json:"download_url"`
}

// MCPComponent represents an MCP server configuration.
// Supports both stdio mode (command/args/env) and streamable-http mode (url/transport/headers).
type MCPComponent struct {
	Name      string            `json:"name"`
	Config    map[string]any    `json:"config"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// MCPConfigTarget represents an MCP config file target from the backend.
type MCPConfigTarget struct {
	Type  string   `json:"type"`
	Paths []string `json:"paths"`
}

// PluginComponent represents a plugin component from the backend.
type PluginComponent struct {
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
}

// TaskComponentsResp is the response from GET /internal/v1/tasks/:task_id/components.
type TaskComponentsResp struct {
	ExecutionMode    string            `json:"execution_mode"`
	Agent            *AgentInfo        `json:"agent,omitempty"`
	Skills           []SkillComponent  `json:"skills"`
	MCPServers       []MCPComponent    `json:"mcp_servers"`
	MCPConfigTargets []MCPConfigTarget `json:"mcp_config_targets,omitempty"`
	PluginServers    []PluginComponent `json:"plugin_servers,omitempty"` // 新增
	PromptTemplate   string            `json:"prompt_template"`
	// DeprecatedPaths maps platform name to list of deprecated directory paths to clean up.
	// Only present when backend has configured deprecated paths for the current platform.
	DeprecatedPaths map[string][]string `json:"deprecated_paths,omitempty"`
}

// AgentInfo represents agent information for task execution.
type AgentInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Instruction string `json:"instruction"`
}

type TaskSkillSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SkillKey string `json:"skill_key"`
}

type TaskDocument struct {
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
}

type TaskMaterial struct {
	ArtifactID string `json:"artifact_id"`
	TaskID     string `json:"task_id,omitempty"`
	Name       string `json:"name"`
	FileName   string `json:"file_name,omitempty"`
	Format     string `json:"format,omitempty"`
	MimeType   string `json:"mime_type,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
}

type TaskNexusKnowledge struct {
	WikiID   string `json:"wiki_id"`
	WikiName string `json:"wiki_name"`
	Enabled  bool   `json:"enabled"`
}

type TaskDetail struct {
	ID                     string              `json:"id"`
	RequirementID          string              `json:"requirement_id"`
	RequirementNodeID      string              `json:"requirement_node_id"`
	CardID                 string              `json:"card_id"`
	RequirementTitle       string              `json:"requirement_title"`
	RequirementDescription string              `json:"requirement_description"`
	SkillID                string              `json:"skill_id"`
	SkillIDs               []string            `json:"skill_ids"`
	Skills                 []TaskSkillSummary  `json:"skills"`
	SkillKey               string              `json:"skill_key"`
	SkillName              string              `json:"skill_name"`
	SkillDisplayName       string              `json:"skill_display_name"`
	SkillDownloadURL       string              `json:"skill_download_url"`
	PromptTemplate         string              `json:"prompt_template"`
	RenderedPrompt         string              `json:"rendered_prompt,omitempty"`
	ContextText            string              `json:"context_text"`
	ExpectedOutput         string              `json:"expected_output"`
	Status                 string              `json:"status"`
	StatusNote             string              `json:"status_note"`
	ResultText             string              `json:"result_text"`
	Summary                string              `json:"summary"`
	CreatedAt              int64               `json:"created_at"`
	UpdatedAt              int64               `json:"updated_at"`
	OpenedAt               int64               `json:"opened_at"`
	StartedAt              int64               `json:"started_at"`
	CompletedAt            int64               `json:"completed_at"`
	FailedAt               int64               `json:"failed_at"`
	Metadata               map[string]any      `json:"metadata"`
	Attachments            []map[string]any    `json:"attachments"`
	WorkspaceHint          string              `json:"workspace_hint"`
	Documents              []TaskDocument      `json:"documents"`
	Materials              []TaskMaterial      `json:"materials"`
	NexusKnowledge         *TaskNexusKnowledge `json:"nexus_knowledge,omitempty"`
	TraceID                string              `json:"trace_id"`
	TraceDocPath           string              `json:"trace_doc_path"`
	TraceDocsBranch        string              `json:"trace_docs_branch"`
	TraceStatus            string              `json:"trace_status"`
	TraceStatusText        string              `json:"trace_status_text"`
}

func (c *BackendClient) GetTask(ctx context.Context, taskID string) (*TaskDetail, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/internal/v1/tasks/"+url.PathEscape(taskID), nil)
	if err != nil {
		return nil, err
	}
	var out TaskDetail
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *BackendClient) GetRenderedTaskPrompt(ctx context.Context, taskID, platform, userID string) (string, error) {
	query := url.Values{}
	query.Set("render_prompt", "1")
	if strings.TrimSpace(platform) != "" {
		query.Set("prompt_platform", strings.TrimSpace(platform))
	}
	if currentVersion := strings.TrimSpace(version.LocalVersion()); currentVersion != "" {
		query.Set("prompt_version", currentVersion)
	}

	path := "/internal/v1/tasks/" + url.PathEscape(taskID)
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(userID) != "" {
		req.Header.Set("X-User-Id", strings.TrimSpace(userID))
	}
	var out TaskDetail
	if err := c.doJSON(req, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.RenderedPrompt), nil
}

// GetTaskComponents fetches all skills, MCP servers and plugin servers required for a task.
func (c *BackendClient) GetTaskComponents(ctx context.Context, taskID, platform, username string) (*TaskComponentsResp, error) {
	reqCtx, cancel := context.WithTimeout(context.Background(), c.httpClient.Timeout)
	defer cancel()
	query := url.Values{}
	query.Set("platform", platform)
	query.Set("version", version.LocalVersion())
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/internal/v1/tasks/"+url.PathEscape(taskID)+"/components?"+query.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	if username != "" {
		req.Header.Set("X-User-Id", username)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	// 先读取原始响应体
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// Debug: 打印原始 JSON 响应
	if idx := bytes.Index(bodyBytes, []byte(`"mcp_servers"`)); idx > 0 {
		// 只打印包含 mcp_servers 的那段，避免日志太长
		start := max(0, idx-200)
		end := min(len(bodyBytes), idx+2000)
		fmt.Printf("[backend-client] Raw response snippet: %s\n", string(bodyBytes[start:end]))
	}

	var body struct {
		Code    int                `json:"code"`
		Message string             `json:"message"`
		Data    TaskComponentsResp `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if body.Code != http.StatusOK {
		return nil, fmt.Errorf("api error: %s", body.Message)
	}

	// Debug: 打印 MCP server config 调试信息
	for _, ms := range body.Data.MCPServers {
		fmt.Printf("[backend-client] MCP server | name=%s config=%v url=%s\n", ms.Name, ms.Config, ms.URL)
	}

	return &body.Data, nil
}

// ---- Task Artifacts ----

type TaskArtifact struct {
	ArtifactID      string `json:"artifact_id"`
	TaskID          string `json:"task_id,omitempty"`
	StorageObjectID string `json:"storage_object_id,omitempty"`
	ObjectKey       string `json:"object_key,omitempty"`
	FileName        string `json:"file_name"`
	Format          string `json:"format"`
	MimeType        string `json:"mime_type"`
	Title           string `json:"title,omitempty"`
	SizeBytes       int64  `json:"size_bytes"`
	ChecksumSHA256  string `json:"checksum_sha256,omitempty"`
	CreatedAt       int64  `json:"created_at,omitempty"`
}

type UploadTaskArtifactResp struct {
	ArtifactID      string `json:"artifact_id"`
	StorageObjectID string `json:"storage_object_id"`
	ObjectKey       string `json:"object_key"`
	FileName        string `json:"file_name"`
	Format          string `json:"format"`
	MimeType        string `json:"mime_type"`
	SizeBytes       int64  `json:"size_bytes"`
	ChecksumSHA256  string `json:"checksum_sha256"`
}

type SubmitTaskResultRequest struct {
	ResultText  string         `json:"result_text,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	ArtifactIDs []string       `json:"artifact_ids,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type TaskResultResp struct {
	TaskID        string `json:"task_id"`
	Status        string `json:"status"`
	ArtifactCount int    `json:"artifact_count"`
}

type UpdateTaskStatusRequest struct {
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

type TaskStatusResp struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

func (c *BackendClient) UploadTaskArtifact(ctx context.Context, taskID, filePath, format, title, workDir, inputMaterials string, overwriteArtifactIDs ...string) (*UploadTaskArtifactResp, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}
	defer file.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return nil, fmt.Errorf("create form file: %w", err)
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, fmt.Errorf("copy file: %w", err)
	}
	if err := writer.WriteField("format", strings.TrimSpace(format)); err != nil {
		return nil, fmt.Errorf("write format: %w", err)
	}
	if strings.TrimSpace(title) != "" {
		if err := writer.WriteField("title", title); err != nil {
			return nil, fmt.Errorf("write title: %w", err)
		}
	}
	if strings.TrimSpace(workDir) != "" {
		if err := writer.WriteField("workdir", strings.TrimSpace(workDir)); err != nil {
			return nil, fmt.Errorf("write workdir: %w", err)
		}
	}
	if strings.TrimSpace(inputMaterials) != "" {
		if err := writer.WriteField("input_materials", strings.TrimSpace(inputMaterials)); err != nil {
			return nil, fmt.Errorf("write input_materials: %w", err)
		}
	}
	if len(overwriteArtifactIDs) > 0 && strings.TrimSpace(overwriteArtifactIDs[0]) != "" {
		if err := writer.WriteField("artifact_id", strings.TrimSpace(overwriteArtifactIDs[0])); err != nil {
			return nil, fmt.Errorf("write artifact_id: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close multipart writer: %w", err)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/internal/v1/tasks/"+url.PathEscape(taskID)+"/artifacts", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	var out UploadTaskArtifactResp
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *BackendClient) GetTaskArtifactContent(ctx context.Context, taskID, artifactID string) ([]byte, http.Header, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/internal/v1/tasks/"+url.PathEscape(taskID)+"/artifacts/"+url.PathEscape(artifactID)+"/content", nil)
	if err != nil {
		return nil, nil, err
	}
	return c.doBytes(req)
}

func (c *BackendClient) GetArtifactContent(ctx context.Context, artifactID string) ([]byte, http.Header, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/internal/v1/artifacts/"+url.PathEscape(artifactID)+"/content", nil)
	if err != nil {
		return nil, nil, err
	}
	return c.doBytes(req)
}

func (c *BackendClient) doBytes(req *http.Request) ([]byte, http.Header, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, nil, fmt.Errorf("read response: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("unexpected status: %d body: %s", resp.StatusCode, string(body))
	}
	return body, resp.Header.Clone(), nil
}

func (c *BackendClient) UpdateTaskStatus(ctx context.Context, taskID string, input UpdateTaskStatusRequest) (*TaskStatusResp, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(input); err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/internal/v1/tasks/"+url.PathEscape(taskID)+"/status", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out TaskStatusResp
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *BackendClient) SubmitTaskResult(ctx context.Context, taskID string, input SubmitTaskResultRequest) (*TaskResultResp, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(input); err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/internal/v1/tasks/"+url.PathEscape(taskID)+"/result", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out TaskResultResp
	if err := c.doJSON(req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *BackendClient) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	reqCtx := ctx
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	base := strings.TrimRight(c.baseURL, "/")
	req, err := http.NewRequestWithContext(reqCtx, method, base+path, body)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	return req, nil
}

func (c *BackendClient) doJSON(req *http.Request, data any) error {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("unexpected status: %d body: %s", resp.StatusCode, string(body))
	}
	var body struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if body.Code != http.StatusOK {
		return fmt.Errorf("api error: %s", body.Message)
	}
	if data == nil || len(body.Data) == 0 || string(body.Data) == "null" {
		return nil
	}
	if err := json.Unmarshal(body.Data, data); err != nil {
		return fmt.Errorf("decode data: %w", err)
	}
	return nil
}
