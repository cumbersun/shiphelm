package platform

import (
	"context"
	"gateai_aicp/apps/local-gateway/internal/adapter"
)

// ComponentManager 通用组件管理器接口
// 每个 Platform 通过 Managers map 注册 skill/mcp/agent 等组件的管理器
type ComponentManager interface {
	// Install 安装组件
	Install(ctx context.Context, info *ComponentInfo) error
	// Uninstall 卸载组件
	Uninstall(ctx context.Context, info *ComponentInfo) error
	// IsInstalled 检查组件是否已安装
	IsInstalled(ctx context.Context, info *ComponentInfo) bool
	// HealthCheck 健康检查
	HealthCheck(ctx context.Context) bool
	// ListInstalled 列出所有已安装的组件
	ListInstalled(ctx context.Context) []*ComponentInfo
}

// ComponentInfo 组件信息
type ComponentInfo struct {
	Type    string         `json:"type"`    // skill / mcp / agent
	Key     string         `json:"key"`     // 唯一标识 (skillKey / mcpName / agentID)
	Name    string         `json:"name"`    // 显示名称
	Version string         `json:"version"` // 版本号
	Config  map[string]any `json:"config"`  // 安装参数
	// Skill specific fields
	Checksum    string `json:"checksum"`
	DownloadURL string `json:"download_url"`
}

// Mode 平台运行模式
type Mode string

const (
	ModeCLI Mode = "cli"
	ModeGUI Mode = "gui"
)

// Platform 平台定义
type Platform struct {
	Name      string                      // "cursor" / "claude" / "codex"
	BaseDir   string                      // 平台基础目录
	Modes     []Mode                      // 支持的模式: [gui] / [cli, gui]
	Managers  map[string]ComponentManager // "skill" / "mcp" / "agent"
	Launchers map[Mode]adapter.Adapter    // "cli" / "gui" → Adapter
}

// GetManager 获取指定类型的组件管理器
func (p *Platform) GetManager(componentType string) ComponentManager {
	return p.Managers[componentType]
}

// GetLauncher 获取指定模式的启动器
func (p *Platform) GetLauncher(mode Mode) adapter.Adapter {
	return p.Launchers[mode]
}

// DefaultMode 返回默认模式（CLI 优先，无 CLI 则用 GUI）
func (p *Platform) DefaultMode() Mode {
	for _, m := range p.Modes {
		if m == ModeCLI {
			return ModeCLI
		}
	}
	return ModeGUI
}
