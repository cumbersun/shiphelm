package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/skillcache"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Cursor uses native per-process approval modes; remaining ACP requests stay manual.
type cursorAdapter struct {
	factory        CommandFactory
	manualMCP      bool
	startupTimeout time.Duration
}

func newCursorAdapter(factory CommandFactory) *cursorAdapter { return &cursorAdapter{factory: factory} }
func (a *cursorAdapter) Probe(ctx context.Context) (Capability, error) {
	capability, err := probeInstallation(ctx, Cursor, "acp_stdio")
	capability.PermissionModes = []string{"ask"}
	if err == nil && capability.Installed {
		if path, resolveErr := resolveProviderExecutable(ctx, Cursor); resolveErr == nil {
			if help, helpErr := exec.CommandContext(ctx, path, "--help").Output(); helpErr == nil {
				capability.PermissionModes = cursorPermissionModes(string(help))
			}
		}
	}
	return capability, err
}

func (a *cursorAdapter) ListModels(ctx context.Context) (ModelCatalog, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return ModelCatalog{}, err
	}
	models := make(chan ModelCatalog, 1)
	h, err := a.start(ctx, RunInput{Provider: Cursor, Workspace: home}, nil, models)
	if err != nil {
		return ModelCatalog{}, err
	}
	select {
	case r := <-h.Done:
		if r.Err != nil {
			return ModelCatalog{}, cursorProbeFailure(ctx, r.Err, "acp_probe_failed")
		}
		select {
		case m := <-models:
			return m, nil
		default:
			return ModelCatalog{}, errors.New("Cursor model catalog unavailable")
		}
	case <-ctx.Done():
		return ModelCatalog{}, ctx.Err()
	}
}
func (a *cursorAdapter) Start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	input.SessionID = ""
	return a.start(ctx, input, sink, nil)
}
func (a *cursorAdapter) Resume(ctx context.Context, input RunInput, id string, sink EventSink) (ProcessHandle, error) {
	input.SessionID = id
	return a.start(ctx, input, sink, nil)
}
func (a *cursorAdapter) start(ctx context.Context, input RunInput, sink EventSink, models chan<- ModelCatalog) (ProcessHandle, error) {
	if _, err := protocol.NormalizePermissionMode(input.PermissionMode); err != nil {
		return ProcessHandle{}, err
	}
	if len(input.ImagePaths) > 0 {
		return ProcessHandle{}, errors.New("Cursor 暂不支持图片")
	}
	inv, env, err := a.factory(input)
	if err != nil {
		return ProcessHandle{}, err
	}
	if a.manualMCP && models == nil {
		for _, item := range env {
			if strings.HasPrefix(item, "CURSOR_CONFIG_DIR=") {
				input.ManualMCPServers, err = cursorManualMCPServers(filepath.Join(strings.TrimPrefix(item, "CURSOR_CONFIG_DIR="), "mcp.json"), input.Workspace)
				if err != nil {
					return ProcessHandle{}, err
				}
			}
		}
	}
	path := inv.Binary
	if path == "cursor-agent" {
		path, err = resolveProviderExecutable(ctx, Cursor)
	} else {
		path, err = exec.LookPath(path)
	}
	if err != nil {
		return ProcessHandle{}, err
	}
	cmd := exec.CommandContext(ctx, path, inv.Args...)
	cmd.Dir = input.Workspace
	cmd.Env = providerEnvironment(Cursor, env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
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
	identity, err := executableIdentity(path)
	if err != nil {
		return ProcessHandle{}, err
	}
	if err = cmd.Start(); err != nil {
		return ProcessHandle{}, err
	}
	state := &processState{cmd: cmd, stdin: stdin, processDone: make(chan struct{}), cursor: &cursorProcess{}}
	result := make(chan RunResult, 1)
	h := ProcessHandle{PID: cmd.Process.Pid, PGID: cmd.Process.Pid, StartedAt: time.Now().UTC(), ExecutableIdentity: identity, Done: result, state: state}
	go a.run(ctx, input, sink, stdout, stderr, state, result, models)
	return h, nil
}

// Protected separately from the transport lock: no callback can approve after Stop.
type cursorProcess struct {
	mu      sync.Mutex
	session string
	stopped atomic.Bool
	cancel  context.CancelFunc
}

func (a *cursorAdapter) run(parent context.Context, input RunInput, sink EventSink, stdout, stderr io.Reader, state *processState, results chan<- RunResult, models chan<- ModelCatalog) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cp := state.cursor
	cp.mu.Lock()
	cp.cancel = cancel
	if cp.stopped.Load() {
		cancel()
	}
	cp.mu.Unlock()
	var workers sync.WaitGroup
	stderrDone := make(chan struct{})
	stderrTail := &cursorStderrTail{}
	go func() { defer close(stderrDone); _, _ = io.Copy(stderrTail, stderr) }()
	result := RunResult{}
	phase := 1
	terminal := false
	protocolComplete := false
	started := false
	tools := map[string]map[string]any{}
	completed := map[string]bool{}
	startupTimeout := a.startupTimeout
	if startupTimeout <= 0 {
		startupTimeout = 90 * time.Second
	}
	startupExpired := make(chan struct{})
	timer := time.AfterFunc(startupTimeout, func() {
		close(startupExpired)
		_ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGKILL)
	})
	defer timer.Stop()
	send := func(id int, method string, p any) {
		if err := codexWriteRPC(state, id, method, p); err != nil {
			result.Err = err
			terminal = true
		}
	}
	send(1, "initialize", map[string]any{"protocolVersion": 1, "clientInfo": map[string]any{"name": "gate-codriver", "version": "1"}, "clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false}})
	scanner := newCodexFrameReader(stdout)
	for !terminal && scanner.Scan() {
		// Stop wins over provider output already queued on stdout, including a
		// late end_turn after a cancelled approval or interaction.
		if cp.stopped.Load() {
			result.Err = context.Canceled
			break
		}
		var raw map[string]any
		if json.Unmarshal(scanner.Bytes(), &raw) != nil {
			result.Err = errors.New("Cursor ACP invalid JSON")
			break
		}
		method, _ := raw["method"].(string)
		p, _ := raw["params"].(map[string]any)
		if cursorExtensionMethod(method) {
			if !started || (p["sessionId"] != nil && p["sessionId"] != result.ProviderSessionID) {
				if raw["id"] != nil {
					_ = codexWriteResponse(state, raw["id"], map[string]any{"outcome": InteractionResponse{Outcome: "cancelled"}})
				}
				continue
			}
			ext, details, err := parseCursorExtension(method, p)
			if err != nil {
				if raw["id"] != nil {
					_ = codexWriteError(state, raw["id"], -32602, err.Error())
				}
				continue
			}
			result.SemanticActivity = true
			if cursorInteractive(method) {
				if raw["id"] != nil {
					workers.Add(1)
					go func(request map[string]any, details map[string]any) {
						defer workers.Done()
						cursorInteraction(ctx, input, state, request, details)
					}(raw, details)
				}
			} else if err := cursorProgress(ctx, sink, state, raw, ext, details); err != nil {
				result.Err = err
				terminal = true
			}
			continue
		}
		if method != "" && raw["id"] != nil {
			if method != "session/request_permission" {
				_ = codexWriteError(state, raw["id"], -32601, "Cursor does not support this interaction")
				result.Err = fmt.Errorf("Cursor 暂不支持交互 %s，请在 Cursor 中处理", method)
				break
			}
			if !started || p["sessionId"] != result.ProviderSessionID {
				_ = codexWriteResponse(state, raw["id"], map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
				continue
			}
			workers.Add(1)
			go func(request map[string]any) { defer workers.Done(); cursorApproval(ctx, input, state, request) }(raw)
			continue
		}
		if method == "session/update" {
			if !started || p["sessionId"] != result.ProviderSessionID {
				continue
			}
			update, _ := p["update"].(map[string]any)
			switch update["sessionUpdate"] {
			case "agent_message_chunk":
				content, _ := update["content"].(map[string]any)
				text, _ := content["text"].(string)
				if text != "" {
					result.SemanticActivity = true
					result.FinalText += text
					for len(text) > 0 {
						chunk, _ := boundedContent(text)
						if err := emitCursor(ctx, sink, protocol.EventText, protocol.EventTextDelta, map[string]any{"content": chunk}); err != nil {
							result.Err = err
							terminal = true
							break
						}
						text = text[len(chunk):]
					}
				}
			case "tool_call", "tool_call_update":
				id, _ := update["toolCallId"].(string)
				if id == "" {
					continue
				}
				item := tools[id]
				first := item == nil
				if first {
					// Text before a tool belongs to the process timeline. Only the
					// trailing assistant text is the final answer persisted by the platform.
					result.FinalText = ""
					item = map[string]any{}
					tools[id] = item
				}
				for k, v := range update {
					item[k] = v
				}
				result.SemanticActivity = true
				if first {
					data := cursorToolEvent(item, false)
					if err := emitCursor(ctx, sink, protocol.EventToolUse, protocol.EventToolUseStarted, data); err != nil {
						result.Err = err
						terminal = true
					}
				}
				if (item["status"] == "completed" || item["status"] == "failed") && !completed[id] {
					completed[id] = true
					if err := emitCursor(ctx, sink, protocol.EventToolResult, protocol.EventToolResultCompleted, cursorToolEvent(item, true)); err != nil {
						result.Err = err
						terminal = true
					}
				}
			}
			continue
		}
		if raw["id"] == nil || rpcID(raw["id"]) != phase {
			continue
		}
		if err := codexRPCError(raw); err != nil {
			if phase == 3 && input.SessionID != "" && !started {
				object, _ := raw["error"].(map[string]any)
				data, _ := object["data"].(map[string]any)
				result.ResumeRejected = object["code"] == float64(-32602) && data["message"] == fmt.Sprintf("Session \"%s\" not found", input.SessionID)
			}
			result.FailureCode = providerExecutionFailureCategory(err.Error())
			result.Err = fmt.Errorf("Cursor ACP: %s", sanitizeProviderDiagnostic(err.Error()))
			break
		}
		r, _ := raw["result"].(map[string]any)
		switch phase {
		case 1:
			caps, _ := r["agentCapabilities"].(map[string]any)
			if r["protocolVersion"] != float64(1) || (input.SessionID != "" && caps["loadSession"] != true) {
				result.Err = errors.New("Cursor ACP protocol/session restore unsupported")
				terminal = true
				break
			}
			// ACP loads existing CLI credentials at startup. cursor_login can
			// launch a browser, so never request it from detection or execution.
			// Missing credentials must return an actionable error to the UI.
			phase = 3
			params := map[string]any{"cwd": input.Workspace, "mcpServers": []any{}}
			if len(input.ManualMCPServers) > 0 {
				mcpCaps, _ := caps["mcpCapabilities"].(map[string]any)
				for _, server := range input.ManualMCPServers {
					entry := server.(map[string]any)
					if transport, ok := entry["type"].(string); ok && mcpCaps[transport] != true {
						result.Err = errors.New("当前 Cursor CLI 不支持配置的 MCP 传输类型，请更新 Cursor CLI")
						terminal = true
						break
					}
				}
				if terminal {
					break
				}
				params["mcpServers"] = input.ManualMCPServers
			}
			if input.Nexus != nil {
				mcpCaps, _ := caps["mcpCapabilities"].(map[string]any)
				if mcpCaps["http"] != true {
					result.Err = errors.New("当前 Cursor CLI 不支持 Nexus HTTP MCP，请更新 Cursor CLI")
					terminal = true
					break
				}
				if err := input.Nexus.Validate(); err != nil {
					result.Err = err
					terminal = true
					break
				}
				params["mcpServers"] = cursorNexusServers(input.Nexus)
			}
			if input.Workflow != nil {
				mcpCaps, _ := caps["mcpCapabilities"].(map[string]any)
				if mcpCaps["http"] != true {
					result.Err = errors.New("当前 Cursor CLI 不支持产物登记 HTTP MCP，请更新 CLI")
					terminal = true
					break
				}
				if err := input.Workflow.Validate(); err != nil {
					result.Err = err
					terminal = true
					break
				}
				servers, _ := params["mcpServers"].([]any)
				filtered := []any{}
				for _, server := range servers {
					entry, _ := server.(map[string]any)
					if entry["name"] != "workflow" {
						filtered = append(filtered, server)
					}
				}
				servers = filtered
				extra := cursorNexusServers((*protocol.NexusMCPConfig)(input.Workflow))
				extra[0].(map[string]any)["name"] = "workflow"
				params["mcpServers"] = append(servers, extra...)
			}
			method := "session/new"
			if input.SessionID != "" {
				params["sessionId"] = input.SessionID
				method = "session/load"
			}
			send(3, method, params)
		case 3:
			sid, _ := r["sessionId"].(string)
			if sid == "" {
				sid = input.SessionID
			}
			if sid == "" {
				result.Err = errors.New("Cursor ACP missing session ID")
				terminal = true
				break
			}
			result.ProviderSessionID = sid
			cp.mu.Lock()
			cp.session = sid
			stopped := cp.stopped.Load()
			cp.mu.Unlock()
			if stopped {
				result.Err = context.Canceled
				terminal = true
				break
			}
			if models != nil {
				catalog := cursorCatalog(r)
				if len(catalog.Models) == 0 {
					result.Err = errors.New("Cursor model catalog empty")
				} else {
					models <- catalog
					protocolComplete = true
				}
				terminal = true
				break
			}
			if err := emitCursor(ctx, sink, protocol.EventProviderSession, protocol.EventProviderSessionUpdated, map[string]any{"session_id": sid}); err != nil {
				result.Err = err
				terminal = true
				break
			}
			if input.Model != "" {
				found := false
				for _, m := range cursorCatalog(r).Models {
					if m.ID == input.Model {
						found = true
					}
				}
				if !found {
					result.Err = errors.New("所选 Cursor 模型已不可用，请重新选择")
					terminal = true
					break
				}
				phase = 4
				send(4, "session/set_model", map[string]any{"sessionId": sid, "modelId": input.Model})
				continue
			}
			fallthrough
		case 4:
			phase = 5
			started = true
			timer.Stop()
			send(5, "session/prompt", map[string]any{"sessionId": result.ProviderSessionID, "prompt": []any{map[string]any{"type": "text", "text": cursorPrompt(input)}}})
		case 5:
			terminal = true
			if r["stopReason"] == "cancelled" {
				result.Err = context.Canceled
			} else if r["stopReason"] == "end_turn" {
				// Cursor ACP reports this plan restriction as ordinary text plus
				// end_turn. Match the complete trailing reply, never a substring
				// in an otherwise useful answer, and preserve the original detail.
				if strings.TrimSpace(result.FinalText) == "Upgrade your plan to continue" {
					result.FailureCode = "provider_quota_exhausted"
					result.Err = errors.New(result.FinalText)
				} else {
					result.CompletionConfirmed = true
					protocolComplete = true
				}
			} else {
				result.Err = fmt.Errorf("Cursor stopped: %v", r["stopReason"])
			}
		}
	}
	timer.Stop()
	cancel()
	workers.Wait()
	select {
	case <-startupExpired:
		result.Err = fmt.Errorf("Cursor ACP 初始化或恢复会话超时（阶段 %d）: %w", phase, context.DeadlineExceeded)
	default:
	}
	if result.Err == nil && !terminal {
		result.Err = scanner.Err()
		if result.Err == nil {
			result.FailureCode = "provider_process_interrupted"
			result.Err = errors.New("Cursor ACP exited before completing response")
		}
	}
	// Close stdin then reap the process group. Result is sent only after cleanup.
	state.stdinOnce.Do(func() { _ = state.stdin.Close() })
	waitErr := waitCodexProcess(state.cmd, state.cmd.Process.Pid)
	<-stderrDone
	if state.cmd.ProcessState != nil {
		result.ExitCode = state.cmd.ProcessState.ExitCode()
	}
	// A completed ACP response is authoritative. Cursor is a persistent server;
	// our cleanup may terminate it with 143 after an acknowledged end_turn.
	if result.Err == nil && protocolComplete {
		result.ExitCode = 0
		if waitErr != nil {
			result.CleanupError = waitErr.Error()
		}
	} else if waitErr != nil && result.Err == nil {
		if result.CompletionConfirmed {
			result.CleanupError = waitErr.Error()
		} else {
			result.Err = waitErr
		}
	}
	if result.Err != nil && !errors.Is(result.Err, context.Canceled) {
		if category := providerExecutionFailureCategory(result.Err.Error()); category != "" {
			result.FailureCode = category
		} else if category, summary := stderrFailureSummary(stderrTail.data); category != "" {
			result.FailureCode = category
			result.Err = fmt.Errorf("%w；%s", result.Err, summary)
		}
		result.Err = fmt.Errorf("Cursor 在%s阶段失败（%s）：%w。%s", cursorPhase(phase), providerExitDetail(state.cmd.ProcessState), result.Err, stderrTail.remedy())
		if models != nil {
			result.Err = &cursorProbeError{code: cursorProbeCode(result.Err, cursorStderrCode([]byte(result.Err.Error()+" "+string(stderrTail.data)), "acp_probe_failed")), cause: result.Err}
		}
	}
	close(state.processDone)
	results <- result
	close(results)
}
func cursorCatalog(r map[string]any) ModelCatalog {
	catalog := ModelCatalog{Source: "provider", Models: []protocol.Model{}}
	m, _ := r["models"].(map[string]any)
	rows, _ := m["availableModels"].([]any)
	for _, v := range rows {
		row, _ := v.(map[string]any)
		id, _ := row["modelId"].(string)
		name, _ := row["name"].(string)
		if id != "" {
			catalog.Models = append(catalog.Models, protocol.Model{ID: id, Label: name, IsDefault: id == m["currentModelId"]})
		}
	}
	return catalog
}
func cursorApproval(ctx context.Context, input RunInput, state *processState, raw map[string]any) {
	p, _ := raw["params"].(map[string]any)
	call, _ := p["toolCall"].(map[string]any)
	opts, _ := p["options"].([]any)
	yes, no := "", ""
	for _, v := range opts {
		option, _ := v.(map[string]any)
		id, _ := option["optionId"].(string)
		if option["kind"] == "allow_once" {
			yes = id
		}
		if option["kind"] == "reject_once" {
			no = id
		}
	}
	allow := false
	if input.RequestApproval != nil && yes != "" && no != "" && ctx.Err() == nil {
		details := cursorApprovalDetails(call, input.Workspace)
		if b, err := input.RequestApproval(ctx, "cursor/request_permission", details); err == nil {
			allow = b
		}
	}
	cp := state.cursor
	cp.mu.Lock()
	defer cp.mu.Unlock()
	outcome := map[string]any{"outcome": "cancelled"}
	if !cp.stopped.Load() && ctx.Err() == nil {
		chosen := no
		if allow {
			chosen = yes
		}
		if chosen != "" {
			outcome = map[string]any{"outcome": "selected", "optionId": chosen}
		}
	}
	_ = codexWriteResponse(state, raw["id"], map[string]any{"outcome": outcome})
}
func cursorToolEvent(item map[string]any, complete bool) map[string]any {
	kind := "cursorTool"
	if item["kind"] == "execute" {
		kind = "commandExecution"
	}
	title, _ := item["title"].(string)
	converted := map[string]any{"id": item["toolCallId"], "type": kind, "command": title, "status": item["status"]}
	if input, ok := item["rawInput"].(map[string]any); ok {
		if c, ok := input["command"]; ok {
			converted["command"] = c
		}
	}
	if complete {
		output, _ := item["rawOutput"].(map[string]any)
		converted["exitCode"] = output["exitCode"]
		b, _ := json.Marshal(item["rawOutput"])
		if item["rawOutput"] == nil {
			b, _ = json.Marshal(item["content"])
		}
		converted["aggregatedOutput"] = string(b)
	}
	return codexToolEvent(converted, complete)
}
func (a *cursorAdapter) Stop(ctx context.Context, h ProcessHandle) error {
	if h.state == nil || h.state.cursor == nil {
		return errors.New("invalid Cursor handle")
	}
	if h.PGID <= 0 {
		return errors.New("invalid Cursor process group")
	}
	cp := h.state.cursor
	cp.stopped.Store(true)
	h.state.stopOnce.Do(func() {
		go func() {
			cp.mu.Lock()
			if cp.cancel != nil {
				cp.cancel()
			}
			sid := cp.session
			cp.mu.Unlock()
			if sid != "" {
				_ = codexNotify(h.state, "session/cancel", map[string]any{"sessionId": sid})
			}
		}()
	})
	return stopProcessGroup(ctx, h)
}

// The binding and conversation each receive separate native session storage.
func NewScopedCursorAdapter(home, backend, user, gateway string) (ProviderAdapter, error) {
	if backend == "" || user == "" || gateway == "" {
		return nil, errors.New("Cursor 环境缺少绑定信息")
	}
	root := filepath.Join(home, ".gcursor")
	if err := privateCodexDir(root); err != nil {
		return nil, err
	}
	root = filepath.Join(root, scopeHash(backend+"\x00"+user+"\x00"+gateway))
	if err := privateCodexDir(root); err != nil {
		return nil, err
	}
	adapter := newCursorAdapter(func(input RunInput) (Invocation, []string, error) {
		config := filepath.Join(root, "config")
		if err := privateCodexDir(config); err != nil {
			return Invocation{}, nil, err
		}
		// Keep personal deny rules, but never inherit automatic allow rules.
		source := os.Getenv("CURSOR_CONFIG_DIR")
		if source == "" {
			source = filepath.Join(home, ".cursor")
		}
		deny := []string{}
		b, err := os.ReadFile(filepath.Join(source, "cli-config.json"))
		if err == nil {
			var c struct {
				Permissions struct {
					Deny []string `json:"deny"`
				} `json:"permissions"`
			}
			if json.Unmarshal(b, &c) != nil {
				return Invocation{}, nil, errors.New("Cursor 配置无效")
			}
			deny = c.Permissions.Deny
		} else if !os.IsNotExist(err) {
			return Invocation{}, nil, err
		}
		b, _ = json.Marshal(map[string]any{"version": 1, "permissions": map[string]any{"allow": []string{}, "deny": deny}})
		if err := writePrivateCodexFile(filepath.Join(config, "cli-config.json"), b); err != nil {
			return Invocation{}, nil, err
		}
		servers, err := readManualMCP(filepath.Join(source, "mcp.json"))
		if err != nil {
			return Invocation{}, nil, err
		}
		mcp, err := manualMCPJSON(servers)
		if err != nil {
			return Invocation{}, nil, err
		}
		if err := writePrivateCodexFile(filepath.Join(config, "mcp.json"), mcp); err != nil {
			return Invocation{}, nil, err
		}
		data := filepath.Join(root, "data-"+scopeHash(input.ConversationID))
		if err := privateCodexDir(data); err != nil {
			return Invocation{}, nil, err
		}
		inv, err := BuildInvocation(input)
		return inv, []string{"CURSOR_CONFIG_DIR=" + config, "CURSOR_DATA_DIR=" + data}, err
	})
	adapter.manualMCP = true
	return &scopedCursorAdapter{cursorAdapter: adapter, home: root}, nil
}

type scopedCursorAdapter struct {
	*cursorAdapter
	home string
}

func (a *scopedCursorAdapter) InstallSkill(ctx context.Context, ref protocol.SkillRef, url string) (SkillInput, error) {
	installed, err := skillcache.New(filepath.Join(a.home, "skill-cache"), nil).Install(ctx, ref, url)
	return SkillInput{Name: installed.Name, Path: installed.Path}, err
}

func emitCursor(ctx context.Context, sink EventSink, kind protocol.EventType, name protocol.EventName, data map[string]any) error {
	if sink == nil {
		return nil
	}
	return emitMap(ctx, sink, kind, name, data)
}

// Skills have already been authorized, downloaded and digest-checked by the
// platform client. Reference only this request's installed packages, without
// changing workspace rules or global Cursor skill configuration.
func cursorPrompt(input RunInput) string {
	if len(input.Skills) == 0 {
		return input.Prompt
	}
	var prompt strings.Builder
	prompt.WriteString("Use the following selected skill packages for this request. Read each SKILL.md and resolve its supporting files relative to its package directory.\n")
	for _, skill := range input.Skills {
		fmt.Fprintf(&prompt, "- %s: %q\n", skill.Name, skill.Path)
	}
	prompt.WriteString("\n")
	prompt.WriteString(input.Prompt)
	return prompt.String()
}

// Fail closed for older CLIs without the native flags. No local config is changed.
func cursorPermissionModes(help string) []string {
	modes := []string{"ask"}
	if strings.Contains(help, "--auto-review") {
		modes = append(modes, "auto")
	}
	if strings.Contains(help, "--force") && strings.Contains(help, "--sandbox") {
		modes = append(modes, "full")
	}
	return modes
}
