package cmd

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"github.com/spf13/cobra"
	"github.com/zeromicro/go-zero/core/conf"
)

var managedExecutable = os.Executable

func managementDir() string   { return filepath.Join(homeDir(), config.DefaultDataDirName) }
func installedConfig() string { return filepath.Join(managementDir(), "config.json") }
func managementConfig() (string, config.Config, error) {
	path := installedConfig()
	if cfgPath != "" {
		path = expandHome(cfgPath)
	}
	path, err := filepath.Abs(path)
	cfg := config.Default()
	if err == nil {
		err = conf.Load(path, &cfg, conf.UseEnv())
	}
	return path, cfg, err
}
func init() {
	for _, action := range []string{"start", "stop", "restart"} {
		action := action
		rootCmd.AddCommand(&cobra.Command{Use: action, Short: map[string]string{"start": "后台启动 Gateway（不注册自启动）", "stop": "安全停止 Gateway，保留配置和绑定", "restart": "安全重启 Gateway，读取最新配置"}[action], Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			unlock, err := lifecycle.Lock(managementDir(), "operation.lock")
			if err != nil {
				return err
			}
			defer unlock()
			path, cfg, err := managementConfig()
			if err != nil {
				return fmt.Errorf("无法读取安装配置，请先安装 Gateway: %w", err)
			}
			if action == "stop" || action == "restart" {
				if err = stopManaged(path, cfg.Port, cmd.OutOrStdout()); err != nil {
					return err
				}
			}
			if action != "stop" {
				return startManaged(path, cfg.Port, cmd.OutOrStdout())
			}
			return nil
		}})
	}
}
func portOccupied(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
func managedState(path string, port int) (lifecycle.Status, bool, error) {
	state, err := lifecycle.Request(managementDir(), http.MethodGet, "/status")
	if err != nil {
		// An unavailable socket is not proof the process has exited (startup,
		// permissions or a changed port). Fail closed before consuming a token.
		unlock, lockErr := lifecycle.Lock(managementDir(), "instance.lock")
		if lockErr != nil {
			return state, true, fmt.Errorf("Gateway 进程仍在运行但管理接口暂不可用，请稍后重试: %w", err)
		}
		unlock()
		if portOccupied(port) {
			return state, false, fmt.Errorf("端口 %d 被未受管理的服务占用；请先停止旧版或开发进程，不会强行结束它", port)
		}
		return state, false, nil
	}
	if state.Config != path {
		return state, true, fmt.Errorf("当前 Gateway 使用 %s，与目标配置 %s 不同；请使用相同的 -f 配置管理", state.Config, path)
	}
	return state, true, nil
}
func stopManaged(path string, port int, out io.Writer) error {
	state, running, err := managedState(path, port)
	if err != nil {
		return err
	}
	if !running {
		notice(out, "完成", "本机服务已停止，配置和账号绑定已保留")
		return nil
	}
	notice(out, "进行中", "正在检查任务并停止本机服务…")
	if _, err = lifecycle.Request(managementDir(), http.MethodPost, "/stop"); err != nil {
		return err
	}
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
		_, err = lifecycle.Request(managementDir(), http.MethodGet, "/status")
		if err != nil && !portOccupied(state.Port) {
			notice(out, "完成", "本机服务已停止，配置和账号绑定已保留")
			return nil
		}
	}
	return fmt.Errorf("Gateway 未在规定时间内停止，未强制终止；请稍后重试")
}
func startManaged(path string, port int, out io.Writer) error {
	state, running, err := managedState(path, port)
	if err != nil {
		return err
	}
	if running {
		if !state.Ready {
			return fmt.Errorf("Gateway 正在启动，请稍后执行 status")
		}
		notice(out, "提示", "本机服务已运行，无需重复启动")
		detail(out, "进程 PID", state.PID)
		return nil
	}
	binary, err := managedExecutable()
	if err != nil {
		return err
	}
	logPath := filepath.Join(managementDir(), "logs", "gateway-server.log")
	if err = os.MkdirAll(filepath.Dir(logPath), 0700); err != nil {
		return err
	}
	output, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer output.Close()
	child := exec.Command(binary, "server", "-f", path)
	child.Dir = managementDir()
	child.Stdout = output
	child.Stderr = output
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	notice(out, "进行中", "正在启动本机服务，等待就绪…")
	if err = child.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	for until := time.Now().Add(45 * time.Second); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
		select {
		case <-exited:
			return fmt.Errorf("Gateway 启动失败，请查看 %s", logPath)
		default:
		}
		state, err = lifecycle.Request(managementDir(), http.MethodGet, "/status")
		if err == nil && state.PID == child.Process.Pid && state.Ready {
			notice(out, "完成", "本机服务已启动")
			detail(out, "版本", state.Version)
			detail(out, "进程 PID", state.PID)
			detail(out, "配置文件", path)
			detail(out, "服务日志", logPath)
			detail(out, "平台连接", "执行 shiphelm-gateway status 查看账号绑定及连接状态")
			return nil
		}
	}
	return fmt.Errorf("尚未确认启动完成，请执行 shiphelm-gateway status；日志：%s（请勿重复启动）", logPath)
}
