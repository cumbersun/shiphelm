/**
 * @file apps/local-gateway/internal/conversation/provider/adapter.go
 * @module local-gateway/conversation/provider
 * @description Provider Adapter 公共接口、统一事件、进程句柄与 JSONL CLI 实现。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type Capability struct {
	PermissionModes []string
	Installed       bool
	Version         string
	Protocol        string
}

type ModelCatalog struct {
	Models []protocol.Model
	Source string
}

type SinkEvent struct {
	EventType protocol.EventType
	Name      protocol.EventName
	Data      json.RawMessage
	EmittedAt time.Time
}

type EventSink interface {
	Emit(context.Context, SinkEvent) error
}

type RunResult struct {
	CompletionConfirmed bool
	CleanupError        string
	FailureCode         string
	ExitCode            int
	FinalText           string
	ProviderSessionID   string
	ResumeRejected      bool
	SemanticActivity    bool
	Err                 error
}

type processState struct {
	codexStopped atomic.Bool
	workspace    string
	claude       *claudeProcess
	cursor       *cursorProcess
	cmd          *exec.Cmd
	processDone  chan struct{}
	stopOnce     sync.Once
	stdin        io.WriteCloser
	stdinMu      sync.Mutex
	stdinOnce    sync.Once
	threadID     string
	turnID       string
	textItems    map[string]string // Owned by the stdout reader, scoped to this Run.
}

type ProcessHandle struct {
	PID                int
	PGID               int
	StartedAt          time.Time
	ExecutableIdentity string
	Done               <-chan RunResult
	state              *processState
}

type ProviderAdapter interface {
	Probe(context.Context) (Capability, error)
	ListModels(context.Context) (ModelCatalog, error)
	Start(context.Context, RunInput, EventSink) (ProcessHandle, error)
	Resume(context.Context, RunInput, string, EventSink) (ProcessHandle, error)
	Stop(context.Context, ProcessHandle) error
}

type CommandFactory func(RunInput) (Invocation, []string, error)

type JSONLAdapter struct {
	provider Name
	factory  CommandFactory
}

// NewAdapter returns the production CLI adapter without shell expansion.
func NewAdapter(name Name) (ProviderAdapter, error) {
	if _, err := Spec(name); err != nil {
		return nil, err
	}
	factory := func(input RunInput) (Invocation, []string, error) {
		invocation, err := BuildInvocation(input)
		return invocation, nil, err
	}
	if name == Codex {
		return newCodexAdapter(factory), nil
	}
	if name == Cursor {
		return newCursorAdapter(factory), nil
	}
	return newClaudeAdapter(factory), nil
}

func NewJSONLAdapter(name Name, factory CommandFactory) *JSONLAdapter {
	return &JSONLAdapter{provider: name, factory: factory}
}

func (a *JSONLAdapter) Probe(ctx context.Context) (Capability, error) {
	spec, err := Spec(a.provider)
	if err != nil {
		return Capability{}, err
	}
	path, err := exec.LookPath(spec.Binary)
	if err != nil {
		return Capability{}, err
	}
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	return Capability{Installed: err == nil, Version: strings.TrimSpace(string(out)), Protocol: "stream-json"}, err
}

func (a *JSONLAdapter) ListModels(ctx context.Context) (ModelCatalog, error) {
	return ProbeModels(ctx, a.provider)
}

func (a *JSONLAdapter) Start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	return a.start(ctx, input, sink)
}

func (a *JSONLAdapter) Resume(ctx context.Context, input RunInput, sessionID string, sink EventSink) (ProcessHandle, error) {
	input.SessionID = sessionID
	return a.start(ctx, input, sink)
}

func (a *JSONLAdapter) start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	invocation, extraEnv, err := a.factory(input)
	if err != nil {
		return ProcessHandle{}, err
	}
	path, err := exec.LookPath(invocation.Binary)
	if err != nil {
		return ProcessHandle{}, err
	}
	cmd := exec.CommandContext(ctx, path, invocation.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = providerEnvironment(a.provider, extraEnv)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	if err := cmd.Start(); err != nil {
		return ProcessHandle{}, err
	}
	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ProcessHandle{}, err
	}
	identity, err := executableIdentity(path)
	if err != nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		_ = cmd.Wait()
		return ProcessHandle{}, err
	}
	resultCh := make(chan RunResult, 1)
	state := &processState{cmd: cmd, processDone: make(chan struct{})}
	handle := ProcessHandle{PID: cmd.Process.Pid, PGID: pgid, StartedAt: time.Now().UTC(), ExecutableIdentity: identity, Done: resultCh, state: state}
	threadIDs := make(chan string, 1)
	go writeProviderInput(a.provider, stdin, input, threadIDs)
	go a.collect(ctx, stdout, stderr, sink, state, resultCh, threadIDs)
	return handle, nil
}

func providerEnvironment(name Name, extra []string) []string {
	env := make([]string, 0, len(os.Environ())+len(extra))
	for _, item := range os.Environ() {
		if name == Claude && (strings.HasPrefix(item, "CLAUDE_CODE_SESSION_ID=") || strings.HasPrefix(item, "CLAUDECODE=") || strings.HasPrefix(item, "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=")) {
			continue
		}
		env = append(env, item)
	}
	env = append(env, extra...)
	if name == Claude {
		env = append(env, "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1")
	}
	return env
}

func writeProviderInput(name Name, stdin io.WriteCloser, input RunInput, threadIDs <-chan string) {
	defer stdin.Close()
	if name == Codex {
		writeRPC := func(id int, method string, params any) bool {
			payload, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
			if err != nil {
				return false
			}
			_, err = fmt.Fprintf(stdin, "%s\n", payload)
			return err == nil
		}
		if !writeRPC(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "gate-codriver", "version": "1"}}) {
			return
		}
		method := "thread/start"
		params := map[string]any{"cwd": input.Workspace}
		if input.SessionID != "" {
			method = "thread/resume"
			params = map[string]any{"threadId": input.SessionID}
		}
		if input.Model != "" {
			params["model"] = input.Model
		}
		if !writeRPC(2, method, params) {
			return
		}
		select {
		case threadID := <-threadIDs:
			_ = writeRPC(3, "turn/start", map[string]any{"threadId": threadID, "input": []map[string]string{{"type": "text", "text": input.Prompt}}})
		case <-time.After(15 * time.Second):
		}
		return
	}
	if name == Claude {
		payload, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []map[string]string{{"type": "text", "text": input.Prompt}}}})
		_, _ = fmt.Fprintf(stdin, "%s\n", payload)
		return
	}
	_, _ = io.WriteString(stdin, input.Prompt+"\n")
}

func executableIdentity(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(digest.Sum(nil)), nil
}
