package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"github.com/spf13/cobra"
)

var enableCmd = &cobra.Command{
	Use:   "enable",
	Short: "允许本地代理接收任务（不启动服务）",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runToggleAgent(cmd.OutOrStdout(), true)
	},
}

var disableCmd = &cobra.Command{
	Use:   "disable",
	Short: "暂停本地代理接收任务（不停止服务）",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runToggleAgent(cmd.OutOrStdout(), false)
	},
}

func init() {
	rootCmd.AddCommand(enableCmd)
	rootCmd.AddCommand(disableCmd)
}

func runToggleAgent(out io.Writer, enabled bool) error {
	cfg := loadConfigForCLI()
	ip := net.ParseIP(cfg.Host)
	if !strings.EqualFold(cfg.Host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("代理开关只能连接本机 loopback 地址")
	}
	// Read the credential created by the running server. Generating or writing
	// a new one here would desynchronize independently started clients.
	data, err := os.ReadFile(filepath.Join(maintenance.Dir(), "bridge-token"))
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return fmt.Errorf("本机连接凭证不可用，请启动或升级 codriver-gateway 后重试")
	}
	secret := strings.TrimSpace(string(data))
	addr := "http://" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)) + "/api/gateway/enable"

	body, _ := json.Marshal(map[string]bool{"enabled": enabled})
	req, err := http.NewRequest(http.MethodPut, addr, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("无法创建代理设置请求：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)

	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接本机服务，请执行 codriver-gateway status 检查状态：%w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("无法读取代理设置结果：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("代理设置未完成（HTTP %d），请查看服务日志", resp.StatusCode)
	}

	var result struct {
		Code int `json:"code"`
		Data struct {
			Enabled *bool `json:"enabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("无法确认代理设置结果：%w", err)
	}
	if result.Code != http.StatusOK {
		return fmt.Errorf("代理设置未完成（返回代码 %d），请查看服务日志", result.Code)
	}
	if result.Data.Enabled != nil && *result.Data.Enabled != enabled {
		return fmt.Errorf("代理状态与请求不一致，请执行 codriver-gateway status 检查状态")
	}
	if enabled {
		notice(out, "完成", "本地代理已开启，可接收任务")
	} else {
		notice(out, "完成", "本地代理已暂停接收任务")
	}
	detail(out, "本机服务", "仍在运行；停止服务请执行 codriver-gateway stop")
	return nil
}
