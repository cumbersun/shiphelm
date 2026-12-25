package maintenance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/lifecycle"
)

type Job struct {
	Backend   string    `json:"backend_url,omitempty"`
	GatewayID string    `json:"gateway_id,omitempty"`
	ID        string    `json:"task_id"`
	Action    string    `json:"action"`
	Status    string    `json:"status"`
	Stage     string    `json:"stage"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version,omitempty"`
}
type Request struct {
	Origin    string `json:"origin,omitempty"`
	GatewayID string `json:"gateway_id,omitempty"`
	Action    string `json:"action"`
	Token     string `json:"token,omitempty"`
	Backend   string `json:"backend,omitempty"`
	Enabled   bool   `json:"enabled,omitempty"`
}

func Dir() string { home, _ := os.UserHomeDir(); return filepath.Join(home, ".shiphelm-gateway") }
func Save(dir string, job Job) error {
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "maintenance.json")
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func Load(dir string) *Job {
	data, err := os.ReadFile(filepath.Join(dir, "maintenance.json"))
	if err != nil {
		return nil
	}
	var job Job
	if json.Unmarshal(data, &job) != nil {
		return nil
	}
	return &job
}

// Only a wait may be cancelled; after stop/replacement the worker must finish recovery.
func Cancel(dir string) error {
	unlock, err := lifecycle.Lock(dir, "maintenance-transition.lock")
	if err != nil {
		return err
	}
	defer unlock()
	job := Load(dir)
	if job == nil || job.Status != "running" || job.Stage != "waiting" {
		return errors.New("当前步骤不可取消")
	}
	return os.WriteFile(filepath.Join(dir, "maintenance.cancel"), []byte(job.ID), 0600)
}
func Cancelled(dir, id string) bool {
	b, _ := os.ReadFile(filepath.Join(dir, "maintenance.cancel"))
	return string(b) == id
}
func Start(req Request) (*Job, error) {
	switch req.Action {
	case "update", "restart", "stop", "bind", "autostart", "switch_environment":
	default:
		return nil, errors.New("不支持的操作")
	}
	dir := Dir()
	unlock, err := lifecycle.Lock(dir, "maintenance-launch.lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	if job := inspectLocked(dir); job != nil && job.Status == "running" {
		if job.Action != req.Action || req.Action == "switch_environment" {
			return nil, errors.New("另一个维护操作正在进行，请等待完成")
		}
		return job, nil
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(dir, "maintenance-")
	if err != nil {
		return nil, err
	}
	launched := false
	defer func() {
		if !launched {
			_ = os.RemoveAll(work)
		}
	}()
	// Run an independent copy so replacing the installed executable cannot kill the updater.
	data, err := os.ReadFile(exe)
	if err != nil {
		return nil, err
	}
	worker := filepath.Join(work, "worker")
	if err = os.WriteFile(worker, data, 0700); err != nil {
		return nil, err
	}
	body, _ := json.Marshal(req)
	if err = os.WriteFile(filepath.Join(work, "request.json"), body, 0600); err != nil {
		return nil, err
	}
	job := &Job{Backend: req.Backend, ID: filepath.Base(work), Action: req.Action, Status: "running", Stage: "preparing", StartedAt: time.Now()}
	if err = Save(dir, *job); err != nil {
		return nil, err
	}
	log, err := os.OpenFile(filepath.Join(dir, "maintenance.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		job.Status = "failed"
		job.Error = "无法创建维护日志，请检查本机目录权限"
		_ = Save(dir, *job)
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(worker, "maintenance-worker", work)
	cmd.Dir = dir
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		job.Status = "failed"
		job.Error = fmt.Sprint(err)
		_ = Save(dir, *job)
		return nil, err
	}
	launched = true
	go func() { _ = cmd.Wait() }()
	return job, nil
}

func BeginStop(dir string, job *Job) error {
	unlock, err := lifecycle.Lock(dir, "maintenance-transition.lock")
	if err != nil {
		return err
	}
	defer unlock()
	if Cancelled(dir, job.ID) {
		return errors.New("已取消等待，原服务继续运行")
	}
	job.Stage = "stopping"
	return Save(dir, *job)
}

// Inspect recovers status after a crash under the same launch lock used by Start.
// The OS worker lock, not a stale PID, proves that no worker is still running.
func Inspect(dir string) *Job {
	unlock, err := lifecycle.Lock(dir, "maintenance-launch.lock")
	if err != nil {
		return Load(dir)
	}
	defer unlock()
	return inspectLocked(dir)
}
func inspectLocked(dir string) *Job {
	job := Load(dir)
	if job == nil || job.Status != "running" || time.Since(job.StartedAt) < 10*time.Second {
		return job
	}
	unlock, err := lifecycle.Lock(dir, "maintenance-worker.lock")
	if err != nil {
		return job
	}
	defer unlock()
	job.Status = "failed"
	job.Error = "维护进程意外退出，请重新检测后重试；原版本备份已保留"
	if err := Save(dir, *job); err != nil {
		return job
	}
	lock := filepath.Join(dir, "install.lock")
	owner, _ := os.ReadFile(filepath.Join(lock, "maintenance-owner"))
	if string(owner) == job.ID {
		_ = os.Remove(filepath.Join(lock, "maintenance-owner"))
		_ = os.Remove(lock)
	}
	// Reject any path traversal in a damaged job file.
	if filepath.Base(job.ID) == job.ID && job.ID != "." && job.ID != ".." {
		for _, name := range []string{"request.json", "worker", "new"} {
			_ = os.Remove(filepath.Join(dir, job.ID, name))
		}
	}
	return job
}
