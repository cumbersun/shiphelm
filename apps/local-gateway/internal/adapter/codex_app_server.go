package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const codexThreadListLimit = 100

type codexThreadSummary struct {
	ID        string `json:"id"`
	Preview   string `json:"preview"`
	CreatedAt int64  `json:"createdAt"`
}

type codexRPCResponse struct {
	ID     int `json:"id"`
	Result struct {
		Data   []codexThreadSummary `json:"data"`
		Thread *codexThreadSummary  `json:"thread"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func validateCodexThread(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("Codex 会话 ID 为空")
	}
	response, err := callCodexAppServer(ctx, 1, map[string]any{
		"method": "thread/read",
		"id":     1,
		"params": map[string]any{
			"threadId":     sessionID,
			"includeTurns": false,
		},
	})
	if err != nil {
		return err
	}
	if response.Result.Thread == nil || response.Result.Thread.ID != sessionID {
		return fmt.Errorf("Codex 会话 %s 已不可用", sessionID)
	}
	return nil
}

// resolveCodexThread 使用 Codex 官方 App Server 的 thread/list 接口读取本地会话索引。
// 平台 prompt 的开头包含完整 task ID，因此它可以作为稳定且无歧义的关联键。
func resolveCodexThread(ctx context.Context, taskID string) (string, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return "", fmt.Errorf("task ID 为空")
	}

	threads, err := listCodexThreads(ctx)
	if err != nil {
		return "", err
	}
	if sessionID := findCodexThreadByTaskID(threads, taskID); sessionID != "" {
		return sessionID, nil
	}
	return "", fmt.Errorf("未找到 task %s 对应的 Codex 会话", taskID)
}

func findCodexThreadByTaskID(threads []codexThreadSummary, taskID string) string {
	for _, thread := range threads {
		if strings.Contains(thread.Preview, taskID) {
			return thread.ID
		}
	}
	return ""
}

func listCodexThreads(ctx context.Context) ([]codexThreadSummary, error) {
	response, err := callCodexAppServer(ctx, 1, map[string]any{
		"method": "thread/list",
		"id":     1,
		"params": map[string]any{
			"limit":         codexThreadListLimit,
			"sortKey":       "created_at",
			"sortDirection": "desc",
			"sourceKinds":   []string{"cli", "vscode", "appServer", "unknown"},
		},
	})
	if err != nil {
		return nil, err
	}
	return response.Result.Data, nil
}

func callCodexAppServer(ctx context.Context, responseID int, request any) (*codexRPCResponse, error) {
	binary, err := findCodexBinary()
	if err != nil {
		return nil, err
	}

	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(requestCtx, binary, "app-server")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 Codex App Server 失败: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	messages := []any{
		map[string]any{
			"method": "initialize",
			"id":     0,
			"params": map[string]any{
				"clientInfo": map[string]string{
					"name":    "gate_codriver_gateway",
					"title":   "Gate Codriver Gateway",
					"version": "0.1.0",
				},
			},
		},
		map[string]any{"method": "initialized", "params": map[string]any{}},
		request,
	}
	encoder := json.NewEncoder(stdin)
	for _, message := range messages {
		if err := encoder.Encode(message); err != nil {
			return nil, fmt.Errorf("请求 Codex App Server 失败: %w", err)
		}
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		var response codexRPCResponse
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil || response.ID != responseID {
			continue
		}
		if response.Error != nil {
			return nil, fmt.Errorf("Codex App Server 请求失败: %s", response.Error.Message)
		}
		return &response, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取 Codex App Server 失败: %w", err)
	}
	if err := requestCtx.Err(); err != nil {
		return nil, fmt.Errorf("Codex App Server 请求超时: %w", err)
	}
	return nil, fmt.Errorf("Codex App Server 未返回请求结果")
}

func findCodexBinary() (string, error) {
	if runtime.GOOS == "darwin" {
		const bundledCodex = "/Applications/ChatGPT.app/Contents/Resources/codex"
		if _, err := exec.LookPath(bundledCodex); err == nil {
			return bundledCodex, nil
		}
	}
	if binary, err := exec.LookPath("codex"); err == nil {
		return binary, nil
	}
	return "", fmt.Errorf("未找到 Codex App Server 可执行文件")
}
