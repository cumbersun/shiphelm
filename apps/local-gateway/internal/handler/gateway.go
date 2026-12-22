package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/platform"
	"gateai_aicp/apps/local-gateway/internal/upgrade"
	"gateai_aicp/apps/local-gateway/pkg/types"
	"gateai_aicp/apps/local-gateway/pkg/version"

	goversion "github.com/hashicorp/go-version"
)

// GatewayHandler 处理网关管理相关接口
type GatewayHandler struct {
	Enabled        *bool
	Registry       *platform.PlatformRegistry
	BackendClient  *client.BackendClient
	UpgradeManager *upgrade.Manager
}

// HandleEnable 处理 PUT /api/gateway/enable
func (h *GatewayHandler) HandleEnable(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var req types.EnableGatewayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "请求体解析失败",
		})
		return
	}

	if h.Enabled != nil {
		*h.Enabled = req.Enabled
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.EnableData{
			Enabled: req.Enabled,
		},
	})
}

// HandleStatus 处理 GET /api/gateway/status
func (h *GatewayHandler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var platforms []types.PlatformStatus

	// Cursor CLI executes through the conversation provider, independently of GUI.
	cursorCLIStatus := "not_installed"
	if provider.IsInstalled(r.Context(), provider.Cursor) {
		cursorCLIStatus = "installed"
	}
	platforms = append(platforms, types.PlatformStatus{Name: "cursor-cli", Status: cursorCLIStatus, Mode: "cli"})

	// Cursor GUI
	cursorP, _ := h.Registry.Get("cursor")
	if cursorP != nil {
		if mgr := cursorP.GetManager("agent-gui"); mgr != nil {
			status := "not_installed"
			if mgr.HealthCheck(r.Context()) {
				status = "installed"
			}
			platforms = append(platforms, types.PlatformStatus{
				Name:   "cursor",
				Status: status,
				Mode:   "gui",
			})
		}
	}

	// Claude: CLI + GUI
	claudeP, _ := h.Registry.Get("claude")
	if claudeP != nil {
		if mgr := claudeP.GetManager("agent-cli"); mgr != nil {
			status := "not_installed"
			if mgr.HealthCheck(r.Context()) {
				status = "installed"
			}
			platforms = append(platforms, types.PlatformStatus{
				Name:   "claude-cli",
				Status: status,
				Mode:   "cli",
			})
		}
		if mgr := claudeP.GetManager("agent-gui"); mgr != nil {
			status := "not_installed"
			if mgr.HealthCheck(r.Context()) {
				status = "installed"
			}
			platforms = append(platforms, types.PlatformStatus{
				Name:   "claude-gui",
				Status: status,
				Mode:   "gui",
			})
		}
	}

	// Codex: CLI + GUI
	codexP, _ := h.Registry.Get("codex")
	if codexP != nil {
		if mgr := codexP.GetManager("agent-cli"); mgr != nil {
			status := "not_installed"
			if mgr.HealthCheck(r.Context()) {
				status = "installed"
			}
			platforms = append(platforms, types.PlatformStatus{
				Name:   "codex-cli",
				Status: status,
				Mode:   "cli",
			})
		}
		if mgr := codexP.GetManager("agent-gui"); mgr != nil {
			status := "not_installed"
			if healthCheckForStatus("codex-gui", mgr, r.Context()) {
				status = "installed"
			}
			platforms = append(platforms, types.PlatformStatus{
				Name:   "codex-gui",
				Status: status,
				Mode:   "gui",
			})
		}
	}

	localVer := version.LocalVersion()

	guiBlacklist := map[string]bool{
		// "claude-gui": true,
		// "codex-gui":  true,
	}
	var filteredPlatforms []types.PlatformStatus
	for _, p := range platforms {
		if !guiBlacklist[p.Name] {
			filteredPlatforms = append(filteredPlatforms, p)
		}
	}

	statusData := types.StatusData{
		MaintenanceProtocol: 1,
		Enabled:             h.Enabled != nil && *h.Enabled,
		GatewayVersion:      localVer,
		Platforms:           filteredPlatforms,
		NexusMCP:            detectNexusMCPStatus(),
	}
	if h.BackendClient != nil {
		if info, err := h.BackendClient.GetLatestVersion(r.Context()); err == nil && info != nil {
			statusData.LatestVersion = info.LatestVersion
			statusData.WarnVersion = info.WarnVersion
			statusData.FatalVersion = info.FatalVersion
			statusData.WarnMessage = replaceVersionPlaceholder(info.WarnMessageZH, localVer)
			statusData.FatalMessage = replaceVersionPlaceholder(info.FatalMessageZH, localVer)
			statusData.UpdateCommand = replaceVersionPlaceholder(info.FatalMessageZH, localVer)
		}
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    statusData,
	})
}

// HandleVersion 处理 GET /api/gateway/version
func (h *GatewayHandler) HandleVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	buildTime, commit := version.BuildInfo()
	localVer := version.LocalVersion()

	remoteVersion := ""
	hasUpdate := false
	updateStatus := "normal"
	updateMessage := ""
	updateCommand := ""

	if h.BackendClient != nil {
		info, err := h.BackendClient.GetLatestVersion(r.Context())
		if err == nil && info != nil {
			remoteVersion = info.LatestVersion
			updateCommand = replaceVersionPlaceholder(info.FatalMessageZH, localVer)

			localV, localErr := goversion.NewVersion(localVer)
			remoteV, remoteErr := goversion.NewVersion(remoteVersion)
			warnV, warnErr := goversion.NewVersion(info.WarnVersion)
			fatalV, fatalErr := goversion.NewVersion(info.FatalVersion)

			if localErr == nil && remoteErr == nil && localV.LessThan(remoteV) {
				hasUpdate = true

				// 三段式判断
				if fatalErr == nil && localErr == nil && !localV.GreaterThan(fatalV) {
					updateStatus = "fatal"
					updateMessage = replaceVersionPlaceholder(info.FatalMessageZH, localVer)
				} else if warnErr == nil && localErr == nil && !localV.GreaterThan(warnV) {
					updateStatus = "warning"
					updateMessage = replaceVersionPlaceholder(info.WarnMessageZH, localVer)
				}
			}
		}
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.VersionData{
			LocalVersion:    localVer,
			RemoteVersion:   remoteVersion,
			HasUpdate:       hasUpdate,
			UpdateStatus:    updateStatus,
			UpdateMessageZH: updateMessage,
			UpdateCommand:   updateCommand,
			BuildTime:       buildTime,
			Commit:          commit,
		},
	})
}

func healthCheckForStatus(platformName string, mgr platform.ComponentManager, ctx context.Context) bool {
	if platformName == "codex-gui" {
		if guiChecker, ok := mgr.(*platform.GUIChecker); ok {
			return guiChecker.HealthCheckNoLaunch(ctx)
		}
	}
	return mgr.HealthCheck(ctx)
}

func replaceVersionPlaceholder(template, ver string) string {
	s := strings.ReplaceAll(template, "${gateway_version}", ver)
	return strings.ReplaceAll(s, "${current_version}", ver)
}

// HandleUpgrade 处理 POST /api/gateway/upgrade
func (h *GatewayHandler) HandleUpgrade(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	resourceType := r.URL.Query().Get("resource_type")
	resourceID := r.URL.Query().Get("resource_id")

	if resourceType == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "resource_type 参数必填",
		})
		return
	}

	switch resourceType {
	case "cli":
		h.handleCLIUpgrade(w)
	case "skill":
		h.handleSkillUpgrade(w, resourceID)
	case "mcp":
		h.handleMCPUpgrade(w, resourceID)
	default:
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "不支持的资源类型: " + resourceType,
		})
		return
	}
}

func (h *GatewayHandler) handleCLIUpgrade(w http.ResponseWriter) {
	if h.UpgradeManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusServiceUnavailable,
			Message: "升级管理器未初始化",
		})
		return
	}

	taskID, err := h.UpgradeManager.CLIUpgrade()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusInternalServerError,
			Message: "创建升级任务失败: " + err.Error(),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.UpgradeData{
			ResourceType: "cli",
			TaskID:       taskID,
		},
	})
}

// HandleUpgradeTask 处理 GET /api/gateway/upgrade?task_id=xxx
func (h *GatewayHandler) HandleUpgradeTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	taskID := r.URL.Query().Get("task_id")
	if taskID == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "task_id 参数必填",
		})
		return
	}

	if h.UpgradeManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusServiceUnavailable,
			Message: "升级管理器未初始化",
		})
		return
	}

	task, ok := h.UpgradeManager.GetTask(taskID)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusNotFound,
			Message: "未找到升级任务: " + taskID,
		})
		return
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    task,
	})
}

func (h *GatewayHandler) handleSkillUpgrade(w http.ResponseWriter, resourceID string) {
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.UpgradeData{
			ResourceType: "skill",
		},
	})
}

func (h *GatewayHandler) handleMCPUpgrade(w http.ResponseWriter, resourceID string) {
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.UpgradeData{
			ResourceType: "mcp",
		},
	})
}

func detectNexusMCPStatus() types.NexusMCPStatus {
	hostConfigured := strings.TrimSpace(os.Getenv("NEXUS_MCP_HOST_CONFIGURED")) == "1" ||
		strings.TrimSpace(os.Getenv("NEXUS_MCP_HEALTH_STATUS")) != "" ||
		strings.TrimSpace(os.Getenv("NEXUS_MCP_SEARCH_HEALTH_CMD")) != ""
	tokenConfigured := strings.TrimSpace(os.Getenv("NEXUS_TOKEN")) != ""
	if cmdText := strings.TrimSpace(os.Getenv("NEXUS_MCP_SEARCH_HEALTH_CMD")); cmdText != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sh", "-c", cmdText).CombinedOutput()
		text := strings.TrimSpace(string(out))
		if ctx.Err() == context.DeadlineExceeded {
			return types.NexusMCPStatus{
				Status:          "search_unavailable",
				Error:           "Nexus MCP search_health timed out",
				HostConfigured:  true,
				TokenConfigured: tokenConfigured,
				SearchHealth:    "timeout",
				HealthCheckMode: "command",
			}
		}
		if err != nil {
			status := nexusMCPStatusFromText(text, err.Error())
			status.HostConfigured = true
			status.TokenConfigured = tokenConfigured
			status.HealthCheckMode = "command"
			status.SearchHealth = status.Status
			return status
		}
		status := nexusMCPStatusFromText(text, "")
		status.HostConfigured = true
		status.TokenConfigured = tokenConfigured
		status.HealthCheckMode = "command"
		status.SearchHealth = status.Status
		return status
	}
	if reported := strings.TrimSpace(os.Getenv("NEXUS_MCP_HEALTH_STATUS")); reported != "" {
		status := nexusMCPStatusFromText(reported, strings.TrimSpace(os.Getenv("NEXUS_MCP_HEALTH_ERROR")))
		status.HostConfigured = true
		status.TokenConfigured = tokenConfigured
		status.HealthCheckMode = "reported"
		status.SearchHealth = status.Status
		status.DoctorStatus = strings.TrimSpace(os.Getenv("NEXUS_MCP_DOCTOR_STATUS"))
		return status
	}
	if !tokenConfigured {
		return types.NexusMCPStatus{
			Status:          "needs_token",
			Error:           "Nexus MCP host token is not reported as configured; run scripts/codrive_nexus_setup.sh for the target host or generate a token in Nexus Web and install it into the MCP host env",
			HostConfigured:  hostConfigured,
			TokenConfigured: false,
		}
	}
	return types.NexusMCPStatus{
		Status:          "mcp_unavailable",
		Error:           "Nexus MCP host health is not configured; set NEXUS_MCP_SEARCH_HEALTH_CMD to verify search_health",
		HostConfigured:  hostConfigured,
		TokenConfigured: tokenConfigured,
	}
}

func nexusMCPStatusFromText(text string, fallbackError string) types.NexusMCPStatus {
	lower := strings.ToLower(strings.TrimSpace(text + " " + fallbackError))
	status := "ready"
	switch {
	case strings.Contains(lower, "needs_token") || strings.Contains(lower, "missing token") || strings.Contains(lower, "not configured"):
		status = "needs_token"
	case strings.Contains(lower, "token_expired") || strings.Contains(lower, "expired token") || strings.Contains(lower, "token expired"):
		status = "token_expired"
	case strings.Contains(lower, "permission_denied") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "unauthorized"):
		status = "permission_denied"
	case strings.Contains(lower, "search_unavailable") || strings.Contains(lower, "search health failed") || strings.Contains(lower, "index unavailable"):
		status = "search_unavailable"
	case strings.Contains(lower, "mcp_unavailable") || strings.Contains(lower, "connection refused") || strings.Contains(lower, "not found"):
		status = "mcp_unavailable"
	case strings.Contains(lower, "ready") || strings.Contains(lower, "ok") || strings.TrimSpace(lower) == "":
		status = "ready"
	default:
		status = "search_unavailable"
	}
	if status == "ready" {
		return types.NexusMCPStatus{Status: status}
	}
	errText := strings.TrimSpace(fallbackError)
	if errText == "" {
		errText = strings.TrimSpace(text)
	}
	return types.NexusMCPStatus{Status: status, Error: errText}
}
