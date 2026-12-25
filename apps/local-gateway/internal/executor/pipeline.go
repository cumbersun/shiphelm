package executor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"

	"gateai_aicp/apps/local-gateway/internal/adapter"
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/internal/platform"
	"gateai_aicp/apps/local-gateway/internal/prompt"
)

// Pipeline 执行流水线
type Pipeline struct {
	registry      *platform.PlatformRegistry
	backendClient *client.BackendClient
}

const maxPromptDocumentBodyChars = 12000

type executionContext struct {
	Components *client.TaskComponentsResp
	Task       *client.TaskDetail
	Materials  []prompt.TaskMaterialInfo
}

func NewPipeline(registry *platform.PlatformRegistry, backendClient *client.BackendClient) *Pipeline {
	return &Pipeline{
		registry:      registry,
		backendClient: backendClient,
	}
}

// LaunchConfig 任务启动配置（简化函数参数传递）
type LaunchConfig struct {
	TaskID        string
	SessionTaskID string // 续执行时提供历史会话来源；任务状态仍归属 TaskID
	PlatformName  string
	Prompt        string
	Folder        string
	UserID        string // X-User-Id header，用于后端 components 接口鉴权
}

// Execute 执行任务
func (p *Pipeline) Execute(ctx context.Context, cfg LaunchConfig) error {
	startTime := time.Now()
	logger.Info(ctx, "[pipeline] 开始执行任务 | task_id=%s platform=%s folder=%s", cfg.TaskID, cfg.PlatformName, cfg.Folder)

	// 初始化任务状态
	Tasks.Set(cfg.TaskID, &TaskStatus{
		TaskID:   cfg.TaskID,
		Platform: cfg.PlatformName,
		Status:   "running",
		Stage:    "initializing",
		Progress: 0,
	})

	defer func() {
		duration := time.Since(startTime)
		status := Tasks.Get(cfg.TaskID)
		if status != nil && status.Status == "failed" {
			logger.Error(ctx, "[pipeline] 任务执行失败 | task_id=%s platform=%s duration=%s stage=%s error=%s",
				cfg.TaskID, cfg.PlatformName, duration.String(), status.Stage, status.Error)
		}
	}()

	// === 执行前：依赖检查与安装 ===
	execCtx, err := p.executePre(ctx, cfg)
	if err != nil {
		Tasks.MarkFailed(cfg.TaskID, err.Error())
		p.markBackendLaunchFailed(ctx, cfg.TaskID, err)
		return fmt.Errorf("执行前准备失败：%w", err)
	}

	// === 执行中：启动平台 ===
	if err := p.executePlatform(ctx, cfg, execCtx); err != nil {
		Tasks.MarkFailed(cfg.TaskID, err.Error())
		p.markBackendLaunchFailed(ctx, cfg.TaskID, err)
		return fmt.Errorf("启动平台失败：%w", err)
	}

	// === 执行后：标记成功 ===
	Tasks.MarkSuccess(cfg.TaskID)
	logger.Info(ctx, "[pipeline] 任务执行完成 | task_id=%s duration=%s", cfg.TaskID, time.Since(startTime).String())
	return nil
}

func (p *Pipeline) markBackendLaunchFailed(ctx context.Context, taskID string, launchErr error) {
	note := "本地执行工具启动失败"
	if launchErr != nil {
		note += "：" + launchErr.Error()
	}
	if chars := []rune(note); len(chars) > 1000 {
		note = string(chars[:1000])
	}
	if _, err := p.backendClient.UpdateTaskStatus(ctx, taskID, client.UpdateTaskStatusRequest{
		Status: "failed",
		Note:   note,
	}); err != nil {
		logger.Warn(ctx, "[pipeline] 回写平台 task 失败状态失败 | task_id=%s error=%v", taskID, err)
	}
}

// FocusSession 聚焦已由该 task 启动的平台会话，不重新发送 prompt。
func (p *Pipeline) FocusSession(ctx context.Context, platformName, taskID string) error {
	plat, err := p.registry.Get(platformName)
	if err != nil {
		return err
	}
	mode, err := p.registry.GetMode(platformName)
	if err != nil {
		return err
	}
	launcher := plat.GetLauncher(mode)
	if launcher == nil {
		mode = plat.DefaultMode()
		launcher = plat.GetLauncher(mode)
	}
	if launcher == nil {
		return fmt.Errorf("平台 %s 无可用启动器", platformName)
	}

	// Codex Desktop 等支持稳定会话 ID 的平台优先精确打开原对话。
	// 兼容旧 binding：若尚未记录 ID，则先按 task ID 从平台本地会话索引中补齐。
	if exactFocuser, ok := launcher.(adapter.ExactSessionFocuser); ok {
		binding, _ := TaskSessions.Get(taskID, platformName)
		sessionID := binding.SessionID
		if sessionID == "" {
			if resolver, supportsResolve := launcher.(adapter.SessionResolver); supportsResolve {
				resolvedID, resolveErr := resolver.ResolveSession(ctx, taskID)
				if resolveErr == nil && resolvedID != "" {
					sessionID = resolvedID
					TaskSessions.SetSessionID(taskID, platformName, sessionID)
				}
			}
		}
		if sessionID != "" {
			return exactFocuser.FocusSession(ctx, taskID, sessionID)
		}
		// Codex 尚未发送预填 prompt 时不会创建 thread ID。此时用首次启动时保存的
		// 完整 prompt 和工作目录恢复同一草稿，避免只把应用窗口带到前台。
		if restorer, supportsRestore := launcher.(adapter.SessionDraftRestorer); supportsRestore && binding.LastPrompt != "" {
			return restorer.RestoreDraft(ctx, taskID, binding.LastPrompt, binding.WorkingDir)
		}
		return fmt.Errorf("平台 %s 的任务会话尚未创建", platformName)
	}

	focuser, ok := launcher.(adapter.SessionFocuser)
	if !ok {
		return fmt.Errorf("平台 %s 不支持会话复用", platformName)
	}
	return focuser.Focus(ctx, taskID)
}

// PromptSession 在 task 已绑定的原会话中带入本次 prompt，不重新创建会话。
func (p *Pipeline) PromptSession(ctx context.Context, cfg LaunchConfig) error {
	plat, err := p.registry.Get(cfg.PlatformName)
	if err != nil {
		return err
	}
	mode, err := p.registry.GetMode(cfg.PlatformName)
	if err != nil {
		return err
	}
	launcher := plat.GetLauncher(mode)
	if launcher == nil {
		mode = plat.DefaultMode()
		launcher = plat.GetLauncher(mode)
	}
	if launcher == nil {
		return fmt.Errorf("平台 %s 无可用启动器", cfg.PlatformName)
	}

	prompter, ok := launcher.(adapter.SessionPrompter)
	if !ok {
		return fmt.Errorf("平台 %s 不支持在原会话中带入 prompt", cfg.PlatformName)
	}

	sessionTaskID := strings.TrimSpace(cfg.SessionTaskID)
	if sessionTaskID == "" {
		sessionTaskID = cfg.TaskID
	}

	// 先做只读范围校验，再安装任何组件，避免任意来源 task 触发跨需求续执行。
	if sessionTaskID != cfg.TaskID {
		currentTask, currentErr := p.backendClient.GetTask(ctx, cfg.TaskID)
		if currentErr != nil {
			return fmt.Errorf("获取新任务失败：%w", currentErr)
		}
		sourceTask, sourceErr := p.backendClient.GetTask(ctx, sessionTaskID)
		if sourceErr != nil {
			return fmt.Errorf("获取来源任务失败：%w", sourceErr)
		}
		if !sameTaskScope(currentTask, sourceTask) {
			return fmt.Errorf("来源任务与新任务不属于同一需求节点")
		}
		if !sameTaskSkills(currentTask, sourceTask) {
			return fmt.Errorf("新任务与来源任务的 Skill 配置不一致")
		}
	}

	binding, found := TaskSessions.Get(sessionTaskID, cfg.PlatformName)
	if !found {
		return fmt.Errorf("task %s 没有本地会话绑定", sessionTaskID)
	}

	// 多轮续执行必须优先使用 ReserveFrom 继承的准确 session ID，不能再依赖
	// thread preview 是否包含最新 task ID。旧绑定没有 ID 时才按 task ID 补齐。
	sessionID := strings.TrimSpace(binding.SessionID)
	if sessionID != "" {
		if validator, ok := launcher.(adapter.SessionValidator); ok {
			if err := validator.ValidateSession(ctx, sessionID); err != nil {
				return err
			}
		}
	} else {
		resolver, supportsResolve := launcher.(adapter.SessionResolver)
		if !supportsResolve {
			return fmt.Errorf("平台 %s 无法解析原会话", cfg.PlatformName)
		}
		resolvedID, resolveErr := resolver.ResolveSession(ctx, sessionTaskID)
		if resolveErr != nil {
			return resolveErr
		}
		sessionID = resolvedID
		TaskSessions.SetSessionID(sessionTaskID, cfg.PlatformName, sessionID)
	}
	prompt := strings.TrimSpace(binding.LastPrompt)
	if prompt == "" {
		return fmt.Errorf("task %s 未保存首次执行 prompt", sessionTaskID)
	}
	if sessionTaskID != cfg.TaskID {
		prompt = promptForContinuedTask(prompt, sessionTaskID, cfg.TaskID)
	}

	// 续执行仍是一条新的平台 task：完成组件准备后才向原会话注入 prompt。
	// 前端会复制来源 task 的 skill/prompt 配置，避免审计记录与实际快照分叉。
	if _, err := p.executePre(ctx, cfg); err != nil {
		return fmt.Errorf("续执行前准备失败：%w", err)
	}
	if mode == platform.ModeGUI {
		status := Tasks.Get(cfg.TaskID)
		if status != nil && (status.HasNewMCP || status.HasNewPlugin) {
			Tasks.SetStage(cfg.TaskID, "preparing_gui_restart", 85)
			if err := killGUIProcess(ctx, cfg.PlatformName); err != nil {
				logger.Warn(ctx, "[pipeline] 续执行前关闭 GUI 失败（继续打开原会话） | task_id=%s error=%v", cfg.TaskID, err)
			}
		}
	}
	syncPlatformDirs(ctx, cfg.PlatformName)
	Tasks.SetStage(cfg.TaskID, "executing", 90)

	TaskSessions.SetSessionID(cfg.TaskID, cfg.PlatformName, sessionID)

	// 延续旧任务的完整 prompt，只替换稳定 task ID，使状态回传和产物归属本次新执行记录。
	// 其他上下文、Skill 和用户指令保持首次执行时的原样快照。
	TaskSessions.SetPrompt(cfg.TaskID, cfg.PlatformName, prompt)
	if binding.WorkingDir != "" {
		TaskSessions.SetWorkingDir(cfg.TaskID, cfg.PlatformName, binding.WorkingDir)
	}
	return prompter.PromptSession(ctx, cfg.TaskID, sessionID, prompt, binding.WorkingDir)
}

func sameTaskScope(current, source *client.TaskDetail) bool {
	if current == nil || source == nil {
		return false
	}
	return current.RequirementID != "" && current.RequirementID == source.RequirementID &&
		current.CardID != "" && current.CardID == source.CardID &&
		current.RequirementNodeID != "" && current.RequirementNodeID == source.RequirementNodeID
}

func sameTaskSkills(current, source *client.TaskDetail) bool {
	if current == nil || source == nil {
		return false
	}
	return slices.Equal(effectiveTaskSkillIDs(current), effectiveTaskSkillIDs(source))
}

func effectiveTaskSkillIDs(task *client.TaskDetail) []string {
	if len(task.SkillIDs) > 0 {
		return task.SkillIDs
	}
	if task.SkillID != "" {
		return []string{task.SkillID}
	}
	return nil
}

func promptForContinuedTask(prompt, sourceTaskID, taskID string) string {
	if sourceTaskID == "" || taskID == "" || sourceTaskID == taskID {
		return prompt
	}
	return strings.ReplaceAll(prompt, sourceTaskID, taskID)
}

// executePre 执行前：任务详情获取、依赖解析与安装
func (p *Pipeline) executePre(ctx context.Context, cfg LaunchConfig) (*executionContext, error) {
	startTime := time.Now()
	Tasks.SetStage(cfg.TaskID, "fetching_task", 10)
	logger.Debug(ctx, "[pipeline] 阶段 1/6: 获取任务详情 | task_id=%s progress=10%%", cfg.TaskID)

	task, err := p.backendClient.GetTask(ctx, cfg.TaskID)
	if err != nil {
		logger.Error(ctx, "[pipeline] 获取任务详情失败 | task_id=%s duration=%s error=%v",
			cfg.TaskID, time.Since(startTime).String(), err)
		return nil, fmt.Errorf("获取任务详情失败：%w", err)
	}
	logger.Info(ctx, "[pipeline] 获取任务详情成功 | task_id=%s documents_count=%d duration=%s",
		cfg.TaskID, len(task.Documents), time.Since(startTime).String())

	// 下载输入物料到本地归档目录
	materials := p.downloadTaskMaterials(ctx, task)
	if len(materials) > 0 {
		logger.Info(ctx, "[pipeline] 物料归档完成 | task_id=%s materials_count=%d", cfg.TaskID, len(materials))
	}

	Tasks.SetStage(cfg.TaskID, "fetching_components", 20)
	logger.Debug(ctx, "[pipeline] 阶段 2/6: 获取任务组件 | task_id=%s progress=20%%", cfg.TaskID)

	// 1. 获取任务依赖组件
	components, err := p.backendClient.GetTaskComponents(ctx, cfg.TaskID, cfg.PlatformName, cfg.UserID)
	if err != nil {
		logger.Error(ctx, "[pipeline] 获取任务组件失败 | task_id=%s platform=%s duration=%s error=%v",
			cfg.TaskID, cfg.PlatformName, time.Since(startTime).String(), err)
		return nil, fmt.Errorf("获取任务依赖失败：%w", err)
	}
	logger.Info(ctx, "[pipeline] 获取任务组件成功 | task_id=%s skills_count=%d mcp_count=%d plugin_count=%d duration=%s",
		cfg.TaskID, len(components.Skills), len(components.MCPServers), len(components.PluginServers), time.Since(startTime).String())

	// 3. 清理过期目录
	p.executeCleanup(ctx, cfg, components)

	plat, err := p.registry.Get(cfg.PlatformName)
	if err != nil {
		logger.Error(ctx, "[pipeline] 获取平台配置失败 | task_id=%s platform=%s error=%v",
			cfg.TaskID, cfg.PlatformName, err)
		return nil, err
	}

	// 2. 安装 Skills（并发）
	if skillMgr := plat.GetManager("skill"); skillMgr != nil {
		Tasks.SetStage(cfg.TaskID, "installing_skills", 40)
		logger.Debug(ctx, "[pipeline] 阶段 3/6: 安装 Skills | task_id=%s progress=40%% skills_count=%d",
			cfg.TaskID, len(components.Skills))

		// 初始化 Skill 安装状态
		skillInstalls := make([]SkillInstallStatus, len(components.Skills))
		for i, skill := range components.Skills {
			skillInstalls[i] = SkillInstallStatus{
				SkillKey: skill.SkillKey,
				Name:     skill.Name,
				Status:   "installing",
			}
		}
		Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
			t.SkillInstalls = skillInstalls
		})

		// 检查是否真的有新 Skill 需要安装
		var skillChanged bool
		for _, skill := range components.Skills {
			info := &platform.ComponentInfo{
				Type:     "skill",
				Key:      skill.SkillKey,
				Name:     skill.Name,
				Checksum: skill.Checksum,
			}
			if skillMgr.IsInstalled(ctx, info) {
				continue
			}
			skillChanged = true
			break
		}

		var wg sync.WaitGroup
		var skillErrMu sync.Mutex
		var skillErr error
		for i, skill := range components.Skills {
			wg.Add(1)
			go func(idx int, skill client.SkillComponent) {
				defer wg.Done()
				skillStart := time.Now()
				info := &platform.ComponentInfo{
					Type:        "skill",
					Key:         skill.SkillKey,
					Name:        skill.Name,
					Checksum:    skill.Checksum,
					DownloadURL: skill.DownloadURL,
				}
				logger.Info(ctx, "[pipeline] 开始安装 Skill | task_id=%s skill_key=%s skill_name=%s download_url=%s",
					cfg.TaskID, skill.SkillKey, skill.Name, skill.DownloadURL)
				if err := skillMgr.Install(ctx, info); err != nil {
					logger.Error(ctx, "[pipeline] Skill 安装失败（阻断执行） | task_id=%s skill_key=%s skill_name=%s duration=%s error=%v",
						cfg.TaskID, skill.SkillKey, skill.Name, time.Since(skillStart).String(), err)
					Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
						if idx < len(t.SkillInstalls) {
							t.SkillInstalls[idx].Status = "failed"
							t.SkillInstalls[idx].Error = err.Error()
						}
					})
					skillErrMu.Lock()
					if skillErr == nil {
						skillErr = fmt.Errorf("Skill %s 安装失败：%w", skill.SkillKey, err)
					}
					skillErrMu.Unlock()
				} else {
					logger.Info(ctx, "[pipeline] Skill 安装成功 | task_id=%s skill_key=%s skill_name=%s duration=%s",
						cfg.TaskID, skill.SkillKey, skill.Name, time.Since(skillStart).String())
					Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
						if idx < len(t.SkillInstalls) {
							t.SkillInstalls[idx].Status = "success"
						}
						if skillChanged {
							t.HasNewComponents = true
						}
					})
				}
			}(i, skill)
		}
		wg.Wait()
		if skillErr != nil {
			return nil, skillErr
		}
	}

	// 3. 安装 Plugins
	if pluginMgr := plat.GetManager("plugin"); pluginMgr != nil && len(components.PluginServers) > 0 {
		Tasks.SetStage(cfg.TaskID, "installing_plugins", 60)
		logger.Debug(ctx, "[pipeline] 阶段 4/6: 安装 Plugins | task_id=%s progress=60%% plugin_count=%d",
			cfg.TaskID, len(components.PluginServers))

		// 初始化 Plugin 安装状态
		pluginInstalls := make([]PluginInstallStatus, len(components.PluginServers))
		for i, ps := range components.PluginServers {
			pluginInstalls[i] = PluginInstallStatus{
				Name:   ps.Name,
				Status: "installing",
			}
		}
		Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
			t.PluginInstalls = pluginInstalls
		})

		for i, ps := range components.PluginServers {
			info := &platform.ComponentInfo{
				Type:   "plugin",
				Key:    ps.Name,
				Name:   ps.Name,
				Config: ps.Config,
			}
			logger.Info(ctx, "[pipeline] 开始安装 Plugin | task_id=%s plugin=%s", cfg.TaskID, ps.Name)
			var result *platform.InstallResult
			if pi, ok := pluginMgr.(*platform.PluginInstaller); ok {
				result, err = pi.InstallWithResult(ctx, info)
			} else {
				err = pluginMgr.Install(ctx, info)
			}
			if err != nil {
				logger.Error(ctx, "[pipeline] Plugin 安装失败（阻断执行） | task_id=%s plugin=%s error=%v",
					cfg.TaskID, ps.Name, err)
				Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
					if i < len(t.PluginInstalls) {
						t.PluginInstalls[i].Status = "failed"
						t.PluginInstalls[i].Error = err.Error()
					}
				})
				return nil, fmt.Errorf("Plugin %s 安装失败：%w", ps.Name, err)
			} else {
				if result != nil {
					logger.Info(ctx, "[pipeline] Plugin %s | task_id=%s action=%s local_sha256=%s remote_sha256=%s install_path=%s config_paths=%v",
						ps.Name, cfg.TaskID, result.Action, result.LocalChecksum, result.RemoteChecksum, result.InstallPath, result.ConfigPaths)
				} else {
					logger.Info(ctx, "[pipeline] Plugin 安装成功 | task_id=%s plugin=%s", cfg.TaskID, ps.Name)
				}
				pluginChanged := result == nil || result.Action != "skipped"
				Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
					if i < len(t.PluginInstalls) {
						t.PluginInstalls[i].Status = "success"
					}
					if pluginChanged {
						t.HasNewComponents = true
						t.HasNewPlugin = true
					}
				})
			}
		}
	}

	// 4. 安装 MCP（通过 targets 多平台分发）
	if mgr := plat.GetManager("mcp"); mgr != nil && len(components.MCPServers) > 0 {
		Tasks.SetStage(cfg.TaskID, "installing_mcp", 70)
		logger.Debug(ctx, "[pipeline] 阶段 5/6: 安装 MCP | task_id=%s progress=70%% mcp_count=%d",
			cfg.TaskID, len(components.MCPServers))

		// 初始化 MCP 安装状态
		mcpInstalls := make([]MCPInstallStatus, len(components.MCPServers))
		for i, ms := range components.MCPServers {
			mcpInstalls[i] = MCPInstallStatus{
				Name:   ms.Name,
				Status: "installing",
			}
		}
		Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
			t.MCPInstalls = mcpInstalls
		})

		servers := make([]platform.MCPServerConfig, 0, len(components.MCPServers))
		for _, ms := range components.MCPServers {
			server := platform.MCPServerConfig{
				Name:      ms.Name,
				Command:   ms.Command,
				Args:      ms.Args,
				Env:       ms.Env,
				URL:       ms.URL,
				Transport: ms.Transport,
				Headers:   ms.Headers,
			}
			// 兼容：如果 URL 为空，尝试从 Config map 中提取
			if server.URL == "" && ms.Config != nil {
				if url, ok := ms.Config["url"].(string); ok {
					server.URL = url
				}
				if transport, ok := ms.Config["transport"].(string); ok {
					server.Transport = transport
				}
				if headers, ok := ms.Config["headers"].(map[string]any); ok {
					server.Headers = make(map[string]string)
					for k, v := range headers {
						if s, ok := v.(string); ok {
							server.Headers[k] = s
						}
					}
				}
			}
			logger.Info(ctx, "[pipeline] MCP server config | name=%s url=%s transport=%s command=%s hasHeaders=%v",
				server.Name, server.URL, server.Transport, server.Command, len(server.Headers) > 0)
			servers = append(servers, server)
		}
		targets := p.filterTargetsForPlatform(components.MCPConfigTargets, cfg.PlatformName)

		// Claude GUI 特殊处理：先过滤 HTTP 类 MCP，避免写入 claude_desktop_config.json
		// claude_desktop_config.json 仅支持 stdio 格式，HTTP 格式后续写入 .mcp.json
		// 其他平台（cursor/claude-cli/codex-cli/codex-gui）不拆分，全部走各自配置文件
		installServers := servers
		if cfg.PlatformName == "claude-gui" {
			installServers = platform.FilterStdioServers(servers)
		}

		var installErr error
		var mcpChanged bool
		if len(installServers) > 0 && len(targets) > 0 {
			mcpChanged = mgr.(*platform.MCPManager).NeedsInstallWithTargets(ctx, installServers, targets)
			installErr = mgr.(*platform.MCPManager).InstallServersWithTargets(ctx, installServers, targets)
		} else if len(installServers) > 0 {
			mcpChanged = mgr.(*platform.MCPManager).NeedsInstall(ctx, installServers)
			installErr = mgr.(*platform.MCPManager).InstallServers(ctx, installServers)
		}

		// Claude GUI：HTTP 类 MCP 写入工作目录 .mcp.json
		if installErr == nil && cfg.PlatformName == "claude-gui" {
			httpServers := platform.FilterHTTPServers(servers)
			if len(httpServers) > 0 {
				if err := platform.WriteHTTPServersToProject(cfg.Folder, httpServers); err != nil {
					logger.Warn(ctx, "[pipeline] HTTP MCP 写入 .mcp.json 失败 | task_id=%s error=%v", cfg.TaskID, err)
				} else {
					logger.Info(ctx, "[pipeline] HTTP MCP 已写入 .mcp.json | task_id=%s count=%d", cfg.TaskID, len(httpServers))
				}
			}
		}

		if installErr != nil {
			logger.Error(ctx, "[pipeline] MCP 安装失败（阻断执行） | task_id=%s error=%v", cfg.TaskID, installErr)
			// 更新所有 MCP 状态为 failed
			Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
				for i := range t.MCPInstalls {
					t.MCPInstalls[i].Status = "failed"
					t.MCPInstalls[i].Error = installErr.Error()
				}
			})
			return nil, fmt.Errorf("MCP 安装失败：%w", installErr)
		} else {
			Tasks.Update(cfg.TaskID, func(t *TaskStatus) {
				for i := range t.MCPInstalls {
					t.MCPInstalls[i].Status = "success"
				}
				if mcpChanged {
					t.HasNewMCP = true
					t.HasNewComponents = true
				}
			})
		}
	}

	// 6. 检查 Agent 可用性
	if agentMgr := plat.GetManager("agent"); agentMgr != nil {
		Tasks.SetStage(cfg.TaskID, "checking_agent", 80)
		logger.Debug(ctx, "[pipeline] 阶段 6/6: 检查 Agent | task_id=%s platform=%s progress=80%%",
			cfg.TaskID, cfg.PlatformName)

		logger.Info(ctx, "[pipeline] 开始检测 Agent | task_id=%s platform=%s check_type=health_check",
			cfg.TaskID, cfg.PlatformName)
		if !agentMgr.HealthCheck(ctx) {
			logger.Error(ctx, "[pipeline] Agent 检测失败 | task_id=%s platform=%s reason=\"未安装或不可用\"",
				cfg.TaskID, cfg.PlatformName)
			return nil, fmt.Errorf("%s 未安装或不可用", plat.Name)
		}
		logger.Info(ctx, "[pipeline] Agent 检测通过 | task_id=%s platform=%s", cfg.TaskID, cfg.PlatformName)
	}

	Tasks.SetStage(cfg.TaskID, "ready", 80)
	logger.Debug(ctx, "[pipeline] 执行前准备完成 | task_id=%s duration=%s", cfg.TaskID, time.Since(startTime).String())
	return &executionContext{Components: components, Task: task, Materials: materials}, nil
}

// executeCleanup 清理后端下发的过期目录（按 platform 过滤）。
// 找不到 platform key 或目录不存在时跳过，不阻断 pipeline。
// platform 规范化：将入参 "claude" 转为 "claude-cli"，"codex" 转为 "codex-cli"，
// 与 MCPConfigTargets.Type 保持一致。
func (p *Pipeline) executeCleanup(ctx context.Context, cfg LaunchConfig, components *client.TaskComponentsResp) {
	if len(components.DeprecatedPaths) == 0 {
		return
	}
	platKey := normalizePlatformType(cfg.PlatformName)
	paths, ok := components.DeprecatedPaths[platKey]
	if !ok || len(paths) == 0 {
		logger.Debug(ctx, "[cleanup] no deprecated paths for platform=%s (%s), skip", cfg.PlatformName, platKey)
		return
	}

	Tasks.SetStage(cfg.TaskID, "cleanup_deprecated", 30)
	logger.Info(ctx, "[cleanup] start cleanup | task_id=%s platform=%s (%s) total_paths=%d",
		cfg.TaskID, cfg.PlatformName, platKey, len(paths))

	mover := platform.NewDeprecatedPathMover()
	var successCount, skipCount, failCount int
	for _, rawPath := range paths {
		msg, err := mover.Move(ctx, rawPath)
		if err != nil {
			logger.Warn(ctx, "[cleanup] %s | task_id=%s error=%v", msg, cfg.TaskID, err)
			failCount++
			continue
		}
		if strings.Contains(msg, "skip") || strings.Contains(msg, "not found") || strings.Contains(msg, "not a directory") {
			skipCount++
		} else {
			successCount++
		}
		logger.Info(ctx, "%s | task_id=%s", msg, cfg.TaskID)
	}
	logger.Info(ctx, "[cleanup] cleanup done | task_id=%s platform=%s success=%d skipped=%d failed=%d",
		cfg.TaskID, platKey, successCount, skipCount, failCount)
}

// executePlatform 执行中：启动平台
func (p *Pipeline) executePlatform(ctx context.Context, cfg LaunchConfig, execCtx *executionContext) error {
	startTime := time.Now()
	logger.Debug(ctx, "[pipeline] 阶段 6/6: 启动平台 | task_id=%s progress=90%%", cfg.TaskID)

	plat, err := p.registry.Get(cfg.PlatformName)
	if err != nil {
		logger.Error(ctx, "[pipeline] 获取平台配置失败 | task_id=%s platform=%s error=%v",
			cfg.TaskID, cfg.PlatformName, err)
		return err
	}

	// Prompt 以服务端从 prompt_templates 读取的 SQL 配置为唯一来源。
	// 模板缺失或渲染失败时直接阻断，避免本地兜底造成执行口径漂移。
	enrichedPrompt, err := p.buildPrompt(ctx, cfg, execCtx)
	if err != nil {
		logger.Error(ctx, "[pipeline] SQL prompt 模板不可用 | task_id=%s platform=%s error=%v",
			cfg.TaskID, cfg.PlatformName, err)
		return err
	}

	mode, err := p.registry.GetMode(cfg.PlatformName)
	if err != nil {
		logger.Error(ctx, "[pipeline] 获取平台模式失败 | task_id=%s platform=%s error=%v",
			cfg.TaskID, cfg.PlatformName, err)
		return err
	}
	launcher := plat.GetLauncher(mode)
	if launcher == nil {
		mode = plat.DefaultMode()
		launcher = plat.GetLauncher(mode)
	}
	if launcher == nil {
		logger.Error(ctx, "[pipeline] 平台无可用启动器 | task_id=%s platform=%s", cfg.TaskID, cfg.PlatformName)
		return fmt.Errorf("平台 %s 无可用启动器", cfg.PlatformName)
	}

	// GUI 平台：仅 MCP 有新安装或更新时关闭 GUI，通过 deeplink 拉起实现重启效果
	// Skill/Plugin 的更新也需要重启，因为各平台都在启动时读取 plugin 配置并缓存
	// CLI 平台：每次都是新进程，无需 kill
	if mode == platform.ModeGUI {
		status := Tasks.Get(cfg.TaskID)
		if status != nil && (status.HasNewMCP || status.HasNewPlugin) {
			Tasks.SetStage(cfg.TaskID, "preparing_gui_restart", 85)
			logger.Info(ctx, "[pipeline] 检测到新 MCP 或组件更新，关闭 GUI 以应用新配置 | task_id=%s platform=%s",
				cfg.TaskID, cfg.PlatformName)
			if err := killGUIProcess(ctx, cfg.PlatformName); err != nil {
				logger.Warn(ctx, "[pipeline] 关闭 GUI 失败（继续尝试启动） | task_id=%s error=%v", cfg.TaskID, err)
			}
		} else {
			logger.Info(ctx, "[pipeline] MCP 已存在或无需安装，直接启动 GUI | task_id=%s platform=%s",
				cfg.TaskID, cfg.PlatformName)
		}
	}

	// 启动前刷盘：确保 skills/plugin/MCP 配置文件已落盘，
	// 避免平台进程启动时读到旧缓存导致加载失败。
	// 此步骤为辅助操作，失败不阻断执行。
	syncPlatformDirs(ctx, cfg.PlatformName)

	Tasks.SetStage(cfg.TaskID, "executing", 90)
	logger.Info(ctx, "[pipeline] 启动平台 | task_id=%s platform=%s mode=%s", cfg.TaskID, cfg.PlatformName, mode)

	// 必须在 deeplink 发出前保存快照。Codex 的 prompt 在用户发送前只是草稿，尚无
	// thread ID；用户此时点击“返回会话”要靠这份快照恢复原草稿。
	TaskSessions.SetPrompt(cfg.TaskID, cfg.PlatformName, enrichedPrompt)
	TaskSessions.SetWorkingDir(cfg.TaskID, cfg.PlatformName, cfg.Folder)

	var sessionID string
	if sessionLauncher, ok := launcher.(adapter.SessionLauncher); ok {
		sessionID, err = sessionLauncher.LaunchWithSession(ctx, cfg.TaskID, enrichedPrompt, cfg.Folder)
	} else {
		err = launcher.Launch(ctx, cfg.TaskID, enrichedPrompt, cfg.Folder)
	}
	if err != nil {
		logger.Error(ctx, "[pipeline] 平台启动失败 | task_id=%s platform=%s mode=%s duration=%s error=%v",
			cfg.TaskID, cfg.PlatformName, mode, time.Since(startTime).String(), err)
		return err
	}
	if sessionID != "" {
		TaskSessions.SetSessionID(cfg.TaskID, cfg.PlatformName, sessionID)
		logger.Info(ctx, "[pipeline] 已绑定平台会话 | task_id=%s platform=%s session_id=%s",
			cfg.TaskID, cfg.PlatformName, sessionID)
	}
	logger.Info(ctx, "[pipeline] 平台启动成功 | task_id=%s platform=%s duration=%s",
		cfg.TaskID, cfg.PlatformName, time.Since(startTime).String())
	return nil
}

// GetProgress 查询任务进度
func (p *Pipeline) GetProgress(taskID string) *TaskStatus {
	return Tasks.Get(taskID)
}

// buildPrompt 使用服务端从 prompt_templates 返回的 SQL 模板构建完整 prompt。
// 本地不提供 PromptBuilder 或用户 prompt 兜底；配置异常必须显式失败。
func (p *Pipeline) buildPrompt(ctx context.Context, cfg LaunchConfig, execCtx *executionContext) (string, error) {
	if shouldUseBackendRenderedPrompt(cfg.Prompt) {
		renderedPrompt, err := p.backendClient.GetRenderedTaskPrompt(ctx, cfg.TaskID, cfg.PlatformName, cfg.UserID)
		if err == nil && strings.TrimSpace(renderedPrompt) != "" {
			return renderedPrompt, nil
		}
	}

	components := execCtx.Components
	task := execCtx.Task
	taskPrompt := buildTaskPromptData(cfg.TaskID, task, execCtx.Materials)
	backendURL := p.backendClient.BaseURL()
	taskContext := buildTaskContext(cfg.TaskID, taskPrompt, backendURL)
	// 1. 根据 execution_mode 提取信息
	var skillKey, skillName string
	var agentID, agentName, agentInstruction string
	var agentSkills []prompt.AgentSkillItem
	taskSkills := make([]prompt.AgentSkillItem, 0, len(components.Skills))
	for _, skill := range components.Skills {
		taskSkills = append(taskSkills, prompt.AgentSkillItem{
			ID:       skill.ID,
			SkillKey: skill.SkillKey,
			Name:     skill.Name,
		})
	}

	if components.ExecutionMode == "agent" && components.Agent != nil {
		// Agent 任务：填充 Agent 信息，不填 SkillKey（避免误走 Skill 段）
		agentID = components.Agent.ID
		agentName = components.Agent.Name
		agentInstruction = components.Agent.Instruction
		// 转换 skills 为 AgentSkillItem
		agentSkills = taskSkills
	} else {
		// Skill 任务：填充第一个 Skill 信息
		if len(components.Skills) > 0 {
			skillKey = components.Skills[0].SkillKey
			skillName = components.Skills[0].Name
		}
	}
	if skillKey == "" && taskPrompt != nil {
		skillKey = taskPrompt.SkillKey
		skillName = taskPrompt.SkillName
	}

	// 2. SQL 模板是唯一提示词来源。
	if strings.TrimSpace(components.PromptTemplate) == "" {
		return "", fmt.Errorf("prompt_templates 未返回 platform=%s 的有效模板", cfg.PlatformName)
	}
	rendered, err := p.renderTemplateWithAgent(components.PromptTemplate, cfg, backendURL, skillKey, skillName, agentID, agentName, agentInstruction, agentSkills, taskSkills, taskPrompt, taskContext)
	if err != nil {
		return "", fmt.Errorf("渲染 prompt_templates 模板失败：%w", err)
	}
	if strings.TrimSpace(rendered) == "" {
		return "", fmt.Errorf("prompt_templates 模板渲染结果为空")
	}
	return sanitizeExecutionPrompt(rendered), nil
}

func shouldUseBackendRenderedPrompt(prompt string) bool {
	trimmed := strings.TrimSpace(prompt)
	return trimmed == "" || trimmed == "无"
}

func sanitizeExecutionPrompt(text string) string {
	lines := strings.Split(text, "\n")
	cleaned := make([]string, 0, len(lines))
	skippingEnvBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "# 设置环境变量" {
			skippingEnvBlock = true
			continue
		}
		if skippingEnvBlock {
			if trimmed == "" || strings.HasPrefix(trimmed, "CODRIVER_BACKEND_URL=") || strings.HasPrefix(trimmed, "CODRIVER_ALLOWED_ORIGINS=") {
				continue
			}
			skippingEnvBlock = false
		}
		cleaned = append(cleaned, line)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func buildTaskPromptData(taskID string, task *client.TaskDetail, materials []prompt.TaskMaterialInfo) *prompt.TaskDetailInfo {
	if task == nil {
		return &prompt.TaskDetailInfo{ID: taskID}
	}
	var nexusKnowledge *prompt.TaskNexusKnowledgeInfo
	if task.NexusKnowledge != nil {
		nexusKnowledge = &prompt.TaskNexusKnowledgeInfo{
			WikiID:   task.NexusKnowledge.WikiID,
			WikiName: task.NexusKnowledge.WikiName,
			Enabled:  task.NexusKnowledge.Enabled,
		}
	}
	docs := make([]prompt.TaskDocumentInfo, 0, len(task.Documents))
	totalBodyLen := 0
	for _, doc := range task.Documents {
		totalBodyLen += len([]rune(doc.Body))
		docs = append(docs, prompt.TaskDocumentInfo{
			DocumentID: doc.DocumentID,
			Title:      doc.Title,
			Body:       doc.Body,
		})
	}
	omitted := totalBodyLen > maxPromptDocumentBodyChars
	if omitted {
		for i := range docs {
			docs[i].Body = ""
		}
	}
	return &prompt.TaskDetailInfo{
		ID:                     firstNonEmpty(task.ID, taskID),
		RequirementID:          task.RequirementID,
		RequirementNodeID:      task.RequirementNodeID,
		CardID:                 task.CardID,
		RequirementTitle:       task.RequirementTitle,
		RequirementDescription: task.RequirementDescription,
		SkillKey:               task.SkillKey,
		SkillName:              firstNonEmpty(task.SkillDisplayName, task.SkillName),
		ContextText:            task.ContextText,
		ExpectedOutput:         task.ExpectedOutput,
		TraceID:                task.TraceID,
		TraceDocPath:           task.TraceDocPath,
		TraceDocsBranch:        task.TraceDocsBranch,
		TraceStatus:            task.TraceStatus,
		TraceStatusText:        task.TraceStatusText,
		Documents:              docs,
		DocumentsBodyOmitted:   omitted,
		Materials:              materials,
		NexusKnowledge:         nexusKnowledge,
	}
}

func buildTaskContext(taskID string, task *prompt.TaskDetailInfo, backendURL string) string {
	if task == nil {
		task = &prompt.TaskDetailInfo{ID: taskID}
	}

	var b strings.Builder
	if strings.TrimSpace(task.ExpectedOutput) != "" {
		b.WriteString("### expected_output\n\n")
		b.WriteString(strings.TrimSpace(task.ExpectedOutput))
		b.WriteString("\n\n")
	}
	if len(task.Documents) > 0 {
		b.WriteString("### document\n\n")
		if task.DocumentsBodyOmitted {
			b.WriteString("documents.body 过长，已从启动 prompt 中省略。需要完整参考文档时，执行以下接口读取：\n\n")
			fmt.Fprintf(&b, "```bash\nshiphelm-gateway task get --task-id %s --json\n```\n\n", firstNonEmpty(task.ID, taskID))
			for i, doc := range task.Documents {
				fmt.Fprintf(&b, "%d. %s", i+1, firstNonEmpty(doc.Title, "未命名文档"))
				if strings.TrimSpace(doc.DocumentID) != "" {
					fmt.Fprintf(&b, "（document_id: `%s`）", doc.DocumentID)
				}
				b.WriteString("\n")
			}
		} else {
			for i, doc := range task.Documents {
				fmt.Fprintf(&b, "### 文档 %d：%s\n", i+1, firstNonEmpty(doc.Title, "未命名文档"))
				if strings.TrimSpace(doc.DocumentID) != "" {
					fmt.Fprintf(&b, "- document_id：`%s`\n", doc.DocumentID)
				}
				if strings.TrimSpace(doc.Body) != "" {
					b.WriteString("\n")
					b.WriteString(strings.TrimSpace(doc.Body))
					b.WriteString("\n\n")
				} else {
					b.WriteString("\n无正文。\n\n")
				}
			}
		}
	}

	if len(task.Materials) > 0 {
		b.WriteString("### materials\n\n")
		b.WriteString("执行前必须读取以下物料；若读取失败，在结果中说明失败路径、错误原因和后续建议。\n\n")
		for i, mat := range task.Materials {
			name := firstNonEmpty(mat.Name, mat.FileName, mat.ArtifactID)
			fmt.Fprintf(&b, "%d. %s\n", i+1, name)
			if mat.DownloadFailed || mat.LocalPath == "" {
				outputPath := firstNonEmpty(mat.LocalPath, mat.FileName, mat.ArtifactID)
				b.WriteString("- 状态：下载失败。可手动重试：\n\n")
				fmt.Fprintf(&b, "```bash\nshiphelm-gateway artifact get --artifact-id %s --output %s\n```\n\n",
					mat.ArtifactID, shellQuote(outputPath))
			} else {
				fmt.Fprintf(&b, "- 本地路径：`%s`\n\n", mat.LocalPath)
			}
		}
	}

	return strings.TrimSpace(b.String())
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func shellQuote(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// promptTemplateData 模板渲染数据（支持 Agent）
type promptTemplateData struct {
	TaskID           string
	Platform         string
	BackendURL       string
	Task             *prompt.TaskDetailInfo
	Documents        []prompt.TaskDocumentInfo
	TaskContext      string
	SkillKey         string
	SkillName        string
	AgentID          string
	AgentName        string
	AgentInstruction string
	AgentSkills      []prompt.AgentSkillItem
	TaskSkills       []prompt.AgentSkillItem
	UserPrompt       string
}

// renderTemplateWithAgent 渲染 Go template 语法的提示词模板（支持 Agent）
func (p *Pipeline) renderTemplateWithAgent(tpl string, cfg LaunchConfig, backendURL, skillKey, skillName, agentID, agentName, agentInstruction string, agentSkills, taskSkills []prompt.AgentSkillItem, task *prompt.TaskDetailInfo, taskContext string) (string, error) {
	data := promptTemplateData{
		TaskID:           cfg.TaskID,
		Platform:         cfg.PlatformName,
		BackendURL:       strings.TrimSpace(backendURL),
		Task:             task,
		TaskContext:      taskContext,
		SkillKey:         skillKey,
		SkillName:        skillName,
		AgentID:          agentID,
		AgentName:        agentName,
		AgentInstruction: agentInstruction,
		AgentSkills:      agentSkills,
		TaskSkills:       taskSkills,
		UserPrompt:       cfg.Prompt,
	}
	if task != nil {
		data.Documents = task.Documents
	}

	t, err := template.New("prompt").Parse(tpl)
	if err != nil {
		return "", fmt.Errorf("解析模板失败：%w", err)
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("渲染模板失败：%w", err)
	}

	return buf.String(), nil
}

// syncPlatformDirs 在平台启动前对可能写入配置的目录做 fsync，
// 确保 skills/plugin/MCP 配置已落盘，避免新进程读到旧缓存。
// 此步骤为辅助操作，失败仅记录日志，不阻断执行。
func syncPlatformDirs(ctx context.Context, platformName string) {
	home, err := os.UserHomeDir()
	if err != nil {
		logger.Warn(ctx, "[sync] 无法获取 home 目录，跳过刷盘 | error=%v", err)
		return
	}

	// 按平台确定需要同步的目录
	dirs := []string{filepath.Join(home, ".shiphelm-gateway")}
	switch normalizePlatformType(platformName) {
	case "claude-cli", "claude-gui":
		dirs = append(dirs, home+"/.claude")
	case "codex-cli", "codex-gui":
		dirs = append(dirs, home+"/.codex")
	case "cursor":
		dirs = append(dirs, home+"/.cursor")
	}

	for _, dir := range dirs {
		f, err := os.Open(dir)
		if err != nil {
			logger.Warn(ctx, "[sync] 打开目录失败，跳过 | dir=%s error=%v", dir, err)
			continue
		}
		if err := f.Sync(); err != nil {
			logger.Warn(ctx, "[sync] 刷盘失败 | dir=%s error=%v", dir, err)
		}
		f.Close()
	}
}

// normalizePlatformType 将 launch 入参规范化为 MCPConfigTargets.Type 格式。
// "claude" → "claude-cli", "codex" → "codex-cli", 其余保持不变。
func normalizePlatformType(platformName string) string {
	switch platformName {
	case "claude":
		return "claude-cli"
	case "codex":
		return "codex-cli"
	default:
		return platformName
	}
}

// filterTargetsForPlatform 按当前平台过滤 MCP 配置目标，避免跨平台误校验
// 例如：platformName="claude-gui" 只保留 type 为 "claude-gui" 的 target
func (p *Pipeline) filterTargetsForPlatform(targets []client.MCPConfigTarget, platformName string) []platform.MCPConfigTarget {
	platKey := normalizePlatformType(platformName)
	filtered := make([]platform.MCPConfigTarget, 0, len(targets))
	for _, t := range targets {
		if t.Type == platKey {
			filtered = append(filtered, platform.MCPConfigTarget{
				Type:  t.Type,
				Paths: t.Paths,
			})
		}
	}
	return filtered
}

// materialArchiveDir 返回物料归档目录：~/.shiphelm-gateway/archived/{requirementId}/{nodeId}
func materialArchiveDir(requirementID, nodeID string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("获取 home 目录失败：%w", err)
	}
	return filepath.Join(home, ".shiphelm-gateway", "archived", requirementID, nodeID), nil
}

// downloadTaskMaterials 将任务输入物料下载到本地归档目录，返回带本地路径的 TaskMaterialInfo 列表。
// 下载失败不阻断流程，仅标记 DownloadFailed=true。
func (p *Pipeline) downloadTaskMaterials(ctx context.Context, task *client.TaskDetail) []prompt.TaskMaterialInfo {
	if task == nil || len(task.Materials) == 0 {
		return nil
	}
	archiveDir, err := materialArchiveDir(task.RequirementID, task.RequirementNodeID)
	if err != nil {
		logger.Warn(ctx, "[pipeline] 无法确定物料归档目录，跳过下载 | task_id=%s error=%v", task.ID, err)
		return nil
	}
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		logger.Warn(ctx, "[pipeline] 创建物料归档目录失败，跳过下载 | dir=%s error=%v", archiveDir, err)
		return nil
	}
	out := make([]prompt.TaskMaterialInfo, 0, len(task.Materials))
	for _, mat := range task.Materials {
		ownerTaskID := mat.TaskID
		if strings.TrimSpace(ownerTaskID) == "" {
			ownerTaskID = task.ID
		}
		info := prompt.TaskMaterialInfo{
			ArtifactID: mat.ArtifactID,
			TaskID:     task.ID,
			Name:       mat.Name,
			FileName:   mat.FileName,
		}
		fileName := strings.TrimSpace(mat.FileName)
		if fileName == "" {
			fileName = mat.ArtifactID
		}
		localPath := filepath.Join(archiveDir, fileName)
		info.LocalPath = localPath
		body, _, dlErr := p.backendClient.GetArtifactContent(ctx, mat.ArtifactID)
		if dlErr != nil {
			body, _, dlErr = p.backendClient.GetTaskArtifactContent(ctx, task.ID, mat.ArtifactID)
		}
		if dlErr != nil && strings.TrimSpace(ownerTaskID) != "" && ownerTaskID != task.ID {
			body, _, dlErr = p.backendClient.GetTaskArtifactContent(ctx, ownerTaskID, mat.ArtifactID)
		}
		if dlErr != nil {
			logger.Warn(ctx, "[pipeline] 物料下载失败（继续执行） | artifact_id=%s owner_task_id=%s error=%v",
				mat.ArtifactID, ownerTaskID, dlErr)
			info.DownloadFailed = true
		} else {
			if writeErr := os.WriteFile(localPath, body, 0o644); writeErr != nil {
				logger.Warn(ctx, "[pipeline] 物料写入失败（继续执行） | path=%s error=%v", localPath, writeErr)
				info.DownloadFailed = true
			} else {
				logger.Info(ctx, "[pipeline] 物料归档成功 | artifact_id=%s path=%s", mat.ArtifactID, localPath)
			}
		}
		out = append(out, info)
	}
	return out
}
