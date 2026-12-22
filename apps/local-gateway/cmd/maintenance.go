package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{Use: "maintenance-worker directory", Hidden: true, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error { return runMaintenance(args[0]) }})
	var enabled bool
	auto := &cobra.Command{Use: "autostart", Short: "设置登录电脑后启动本机连接（不重启运行中的服务）", RunE: func(cmd *cobra.Command, _ []string) error {
		if err := maintenance.SetAutostart(enabled); err != nil {
			return err
		}
		if enabled {
			notice(cmd.OutOrStdout(), "完成", "已开启登录启动，下次登录电脑时自动启动本机服务")
		} else {
			notice(cmd.OutOrStdout(), "完成", "已关闭登录启动")
		}
		detail(cmd.OutOrStdout(), "当前服务", "保持现状；此设置不会启动或停止正在运行的服务")
		return nil
	}}
	auto.Flags().BoolVar(&enabled, "enable", true, "开启登录启动，关闭使用 --enable=false")
	serviceCmd.AddCommand(auto)
}
func runMaintenance(work string) (result error) {
	dir := managementDir()
	if filepath.Dir(work) != dir || !strings.HasPrefix(filepath.Base(work), "maintenance-") {
		return errors.New("invalid worker directory")
	}
	job := maintenance.Load(dir)
	if job == nil || job.ID != filepath.Base(work) {
		return errors.New("maintenance job no longer current")
	}
	unlock, err := lifecycle.Lock(dir, "maintenance-worker.lock")
	if err != nil {
		return err
	}
	defer unlock()
	maintenance.LogJob(os.Stderr, *job)
	defer func() {
		if failure := recover(); failure != nil {
			result = fmt.Errorf("维护过程异常，请重新检测：%v", failure)
		}
		if result != nil {
			job.Status = "failed"
			job.Error = result.Error()
		} else {
			job.Status = "success"
			job.Stage = "completed"
		}
		if e := maintenance.Save(dir, *job); e != nil {
			result = errors.Join(result, e)
			job.Status = "failed"
			job.Error = fmt.Sprintf("无法保存维护结果：%v", result)
		}
		maintenance.LogJob(os.Stderr, *job)
		// Keep binary backup for support, but never retain a binding credential or worker executable.
		_ = os.Remove(filepath.Join(work, "request.json"))
		_ = os.Remove(filepath.Join(work, "worker"))
		_ = os.Remove(filepath.Join(work, "new"))
	}()
	data, err := os.ReadFile(filepath.Join(work, "request.json"))
	if err != nil {
		return err
	}
	var req maintenance.Request
	if err = json.Unmarshal(data, &req); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(work, "request.json"))
	if req.Action == "autostart" {
		return maintenance.SetAutostart(req.Enabled)
	}
	path, cfg, err := managementConfig()
	if err != nil {
		return fmt.Errorf("请先完成安装：%w", err)
	}
	state, running, err := managedState(path, cfg.Port)
	if err != nil {
		return err
	}
	if running && strings.TrimRight(state.Backend, "/") != strings.TrimRight(cfg.BackendURL, "/") {
		return errors.New("运行环境与安装环境不同，请先检查配置")
	}
	installed := filepath.Join(homeDir(), ".local/bin/codriver-gateway")
	originalExecutable := managedExecutable
	managedExecutable = func() (string, error) { return installed, nil }
	defer func() { managedExecutable = originalExecutable }()
	phase := func(stage string) {
		job.Stage = stage
		maintenance.LogJob(os.Stderr, *job)
		if e := maintenance.Save(dir, *job); e != nil {
			notice(os.Stderr, "失败", "无法保存维护进度：%v", e)
		}
	}
	if err = os.Mkdir(filepath.Join(dir, "install.lock"), 0700); err != nil {
		return errors.New("另一安装或更新正在进行")
	}
	defer os.Remove(filepath.Join(dir, "install.lock"))
	ownerFile := filepath.Join(dir, "install.lock", "maintenance-owner")
	if err = os.WriteFile(ownerFile, []byte(job.ID), 0600); err != nil {
		return err
	}
	defer os.Remove(ownerFile)
	operationUnlock, err := lifecycle.Lock(dir, "operation.lock")
	if err != nil {
		return err
	}
	defer operationUnlock()
	defer func() { _, _ = lifecycle.Request(dir, http.MethodPost, "/resume") }()
	wait := func() error {
		phase("waiting")
		if !running {
			return nil
		}
		for until := time.Now().Add(24 * time.Hour); time.Now().Before(until); time.Sleep(time.Second) {
			if maintenance.Cancelled(dir, job.ID) {
				return errors.New("已取消等待，原服务继续运行")
			}
			_, e := lifecycle.Request(dir, http.MethodPost, "/drain")
			if e == nil {
				return nil
			}
			var busy *lifecycle.ResponseError
			if !errors.As(e, &busy) || busy.Code != http.StatusConflict {
				return e
			}
		}
		return errors.New("等待超过一天，已恢复接收任务，请重新更新")
	}
	stop := func() error {
		if e := maintenance.BeginStop(dir, job); e != nil {
			return e
		}
		maintenance.LogJob(os.Stderr, *job)
		return stopManaged(path, cfg.Port, io.Discard)
	}
	start := func() error { phase("restarting"); return startManaged(path, cfg.Port, io.Discard) }
	switch req.Action {
	case "switch_environment":
		return switchGatewayEnvironment(req, job, work, path, cfg, running, phase)
	case "stop", "restart":
		if err = wait(); err != nil {
			return err
		}
		if err = stop(); err != nil {
			return err
		}
		if req.Action == "restart" {
			return start()
		}
		return nil
	case "bind":
		if strings.TrimRight(req.Backend, "/") != strings.TrimRight(cfg.BackendURL, "/") {
			return errors.New("账号所属平台与本机配置不一致，未使用连接凭证")
		}
		if req.Token == "" {
			return errors.New("连接凭证缺失，请重新连接")
		}
		if running {
			if _, err = lifecycle.Request(dir, http.MethodPost, "/prepare"); err != nil {
				return fmt.Errorf("请在任务完成后再连接账号：%w", err)
			}
		}
		phase("binding")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err = exchangeBinding(ctx, cfg.BackendURL, req.Backend, req.Token); err != nil {
			return err
		}
		if err = stop(); err == nil {
			err = start()
		}
		if err != nil {
			return fmt.Errorf("账号连接已保存，无需再次绑定；启动未完成：%w", err)
		}
		return nil
	case "update":
		newPath := filepath.Join(work, "new")
		backup := filepath.Join(work, "previous")
		return maintenance.RunTransaction(maintenance.Transaction{
			Download: func() error {
				phase("downloading")
				info, e := client.NewBackendClient(cfg.BackendURL, 10*time.Second).GetLatestVersion(context.Background())
				if e != nil {
					return e
				}
				if info == nil || info.LatestVersion == "" {
					return errors.New("平台尚未配置目标版本，请使用安装入口")
				}
				job.Version = strings.TrimPrefix(info.LatestVersion, "v")
				return fetchMaintenanceRelease(info.DownloadDir, job.Version, newPath)
			},
			Wait:    wait,
			Backup:  func() error { return copyMaintenanceFile(installed, backup) },
			Stop:    stop,
			Replace: func() error { phase("installing"); return copyMaintenanceFile(newPath, installed) },
			Start:   start,
			Verify: func() error {
				phase("verifying")
				s, e := lifecycle.Request(dir, http.MethodGet, "/status")
				if e != nil {
					return e
				}
				if !s.Ready || strings.TrimPrefix(s.Version, "v") != job.Version || s.Config != path {
					return errors.New("新版本启动验证未通过")
				}
				return nil
			},
			Restore: func() error {
				phase("restoring")
				if e := stopManaged(path, cfg.Port, io.Discard); e != nil {
					return e
				}
				if e := copyMaintenanceFile(backup, installed); e != nil {
					return e
				}
				return startManaged(path, cfg.Port, io.Discard)
			},
		})
	}
	return errors.New("unsupported maintenance action")
}
func copyMaintenanceFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(target), ".gateway-copy-")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(0700)
	}
	if err == nil {
		err = out.Sync()
	}
	err = errors.Join(err, out.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

var fetchMaintenanceRelease = downloadRelease

func downloadRelease(base, target, destination string) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("平台尚未配置 HTTPS 更新目录，请使用兼容安装入口")
	}
	binaryURL := strings.TrimRight(base, "/") + "/codriver-gateway-" + runtime.GOOS + "-" + runtime.GOARCH
	fetch := func(address string, limit int64) ([]byte, error) {
		client := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 || req.URL.Scheme != "https" || req.URL.Host != u.Host {
				return errors.New("更新包重定向不可信")
			}
			return nil
		}}
		resp, e := client.Get(address)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("获取更新包失败（HTTP %d），请使用兼容安装入口", resp.StatusCode)
		}
		data, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if int64(len(data)) > limit {
			return nil, errors.New("发布文件过大")
		}
		return data, e
	}
	body, err := fetch(binaryURL, 256<<20)
	if err != nil {
		return err
	}
	if err = os.WriteFile(destination, body, 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, destination, "version").Output()
	if err != nil {
		return fmt.Errorf("新程序无法在此电脑运行：%w", err)
	}
	fields := strings.Fields(string(output))
	if len(fields) == 0 || strings.TrimPrefix(fields[0], "v") != target {
		return errors.New("安装包版本与目标版本不一致，旧服务未停止")
	}
	return nil
}
