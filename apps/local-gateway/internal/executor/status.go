package executor

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// SkillInstallStatus 单个 Skill 安装状态
type SkillInstallStatus struct {
	SkillKey string `json:"skill_key"`
	Name     string `json:"name"`
	Status   string `json:"status"` // installing / success / failed / skipped
	Error    string `json:"error,omitempty"`
}

// PluginInstallStatus 单个 Plugin 安装状态
type PluginInstallStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // installing / success / failed / skipped
	Error  string `json:"error,omitempty"`
}

// MCPInstallStatus 单个 MCP 安装状态
type MCPInstallStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // installing / success / failed / skipped
	Error  string `json:"error,omitempty"`
}

// TaskStatus 任务执行状态
type TaskStatus struct {
	TaskID           string                `json:"task_id"`
	Platform         string                `json:"platform"`
	Status           string                `json:"status"`   // running / success / failed
	Stage            string                `json:"stage"`    // initializing / executing / completed
	Progress         int                   `json:"progress"` // 0-100
	StartedAt        time.Time             `json:"started_at"`
	Error            string                `json:"error"`
	SkillInstalls    []SkillInstallStatus  `json:"skill_installs,omitempty"`  // Skill 安装详情
	PluginInstalls   []PluginInstallStatus `json:"plugin_installs,omitempty"` // Plugin 安装详情
	MCPInstalls      []MCPInstallStatus    `json:"mcp_installs,omitempty"`    // MCP 安装详情
	HasNewMCP        bool                  `json:"-"`                         // 内部标记：是否有新的 MCP 需要安装（向后兼容）
	HasNewPlugin     bool                  `json:"-"`                         // 内部标记：是否有新的 Plugin 需要安装
	HasNewComponents bool                  `json:"-"`                         // 内部标记：是否有新的 MCP/Plugin/Skill 需要安装
}

// Tasks 管理所有运行中任务的状态（内存中，不持久化）
var Tasks = newTaskManager()

const (
	SessionLaunching = "launching"
	SessionAvailable = "available"

	sessionBindingMaxAge     = 30 * 24 * time.Hour
	sessionBindingMaxEntries = 200
)

// SessionBinding 记录 Codex / Claude task 与本地 AI 会话的绑定状态。
// SessionID 在平台支持时保存稳定的对话 ID，用于精确返回原对话。
type SessionBinding struct {
	TaskID     string
	Platform   string
	SessionID  string `json:",omitempty"`
	LastPrompt string `json:"last_prompt,omitempty"`
	WorkingDir string `json:"working_dir,omitempty"`
	State      string
	UpdatedAt  time.Time
}

// TaskSessions 独立于进度缓存保存 Codex / Claude 会话绑定。进度记录可清理，
// 但只要原会话仍可用，同一 task 的后续 launch 就不应创建第二个会话。
var TaskSessions = newSessionManager()

type sessionManager struct {
	mu          sync.Mutex
	sessions    map[string]SessionBinding
	storagePath string
}

func newSessionManager() *sessionManager {
	return &sessionManager{sessions: make(map[string]SessionBinding)}
}

type sessionStore struct {
	Sessions []SessionBinding `json:"sessions"`
}

// EnablePersistence 将已有 Codex / Claude 会话绑定持久化到指定文件。
// Gateway 重启后，launching 状态按 available 恢复，下一次点击会优先复用原会话。
func (sm *sessionManager) EnablePersistence(storagePath string) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	sm.storagePath = storagePath
	data, err := os.ReadFile(storagePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var stored sessionStore
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	for _, binding := range stored.Sessions {
		if binding.TaskID == "" || binding.Platform == "" {
			continue
		}
		if binding.State == SessionLaunching {
			binding.State = SessionAvailable
		}
		if binding.UpdatedAt.IsZero() {
			binding.UpdatedAt = time.Now()
		}
		sm.sessions[sessionKey(binding.TaskID, binding.Platform)] = binding
	}
	sm.pruneLocked(time.Now())
	sm.persistLocked()
	return nil
}

func sessionKey(taskID, platform string) string {
	return taskID + "\x00" + platform
}

// Reserve 原子预留首次启动权。reserved=false 表示已有启动中或可用会话。
func (sm *sessionManager) Reserve(taskID, platform string) (binding SessionBinding, reserved bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if current, ok := sm.sessions[key]; ok {
		return current, false
	}
	binding = SessionBinding{
		TaskID:    taskID,
		Platform:  platform,
		State:     SessionLaunching,
		UpdatedAt: time.Now(),
	}
	sm.sessions[key] = binding
	sm.persistLocked()
	return binding, true
}

// ReserveFrom 为新的执行 task 复用历史 task 的平台会话，并原子预留本次续执行权。
// 新旧 task 各自保留绑定，因此执行中“返回会话”和后续再次执行都能按各自 task ID 定位。
func (sm *sessionManager) ReserveFrom(taskID, sourceTaskID, platform string) (binding SessionBinding, reserved bool, sourceFound bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if current, ok := sm.sessions[key]; ok {
		return current, false, true
	}
	source, ok := sm.sessions[sessionKey(sourceTaskID, platform)]
	if !ok {
		return SessionBinding{}, false, false
	}
	binding = source
	binding.TaskID = taskID
	binding.State = SessionLaunching
	binding.UpdatedAt = time.Now()
	sm.sessions[key] = binding
	sm.persistLocked()
	return binding, true, true
}

func (sm *sessionManager) MarkAvailable(taskID, platform string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if binding, ok := sm.sessions[key]; ok {
		binding.State = SessionAvailable
		binding.UpdatedAt = time.Now()
		sm.sessions[key] = binding
		sm.persistLocked()
	}
}

// SetSessionID 保存平台返回或解析出的稳定会话 ID。
func (sm *sessionManager) SetSessionID(taskID, platform, sessionID string) {
	if sessionID == "" {
		return
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if binding, ok := sm.sessions[key]; ok {
		binding.SessionID = sessionID
		binding.UpdatedAt = time.Now()
		sm.sessions[key] = binding
		sm.persistLocked()
	}
}

// SetPrompt 保存首次成功拉起会话时实际注入的完整 prompt。
// 再次执行必须复用该快照，不能用当前输入框内容重新组装。
func (sm *sessionManager) SetPrompt(taskID, platform, prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if binding, ok := sm.sessions[key]; ok {
		binding.LastPrompt = prompt
		binding.UpdatedAt = time.Now()
		sm.sessions[key] = binding
		sm.persistLocked()
	}
}

// SetWorkingDir 保存首次启动使用的工作目录，供尚未生成会话 ID 时恢复原草稿。
func (sm *sessionManager) SetWorkingDir(taskID, platform, workingDir string) {
	workingDir = strings.TrimSpace(workingDir)
	if workingDir == "" {
		return
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(taskID, platform)
	if binding, ok := sm.sessions[key]; ok {
		binding.WorkingDir = workingDir
		binding.UpdatedAt = time.Now()
		sm.sessions[key] = binding
		sm.persistLocked()
	}
}

// Restart 将调用方观察到的失效会话原子切回 launching。只有首个仍持有
// 当前 binding 的请求能获得重启权，避免并发聚焦失败后拉起多个新会话。
func (sm *sessionManager) Restart(observed SessionBinding) bool {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	key := sessionKey(observed.TaskID, observed.Platform)
	current, ok := sm.sessions[key]
	if !ok || current.State != observed.State || !current.UpdatedAt.Equal(observed.UpdatedAt) {
		return false
	}
	current.State = SessionLaunching
	current.UpdatedAt = time.Now()
	sm.sessions[key] = current
	sm.persistLocked()
	return true
}

func (sm *sessionManager) Release(taskID, platform string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	delete(sm.sessions, sessionKey(taskID, platform))
	sm.persistLocked()
}

func (sm *sessionManager) Get(taskID, platform string) (SessionBinding, bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	binding, ok := sm.sessions[sessionKey(taskID, platform)]
	return binding, ok
}

func (sm *sessionManager) persistLocked() {
	if sm.storagePath == "" {
		return
	}
	sm.pruneLocked(time.Now())
	bindings := make([]SessionBinding, 0, len(sm.sessions))
	for _, binding := range sm.sessions {
		bindings = append(bindings, binding)
	}
	data, err := json.MarshalIndent(sessionStore{Sessions: bindings}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(sm.storagePath), 0700); err != nil {
		return
	}
	tempPath := sm.storagePath + ".tmp"
	if err := os.WriteFile(tempPath, data, 0600); err != nil {
		return
	}
	_ = os.Rename(tempPath, sm.storagePath)
}

// pruneLocked 限制完整 prompt 快照的本地保留时间和数量。调用方必须持有 sm.mu。
func (sm *sessionManager) pruneLocked(now time.Time) {
	cutoff := now.Add(-sessionBindingMaxAge)
	for key, binding := range sm.sessions {
		if !binding.UpdatedAt.IsZero() && binding.UpdatedAt.Before(cutoff) {
			delete(sm.sessions, key)
		}
	}
	if len(sm.sessions) <= sessionBindingMaxEntries {
		return
	}
	type entry struct {
		key       string
		updatedAt time.Time
	}
	entries := make([]entry, 0, len(sm.sessions))
	for key, binding := range sm.sessions {
		entries = append(entries, entry{key: key, updatedAt: binding.UpdatedAt})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].updatedAt.After(entries[j].updatedAt)
	})
	for _, stale := range entries[sessionBindingMaxEntries:] {
		delete(sm.sessions, stale.key)
	}
}

type taskManager struct {
	mu              sync.RWMutex
	tasks           map[string]*TaskStatus
	cleanupInterval time.Duration
}

func newTaskManager() *taskManager {
	tm := &taskManager{
		tasks:           make(map[string]*TaskStatus),
		cleanupInterval: 30 * time.Minute,
	}
	go tm.cleanupLoop()
	return tm
}

func (tm *taskManager) Set(taskID string, status *TaskStatus) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	status.StartedAt = time.Now()
	tm.tasks[taskID] = status
}

func (tm *taskManager) Update(taskID string, update func(*TaskStatus)) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if t, ok := tm.tasks[taskID]; ok {
		update(t)
	}
}

func (tm *taskManager) Get(taskID string) *TaskStatus {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.tasks[taskID]
}

func (tm *taskManager) MarkSuccess(taskID string) {
	tm.Update(taskID, func(t *TaskStatus) {
		t.Status = "success"
		t.Stage = "completed"
		t.Progress = 100
	})
}

func (tm *taskManager) MarkFailed(taskID string, errMsg string) {
	tm.Update(taskID, func(t *TaskStatus) {
		t.Status = "failed"
		t.Error = errMsg
	})
}

func (tm *taskManager) SetStage(taskID string, stage string, progress int) {
	tm.Update(taskID, func(t *TaskStatus) {
		t.Stage = stage
		t.Progress = progress
	})
}

func (tm *taskManager) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		tm.cleanup()
	}
}

func (tm *taskManager) cleanup() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	now := time.Now()
	for id, t := range tm.tasks {
		if t.Status == "success" || t.Status == "failed" {
			if now.Sub(t.StartedAt) > tm.cleanupInterval {
				delete(tm.tasks, id)
			}
		}
	}
}
