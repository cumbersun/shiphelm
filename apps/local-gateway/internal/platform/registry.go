package platform

import (
	"fmt"
	"strings"
)

// Registry 平台注册表
var Registry = NewPlatformRegistry()

// PlatformRegistry 平台注册表
type PlatformRegistry struct {
	platforms map[string]*Platform
}

// NewPlatformRegistry 创建平台注册表
func NewPlatformRegistry() *PlatformRegistry {
	return &PlatformRegistry{
		platforms: make(map[string]*Platform),
	}
}

// Register 注册一个平台
func (r *PlatformRegistry) Register(name string, platform *Platform) {
	r.platforms[name] = platform
}

// Get 按平台名称获取平台实例
// 支持 "cursor" / "claude" / "claude-gui" / "codex" / "codex-gui"
func (r *PlatformRegistry) Get(platformName string) (*Platform, error) {
	// 映射 platform 到 platform key
	key := normalizePlatformKey(platformName)
	p, ok := r.platforms[key]
	if !ok {
		return nil, fmt.Errorf("不支持的平台: %s", platformName)
	}
	return p, nil
}

// GetMode 从平台名称中提取模式
// "cursor" → gui, "claude" → cli, "claude-gui" → gui
func (r *PlatformRegistry) GetMode(platformName string) (Mode, error) {
	p, err := r.Get(platformName)
	if err != nil {
		return "", err
	}
	return resolveMode(p, platformName), nil
}

// normalizePlatformKey 将前端传入的 platform 映射到注册表 key
// "cursor" / "cursor-gui" → "cursor"
// "claude" / "claude-cli" / "claude-gui" → "claude"
// "codex" / "codex-cli" / "codex-gui" → "codex"
func normalizePlatformKey(platformName string) string {
	switch {
	case strings.HasPrefix(platformName, "cursor"):
		return "cursor"
	case strings.HasPrefix(platformName, "claude"):
		return "claude"
	case strings.HasPrefix(platformName, "codex"):
		return "codex"
	default:
		return platformName
	}
}

// resolveMode 根据平台名称和 Platform 定义解析模式
// "cursor-gui" / "cursor" → gui
// "claude-cli" → cli, "claude-gui" → gui
// "codex-cli" → cli, "codex-gui" → gui
func resolveMode(p *Platform, platformName string) Mode {
	if strings.HasSuffix(platformName, "-gui") {
		return ModeGUI
	}
	if strings.HasSuffix(platformName, "-cli") {
		return ModeCLI
	}
	return p.DefaultMode()
}

// DefaultModeForPlatform 获取平台的默认模式
func (r *PlatformRegistry) DefaultModeForPlatform(platformName string) Mode {
	key := normalizePlatformKey(platformName)
	p, ok := r.platforms[key]
	if !ok {
		return ModeCLI
	}
	return p.DefaultMode()
}
