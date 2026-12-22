package cmd

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"

	"github.com/spf13/cobra"
)

var (
	serviceNoService           bool
	serviceCheck               bool
	serviceBackendExplicit     bool
	servicePortExplicit        bool
	serviceBackendURL          string
	servicePort                int
	serviceAllowedOrigins      string
	serviceBindToken           string
	serviceConversationOrigins string
)

var defaultAllowedOrigins = []string{
	"http://127.0.0.1:5173",
	"http://localhost:5173",
	"https://gate-codriver-test.gatexsecurity.com",
	"https://gate-codriver.gatexsecurity.com",
}

var serviceCmd = &cobra.Command{
	Use:   "service",
	Short: "管理系统服务与配置",
	Long:  `管理本地网关的系统服务注册、配置写入与 Skill 安装。`,
	Run: func(cmd *cobra.Command, args []string) {
		_ = cmd.Help()
	},
}

var serviceInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "安装系统服务并写入配置",
	Long: `安装系统服务并写入配置。
职责：
  1. 拷贝当前二进制到 ~/.local/bin/codriver-gateway
  2. 写入 config.json
  3. 注册 launchd / systemd 服务
  4. 安装 gate-codriver-cli Skill（优先从本地磁盘拷贝，降级从服务端下载）
  5. 确保 ~/.local/bin 在 PATH 中`,
	RunE: func(cmd *cobra.Command, args []string) error {
		serviceBackendExplicit = cmd.Flags().Changed("backend-url")
		servicePortExplicit = cmd.Flags().Changed("port")
		return runServiceInstall()
	},
}

func init() {
	serviceInstallCmd.Flags().BoolVar(&serviceNoService, "no-service", false, "不注册系统服务")
	serviceInstallCmd.Flags().BoolVar(&serviceCheck, "check", false, "只校验安装配置，输出旧端口和目标端口，不写入或启动")
	serviceInstallCmd.Flags().StringVar(&serviceBackendURL, "backend-url", "http://127.0.0.1:9090", "后端地址")
	serviceInstallCmd.Flags().IntVar(&servicePort, "port", 18082, "网关监听端口")
	serviceInstallCmd.Flags().StringVar(&serviceAllowedOrigins, "allowed-origins", "", "CORS 允许的域名，逗号分隔")
	serviceInstallCmd.Flags().StringVar(&serviceConversationOrigins, "conversation-allowed-origins", "", "会话允许的完整 Origin，逗号分隔，禁止 *")
	serviceInstallCmd.Flags().StringVar(&serviceBindToken, "bind-token", "", "十分钟有效的一次性 Gateway 绑定 Token")

	serviceCmd.AddCommand(serviceInstallCmd)
	rootCmd.AddCommand(serviceCmd)
}

func runServiceInstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("获取用户目录失败: %w", err)
	}
	previousPort, err := preserveInstallDefaults(filepath.Join(home, ".gate-codriver", "config.json"))
	if err != nil {
		return err
	}
	applyServiceInstallEnvFallback()
	// Validate before binding, copying files or registering a service.
	if _, err := resolvedInstallConfig(filepath.Join(home, ".gate-codriver", "config.json")); err != nil {
		return err
	}
	if strings.TrimSpace(serviceBindToken) != "" {
		return fmt.Errorf("安装不再绑定账号，请在执行页生成 service bind 命令")
	}
	if servicePort < 1 || servicePort > 65535 {
		return fmt.Errorf("invalid Gateway port")
	}
	if serviceCheck {
		fmt.Printf("%d %d\n", previousPort, servicePort)
		return nil
	}

	installDir := filepath.Join(home, ".local", "bin")
	binaryPath := filepath.Join(installDir, "codriver-gateway")
	gateCodriverDir := filepath.Join(home, ".gate-codriver")
	configFile := filepath.Join(gateCodriverDir, "config.json")

	// 1. 将当前运行的二进制文件拷贝到 ~/.local/bin/codriver-gateway
	if err := copySelfBinary(binaryPath); err != nil {
		return fmt.Errorf("拷贝二进制文件失败: %w", err)
	}

	// 2. 写入配置文件
	if err := writeConfigFile(configFile, gateCodriverDir); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}

	// 3. 注册系统服务（除非 --no-service）
	if !serviceNoService {
		if err := registerSystemService(binaryPath, home); err != nil {
			notice(os.Stderr, "提示", "程序已安装，但登录启动未设置：%v", err)
		} else {
			notice(os.Stdout, "完成", "系统服务已注册")
		}
	}

	// 4. 从本地磁盘安装 Skill（优先） + 服务端下载（降级）
	if err := installSkillFromDiskOrServer(); err != nil {
		notice(os.Stderr, "提示", "本机服务已安装，但 Skill 安装未完成：%v", err)
	}

	// 5. 确保 ~/.local/bin 在 PATH 中
	_ = addToPath()

	notice(os.Stdout, "完成", "程序与配置已安装")
	return nil
}

// Preserve unspecified connection settings when upgrading an existing installation.
func preserveInstallDefaults(file string) (int, error) {
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return servicePort, nil
	}
	if err != nil {
		return 0, err
	}
	var previous gatewayConfig
	if err := json.Unmarshal(b, &previous); err != nil {
		return 0, err
	}
	if !serviceBackendExplicit && os.Getenv("CODRIVER_BACKEND_URL") == "" && previous.BackendURL != "" {
		serviceBackendURL = previous.BackendURL
	}
	if !servicePortExplicit && os.Getenv("CODRIVER_GATEWAY_PORT") == "" && previous.Port > 0 {
		servicePort = previous.Port
	}
	if previous.Port < 1 || previous.Port > 65535 {
		return servicePort, nil
	}
	return previous.Port, nil
}

func applyServiceInstallEnvFallback() {
	if serviceConversationOrigins == "" {
		serviceConversationOrigins = strings.TrimSpace(os.Getenv("CODRIVER_CONVERSATION_ORIGINS"))
	}
	if !serviceBackendExplicit && (strings.TrimSpace(serviceBackendURL) == "" || serviceBackendURL == "http://127.0.0.1:9090") {
		if url := strings.TrimSpace(os.Getenv("CODRIVER_BACKEND_URL")); url != "" {
			serviceBackendURL = url
		}
	}
	if !servicePortExplicit && (servicePort <= 0 || servicePort == 18082) {
		if portStr := strings.TrimSpace(os.Getenv("CODRIVER_GATEWAY_PORT")); portStr != "" {
			if port, err := strconv.Atoi(portStr); err == nil && port > 0 {
				servicePort = port
			}
		}
	}
	if strings.TrimSpace(serviceAllowedOrigins) == "" {
		if origins := strings.TrimSpace(os.Getenv("CODRIVER_ALLOWED_ORIGINS")); origins != "" {
			serviceAllowedOrigins = origins
		}
	}
}

// ── 配置文件写入（Go 程序负责，替代 install.sh 中的 cat > << EOF）───

type gatewayConfig struct {
	BackendURL          string   `json:"BackendURL"`
	Port                int      `json:"Port"`
	AllowedOrigins      []string `json:"AllowedOrigins,omitempty"`
	BackendURLLower     string   `json:"backend_url"`
	PortLower           int      `json:"port"`
	AllowedOriginsLower []string `json:"allowed_origins,omitempty"`
}

func writeConfigFile(configFile, dir string) error {
	data, err := resolvedInstallConfig(configFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	return os.WriteFile(configFile, data, 0600)
}

func resolvedInstallConfig(configFile string) ([]byte, error) {
	existing := map[string]json.RawMessage{}
	if data, err := os.ReadFile(configFile); err == nil {
		if err := json.Unmarshal(data, &existing); err != nil {
			return nil, fmt.Errorf("read existing Gateway config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("existing Gateway config must be a JSON object")
	}
	var previous gatewayConfig
	b, _ := json.Marshal(existing)
	if err := json.Unmarshal(b, &previous); err != nil {
		return nil, err
	}
	sameBackend := strings.TrimRight(previous.BackendURL, "/") == strings.TrimRight(serviceBackendURL, "/")
	var conversationOrigins []string
	if raw, ok := existing["ConversationAllowedOrigins"]; ok {
		if err := json.Unmarshal(raw, &conversationOrigins); err != nil {
			return nil, err
		}
	}
	if serviceConversationOrigins != "" {
		conversationOrigins = strings.Split(serviceConversationOrigins, ",")
	} else if !sameBackend && len(conversationOrigins) > 0 {
		return nil, fmt.Errorf("switching Backend requires explicit conversation-allowed-origins; existing config unchanged")
	}
	conversationOrigins, err := protocol.NormalizeConversationOrigins(conversationOrigins)
	if err != nil {
		return nil, err
	}
	cfg := gatewayConfig{
		BackendURL:      serviceBackendURL,
		Port:            servicePort,
		BackendURLLower: serviceBackendURL,
		PortLower:       servicePort,
	}
	origins := normalizeServiceAllowedOrigins(strings.Split(serviceAllowedOrigins, ","))
	if len(origins) == 0 && sameBackend {
		origins = previous.AllowedOrigins
	}
	if len(origins) == 0 && len(conversationOrigins) > 0 {
		origins = conversationOrigins
	}
	if len(origins) == 0 {
		origins = append([]string(nil), defaultAllowedOrigins...)
	}
	cfg.AllowedOrigins = origins
	cfg.AllowedOriginsLower = origins

	b, _ = json.Marshal(cfg)
	var updates map[string]json.RawMessage
	_ = json.Unmarshal(b, &updates)
	for key, value := range updates {
		existing[key] = value
	}
	existing["ConversationAllowedOrigins"], _ = json.Marshal(conversationOrigins)
	return json.MarshalIndent(existing, "", "  ")
}

func normalizeServiceAllowedOrigins(origins []string) []string {
	seen := make(map[string]struct{}, len(origins)+1)
	normalized := make([]string, 0, len(origins)+1)
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			continue
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		normalized = append(normalized, origin)
		if origin == "http://localhost:5173" {
			mirror := "http://127.0.0.1:5173"
			if _, ok := seen[mirror]; !ok {
				seen[mirror] = struct{}{}
				normalized = append(normalized, mirror)
			}
		}
	}
	return normalized
}

// ── 系统服务注册（Go 程序负责，替代 install.sh 中的 cat > << EOF）───

func registerSystemService(binaryPath, home string) error {
	if runtime.GOOS == "darwin" {
		return registerLaunchd(binaryPath, home)
	}
	if runtime.GOOS == "linux" {
		return registerSystemd(binaryPath)
	}
	return fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
}

// launchd plist 通过 encoding/xml 生成
type plistDict struct {
	XMLName xml.Name `xml:"plist"`
	Version string   `xml:"version,attr"`
	Dict    plistDictInner
}

type plistDictInner struct {
	XMLName              xml.Name     `xml:"dict"`
	Label                plistString  `xml:"key,omitempty"`
	ProgramArguments     plistArray   `xml:"key,omitempty"`
	RunAtLoad            plistBool    `xml:"key,omitempty"`
	KeepAlive            plistBool    `xml:"key,omitempty"`
	ThrottleInterval     plistInt     `xml:"key,omitempty"`
	StandardOutPath      plistString  `xml:"key,omitempty"`
	StandardErrorPath    plistString  `xml:"key,omitempty"`
	EnvironmentVariables plistEnvVars `xml:"key,omitempty"`
}

type plistString struct {
	Key   string `xml:",chardata"`
	Value string `xml:"string,omitempty"`
}

type plistArray struct {
	Key    string   `xml:",chardata"`
	Values []string `xml:"string,omitempty"`
}

type plistBool struct {
	Key   string `xml:",chardata"`
	Value string `xml:"true,omitempty"`
}

type plistInt struct {
	Key   string `xml:",chardata"`
	Value int    `xml:"integer,omitempty"`
}

type plistEnvVars struct {
	Key   string            `xml:",chardata"`
	Pairs map[string]string `xml:"key,omitempty"`
}

// 手动构建 plist XML，避免复杂的结构体映射
func registerLaunchd(binaryPath, home string) error {
	plistDir := filepath.Join(home, "Library", "LaunchAgents")
	plistPath := filepath.Join(plistDir, "com.gateai.codriver-gateway.plist")

	if err := os.MkdirAll(plistDir, 0755); err != nil {
		return err
	}

	envVars := serviceEnvironment()

	var envXML string
	for k, v := range envVars {
		envXML += fmt.Sprintf("        <key>%s</key>\n        <string>%s</string>\n", k, v)
	}

	plistContent := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.gateai.codriver-gateway</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
        <string>server</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ThrottleInterval</key>
    <integer>5</integer>
    <key>StandardOutPath</key>
    <string>/tmp/codriver-gateway.log</string>
    <key>StandardErrorPath</key>
    <string>/tmp/codriver-gateway.err</string>
    <key>EnvironmentVariables</key>
    <dict>
%s    </dict>
</dict>
</plist>
`, binaryPath, envXML)

	if err := os.WriteFile(plistPath, []byte(plistContent), 0644); err != nil {
		return err
	}

	// 先 unload（如果已存在），再 load
	exec.Command("launchctl", "unload", plistPath).Run() // 忽略错误
	return exec.Command("launchctl", "load", plistPath).Run()
}

func serviceEnvironment() map[string]string {
	envVars := map[string]string{
		"PATH":                  os.Getenv("PATH"),
		"CODRIVER_BACKEND_URL":  serviceBackendURL,
		"CODRIVER_GATEWAY_PORT": strconv.Itoa(servicePort),
	}
	if serviceAllowedOrigins != "" {
		envVars["CODRIVER_ALLOWED_ORIGINS"] = serviceAllowedOrigins
	}
	// Origins are persisted in config.json, not duplicated in the service environment.
	for _, name := range []string{"CODRIVER_CODEX_PATH", "CODRIVER_CURSOR_PATH", "CODRIVER_CLAUDE_PATH"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			envVars[name] = value
		}
	}
	return envVars
}

func registerSystemd(binaryPath string) error {
	serviceContent := fmt.Sprintf(`[Unit]
Description=GateAI Codriver Local Gateway
After=network.target

[Service]
Type=simple
ExecStart=%s server
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
Environment=PATH=%s
Environment=CODRIVER_BACKEND_URL=%s
Environment=CODRIVER_GATEWAY_PORT=%d
`, binaryPath, os.Getenv("PATH"), serviceBackendURL, servicePort)

	if serviceAllowedOrigins != "" {
		serviceContent += fmt.Sprintf("Environment=CODRIVER_ALLOWED_ORIGINS=%s\n", serviceAllowedOrigins)
	}

	serviceContent += `
[Install]
WantedBy=multi-user.target
`

	serviceFile := "/etc/systemd/system/codriver-gateway.service"

	// systemd 需要 sudo
	cmd := exec.Command("sudo", "tee", serviceFile)
	cmd.Stdin = strings.NewReader(serviceContent)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("写入 systemd unit 文件失败: %w", err)
	}

	if err := exec.Command("sudo", "systemctl", "daemon-reload").Run(); err != nil {
		return fmt.Errorf("systemctl daemon-reload 失败: %w", err)
	}

	return exec.Command("sudo", "systemctl", "enable", "codriver-gateway").Run()
}

// ── Skill 安装（通过 HTTP 从服务器下载）───

func installSkillFromServer() error {
	skillName := "gate-codriver-cli"
	legacySkillName := "gateai-local-proxy"

	// 从 config.json 中读取 S3 地址（或从后端获取）
	// 这里简化为从后端 API 获取安装命令中的 S3 根地址
	skillURL, err := getSkillDownloadURL()
	if err != nil {
		return fmt.Errorf("获取 Skill 下载地址失败: %w", err)
	}

	home, _ := os.UserHomeDir()
	gateCodriverDir := filepath.Join(home, ".gate-codriver")
	if err := os.MkdirAll(gateCodriverDir, 0755); err != nil {
		return err
	}

	tmpSkill := filepath.Join(gateCodriverDir, skillName+".SKILL.md.tmp")

	// 下载 Skill 文件
	resp, err := http.Get(skillURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 Skill 失败: HTTP %d", resp.StatusCode)
	}

	content, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if err := os.WriteFile(tmpSkill, content, 0644); err != nil {
		return err
	}

	// 安装到各个 AI 工具的 skills 目录
	skillRoots := []string{
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(home, ".cursor", "skills"),
		filepath.Join(home, ".codex", "skills"),
	}

	for _, root := range skillRoots {
		skillDir := filepath.Join(root, skillName)
		skillFile := filepath.Join(skillDir, "SKILL.md")
		legacyDir := filepath.Join(root, legacySkillName)

		if err := os.MkdirAll(skillDir, 0755); err != nil {
			continue
		}
		if err := os.WriteFile(skillFile, content, 0644); err != nil {
			continue
		}
		// 清理旧版 Skill
		_ = os.RemoveAll(legacyDir)
	}

	return os.Remove(tmpSkill)
}

func getSkillDownloadURL() (string, error) {
	// 优先从后端 API 获取安装命令中解析 S3 根地址
	cfg := loadConfigForCLI()
	if cfg.BackendURL != "" {
		addr := fmt.Sprintf("%s/api/gateway/config", strings.TrimRight(cfg.BackendURL, "/"))
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get(addr)
		if err == nil && resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			var data struct {
				Code int `json:"code"`
				Data struct {
					InstallCommand string `json:"install_command"`
				} `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&data); err == nil {
				cmd := data.Data.InstallCommand
				// 从安装命令中提取 S3 根地址
				// 格式: curl --fail --show-error --location https://<s3>/install/install.sh | bash
				if idx := strings.Index(cmd, "https://"); idx >= 0 {
					end := strings.Index(cmd[idx:], "/install/install.sh")
					if end >= 0 {
						root := cmd[idx : idx+end]
						return root + "/install/skills/gate-codriver-cli/SKILL.md", nil
					}
				}
			}
		}
	}

	// 降级：使用默认测试地址
	return "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/codriver-gateway/install/skills/gate-codriver-cli/SKILL.md", nil
}

// ── PATH 写入（Go 程序负责）───

func addToPath() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	installDir := filepath.Join(home, ".local", "bin")
	pathLine := fmt.Sprintf("export PATH=\"%s:$PATH\"", installDir)

	// 检查 PATH 中是否已包含
	if strings.Contains(os.Getenv("PATH"), installDir) {
		return nil
	}

	// 确定 shell rc 文件
	var shellRC string
	shell := os.Getenv("SHELL")
	switch {
	case strings.HasSuffix(shell, "/zsh"):
		shellRC = filepath.Join(home, ".zshrc")
	case strings.HasSuffix(shell, "/bash"):
		if fileExists(filepath.Join(home, ".bash_profile")) {
			shellRC = filepath.Join(home, ".bash_profile")
		} else {
			shellRC = filepath.Join(home, ".bashrc")
		}
	default:
		shellRC = filepath.Join(home, ".profile")
	}

	if shellRC == "" {
		return nil
	}

	// 检查是否已写入
	content, err := os.ReadFile(shellRC)
	if err == nil && strings.Contains(string(content), ".local/bin") {
		return nil
	}

	f, err := os.OpenFile(shellRC, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()

	fmt.Fprintf(f, "\n# GateAI Codriver Local Gateway PATH\n%s\n", pathLine)
	return nil
}

// ── 拷贝当前运行的二进制到目标路径 ──

func copySelfBinary(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取可执行文件路径失败: %w", err)
	}
	return copyInstallBinary(src, dst)
}

func copyInstallBinary(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, err := os.Stat(dst); err == nil {
		if os.SameFile(srcInfo, dstInfo) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		dstFile.Close()
		return err
	}

	return dstFile.Close()
}

// ── 从本地磁盘安装 Skill（优先），失败时降级到服务端下载 ──

func installSkillFromDiskOrServer() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	skillRoots := []string{
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(home, ".cursor", "skills"),
		filepath.Join(home, ".codex", "skills"),
	}

	// 尝试从当前目录扫描 skills/* 并逐个覆盖安装
	src, err := os.Executable()
	if err == nil {
		skillsDir := filepath.Join(filepath.Dir(src), "skills")
		if info, err := os.Stat(skillsDir); err == nil && info.IsDir() {
			// 扫描 skills/* 下的所有子目录
			entries, readErr := os.ReadDir(skillsDir)
			if readErr == nil {
				for _, entry := range entries {
					if !entry.IsDir() {
						continue
					}
					skillName := entry.Name()
					srcSkill := filepath.Join(skillsDir, skillName)
					if sInfo, err := os.Stat(srcSkill); err != nil || !sInfo.IsDir() {
						continue
					}

					// 逐个覆盖安装到每个 AI 工具的 skills 目录
					for _, root := range skillRoots {
						dstSkill := filepath.Join(root, skillName)
						// 先删除旧目录，再覆盖
						_ = os.RemoveAll(dstSkill)
						if err := copyDirOverwrite(srcSkill, dstSkill); err != nil {
							notice(os.Stderr, "提示", "Skill %s 安装未完成：%v", skillName, err)
							detail(os.Stderr, "目标目录", dstSkill)
						} else {
							notice(os.Stdout, "完成", "Skill %s 已安装", skillName)
							detail(os.Stdout, "安装目录", dstSkill)
						}
					}
				}
				return nil // 本地拷贝完成，不需要从服务器下载
			}
		}
	}

	// 降级：从服务器下载
	return installSkillFromServer()
}

// copyDirOverwrite 递归复制目录，先删除目标目录再覆盖
func copyDirOverwrite(src, dst string) error {
	// 先删除目标目录（如果存在）
	_ = os.RemoveAll(dst)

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
			if err := copyDirOverwrite(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			if err := copyFile(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// copyDir 递归复制目录（存在则跳过）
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

		if _, err := os.Stat(dstPath); err == nil {
			continue // 目标已存在，跳过
		}

		if entry.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			if err := copyFile(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// copyFile 复制单个文件
func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer dstFile.Close()

	_, err = io.Copy(dstFile, srcFile)
	return err
}
