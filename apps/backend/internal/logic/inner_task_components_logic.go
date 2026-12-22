package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type InnerTaskComponentsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

type agentQueryResult struct {
	info          *types.AgentInfo
	bindings      []agentSkillBinding
	sortOrders    []sortOrderBinding
	executionMode string
}

func NewInnerTaskComponentsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InnerTaskComponentsLogic {
	return &InnerTaskComponentsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// GetTaskComponents returns all skills, MCP servers and plugins needed for a task.
// userID 用于 Nexus JWT 签发（解析需要动态换证的 MCP 配置）。
func (l *InnerTaskComponentsLogic) GetTaskComponents(taskID, platform, gatewayVersion, userID string) (*types.TaskComponentsData, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if l.svcCtx.RequirementTasksModel == nil {
		return nil, fmt.Errorf("task repository not configured")
	}

	// 1. Get the task
	task, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, taskID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("task not found")
		}
		return nil, err
	}
	if metrics.GatewayComponentsPull(l.ctx) {
		metrics.ObserveGatewayFirstPull(task.Status, task.CreatedAt, time.Now())
	}

	// 2. Parse extra to get skillIds and agentIds
	var extra lifecycleTaskExtra
	_, err = parseExtraBucket(task.Extra, &extra)
	if err != nil {
		return nil, fmt.Errorf("parse task extra: %w", err)
	}

	// 3. Collect all skill IDs (from task extra + node extra + direct skill_id)
	skillIDSet := make(map[string]struct{})
	for _, id := range extra.SkillIDs {
		if id = strings.TrimSpace(id); id != "" {
			skillIDSet[id] = struct{}{}
		}
	}

	// 4. Collect all agent IDs (including platformAgentId from agents.extra)
	allAgentIDs, err := l.collectAllAgentIDs(extra.AgentIDs)
	if err != nil {
		return nil, fmt.Errorf("collect agent IDs: %w", err)
	}

	// 5. Concurrently query: agent info/bindings, MCP configs, plugin configs, prompt template
	var (
		agentResult    agentQueryResult
		mcpComponents  []types.MCPComponent
		pluginServers  []types.PluginComponent
		promptTemplate string
	)

	// WaitGroup 用于并发等待
	var wg sync.WaitGroup
	var agentErr, mcpErr, pluginErr error

	// === 并发任务 1: 查询 agent info + bindings ===
	if len(allAgentIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			agentResult, agentErr = l.queryAgentInfoAndBindings(allAgentIDs)
		}()
	}

	// === 并发任务 2: 查询 MCP 配置 ===
	wg.Add(1)
	go func() {
		defer wg.Done()
		// 先用 extra.SkillIDs，后续会用合并后的 skillIDs
		skillIDsForMCP := make([]string, 0, len(extra.SkillIDs))
		skillIDsForMCP = append(skillIDsForMCP, extra.SkillIDs...)
		mcpComponents, mcpErr = l.buildMCPComponents(skillIDsForMCP, userID, platform)
	}()

	// === 并发任务 3: 查询 Plugin 配置 ===
	wg.Add(1)
	go func() {
		defer wg.Done()
		pluginServers, pluginErr = l.buildPluginComponents()
		if pluginErr != nil {
			l.Errorf("build Plugin components failed: %v", pluginErr)
			pluginServers = []types.PluginComponent{}
		}
	}()

	// === 并发任务 4: 查询 prompt template ===
	wg.Add(1)
	go func() {
		defer wg.Done()
		promptTemplate = l.resolvePromptTemplate(platform, gatewayVersion)
	}()

	wg.Wait()

	if mcpErr != nil {
		return nil, fmt.Errorf("build MCP components: %w", mcpErr)
	}
	if agentErr != nil {
		return nil, fmt.Errorf("query agent info and bindings: %w", agentErr)
	}

	// 合并 agent 带来的 skill IDs
	for _, b := range agentResult.bindings {
		if id := strings.TrimSpace(b.SkillID); id != "" {
			skillIDSet[id] = struct{}{}
		}
	}

	// 6. Query skills by IDs (optimized: use IN instead of full table scan)
	skillIDs := make([]string, 0, len(skillIDSet))
	for id := range skillIDSet {
		skillIDs = append(skillIDs, id)
	}

	skillRows, err := l.querySkillsByIDs(skillIDs)
	if err != nil {
		return nil, err
	}

	// 7. Build skill components with download URLs
	skillComponents := make([]types.SkillComponent, 0, len(skillRows))
	for _, s := range skillRows {
		downloadURL := l.svcCtx.GetSkillDownloadURL(l.ctx, s.Id)
		checksum := ""
		if s.ContentChecksum.Valid {
			checksum = s.ContentChecksum.String
		}
		skillComponents = append(skillComponents, types.SkillComponent{
			ID:          s.Id,
			SkillKey:    s.SkillKey,
			Name:        s.Name,
			Checksum:    checksum,
			DownloadURL: downloadURL,
		})
	}

	// 8. Sort by sort_order
	sortOrderMap := make(map[string]int)
	for _, b := range agentResult.sortOrders {
		if existing, ok := sortOrderMap[b.SkillID]; ok {
			if b.SortOrder < existing {
				sortOrderMap[b.SkillID] = b.SortOrder
			}
		} else {
			sortOrderMap[b.SkillID] = b.SortOrder
		}
	}

	sort.Slice(skillComponents, func(i, j int) bool {
		orderI, okI := sortOrderMap[skillComponents[i].ID]
		orderJ, okJ := sortOrderMap[skillComponents[j].ID]
		if okI && okJ {
			return orderI < orderJ
		}
		if okI {
			return true
		}
		if okJ {
			return false
		}
		return skillComponents[i].SkillKey < skillComponents[j].SkillKey
	})

	// 9. 用合并后的 skillIDs 重新查询 MCP（包含 agent bindings 带来的 skill IDs）
	if len(agentResult.bindings) > 0 {
		mcpComponents, mcpErr = l.buildMCPComponents(skillIDs, userID, platform)
		if mcpErr != nil {
			return nil, fmt.Errorf("build MCP components: %w", mcpErr)
		}
	}

	return &types.TaskComponentsData{
		ExecutionMode:    agentResult.executionMode,
		Agent:            agentResult.info,
		Skills:           skillComponents,
		MCPServers:       mcpComponents,
		MCPConfigTargets: l.resolveMCPConfigTargets(),
		PluginServers:    pluginServers,
		PromptTemplate:   promptTemplate,
		DeprecatedPaths:  l.svcCtx.Conf().InstallTargets.DeprecatedPaths,
	}, nil
}

type agentSkillBinding struct {
	SkillID   string
	SkillKey  string
	SortOrder int
}

type sortOrderBinding struct {
	SkillID   string
	SortOrder int
}

// queryAgentInfoAndBindings 并发查询 agent 信息和 skill bindings
func (l *InnerTaskComponentsLogic) queryAgentInfoAndBindings(allAgentIDs []string) (agentQueryResult, error) {
	var result agentQueryResult
	result.executionMode = "skill"

	// 并发查询 agent info 和 bindings
	var wg sync.WaitGroup
	var infoErr, bindingsErr error

	// 查询第一个 agent info
	agentID := strings.TrimSpace(allAgentIDs[0])
	if agentID != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var agentRow struct {
				ID          string `gorm:"column:id"`
				Name        string `gorm:"column:name"`
				Instruction string `gorm:"column:instruction"`
			}
			infoErr = l.svcCtx.DefaultDB.WithContext(l.ctx).
				Table("agents").
				Select("id, name, instruction").
				Where("deleted_at is null and id = ?", agentID).
				First(&agentRow).Error
			if infoErr == nil {
				result.info = &types.AgentInfo{
					ID:          agentRow.ID,
					Name:        agentRow.Name,
					Instruction: agentRow.Instruction,
				}
				result.executionMode = "agent"
			}
		}()
	}

	// 批量查询 agent_skill_bindings（含 skill_id + sort_order，一次查询替代原来两次）
	wg.Add(1)
	go func() {
		defer wg.Done()
		var bindings []struct {
			SkillID   string `gorm:"column:skill_id"`
			SkillKey  string `gorm:"column:skill_key"`
			SortOrder int    `gorm:"column:sort_order"`
		}
		bindingsErr = l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("agent_skill_bindings").
			Select("skill_id, skill_key, sort_order").
			Where("deleted_at is null and agent_id IN ? and disabled = false", allAgentIDs).
			Order("sort_order ASC").
			Find(&bindings).Error
		if bindingsErr == nil {
			result.bindings = make([]agentSkillBinding, len(bindings))
			result.sortOrders = make([]sortOrderBinding, len(bindings))
			for i, b := range bindings {
				result.bindings[i] = agentSkillBinding{
					SkillID:   b.SkillID,
					SkillKey:  b.SkillKey,
					SortOrder: b.SortOrder,
				}
				result.sortOrders[i] = sortOrderBinding{
					SkillID:   b.SkillID,
					SortOrder: b.SortOrder,
				}
			}
		}
	}()

	wg.Wait()

	if infoErr != nil {
		return agentQueryResult{}, fmt.Errorf("load selected agent: %w", infoErr)
	}
	if bindingsErr != nil {
		return agentQueryResult{}, fmt.Errorf("load agent skills: %w", bindingsErr)
	}
	return result, nil
}

// querySkillsByIDs 用 IN 查询替代全表扫描+内存过滤
func (l *InnerTaskComponentsLogic) querySkillsByIDs(skillIDs []string) ([]*model.Skills, error) {
	if len(skillIDs) == 0 {
		return nil, nil
	}

	var skills []*model.Skills
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills").
		Where("id IN ? AND deleted_at IS NULL", skillIDs).
		Find(&skills).Error
	if err != nil {
		return nil, err
	}

	// 过滤掉空的 skill_key
	filtered := make([]*model.Skills, 0, len(skills))
	for _, s := range skills {
		if strings.TrimSpace(s.SkillKey) != "" {
			filtered = append(filtered, s)
		}
	}
	return filtered, nil
}

type promptTemplateCandidate struct {
	TemplateContent string `gorm:"column:template_content"`
	Version         string `gorm:"column:version"`
}

func (l *InnerTaskComponentsLogic) resolvePromptTemplate(platform, gatewayVersion string) string {
	if l.svcCtx.DefaultDB == nil {
		return ""
	}

	var templates []promptTemplateCandidate
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`select template_content, version::text as version
			from prompt_templates
			where platform = ? and is_active = 1
			order by updated_at desc`, strings.TrimSpace(platform)).
		Scan(&templates).Error
	if err != nil {
		l.Infof("resolve prompt template failed: %v, returning empty", err)
		return ""
	}
	template, ok := selectPromptTemplate(templates, gatewayVersion)
	if !ok {
		l.Infof("resolve prompt template found no active templates for platform=%q", platform)
		return ""
	}
	return template.TemplateContent
}

func selectPromptTemplate(templates []promptTemplateCandidate, gatewayVersion string) (promptTemplateCandidate, bool) {
	valid := make([]promptTemplateCandidate, 0, len(templates))
	for _, template := range templates {
		if _, ok := parsePromptTemplateVersion(template.Version); ok {
			valid = append(valid, template)
		}
	}
	if len(valid) == 0 {
		if len(templates) == 0 {
			return promptTemplateCandidate{}, false
		}
		return templates[0], true
	}

	current, hasCurrent := parsePromptTemplateVersion(gatewayVersion)
	if !hasCurrent {
		return promptTemplateCandidate{}, false
	}

	var lower *promptTemplateCandidate
	var lowerVersion parsedPromptVersion
	for _, template := range valid {
		candidateVersion, _ := parsePromptTemplateVersion(template.Version)
		if comparePromptVersions(candidateVersion, current) > 0 {
			continue
		}
		if lower == nil || comparePromptVersions(candidateVersion, lowerVersion) > 0 {
			copyTemplate := template
			lower = &copyTemplate
			lowerVersion = candidateVersion
		}
	}
	if lower != nil {
		return *lower, true
	}

	best := valid[0]
	bestVersion, _ := parsePromptTemplateVersion(best.Version)
	for _, template := range valid[1:] {
		candidateVersion, _ := parsePromptTemplateVersion(template.Version)
		if comparePromptVersions(candidateVersion, bestVersion) < 0 {
			best = template
			bestVersion = candidateVersion
		}
	}
	return best, true
}

func (l *InnerTaskComponentsLogic) buildMCPComponents(skillIDs []string, userID, platform string) ([]types.MCPComponent, error) {
	// 1. 从新表 component_configs 查询 MCP（优先）
	newMCPs, resolverMap := l.queryNewMCPComponents()

	// 2. 从旧表 mcp_server_configs 查询（兼容过渡）
	oldMCPs, err := l.queryOldMCPComponents(skillIDs)
	if err != nil {
		l.Errorf("query old MCP configs: %v", err)
		oldMCPs = []types.MCPComponent{}
	}

	// 3. 合并：新表优先，旧表补充（按 name 去重）
	merged := make(map[string]types.MCPComponent)
	for _, mcp := range newMCPs {
		merged[mcp.Name] = mcp
	}
	for _, mcp := range oldMCPs {
		if _, exists := merged[mcp.Name]; !exists {
			merged[mcp.Name] = mcp
		}
	}

	// 4. 对需要动态解析的 MCP（如 Nexus），用 JWT 换取真实配置
	l.Infof("buildMCP: resolverMap=%v, userID=%s", resolverMap, userID)
	result := make([]types.MCPComponent, 0, len(merged))
	for name, mcp := range merged {
		if resolverMap[name] {
			if strings.TrimSpace(userID) == "" {
				return nil, fmt.Errorf("MCP %s 配置获取失败：缺少用户身份", name)
			}
			l.Infof("resolving MCP config for %s with userID=%s", name, userID)
			if resolved := l.resolveNexusMCPConfig(userID, platform); len(resolved) > 0 {
				mcp.Config = resolved
				if command, ok := resolved["command"].(string); ok {
					mcp.Command = command
					args := resolved["args"].([]any)
					mcp.Args = make([]string, len(args))
					for i, arg := range args {
						mcp.Args[i] = fmt.Sprintf("%v", arg)
					}
				} else {
					mcp.Command = ""
					mcp.Args = nil
				}
				if env, ok := resolved["env"].(map[string]any); ok {
					mcp.Env = make(map[string]string, len(env))
					for key, value := range env {
						mcp.Env[key] = fmt.Sprintf("%v", value)
					}
				} else {
					mcp.Env = nil
				}
			} else {
				return nil, fmt.Errorf("MCP %s 配置获取失败，请稍后重试", name)
			}
		}
		result = append(result, mcp)
	}

	// 按 name 排序保证顺序稳定
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})
	return result, nil
}

// mcpComponentRow 用于解析新表 component_configs 的 MCP 记录
type mcpComponentRow struct {
	Name          string `gorm:"column:name"`
	Config        string `gorm:"column:config"`
	NeedsResolver bool   `gorm:"column:needs_resolver"`
	SortOrder     int    `gorm:"column:sort_order"`
}

// queryNewMCPComponents 从 component_configs 表查询 MCP 配置
func (l *InnerTaskComponentsLogic) queryNewMCPComponents() ([]types.MCPComponent, map[string]bool) {
	if l.svcCtx.DefaultDB == nil {
		return []types.MCPComponent{}, nil
	}

	var rows []mcpComponentRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`select name, config::text as config, needs_resolver, sort_order from component_configs where type = 'mcp' and enabled = true order by sort_order asc`).
		Scan(&rows).Error
	if err != nil {
		l.Infof("query component_configs for MCP failed (table may not exist): %v", err)
		return []types.MCPComponent{}, nil
	}

	resolverMap := make(map[string]bool)
	result := make([]types.MCPComponent, 0, len(rows))
	for _, row := range rows {
		var cfg map[string]any
		if row.Config != "" && row.Config != "{}" {
			_ = json.Unmarshal([]byte(row.Config), &cfg)
		}
		if cfg == nil {
			cfg = map[string]any{}
		}

		resolverMap[row.Name] = row.NeedsResolver

		component := types.MCPComponent{
			Name:   row.Name,
			Config: cfg,
		}
		// 从 config 中提取 command/args/env（向后兼容字段）
		if cmd, ok := cfg["command"].(string); ok {
			component.Command = cmd
		}
		if args, ok := cfg["args"].([]any); ok {
			component.Args = make([]string, len(args))
			for i, a := range args {
				component.Args[i] = fmt.Sprintf("%v", a)
			}
		}
		if env, ok := cfg["env"].(map[string]any); ok {
			component.Env = make(map[string]string)
			for k, v := range env {
				component.Env[k] = fmt.Sprintf("%v", v)
			}
		}

		result = append(result, component)
	}
	return result, resolverMap
}

// queryOldMCPComponents 从旧表 mcp_server_configs 查询（兼容过渡）
func (l *InnerTaskComponentsLogic) queryOldMCPComponents(skillIDs []string) ([]types.MCPComponent, error) {
	if l.svcCtx.MCPServerConfigsModel == nil {
		return []types.MCPComponent{}, nil
	}

	configs, err := l.svcCtx.MCPServerConfigsModel.FindByScopeAndSkillIDs(l.ctx, "GLOBAL", skillIDs)
	if err != nil {
		return nil, err
	}

	result := make([]types.MCPComponent, 0, len(configs))
	for _, cfg := range configs {
		args := cfg.ToMCPArgs()
		env := cfg.ToMCPEnv()
		component := types.MCPComponent{
			Name:    cfg.Name,
			Command: cfg.Command,
			Args:    args,
			Env:     env,
			Config: map[string]any{
				"command": cfg.Command,
				"args":    args,
				"env":     env,
			},
		}
		result = append(result, component)
	}
	return result, nil
}

// buildPluginComponents 从 component_configs 表查询启用的 Plugin 组件，
// 并从 Nacos 注入 InstallTargets.Plugin 到每个 Plugin 的 config.targets。
func (l *InnerTaskComponentsLogic) buildPluginComponents() ([]types.PluginComponent, error) {
	if l.svcCtx.DefaultDB == nil {
		return []types.PluginComponent{}, nil
	}

	pluginServers, err := l.queryComponentConfigsByType("plugin")
	if err != nil {
		l.Infof("query component_configs for plugins failed (table may not exist): %v", err)
		return []types.PluginComponent{}, nil
	}

	// 从 Nacos 注入 Plugin 安装目标
	if targets := l.resolvePluginTargets(); len(targets) > 0 {
		for i := range pluginServers {
			pluginServers[i].Config["targets"] = targets
		}
	}

	return pluginServers, nil
}

// componentConfigRow 表示 component_configs 表的一行
type componentConfigRow struct {
	Name          string `gorm:"column:name"`
	Config        string `gorm:"column:config"`
	NeedsResolver bool   `gorm:"column:needs_resolver"`
}

// queryComponentConfigsByType 从 component_configs 表查询指定类型的启用组件。
func (l *InnerTaskComponentsLogic) queryComponentConfigsByType(compType string) ([]types.PluginComponent, error) {
	var rows []componentConfigRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`select name, config::text as config, needs_resolver from component_configs where type = ? and enabled = true order by sort_order asc`, compType).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]types.PluginComponent, 0, len(rows))
	for _, row := range rows {
		var config map[string]any
		if row.Config != "" && row.Config != "{}" {
			_ = json.Unmarshal([]byte(row.Config), &config)
		}
		if config == nil {
			config = map[string]any{}
		}

		// 对需要动态解析的组件（如 Nexus Plugin），运行时补充配置
		if row.NeedsResolver {
			// Plugin 目前不需要动态解析，保留原始配置
		}

		result = append(result, types.PluginComponent{
			Name:   row.Name,
			Config: config,
		})
	}
	return result, nil
}

// queryComponentResolvers 查询需要动态解析的组件名称映射。
func (l *InnerTaskComponentsLogic) queryComponentResolvers(compType string) map[string]bool {
	if l.svcCtx.DefaultDB == nil {
		return nil
	}
	var rows []componentConfigRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`select name, needs_resolver from component_configs where type = ? and enabled = true and needs_resolver = true`, compType).
		Scan(&rows).Error
	if err != nil {
		return nil
	}
	result := make(map[string]bool)
	for _, row := range rows {
		result[row.Name] = row.NeedsResolver
	}
	return result
}

// resolveNexusMCPConfig 通过 JWT 换取 Nexus MCP 真实配置，并按目标平台选择传输方式。
func (l *InnerTaskComponentsLogic) resolveNexusMCPConfig(userID, platform string) map[string]any {
	if l.svcCtx.NexusClient == nil || l.svcCtx.Conf().Nexus.BaseURL == "" {
		return nil
	}

	// 1. 为 userID 签发 JWT
	tokenResp, err := NewNexusKnowledgeAPILogic(l.ctx, l.svcCtx).GenerateCLILoginToken(userID)
	if err != nil {
		l.Infof("resolveNexusMCP: generate CLI login token failed: %v", err)
		return nil
	}

	// 2. 用 JWT 向 Nexus 换取 MCP 配置
	baseURL := strings.TrimSuffix(l.svcCtx.Conf().Nexus.BaseURL, "/")
	url := baseURL + "/api/developer/api-credentials/mcp-config/signed-token"
	payload, _ := json.Marshal(map[string]any{"token": tokenResp.LoginToken})

	req, err := http.NewRequestWithContext(l.ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		l.Infof("resolveNexusMCP: create request failed: %v", err)
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	if l.svcCtx.Conf().Nexus.APIKey != "" {
		req.Header.Set("X-API-Key", l.svcCtx.Conf().Nexus.APIKey)
	}
	if l.svcCtx.Conf().Nexus.APIToken != "" {
		req.Header.Set("Authorization", "Bearer "+l.svcCtx.Conf().Nexus.APIToken)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		l.Infof("resolveNexusMCP: HTTP request failed: %v", err)
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		l.Infof("resolveNexusMCP: upstream status=%d", resp.StatusCode)
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil {
		l.Infof("resolveNexusMCP: read response failed: %v", err)
		return nil
	}

	// Nexus 返回格式: { "mcpServers": { "nexus": { "url": "...", ... } } }
	// 没有 success 字段，直接解析
	var mcpResp struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(body, &mcpResp); err != nil {
		l.Infof("resolveNexusMCP: invalid configuration response")
		return nil
	}

	if mcpResp.MCPServers == nil {
		var wrapped struct {
			Data struct {
				MCPServers map[string]any `json:"mcpServers"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &wrapped) == nil {
			mcpResp.MCPServers = wrapped.Data.MCPServers
		}
	}
	if nexusCfg, ok := mcpResp.MCPServers["nexus"].(map[string]any); ok {
		return nexusConfigForPlatform(nexusCfg, platform)
	}
	l.Infof("resolveNexusMCP: no 'nexus' entry found in mcpServers, keys=%v", getMapKeys(mcpResp.MCPServers))
	return nil
}

func nexusConfigForPlatform(nexusCfg map[string]any, platform string) map[string]any {
	endpoint, _ := nexusCfg["url"].(string)
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil
	}
	headers, _ := nexusCfg["headers"].(map[string]any)
	if headers == nil {
		headers = map[string]any{}
	}
	if auth, ok := nexusCfg["auth"].(map[string]any); ok && headers["Authorization"] == nil && headers["authorization"] == nil {
		token, _ := auth["token"].(string)
		if token == "" {
			token, _ = auth["bearer"].(string)
		}
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	}
	nexusCfg["headers"] = headers
	if strings.EqualFold(strings.TrimSpace(platform), "claude-gui") {
		return nexusHTTPToMCPRemoteConfig(nexusCfg)
	}
	return map[string]any{
		"url":       nexusCfg["url"],
		"transport": "streamable-http",
		"headers":   nexusCfg["headers"],
	}
}

// nexusHTTPToMCPRemoteConfig converts Nexus's signed streamable HTTP endpoint to stdio.
func nexusHTTPToMCPRemoteConfig(nexusCfg map[string]any) map[string]any {
	url, ok := nexusCfg["url"].(string)
	if !ok || url == "" {
		return nil
	}

	args := []any{"-y", "mcp-remote", url}
	env := make(map[string]any, 2)
	if headers, ok := nexusCfg["headers"].(map[string]any); ok {
		keys := make([]string, 0, len(headers))
		for key := range headers {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := fmt.Sprintf("%v", headers[key])
			switch {
			case strings.EqualFold(key, "authorization"):
				env["NEXUS_MCP_AUTHORIZATION"] = value
				args = append(args, "--header", "Authorization:${NEXUS_MCP_AUTHORIZATION}")
			case strings.EqualFold(key, "x-api-key"):
				env["NEXUS_MCP_X_API_KEY"] = value
				args = append(args, "--header", "x-api-key:${NEXUS_MCP_X_API_KEY}")
			default:
				args = append(args, "--header", key+":"+value)
			}
		}
	}

	return map[string]any{
		"command": "npx",
		"args":    args,
		"env":     env,
	}
}

// resolveMCPConfigTargets 从 Nacos 配置读取 MCP 配置文件目标列表。
// 优先读取 InstallTargets.MCP（新路径），回退到 MCP.ConfigTargets（兼容旧路径）。
func (l *InnerTaskComponentsLogic) resolveMCPConfigTargets() []types.MCPConfigTarget {
	// 1. 优先读取新路径
	targets := l.svcCtx.Conf().InstallTargets.MCP
	// 2. 回退到旧路径
	if len(targets) == 0 {
		targets = l.svcCtx.Conf().MCP.ConfigTargets
	}
	if len(targets) == 0 {
		return nil
	}
	result := make([]types.MCPConfigTarget, 0, len(targets))
	for _, t := range targets {
		if t.Type == "" || len(t.Paths) == 0 {
			continue
		}
		result = append(result, types.MCPConfigTarget{
			Type:  t.Type,
			Paths: t.Paths,
		})
	}
	return result
}

// resolvePluginTargets 从 Nacos 配置读取 Plugin 安装目标列表。
func (l *InnerTaskComponentsLogic) resolvePluginTargets() []config.PluginTarget {
	return l.svcCtx.Conf().InstallTargets.Plugin
}

// findRequirementNode finds a node by requirement_id and card_id
func (l *InnerTaskComponentsLogic) findRequirementNode(requirementID, cardID string) (*model.RequirementNodes, error) {
	var node model.RequirementNodes
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_nodes rn").
		Select("rn.*").
		Joins("JOIN requirement_phases rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL").
		Where("rn.deleted_at IS NULL AND rp.requirement_id = ? AND rn.node_code = ?", requirementID, cardID).
		First(&node).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &node, nil
}

// resolveSkillRef resolves a skill ID or skill key to a skill row
func (l *InnerTaskComponentsLogic) resolveSkillRef(ref string) (*model.Skills, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, ref)
	if err == nil {
		return skill, nil
	}
	skill, err = l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, ref)
	if err != nil {
		return nil, err
	}
	return skill, nil
}

// parseAgentExtra parses agents.extra JSON to extract platformAgentId
// Handles all edge cases: NULL, empty JSON, missing field, invalid JSON
func parseAgentExtra(extra string) string {
	if extra == "" || extra == "null" || extra == "{}" {
		return ""
	}

	var agentExtra struct {
		PlatformAgentID string `json:"platformAgentId,omitempty"`
	}

	if err := json.Unmarshal([]byte(extra), &agentExtra); err != nil {
		logx.Errorf("parse agent extra failed: %v, extra=%s", err, extra)
		return ""
	}

	return strings.TrimSpace(agentExtra.PlatformAgentID)
}

// batchQueryAgents queries multiple agents by IDs in a single database query
// Returns a map of agent ID to agent info (including parsed platformAgentId)
// Only returns agents that are not deleted
func (l *InnerTaskComponentsLogic) batchQueryAgents(agentIDs []string) (map[string]*agentInfo, error) {
	// Deduplicate and filter empty IDs
	uniqueIDs := make(map[string]bool)
	for _, id := range agentIDs {
		if id = strings.TrimSpace(id); id != "" {
			uniqueIDs[id] = true
		}
	}

	if len(uniqueIDs) == 0 {
		return make(map[string]*agentInfo), nil
	}

	// Convert to slice
	idList := make([]string, 0, len(uniqueIDs))
	for id := range uniqueIDs {
		idList = append(idList, id)
	}

	// Batch query all agents (including extra field)
	var agents []struct {
		ID    string `gorm:"column:id"`
		Extra string `gorm:"column:extra"`
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("agents").
		Select("id, extra").
		Where("id IN ? AND deleted_at IS NULL", idList).
		Find(&agents).Error
	if err != nil {
		return nil, err
	}

	// Build map and parse extra
	result := make(map[string]*agentInfo)
	for _, agent := range agents {
		platformAgentID := parseAgentExtra(agent.Extra)
		result[agent.ID] = &agentInfo{
			ID:              agent.ID,
			PlatformAgentID: platformAgentID,
		}
	}

	return result, nil
}

// collectAllAgentIDs collects all agent IDs including platformAgentId from agents.extra
// Uses BFS to handle multi-level inheritance (if platformAgentId also has platformAgentId)
// Prevents circular references
func (l *InnerTaskComponentsLogic) collectAllAgentIDs(agentIDs []string) ([]string, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}

	// Deduplicate initial agent IDs
	uniqueAgentIDs := make(map[string]bool)
	for _, id := range agentIDs {
		if id = strings.TrimSpace(id); id != "" {
			uniqueAgentIDs[id] = true
		}
	}

	// Batch query all agents to get platformAgentId
	agentsMap, err := l.batchQueryAgents(agentIDs)
	if err != nil {
		return nil, fmt.Errorf("batch query agents failed: %w", err)
	}

	result := make([]string, 0, len(uniqueAgentIDs))
	visited := make(map[string]bool)

	// Process each initial agent ID
	for _, agentID := range agentIDs {
		agentID = strings.TrimSpace(agentID)
		if agentID == "" || visited[agentID] {
			continue
		}

		// Use queue for BFS traversal to avoid recursion
		queue := []string{agentID}

		for len(queue) > 0 {
			currentID := queue[0]
			queue = queue[1:]

			if visited[currentID] {
				continue
			}
			visited[currentID] = true
			result = append(result, currentID)

			// Get platformAgentId from memory map (no database query)
			if agent, ok := agentsMap[currentID]; ok && agent.PlatformAgentID != "" {
				// Check if platformAgentId is already visited to prevent circular reference
				if !visited[agent.PlatformAgentID] {
					queue = append(queue, agent.PlatformAgentID)
				}
			}
		}
	}

	return result, nil
}

// agentInfo holds parsed agent information
type agentInfo struct {
	ID              string
	PlatformAgentID string
}

func getMapKeys(m map[string]any) []string {
	if m == nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
