package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "查看或设置网关配置",
	Long: `查看或设置本地网关配置。
子命令:
  shiphelm-gateway config show          显示当前配置
  shiphelm-gateway config set <url>     设置代理地址`,
	Run: func(cmd *cobra.Command, args []string) {
		_ = cmd.Help()
	},
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "显示当前配置",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigShow(cmd.OutOrStdout())
	},
}

var configSetCmd = &cobra.Command{
	Use:   "set [gateway_url]",
	Short: "设置代理地址",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runConfigSet(cmd.OutOrStdout(), args[0])
	},
}

func init() {
	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configSetCmd)
	rootCmd.AddCommand(configCmd)
}

func runConfigShow(out io.Writer) {
	cfg := loadConfigForCLI()

	fmt.Fprintln(out, "Gateway 配置")
	detail(out, "监听地址", fmt.Sprintf("%s:%d", cfg.Host, cfg.Port))
	detail(out, "平台地址", cfg.BackendURL)
	detail(out, "工作目录", cfg.WorkingDir)
	detail(out, "MCP 包", cfg.MCP.PackageName)
	detail(out, "MCP 超时", fmt.Sprintf("%d ms", cfg.MCP.BackendTimeoutMS))
	if cfg.MCP.Registry != "" {
		detail(out, "MCP Registry", cfg.MCP.Registry)
	}

	// 尝试从网关获取配置
	addr := fmt.Sprintf("http://%s:%d/api/gateway/config", cfg.Host, cfg.Port)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(addr)
	if err == nil {
		defer resp.Body.Close()
	}
	if err == nil && resp.StatusCode == http.StatusOK {
		var data map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&data); err == nil {
			if url, ok := data["gateway_url"].(string); ok {
				detail(out, "代理地址", url)
			}
			if installCmd, ok := data["install_command"].(string); ok && installCmd != "" {
				detail(out, "安装命令", "在 ShipHelm「本机连接」中查看或复制")
			}
		}
	}
}

func runConfigSet(out io.Writer, gatewayURL string) error {
	cfg := loadConfigForCLI()

	addr := fmt.Sprintf("http://%s:%d/api/gateway/config", cfg.Host, cfg.Port)

	body, _ := json.Marshal(map[string]string{"gateway_url": gatewayURL})
	req, err := http.NewRequest(http.MethodPut, addr, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("无法创建配置请求：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接本机服务，请执行 shiphelm-gateway status 检查状态：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("代理地址设置未完成（HTTP %d），请查看服务日志", resp.StatusCode)
	}

	notice(out, "完成", "代理地址已更新")
	detail(out, "代理地址", gatewayURL)
	return nil
}
