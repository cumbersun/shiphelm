package platform

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// writeFileSync writes data to path and calls fsync before closing,
// ensuring file contents are flushed to disk.
func writeFileSync(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// PluginInstaller handles plugin installation across multiple platforms.
type PluginInstaller struct {
	httpClient            *http.Client
	targetPlatform        string
	codexMarketplaceRoot  string // resolved marketplace root for codex targets
	codexMarketplaceName  string // per-plugin marketplace section name (e.g. "nexus", "my-plugin")
	claudeMarketplaceName string // claude-specific marketplace name (e.g. "aimarkt-marketplace")
}

// NewPluginInstaller creates a plugin installer for one agent platform.
func NewPluginInstaller(httpClient *http.Client, targetPlatform string, marketplaceName string, claudeMarketplace string) *PluginInstaller {
	return &PluginInstaller{httpClient: httpClient, targetPlatform: targetPlatform, codexMarketplaceName: marketplaceName, claudeMarketplaceName: claudeMarketplace}
}

// PluginTarget represents a platform-specific plugin installation target.
type PluginTarget struct {
	Type        string   `json:"type"`
	InstallPath string   `json:"install_path"`
	Paths       []string `json:"paths"`
}

// InstallResult describes what the installer actually did.
type InstallResult struct {
	Action         string   `json:"action"`          // "skipped" / "installed" / "updated"
	Reason         string   `json:"reason"`          // 为什么跳过/为什么安装
	LocalChecksum  string   `json:"local_checksum"`  // 本地已安装的 checksum
	RemoteChecksum string   `json:"remote_checksum"` // 远程下发的 checksum
	InstallPath    string   `json:"install_path"`    // 实际安装路径
	ConfigPaths    []string `json:"config_paths"`    // 更新了哪些配置文件路径
}

// Install installs or updates a plugin from the given component config.
func (p *PluginInstaller) Install(ctx context.Context, info *ComponentInfo) error {
	result, err := p.InstallWithResult(ctx, info)
	if result != nil {
		fmt.Printf("[plugin] plugin=%s action=%s reason=%s local_sha256=%s remote_sha256=%s install_path=%s config_paths=%v\n",
			info.Key, result.Action, result.Reason, result.LocalChecksum, result.RemoteChecksum, result.InstallPath, result.ConfigPaths)
	}
	return err
}

// InstallWithResult installs a plugin and returns detailed action info.
func (p *PluginInstaller) InstallWithResult(ctx context.Context, info *ComponentInfo) (*InstallResult, error) {
	if info.Config == nil {
		return nil, fmt.Errorf("plugin %s has no config", info.Key)
	}

	// Extract config fields
	downloadURL, _ := info.Config["download_url"].(string)
	checksum, _ := info.Config["checksum"].(string)
	targetsRaw, _ := info.Config["targets"].([]interface{})

	if downloadURL == "" {
		return nil, fmt.Errorf("plugin %s has no download_url", info.Key)
	}

	// Parse targets
	var targets []PluginTarget
	for _, t := range targetsRaw {
		raw, ok := t.(map[string]interface{})
		if !ok {
			continue
		}
		target := PluginTarget{}
		// 兼容 PascalCase（后端 json tag）和 snake_case（旧格式）
		if v, ok := raw["Type"].(string); ok {
			target.Type = v
		} else if v, ok := raw["type"].(string); ok {
			target.Type = v
		}
		if v, ok := raw["InstallPath"].(string); ok {
			target.InstallPath = v
		} else if v, ok := raw["install_path"].(string); ok {
			target.InstallPath = v
		}
		if v, ok := raw["Paths"].([]interface{}); ok {
			for _, pv := range v {
				if ps, ok := pv.(string); ok {
					target.Paths = append(target.Paths, ps)
				}
			}
		} else if v, ok := raw["paths"].([]interface{}); ok {
			for _, pv := range v {
				if ps, ok := pv.(string); ok {
					target.Paths = append(target.Paths, ps)
				}
			}
		}
		targets = append(targets, target)
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("plugin %s has no targets", info.Key)
	}

	targets = p.targetsForPlatform(targets)
	if len(targets) == 0 {
		return nil, fmt.Errorf("plugin %s has no %s target", info.Key, p.targetPlatform)
	}

	// Use plugin key as marketplace name for codex targets.
	if p.codexMarketplaceName == "" {
		p.codexMarketplaceName = info.Key
	}
	// Use aimarkt-marketplace for claude targets.
	if p.claudeMarketplaceName == "" {
		p.claudeMarketplaceName = "aimarkt-marketplace"
	}

	// Resolve codex marketplace root with priority:
	//   1. ~/.agents/plugins/marketplace.json (global personal, highest)
	//   2. ~/.codex/config.toml [marketplaces.<pluginName>].source
	//   3. Nacos InstallPath (fallback)
	if p.targetPlatform == "codex" {
		for _, t := range targets {
			if t.Type == "codex-cli" || t.Type == "codex-gui" {
				if root := p.resolveCodexMarketplaceRoot(t.InstallPath); root != "" {
					p.codexMarketplaceRoot = root
				}
				break
			}
		}
	}

	// Update check: read installed sha256
	localChecksum := p.getLocalChecksum(info.Key)
	if localChecksum != "" && localChecksum == checksum {
		// Even on skip, ensure config integrity for each platform.
		switch p.targetPlatform {
		case "codex":
			if p.codexMarketplaceRoot != "" {
				_ = writeCodexMarketplaceManifest(p.codexMarketplaceRoot, p.codexMarketplaceName)
				configPath := "~/.codex/config.toml"
				if expanded, err := expandTilde(configPath); err == nil {
					_ = p.ensureCodexConfigIntegrity(expanded, info.Key, p.codexMarketplaceRoot)
				}
			}
		case "claude":
			// Re-ensure installed_plugins.json, enabledPlugins, and marketplace.json on every launch.
			home, _ := os.UserHomeDir()
			if home != "" {
				base := filepath.Join(home, ".claude", "plugins", "marketplaces", p.claudeMarketplaceName, "plugins", info.Key)
				if _, err := os.Stat(base); err == nil {
					_ = ensureClaudePluginJSONAtRoot(base)
					// Read version from .nexus-install.json (written by gateway during install).
					installedVersion := ""
					if data, err := os.ReadFile(filepath.Join(base, ".nexus-install.json")); err == nil {
						var installInfo struct{ Version string `json:"version"` }
						if json.Unmarshal(data, &installInfo) == nil {
							installedVersion = installInfo.Version
						}
					}
					_ = writeClaudeInstalledPlugins(info.Key, base, installedVersion, p.claudeMarketplaceName)
					_ = enableClaudePlugin(info.Key, p.claudeMarketplaceName)
					_ = writeClaudeMarketplaceManifest(base, info.Key, installedVersion, p.claudeMarketplaceName)
				}
			}
		}
		return &InstallResult{
			Action:         "skipped",
			Reason:         "checksum match",
			LocalChecksum:  localChecksum,
			RemoteChecksum: checksum,
		}, nil
	}

	// 1. Download tar.gz
	tarData, err := p.download(ctx, downloadURL)
	if err != nil {
		return nil, fmt.Errorf("下载 plugin %s 失败: %w", info.Key, err)
	}

	// 2. Extract to temp directory
	tmpDir, err := os.MkdirTemp("", "plugin-install-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	version, err := p.extractTarGz(tarData, tmpDir)
	if err != nil {
		return nil, fmt.Errorf("解压 plugin %s 失败: %w", info.Key, err)
	}

	// 3. Install to each matching target — use remote checksum directly
	var installPath string
	for _, target := range targets {
		resolvedPath, err := p.installToTargetWithResult(info.Key, tmpDir, target, version, checksum)
		if err != nil {
			return nil, fmt.Errorf("安装到 %s 失败: %w", target.Type, err)
		}
		installPath = resolvedPath
	}

	action := "installed"
	if localChecksum != "" {
		action = "updated"
	}

	// Collect all config paths from matched targets
	var cfgPaths []string
	for _, t := range targets {
		cfgPaths = append(cfgPaths, t.Paths...)
	}

	return &InstallResult{
		Action:         action,
		Reason:         "",
		LocalChecksum:  localChecksum,
		RemoteChecksum: checksum,
		InstallPath:    installPath,
		ConfigPaths:    cfgPaths,
	}, nil
}

// getLocalChecksum reads the installed plugin checksum.
func (p *PluginInstaller) getLocalChecksum(key string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	switch p.targetPlatform {
	case "cursor":
		path := filepath.Join(home, ".cursor", "plugins", "local", key, ".nexus-install.json")
		return readChecksumFile(path)
	case "claude":
		base := filepath.Join(home, ".claude", "plugins", "marketplaces", p.claudeMarketplaceName, "plugins", key)
		if cs := readChecksumFile(filepath.Join(base, ".nexus-install.json")); cs != "" {
			return cs
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			return ""
		}
		for _, entry := range entries {
			if entry.IsDir() {
				if cs := readChecksumFile(filepath.Join(base, entry.Name(), ".nexus-install.json")); cs != "" {
					return cs
				}
			}
		}
		return ""
	case "codex":
		if p.codexMarketplaceRoot != "" {
			base := filepath.Join(p.codexMarketplaceRoot, "plugins", key)
			if cs := readChecksumFile(filepath.Join(base, ".nexus-install.json")); cs != "" {
				return cs
			}
			entries, err := os.ReadDir(base)
			if err == nil {
				for _, entry := range entries {
					if entry.IsDir() {
						if cs := readChecksumFile(filepath.Join(base, entry.Name(), ".nexus-install.json")); cs != "" {
							return cs
						}
					}
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func readChecksumFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var info struct {
		Sha256 string `json:"sha256"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return ""
	}
	return info.Sha256
}

// isInstalled checks if a plugin is already installed with the given checksum.

// isInstalled checks if a plugin is already installed with the given checksum.
func (p *PluginInstaller) isInstalled(key, expectedChecksum string) bool {
	// A placeholder is not a content checksum and must never suppress an install.
	if expectedChecksum == "" || strings.Contains(expectedChecksum, "待填入") {
		return false
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}

	switch p.targetPlatform {
	case "cursor":
		return hasInstallChecksum(filepath.Join(home, ".cursor", "plugins", "local", key), expectedChecksum)
	case "claude":
		base := filepath.Join(home, ".claude", "plugins", "marketplaces", p.claudeMarketplaceName, "plugins", key)
		if hasInstallChecksum(base, expectedChecksum) {
			return true
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			return false
		}
		for _, entry := range entries {
			if entry.IsDir() && hasInstallChecksum(filepath.Join(base, entry.Name()), expectedChecksum) {
				return true
			}
		}
		return false
	case "codex":
		if p.codexMarketplaceRoot != "" {
			base := filepath.Join(p.codexMarketplaceRoot, "plugins", key)
			if hasInstallChecksum(base, expectedChecksum) {
				return true
			}
			entries, err := os.ReadDir(base)
			if err == nil {
				for _, entry := range entries {
					if entry.IsDir() && hasInstallChecksum(filepath.Join(base, entry.Name()), expectedChecksum) {
						return true
					}
				}
			}
		}
		return false
	default:
		return false
	}
}

func hasInstallChecksum(location, expectedChecksum string) bool {
	data, err := os.ReadFile(filepath.Join(location, ".nexus-install.json"))
	if err != nil {
		return false
	}
	var info struct {
		Sha256 string `json:"sha256"`
	}
	return json.Unmarshal(data, &info) == nil && info.Sha256 == expectedChecksum
}

// trashOldVersion moves an existing plugin directory to the trash before installing a new version.
// If the directory does not exist, this is a no-op.
// Returns a log message (empty if no old version existed).
func (p *PluginInstaller) trashOldVersion(installPath string) string {
	if _, err := os.Stat(installPath); err != nil {
		return ""
	}
	mover := NewDeprecatedPathMover()
	msg, merr := mover.Move(context.Background(), installPath)
	if merr != nil {
		fmt.Printf("[plugin] WARN: failed to move old plugin directory to trash: %v\n", merr)
		return ""
	}
	return msg
}

func (p *PluginInstaller) targetsForPlatform(targets []PluginTarget) []PluginTarget {
	prefix := p.targetPlatform + "-"
	var matched []PluginTarget
	for _, target := range targets {
		if target.Type == p.targetPlatform || strings.HasPrefix(target.Type, prefix) {
			matched = append(matched, target)
		}
	}
	return matched
}

func (p *PluginInstaller) download(ctx context.Context, url string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(context.Background(), p.httpClient.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载失败: status %d", resp.StatusCode)
	}

	return io.ReadAll(resp.Body)
}

// extractTarGz extracts a tar.gz archive to the destination directory.
// Returns the version extracted from plugin.json.
func (p *PluginInstaller) extractTarGz(tarData []byte, destDir string) (string, error) {
	gzReader, err := gzip.NewReader(bytes.NewReader(tarData))
	if err != nil {
		return "", fmt.Errorf("gzip 解压失败: %w", err)
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)
	var version string
	hasPluginJSON := false

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}

		// Strip root prefix for security
		cleanName := filepath.Clean(header.Name)
		if idx := strings.Index(cleanName, string(filepath.Separator)); idx > 0 {
			cleanName = cleanName[idx+1:]
		}
		if cleanName == "" || cleanName == "." {
			continue
		}

		destPath := filepath.Join(destDir, cleanName)

		// Prevent path traversal
		if !strings.HasPrefix(filepath.Clean(destPath), filepath.Clean(destDir)) {
			return "", fmt.Errorf("非法路径: %s", header.Name)
		}

		// Skip platform-specific marker files
		baseName := filepath.Base(destPath)
		if isPluginMarkerFile(baseName) {
			continue
		}

		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(destPath, 0755); err != nil {
				return "", err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return "", err
		}

		outFile, err := os.Create(destPath)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(outFile, tarReader); err != nil {
			outFile.Close()
			return "", err
		}
		outFile.Close()

		// Extract version from plugin.json
		if baseName == "plugin.json" {
			hasPluginJSON = true
			data, err := os.ReadFile(destPath)
			if err == nil {
				var pj struct {
					Version string `json:"version"`
				}
				if json.Unmarshal(data, &pj) == nil && pj.Version != "" {
					version = pj.Version
				}
			}
		}
	}

	if !hasPluginJSON {
		return "", fmt.Errorf("压缩包中未找到 plugin.json")
	}

	if version == "" {
		version = "unknown"
	}

	return version, nil
}

// installToTargetWithResult installs the plugin and returns the resolved install path.
func (p *PluginInstaller) installToTargetWithResult(pluginName string, srcDir string, target PluginTarget, version, sha256 string) (string, error) {
	if target.Type == "codex-cli" || target.Type == "codex-gui" {
		return p.installCodexPlugin(pluginName, srcDir, version, sha256, target.InstallPath, target.Paths)
	}

	installPath, err := expandTilde(target.InstallPath)
	if err != nil {
		return "", fmt.Errorf("展开安装路径失败: %w", err)
	}
	installPath = strings.ReplaceAll(installPath, "{{version}}", version)

	// Claude: Gateway copies files directly and writes registry, no CLI dependency.
	if target.Type == "claude-cli" || target.Type == "claude-gui" {
		if msg := p.trashOldVersion(installPath); msg != "" {
			fmt.Printf("[plugin] %s\n", msg)
		}

		if err := copyDir(srcDir, installPath); err != nil {
			return "", fmt.Errorf("复制文件到 %s 失败: %w", installPath, err)
		}
		p.cleanMarkerFiles(installPath)

		installInfo := map[string]string{"sha256": sha256, "version": version}
		data, _ := json.MarshalIndent(installInfo, "", "  ")
		if err := writeFileSync(filepath.Join(installPath, ".nexus-install.json"), data, 0644); err != nil {
			return "", fmt.Errorf("写入安装标记失败: %w", err)
		}

		if err := writeClaudeInstalledPlugins(pluginName, installPath, version, p.claudeMarketplaceName); err != nil {
			fmt.Printf("[plugin] WARN: failed to update installed_plugins.json: %v\n", err)
		}
		if err := enableClaudePlugin(pluginName, p.claudeMarketplaceName); err != nil {
			fmt.Printf("[plugin] WARN: failed to update enabledPlugins: %v\n", err)
		}
		// Update marketplace.json so Claude can discover the plugin.
		if err := writeClaudeMarketplaceManifest(installPath, pluginName, version, p.claudeMarketplaceName); err != nil {
			fmt.Printf("[plugin] WARN: failed to update marketplace.json: %v\n", err)
		}

		return installPath, nil
	}

	if msg := p.trashOldVersion(installPath); msg != "" {
		fmt.Printf("[plugin] %s\n", msg)
	}

	if err := copyDir(srcDir, installPath); err != nil {
		return "", fmt.Errorf("复制文件到 %s 失败: %w", installPath, err)
	}
	p.cleanMarkerFiles(installPath)

	installInfo := map[string]string{
		"sha256":  sha256,
		"version": version,
	}
	data, _ := json.MarshalIndent(installInfo, "", "  ")
	if err := writeFileSync(filepath.Join(installPath, ".nexus-install.json"), data, 0644); err != nil {
		return "", fmt.Errorf("写入安装标记失败: %w", err)
	}

	if err := p.updatePlatformConfig(pluginName, installPath, target, version); err != nil {
		return "", fmt.Errorf("更新平台配置失败: %w", err)
	}

	return installPath, nil
}

// installToTarget installs the plugin for the target platform.
func (p *PluginInstaller) installToTarget(pluginName string, srcDir string, target PluginTarget, version, sha256 string) error {
	if target.Type == "codex-cli" || target.Type == "codex-gui" {
		_, err := p.installCodexPlugin(pluginName, srcDir, version, sha256, target.InstallPath, target.Paths)
		return err
	}

	installPath, err := expandTilde(target.InstallPath)
	if err != nil {
		return fmt.Errorf("展开安装路径失败: %w", err)
	}
	installPath = strings.ReplaceAll(installPath, "{{version}}", version)

	if err := copyDir(srcDir, installPath); err != nil {
		return fmt.Errorf("复制文件到 %s 失败: %w", installPath, err)
	}
	p.cleanMarkerFiles(installPath)

	installInfo := map[string]string{
		"sha256":  sha256,
		"version": version,
	}
	data, _ := json.MarshalIndent(installInfo, "", "  ")
	if err := writeFileSync(filepath.Join(installPath, ".nexus-install.json"), data, 0644); err != nil {
		return fmt.Errorf("写入安装标记失败: %w", err)
	}

	if err := p.updatePlatformConfig(pluginName, installPath, target, version); err != nil {
		return fmt.Errorf("更新平台配置失败: %w", err)
	}

	return nil
}

// updatePlatformConfig updates platform-specific plugin registry files.
func (p *PluginInstaller) updatePlatformConfig(pluginName string, resolvedInstallPath string, target PluginTarget, version string) error {
	platformType := target.Type

	for _, path := range target.Paths {
		expanded, err := expandTilde(path)
		if err != nil {
			return fmt.Errorf("展开路径失败: %w", err)
		}

		switch {
		case platformType == "cursor":
			// Cursor: paths=[], skip config update
			continue

		case platformType == "claude-cli" || platformType == "claude-gui":
			// Claude: registry is written directly by installToTargetWithResult
			continue

		case platformType == "codex-cli" || platformType == "codex-gui":
			// Codex: update config.toml (two sections)
			if err := p.updateCodexConfig(expanded, pluginName, resolvedInstallPath); err != nil {
				return err
			}
		}
	}

	return nil
}

// writeClaudeInstalledPlugins updates ~/.claude/plugins/installed_plugins.json
// so Claude can discover the plugin without running `claude plugins install`.
func writeClaudeInstalledPlugins(pluginName, installPath, version, marketplaceName string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	registryPath := filepath.Join(home, ".claude", "plugins", "installed_plugins.json")
	if err := os.MkdirAll(filepath.Dir(registryPath), 0755); err != nil {
		return err
	}

	var registry struct {
		Version int                    `json:"version"`
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			InstallPath string `json:"installPath"`
			Version     string `json:"version"`
			InstalledAt string `json:"installedAt"`
			LastUpdated string `json:"lastUpdated"`
		} `json:"plugins"`
	}
	if data, err := os.ReadFile(registryPath); err == nil {
		_ = json.Unmarshal(data, &registry)
	}
	if registry.Version == 0 {
		registry.Version = 2
	}
	if registry.Plugins == nil {
		registry.Plugins = make(map[string][]struct {
			Scope       string `json:"scope"`
			InstallPath string `json:"installPath"`
			Version     string `json:"version"`
			InstalledAt string `json:"installedAt"`
			LastUpdated string `json:"lastUpdated"`
		})
	}

	key := pluginName + "@" + marketplaceName
	now := time.Now().UTC().Format(time.RFC3339Nano)
	entry := struct {
		Scope       string `json:"scope"`
		InstallPath string `json:"installPath"`
		Version     string `json:"version"`
		InstalledAt string `json:"installedAt"`
		LastUpdated string `json:"lastUpdated"`
	}{
		Scope:       "user",
		InstallPath: installPath,
		Version:     version,
		InstalledAt: now,
		LastUpdated: now,
	}
	registry.Plugins[key] = []struct {
		Scope       string `json:"scope"`
		InstallPath string `json:"installPath"`
		Version     string `json:"version"`
		InstalledAt string `json:"installedAt"`
		LastUpdated string `json:"lastUpdated"`
	}{entry}

	out, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		return err
	}
	return writeFileSync(registryPath, out, 0644)
}

// ensureClaudePluginJSONAtRoot copies plugin.json from .claude-plugin/ to the plugin root
// if it doesn't already exist there. Claude Code requires plugin.json at the root for discovery.
func ensureClaudePluginJSONAtRoot(pluginDir string) error {
	rootPluginJSON := filepath.Join(pluginDir, "plugin.json")
	if _, err := os.Stat(rootPluginJSON); err == nil {
		return nil // already exists
	}
	markerPluginJSON := filepath.Join(pluginDir, ".claude-plugin", "plugin.json")
	data, err := os.ReadFile(markerPluginJSON)
	if err != nil {
		return nil // no source, skip silently
	}
	return writeFileSync(rootPluginJSON, data, 0644)
}

// writeClaudeMarketplaceManifest updates ~/.claude/plugins/marketplaces/{marketplaceName}/.claude-plugin/marketplace.json
// so Claude can discover the plugin without running `claude plugins install`.
// Claude reads marketplace.json from the .claude-plugin/ directory within the marketplace.
// Having marketplace.json in both root and .claude-plugin/ causes Claude to fail loading plugins,
// so we only write to .claude-plugin/ and clean up any root-level copy that may exist.
func writeClaudeMarketplaceManifest(pluginInstallPath, pluginName, version, marketplaceName string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	marketplaceDir := filepath.Join(home, ".claude", "plugins", "marketplaces", marketplaceName)
	manifestPath := filepath.Join(marketplaceDir, ".claude-plugin", "marketplace.json")

	// Ensure directory structure exists.
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0755); err != nil {
		return err
	}

	var manifest struct {
		Name    string `json:"name"`
		Owner   struct{ Name string } `json:"owner"`
		Plugins []struct {
			Name        string `json:"name"`
			Source      string `json:"source"`
			Description string `json:"description"`
			Version     string `json:"version"`
		} `json:"plugins"`
	}

	// Read existing manifest if present.
	if data, err := os.ReadFile(manifestPath); err == nil {
		_ = json.Unmarshal(data, &manifest)
	}

	manifest.Name = marketplaceName
	if manifest.Owner.Name == "" {
		manifest.Owner.Name = "AIMarkt Team"
	}

	// Read plugin.json for description (version comes from the install parameter).
	pluginJSONPath := filepath.Join(pluginInstallPath, "plugin.json")
	pluginDesc := ""
	if data, err := os.ReadFile(pluginJSONPath); err == nil {
		var pj struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(data, &pj) == nil {
			pluginDesc = pj.Description
		}
	}

	// Update or add plugin entry.
	pluginSource := "./plugins/" + pluginName
	found := false
	for i := range manifest.Plugins {
		if manifest.Plugins[i].Name == pluginName {
			manifest.Plugins[i].Source = pluginSource
			if pluginDesc != "" {
				manifest.Plugins[i].Description = pluginDesc
			}
			if version != "" {
				manifest.Plugins[i].Version = version
			}
			found = true
			break
		}
	}
	if !found {
		manifest.Plugins = append(manifest.Plugins, struct {
			Name        string `json:"name"`
			Source      string `json:"source"`
			Description string `json:"description"`
			Version     string `json:"version"`
		}{Name: pluginName, Source: pluginSource, Description: pluginDesc, Version: version})
	}

	out, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0755); err != nil {
		return err
	}
	if err := writeFileSync(manifestPath, out, 0644); err != nil {
		return err
	}
	// Clean up any root-level marketplace.json that may have been written by a previous version.
	// Having both root and .claude-plugin/marketplace.json causes Claude to fail loading plugins.
	rootManifest := filepath.Join(marketplaceDir, "marketplace.json")
	os.Remove(rootManifest)
	return nil
}

// enableClaudePlugin ensures the plugin is listed in settings.json enabledPlugins.
// Claude Code uses enabledPlugins in settings.json to track which plugins are active,
// separate from installed_plugins.json which only records existence.
func enableClaudePlugin(pluginName, marketplaceName string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(home, ".claude", "settings.json")

	var settings map[string]interface{}
	if data, err := os.ReadFile(settingsPath); err == nil {
		_ = json.Unmarshal(data, &settings)
	}
	if settings == nil {
		settings = make(map[string]interface{})
	}

	key := pluginName + "@" + marketplaceName

	// enabledPlugins is a map[string]interface{} in settings.json
	enabledRaw, _ := settings["enabledPlugins"].(map[string]interface{})
	if enabledRaw == nil {
		enabledRaw = make(map[string]interface{})
	}
	if enabledRaw[key] == true {
		return nil // already enabled
	}
	enabledRaw[key] = true
	settings["enabledPlugins"] = enabledRaw

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return writeFileSync(settingsPath, out, 0644)
}

func stableCommandWorkingDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return firstExistingDir(home, os.TempDir(), string(filepath.Separator))
}

func firstExistingDir(paths ...string) (string, error) {
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		return path, nil
	}
	return "", fmt.Errorf("未找到可用工作目录")
}

// updateCodexConfig updates ~/.codex/config.toml with a Gateway-managed local marketplace.
func (p *PluginInstaller) updateCodexConfig(path, pluginName, marketplaceRoot string) error {
	var cfg map[string]interface{}
	data, err := os.ReadFile(path)
	if err == nil {
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("解析 Codex 配置失败: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	marketplaces, err := configMap(cfg, "marketplaces")
	if err != nil {
		return err
	}
	marketplace, err := configMap(marketplaces, p.codexMarketplaceName)
	if err != nil {
		return err
	}
	marketplace["source"] = marketplaceRoot
	marketplace["source_type"] = "local"
	delete(marketplace, "last_revision")

	plugins, err := configMap(cfg, "plugins")
	if err != nil {
		return err
	}
	delete(plugins, "plugin")
	delete(plugins, pluginName)
	if marketplaceConfig, ok := plugins["marketplace"].(map[string]interface{}); ok {
		delete(marketplaceConfig, p.codexMarketplaceName)
		if len(marketplaceConfig) == 0 {
			delete(plugins, "marketplace")
		}
	}
	plugins[pluginName+"@"+p.codexMarketplaceName] = map[string]interface{}{"enabled": true}

	out, err := toml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("序列化 Codex 配置失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := writeFileSync(path, out, 0600); err != nil {
		return err
	}

	// Verify the write and ensure plugin is enabled (handle race with Codex concurrent writes).
	if err := p.ensureCodexConfigIntegrity(path, pluginName, marketplaceRoot); err != nil {
		fmt.Printf("[plugin] WARN: codex config integrity check failed: %v\n", err)
	}
	return nil
}

// ensureCodexConfigIntegrity re-reads config.toml after write, and re-applies
// missing sections if Codex concurrently overwrote our changes.
func (p *PluginInstaller) ensureCodexConfigIntegrity(path, pluginName, marketplaceRoot string) error {
	const maxRetries = 3
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("[plugin] WARN: codex config re-read failed (attempt %d/%d): %v\n", attempt+1, maxRetries, err)
			continue
		}

		var cfg map[string]interface{}
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("parse config on re-read: %w", err)
		}

		needsFix := false

		// Check marketplaces section
		if mp, ok := cfg["marketplaces"].(map[string]interface{}); !ok {
			needsFix = true
		} else if _, ok := mp[p.codexMarketplaceName]; !ok {
			needsFix = true
		}

		// Check plugins section
		key := pluginName + "@" + p.codexMarketplaceName
		if plugins, ok := cfg["plugins"].(map[string]interface{}); !ok {
			needsFix = true
		} else if entry, ok := plugins[key]; !ok {
			needsFix = true
		} else if m, ok := entry.(map[string]interface{}); !ok || m["enabled"] != true {
			needsFix = true
		}

		if !needsFix {
			if mp, ok := cfg["marketplaces"].(map[string]interface{}); ok {
				if m, ok := mp[p.codexMarketplaceName].(map[string]interface{}); ok {
					fmt.Printf("[plugin] codex config integrity ok | marketplace=%s source=%s\n", p.codexMarketplaceName, m["source"])
				}
			}
			return nil
		}

		fmt.Printf("[plugin] WARN: codex config missing plugin entry after write (attempt %d/%d), repairing...\n", attempt+1, maxRetries)

		// Re-apply our changes
		if err := p.applyCodexConfigUpdates(cfg, pluginName, marketplaceRoot); err != nil {
			return err
		}

		out, err := toml.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("serialize repaired config: %w", err)
		}
		if err := writeFileSync(path, out, 0600); err != nil {
			fmt.Printf("[plugin] WARN: config re-write failed (attempt %d/%d): %v\n", attempt+1, maxRetries, err)
			continue
		}

		if attempt == maxRetries-1 {
			fmt.Printf("[plugin] codex config repaired after %d attempts | plugin=%s\n", attempt+1, key)
		}
	}
	return nil
}

func (p *PluginInstaller) applyCodexConfigUpdates(cfg map[string]interface{}, pluginName, marketplaceRoot string) error {
	marketplaces, err := configMap(cfg, "marketplaces")
	if err != nil {
		return err
	}
	marketplace, err := configMap(marketplaces, p.codexMarketplaceName)
	if err != nil {
		return err
	}
	marketplace["source"] = marketplaceRoot
	marketplace["source_type"] = "local"
	delete(marketplace, "last_revision")

	plugins, err := configMap(cfg, "plugins")
	if err != nil {
		return err
	}
	delete(plugins, "plugin")
	delete(plugins, pluginName)
	if marketplaceConfig, ok := plugins["marketplace"].(map[string]interface{}); ok {
		delete(marketplaceConfig, p.codexMarketplaceName)
		if len(marketplaceConfig) == 0 {
			delete(plugins, "marketplace")
		}
	}
	plugins[pluginName+"@"+p.codexMarketplaceName] = map[string]interface{}{"enabled": true}
	return nil
}

func (p *PluginInstaller) installCodexPlugin(pluginName, srcDir, version, sha256, marketplacePath string, configPaths []string) (string, error) {
	if !isSafePluginName(pluginName) {
		return "", fmt.Errorf("非法 Codex plugin 名称: %q", pluginName)
	}

	manifestName, _, err := readCodexPluginManifest(srcDir)
	if err != nil {
		return "", err
	}
	if manifestName != pluginName {
		return "", fmt.Errorf("Codex plugin manifest 名称 %q 与组件名称 %q 不一致", manifestName, pluginName)
	}

	// Use resolved marketplace root (honours local config priority).
	// Falls back to Nacos InstallPath if not yet resolved.
	marketplaceRoot := p.codexMarketplaceRoot
	if marketplaceRoot == "" {
		root, err := codexMarketplaceRoot(marketplacePath)
		if err != nil {
			return "", err
		}
		marketplaceRoot = root
	}
	installPath := filepath.Join(marketplaceRoot, "plugins", pluginName)
	if msg := p.trashOldVersion(installPath); msg != "" {
		fmt.Printf("[plugin] %s\n", msg)
	}
	if err := copyDir(srcDir, installPath); err != nil {
		return "", fmt.Errorf("复制 Codex plugin 失败: %w", err)
	}

	installInfo := map[string]string{"sha256": sha256, "version": version}
	data, err := json.MarshalIndent(installInfo, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeFileSync(filepath.Join(installPath, ".nexus-install.json"), data, 0600); err != nil {
		return "", fmt.Errorf("写入 Codex plugin 安装标记失败: %w", err)
	}
	if err := writeCodexMarketplaceManifest(marketplaceRoot, p.codexMarketplaceName); err != nil {
		return "", err
	}

	if len(configPaths) == 0 {
		configPaths = []string{"~/.codex/config.toml"}
	}
	// Deduplicate config paths to avoid double-writing and potential race
	// conditions with Codex modifying the file concurrently.
	seen := make(map[string]struct{}, len(configPaths))
	deduped := make([]string, 0, len(configPaths))
	for _, p := range configPaths {
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			deduped = append(deduped, p)
		}
	}
	for _, configPath := range deduped {
		expanded, err := expandTilde(configPath)
		if err != nil {
			return "", fmt.Errorf("展开 Codex 配置路径失败: %w", err)
		}
		if err := p.updateCodexConfig(expanded, pluginName, marketplaceRoot); err != nil {
			return "", err
		}
	}
	return installPath, nil
}

// codexMarketplaceRoot resolves the target InstallPath as the local marketplace root.
// Nacos InstallPath is the full plugin path (e.g. ~/.codex/marketplaces/nexus-download/nexus),
// and we derive the marketplace root by taking the parent directory.
func codexMarketplaceRoot(installPath string) (string, error) {
	root, err := expandTilde(installPath)
	if err != nil {
		return "", fmt.Errorf("展开 Codex marketplace 路径失败: %w", err)
	}
	return filepath.Dir(root), nil
}

// resolveCodexMarketplaceRoot resolves the Codex marketplace root with priority:
//
//	1. ~/.agents/plugins/marketplace.json (global personal, highest priority)
//	2. ~/.codex/config.toml [marketplaces.<pluginName>].source
//	3. Nacos InstallPath (fallback)
func (p *PluginInstaller) resolveCodexMarketplaceRoot(nacosInstallPath string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p.fallbackCodexMarketplaceRoot(nacosInstallPath)
	}

	// Priority 1: ~/.agents/plugins/marketplace.json
	globalManifest := filepath.Join(home, ".agents", "plugins", "marketplace.json")
	if root := p.marketplaceRootFromGlobalManifest(globalManifest); root != "" {
		return root
	}

	// Priority 2: ~/.codex/config.toml [marketplaces.aimarkt-marketplace].source
	configPath := filepath.Join(home, ".codex", "config.toml")
	if root := p.marketplaceRootFromConfigToml(configPath); root != "" {
		return root
	}

	// Priority 3: Nacos InstallPath fallback
	return p.fallbackCodexMarketplaceRoot(nacosInstallPath)
}

func (p *PluginInstaller) marketplaceRootFromGlobalManifest(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var manifest struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ""
	}
	if manifest.Name != p.codexMarketplaceName {
		return ""
	}
	// The marketplace root is the parent of .agents/plugins/
	// path = ~/.agents/plugins/marketplace.json → root = ~/.agents
	root := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	if _, err := os.Stat(root); err == nil {
		return root
	}
	return ""
}

func (p *PluginInstaller) marketplaceRootFromConfigToml(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg map[string]interface{}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	marketplaces, ok := cfg["marketplaces"].(map[string]interface{})
	if !ok {
		return ""
	}
	mp, ok := marketplaces[p.codexMarketplaceName].(map[string]interface{})
	if !ok {
		return ""
	}
	source, ok := mp["source"].(string)
	if !ok || source == "" {
		return ""
	}
	// Remote URL (git marketplace) — not a local directory, skip.
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return ""
	}
	return expandTildeSafe(source)
}

func (p *PluginInstaller) fallbackCodexMarketplaceRoot(installPath string) string {
	root, err := codexMarketplaceRoot(installPath)
	if err != nil {
		return ""
	}
	return root
}

type codexPluginManifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type codexMarketplaceManifest struct {
	Name      string                  `json:"name"`
	Interface struct {
		DisplayName string `json:"displayName"`
	} `json:"interface"`
	Plugins []codexMarketplaceEntry `json:"plugins"`
}

type codexMarketplaceEntry struct {
	Name   string `json:"name"`
	Source struct {
		Source string `json:"source"`
		Path   string `json:"path"`
	} `json:"source"`
	Policy struct {
		Installation   string   `json:"installation"`
		Authentication string   `json:"authentication"`
		Products       []string `json:"products"`
	} `json:"policy"`
	Category string `json:"category"`
}

func readCodexPluginManifest(pluginDir string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(pluginDir, ".codex-plugin", "plugin.json"))
	if err != nil {
		return "", "", fmt.Errorf("读取 Codex plugin manifest 失败: %w", err)
	}
	var manifest codexPluginManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", "", fmt.Errorf("解析 Codex plugin manifest 失败: %w", err)
	}
	if !isSafePluginName(manifest.Name) || manifest.Version == "" {
		return "", "", fmt.Errorf("Codex plugin manifest 无效")
	}
	return manifest.Name, manifest.Version, nil
}

func writeCodexMarketplaceManifest(marketplaceRoot, marketplaceName string) error {
	pluginsRoot := filepath.Join(marketplaceRoot, "plugins")
	entries, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return fmt.Errorf("读取 Codex marketplace plugins 失败: %w", err)
	}

	// Try to read existing marketplace.json to preserve user-configured plugins
	manifestPath := filepath.Join(marketplaceRoot, ".agents", "plugins", "marketplace.json")
	var manifest codexMarketplaceManifest
	if existingData, err := os.ReadFile(manifestPath); err == nil {
		if err := json.Unmarshal(existingData, &manifest); err != nil {
			return fmt.Errorf("解析已有 Codex marketplace.json 失败: %w", err)
		}
	}
	// Ensure required fields are set
	manifest.Name = marketplaceName
	manifest.Interface.DisplayName = marketplaceName + " 插件市场"

	// Build set of valid plugins from marketplace plugins directory
	validPlugins := make(map[string]bool)
	for _, entry := range entries {
		if !entry.IsDir() || !isSafePluginName(entry.Name()) {
			continue
		}
		pluginName, _, err := readCodexPluginManifest(filepath.Join(pluginsRoot, entry.Name()))
		if err != nil {
			return err
		}
		if pluginName != entry.Name() {
			return fmt.Errorf("Codex plugin 目录 %q 与 manifest 名称 %q 不一致", entry.Name(), pluginName)
		}
		validPlugins[pluginName] = true
	}
	if len(validPlugins) == 0 {
		return fmt.Errorf("Codex marketplace 中没有有效 plugin")
	}

	// Merge: keep existing plugins that are still valid, add/update valid ones
	seen := make(map[string]bool)
	var merged []codexMarketplaceEntry
	for _, existing := range manifest.Plugins {
		if !validPlugins[existing.Name] {
			// Keep user-configured plugins that may not have local source
			merged = append(merged, existing)
			continue
		}
		// Rebuild with correct fields
		item := codexMarketplaceEntry{Name: existing.Name}
		item.Source.Source = "local"
		item.Source.Path = "./plugins/" + existing.Name
		item.Policy.Installation = "AVAILABLE"
		item.Policy.Authentication = "ON_USE"
		item.Policy.Products = []string{"CODEX"}
		item.Category = "Productivity"
		merged = append(merged, item)
		seen[existing.Name] = true
	}
	// Add new plugins not yet in manifest
	for _, entry := range entries {
		if !entry.IsDir() || seen[entry.Name()] {
			continue
		}
		pluginName, _, err := readCodexPluginManifest(filepath.Join(pluginsRoot, entry.Name()))
		if err != nil {
			return err
		}
		item := codexMarketplaceEntry{Name: pluginName}
		item.Source.Source = "local"
		item.Source.Path = "./plugins/" + pluginName
		item.Policy.Installation = "AVAILABLE"
		item.Policy.Authentication = "ON_USE"
		item.Policy.Products = []string{"CODEX"}
		item.Category = "Productivity"
		merged = append(merged, item)
		seen[pluginName] = true
	}
	manifest.Plugins = merged
	if len(manifest.Plugins) == 0 {
		return fmt.Errorf("Codex marketplace 中没有有效 plugin")
	}

	outData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	manifestPath = filepath.Join(marketplaceRoot, ".agents", "plugins", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0700); err != nil {
		return err
	}
	return writeFileSync(manifestPath, outData, 0600)
}

func configMap(parent map[string]interface{}, key string) (map[string]interface{}, error) {
	if current, ok := parent[key]; ok {
		asMap, ok := current.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("Codex 配置 %s 不是对象", key)
		}
		return asMap, nil
	}
	current := make(map[string]interface{})
	parent[key] = current
	return current, nil
}

func isSafePluginName(name string) bool {
	return name != "" && filepath.Base(name) == name && name != "." && !strings.Contains(name, "..")
}

// cleanMarkerFiles removes platform-specific marker directories from the install directory.
func (p *PluginInstaller) cleanMarkerFiles(installPath string) {
	markerDirs := []string{
		".claude-plugin",
		".codex-plugin",
		".cursor-plugin",
	}
	for _, d := range markerDirs {
		os.RemoveAll(filepath.Join(installPath, d))
	}
}

// isPluginMarkerFile checks if a file is a platform-specific marker file.
func isPluginMarkerFile(name string) bool {
	markers := []string{
		".claude-plugin",
		".codex-plugin",
		".cursor-plugin",
		".DS_Store",
		"__MACOSX",
	}
	lower := strings.ToLower(name)
	for _, m := range markers {
		if lower == strings.ToLower(m) {
			return true
		}
	}
	return false
}

// copyDir recursively copies a directory from src to dst.
func copyDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		if entry.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}

		// Skip marker files
		if isPluginMarkerFile(entry.Name()) {
			continue
		}

		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
			return err
		}
		if err := writeFileSync(dstPath, data, 0644); err != nil {
			return err
		}
	}

	return nil
}

// ---- ComponentManager interface implementation ----

func (p *PluginInstaller) Uninstall(ctx context.Context, info *ComponentInfo) error {
	// Remove installed plugin directories - find them via common locations
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	locations := []string{
		filepath.Join(home, ".cursor", "plugins", "local", info.Key),
		filepath.Join(home, ".claude", "plugins", "cache", "aimarkt-marketplace", info.Key),
		filepath.Join(home, ".codex", "plugins", "cache", "aimarkt-marketplace", info.Key),
	}

	for _, loc := range locations {
		if _, err := os.Stat(loc); err == nil {
			if err := os.RemoveAll(loc); err != nil {
				return err
			}
		}
	}

	return nil
}

func (p *PluginInstaller) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	if info.Config == nil {
		return false
	}
	checksum, _ := info.Config["checksum"].(string)
	return p.isInstalled(info.Key, checksum)
}

func (p *PluginInstaller) HealthCheck(ctx context.Context) bool {
	// Check if any plugin is installed
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}

	locations := []string{
		filepath.Join(home, ".cursor", "plugins", "local"),
		filepath.Join(home, ".claude", "plugins", "cache"),
		filepath.Join(home, ".codex", "plugins", "cache"),
	}

	for _, loc := range locations {
		if _, err := os.Stat(loc); err == nil {
			return true
		}
	}
	return false
}

func (p *PluginInstaller) ListInstalled(ctx context.Context) []*ComponentInfo {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	var installed []*ComponentInfo

	// Scan common locations
	locations := []struct {
		base string
		rel  string
	}{
		{filepath.Join(home, ".cursor", "plugins", "local"), ""},
		{filepath.Join(home, ".claude", "plugins", "cache", "aimarkt-marketplace"), ""},
		{filepath.Join(home, ".codex", "plugins", "cache", "aimarkt-marketplace"), ""},
	}

	for _, loc := range locations {
		entries, err := os.ReadDir(loc.base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				installed = append(installed, &ComponentInfo{
					Type: "plugin",
					Key:  e.Name(),
					Name: e.Name(),
				})
			}
		}
	}

	return installed
}
