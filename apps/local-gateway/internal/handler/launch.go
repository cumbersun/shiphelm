package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/local-gateway/internal/executor"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

// LaunchHandler 处理 POST /api/launch 和 GET /api/launch 请求
type LaunchHandler struct {
	Pipeline   LaunchPipeline
	Enabled    *bool // 代理开关状态指针
	VersionChk VersionChecker
}

type LaunchPipeline interface {
	Execute(ctx context.Context, cfg executor.LaunchConfig) error
	FocusSession(ctx context.Context, platformName, taskID string) error
	PromptSession(ctx context.Context, cfg executor.LaunchConfig) error
	GetProgress(taskID string) *executor.TaskStatus
}

// VersionChecker 版本检查接口，用于解耦依赖
type VersionChecker interface {
	IsVersionTooLow() bool
	GetUpdateCommand() string
}

func (h *LaunchHandler) HandleLaunch(w http.ResponseWriter, r *http.Request) {
	end, err := lifecycle.Current.BeginActivity()
	if err != nil {
		http.Error(w, err.Error(), 503)
		return
	}
	transferred := false
	defer func() {
		if !transferred {
			end()
		}
	}()

	w.Header().Set("Content-Type", "application/json")

	// 检查代理开关
	if h.Enabled != nil && !*h.Enabled {
		logger.Warn(r.Context(), "[launch] 请求被拒绝：代理已关闭")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusForbidden,
			Message: "代理已关闭，无法执行任务",
		})
		return
	}

	// 检查版本是否过低
	if h.VersionChk != nil && h.VersionChk.IsVersionTooLow() {
		msg := h.VersionChk.GetUpdateCommand()
		if msg == "" {
			msg = "当前版本已停止支持，请先更新后使用"
		}
		logger.Warn(r.Context(), "[launch] 请求被拒绝：版本过低")
		w.WriteHeader(http.StatusUpgradeRequired)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusUpgradeRequired,
			Message: msg,
		})
		return
	}

	// 校验 X-User-Id header（必填）
	userID := r.Header.Get("X-User-Id")
	if userID == "" {
		logger.Warn(r.Context(), "[launch] 请求被拒绝：缺少 X-User-Id")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "X-User-Id header required",
		})
		return
	}

	var req types.LaunchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		logger.Warn(r.Context(), "[launch] 请求体解析失败 | error=%v", err)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "请求体解析失败：" + err.Error(),
		})
		return
	}

	// 参数校验
	if req.Platform == "" {
		logger.Warn(r.Context(), "[launch] 参数校验失败：platform 为空")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "platform 参数必填",
		})
		return
	}
	if req.TaskID == "" {
		logger.Warn(r.Context(), "[launch] 参数校验失败：task_id 为空")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "taskId 参数必填",
		})
		return
	}
	// 记录请求入参
	logger.Info(r.Context(), "[launch] 收到任务启动请求 | task_id=%s platform=%s prompt_length=%d",
		req.TaskID, req.Platform, len(req.Prompt))
	sessionAction := strings.ToLower(strings.TrimSpace(req.SessionAction))
	if sessionAction != "" && sessionAction != "focus" && sessionAction != "continue" {
		logger.Warn(r.Context(), "[launch] 参数校验失败：session_action=%s", req.SessionAction)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "session_action 仅支持 focus 或 continue",
		})
		return
	}

	// 仅 Codex / Claude 使用 task_id + platform 作为会话幂等键。
	// Cursor 保持原有的单次 deeplink 行为，不参与本地会话复用。
	reusesSession := supportsSessionReuse(req.Platform)
	sessionSourceTaskID := strings.TrimSpace(req.SessionTaskID)
	sourceContinuationFallback := false
	if reusesSession && sessionAction == "continue" && sessionSourceTaskID != "" && sessionSourceTaskID != req.TaskID {
		binding, reserved, sourceFound := executor.TaskSessions.ReserveFrom(req.TaskID, sessionSourceTaskID, req.Platform)
		if sourceFound && !reserved {
			// HTTP 重试或极快的重复点击不能把同一条续执行 prompt 注入两次。
			if binding.State == executor.SessionAvailable {
				if err := h.Pipeline.FocusSession(r.Context(), req.Platform, req.TaskID); err == nil {
					writeLaunchResponse(w, req, "focused", fmt.Sprintf("已聚焦 %s 中的现有任务会话", req.Platform))
					return
				}
			}
			writeLaunchResponse(w, req, "launching", fmt.Sprintf("%s 正在打开，已复用当前任务", req.Platform))
			return
		}
		if sourceFound {
			executor.Tasks.Set(req.TaskID, &executor.TaskStatus{
				TaskID:   req.TaskID,
				Platform: req.Platform,
				Status:   "running",
				Stage:    "executing",
				Progress: 90,
			})
			cfg := executor.LaunchConfig{
				TaskID:        req.TaskID,
				SessionTaskID: sessionSourceTaskID,
				PlatformName:  req.Platform,
				Prompt:        req.Prompt,
				Folder:        req.Folder,
				UserID:        userID,
			}
			go h.continueOrExecute(cfg)
			writeLaunchResponse(w, req, "launching", fmt.Sprintf("%s 正在恢复原任务会话", req.Platform))
			return
		}
		// 本地绑定被清理或原会话已删除时不报错，按新 task 的首次执行继续。
		sourceContinuationFallback = true
	}
	if reusesSession {
		if sourceContinuationFallback {
			// 跳过下面基于 session_action=continue 的同 task 分支，直接为新会话预留。
			executor.TaskSessions.Reserve(req.TaskID, req.Platform)
		} else {
			binding, reserved := executor.TaskSessions.Reserve(req.TaskID, req.Platform)
			// Gateway 本地绑定被清理、但平台任务仍处于执行中时，前端会明确请求 focus。
			// 此时只能尝试按 task ID 找回并聚焦会话，绝不能当作首次执行重新注入 prompt。
			if reserved && sessionAction == "focus" {
				if err := h.Pipeline.FocusSession(r.Context(), req.Platform, req.TaskID); err != nil {
					executor.TaskSessions.Release(req.TaskID, req.Platform)
					logger.Error(r.Context(), "[launch] 返回现有会话失败 | task_id=%s platform=%s error=%v",
						req.TaskID, req.Platform, err)
					w.WriteHeader(http.StatusInternalServerError)
					json.NewEncoder(w).Encode(types.APIError{
						Code:    http.StatusInternalServerError,
						Message: "未能返回现有会话：" + err.Error(),
					})
					return
				}
				executor.TaskSessions.MarkAvailable(req.TaskID, req.Platform)
				writeLaunchResponse(w, req, "focused", fmt.Sprintf("已聚焦 %s 中的现有任务会话", req.Platform))
				return
			}
			if !reserved {
				// “返回会话”即使发生在首次 deeplink 的 10 秒会话解析窗口内，也要立即
				// 尝试精确聚焦或恢复原草稿，不能只返回“正在打开”。
				if sessionAction == "focus" {
					if err := h.Pipeline.FocusSession(r.Context(), req.Platform, req.TaskID); err == nil {
						logger.Info(r.Context(), "[launch] 已返回启动中的会话或草稿 | task_id=%s platform=%s", req.TaskID, req.Platform)
						writeLaunchResponse(w, req, "focused", fmt.Sprintf("已聚焦 %s 中的现有任务会话", req.Platform))
						return
					} else if binding.State != executor.SessionLaunching {
						logger.Error(r.Context(), "[launch] 返回现有会话失败 | task_id=%s platform=%s error=%v",
							req.TaskID, req.Platform, err)
						w.WriteHeader(http.StatusInternalServerError)
						json.NewEncoder(w).Encode(types.APIError{
							Code:    http.StatusInternalServerError,
							Message: "未能返回现有会话：" + err.Error(),
						})
						return
					}
				}
				if binding.State == executor.SessionLaunching {
					logger.Info(r.Context(), "[launch] 复用启动中的任务 | task_id=%s platform=%s", req.TaskID, req.Platform)
					writeLaunchResponse(w, req, "launching", fmt.Sprintf("%s 正在打开，已复用当前任务", req.Platform))
					return
				}

				effectiveAction := sessionAction
				if effectiveAction == "" {
					effectiveAction = "continue"
				}

				if effectiveAction == "focus" {
					if err := h.Pipeline.FocusSession(r.Context(), req.Platform, req.TaskID); err == nil {
						logger.Info(r.Context(), "[launch] 已聚焦现有会话 | task_id=%s platform=%s", req.TaskID, req.Platform)
						writeLaunchResponse(w, req, "focused", fmt.Sprintf("已聚焦 %s 中的现有任务会话", req.Platform))
						return
					} else {
						// 前端明确请求 focus 时，失败也不能重新注入 prompt。
						if sessionAction == "focus" {
							logger.Error(r.Context(), "[launch] 返回现有会话失败 | task_id=%s platform=%s error=%v",
								req.TaskID, req.Platform, err)
							w.WriteHeader(http.StatusInternalServerError)
							json.NewEncoder(w).Encode(types.APIError{
								Code:    http.StatusInternalServerError,
								Message: "未能返回现有会话：" + err.Error(),
							})
							return
						}
						logger.Warn(r.Context(), "[launch] 现有会话不可用，重新启动 | task_id=%s platform=%s error=%v",
							req.TaskID, req.Platform, err)
						if !executor.TaskSessions.Restart(binding) {
							writeLaunchResponse(w, req, "launching", fmt.Sprintf("%s 正在重新打开", req.Platform))
							return
						}
					}
				}

				// 支持精确恢复的平台在原会话中带入首次完整 prompt；平台不支持或原会话
				// 已失效时，必须降级成真正的首次执行，不能只聚焦后把新 task 标成成功。
				if effectiveAction == "continue" {
					if !executor.TaskSessions.Restart(binding) {
						writeLaunchResponse(w, req, "launching", fmt.Sprintf("%s 正在带入本次任务", req.Platform))
						return
					}
					cfg := executor.LaunchConfig{
						TaskID:       req.TaskID,
						PlatformName: req.Platform,
						Prompt:       req.Prompt,
						Folder:       req.Folder,
						UserID:       userID,
					}
					if err := h.Pipeline.PromptSession(r.Context(), cfg); err != nil {
						// 原会话已删除、无法解析或旧绑定没有 prompt 快照时，静默按首次执行降级。
						// 保持 launching 预留，直接落到下方 Execute，避免向前端暴露续会话错误。
						logger.Warn(r.Context(), "[launch] 原会话不可续用，按首次执行降级 | task_id=%s platform=%s error=%v",
							req.TaskID, req.Platform, err)
					} else {
						executor.TaskSessions.MarkAvailable(req.TaskID, req.Platform)
						logger.Info(r.Context(), "[launch] 已在原会话中带入首次 prompt | task_id=%s platform=%s", req.TaskID, req.Platform)
						writeLaunchResponse(w, req, "continued", fmt.Sprintf("已在 %s 原会话中带入原任务", req.Platform))
						return
					}
				}

			}
		}
	}

	// 初始化任务状态，让前端可以立即查询进度
	executor.Tasks.Set(req.TaskID, &executor.TaskStatus{
		TaskID:   req.TaskID,
		Platform: req.Platform,
		Status:   "running",
		Stage:    "initializing",
		Progress: 0,
	})

	// 异步执行，立即返回 task_id
	transferred = true
	go func() {
		defer end()
		// 不复用 r.Context(): HTTP 响应返回后请求上下文会被取消，
		// 后台启动流程需要独立上下文继续拉任务、组装 prompt 并打开本地 Agent。
		ctx := logger.NewContext(context.Background(), req.TaskID)
		cfg := executor.LaunchConfig{
			TaskID:       req.TaskID,
			PlatformName: req.Platform,
			Prompt:       req.Prompt,
			Folder:       req.Folder,
			UserID:       userID,
		}
		if err := h.Pipeline.Execute(ctx, cfg); err != nil {
			if reusesSession {
				executor.TaskSessions.Release(req.TaskID, req.Platform)
			}
			logger.Error(ctx, "[launch] 任务执行失败 | task_id=%s platform=%s error=%v",
				req.TaskID, req.Platform, err)
		} else {
			if reusesSession {
				executor.TaskSessions.MarkAvailable(req.TaskID, req.Platform)
			}
			logger.Info(ctx, "[launch] 任务执行成功 | task_id=%s platform=%s",
				req.TaskID, req.Platform)
		}
	}()

	// 立即返回
	writeLaunchResponse(w, req, "launched", fmt.Sprintf("已在 %s 中启动任务", req.Platform))
}

func (h *LaunchHandler) continueOrExecute(cfg executor.LaunchConfig) {
	ctx := logger.NewContext(context.Background(), cfg.TaskID)
	if err := h.Pipeline.PromptSession(ctx, cfg); err == nil {
		executor.TaskSessions.MarkAvailable(cfg.TaskID, cfg.PlatformName)
		executor.Tasks.MarkSuccess(cfg.TaskID)
		logger.Info(ctx, "[launch] 新任务已续用原会话并带入首次 prompt | task_id=%s source_task_id=%s platform=%s",
			cfg.TaskID, cfg.SessionTaskID, cfg.PlatformName)
		return
	} else {
		logger.Warn(ctx, "[launch] 历史会话不可续用，按新任务首次执行降级 | task_id=%s source_task_id=%s platform=%s error=%v",
			cfg.TaskID, cfg.SessionTaskID, cfg.PlatformName, err)
	}

	// 降级必须执行完整 pipeline，不能只聚焦应用后把 task 标成成功。
	executor.TaskSessions.Release(cfg.TaskID, cfg.PlatformName)
	executor.TaskSessions.Reserve(cfg.TaskID, cfg.PlatformName)
	if err := h.Pipeline.Execute(ctx, cfg); err != nil {
		executor.TaskSessions.Release(cfg.TaskID, cfg.PlatformName)
		logger.Error(ctx, "[launch] 续执行降级失败 | task_id=%s platform=%s error=%v", cfg.TaskID, cfg.PlatformName, err)
		return
	}
	executor.TaskSessions.MarkAvailable(cfg.TaskID, cfg.PlatformName)
}

func supportsSessionReuse(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "codex", "codex-gui", "claude", "claude-gui":
		return true
	default:
		return false
	}
}

func writeLaunchResponse(w http.ResponseWriter, req types.LaunchRequest, action, message string) {
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.LaunchData{
			TaskID:  req.TaskID,
			Message: message,
			Action:  action,
		},
	})
}

// HandleProgress 处理 GET /api/launch 请求（查询任务进度）
func (h *LaunchHandler) HandleProgress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	taskID := r.URL.Query().Get("task_id")
	if taskID == "" {
		logger.Warn(r.Context(), "[launch] 进度查询失败：task_id 为空")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "task_id 参数必填",
		})
		return
	}

	logger.Debug(r.Context(), "[launch] 查询任务进度 | task_id=%s", taskID)

	status := h.Pipeline.GetProgress(taskID)
	if status == nil {
		logger.Warn(r.Context(), "[launch] 任务未找到 | task_id=%s", taskID)
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusNotFound,
			Message: "未找到任务：" + taskID,
		})
		return
	}

	logger.Debug(r.Context(), "[launch] 任务进度 | task_id=%s status=%s stage=%s progress=%d",
		taskID, status.Status, status.Stage, status.Progress)

	skillInstalls := make([]types.SkillInstallStatus, 0, len(status.SkillInstalls))
	for _, s := range status.SkillInstalls {
		skillInstalls = append(skillInstalls, types.SkillInstallStatus{
			SkillKey: s.SkillKey,
			Name:     s.Name,
			Status:   s.Status,
			Error:    s.Error,
		})
	}

	pluginInstalls := make([]types.PluginInstallStatus, 0, len(status.PluginInstalls))
	for _, p := range status.PluginInstalls {
		pluginInstalls = append(pluginInstalls, types.PluginInstallStatus{
			Name:   p.Name,
			Status: p.Status,
			Error:  p.Error,
		})
	}

	mcpInstalls := make([]types.MCPInstallStatus, 0, len(status.MCPInstalls))
	for _, m := range status.MCPInstalls {
		mcpInstalls = append(mcpInstalls, types.MCPInstallStatus{
			Name:   m.Name,
			Status: m.Status,
			Error:  m.Error,
		})
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data: types.TaskProgressData{
			TaskID:         status.TaskID,
			Status:         status.Status,
			Stage:          status.Stage,
			Progress:       status.Progress,
			Platform:       status.Platform,
			StartedAt:      status.StartedAt.Format("2006-01-02T15:04:05Z"),
			Error:          status.Error,
			SkillInstalls:  skillInstalls,
			PluginInstalls: pluginInstalls,
			MCPInstalls:    mcpInstalls,
		},
	})
}
