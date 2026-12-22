package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

// ChatHandler 处理 POST /api/chat 请求，通过 Claude CLI 以 SSE 流式返回对话回复
type ChatHandler struct{}

type chatSSEEvent struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

// Claude --output-format stream-json 的行格式
type claudeStreamLine struct {
	Type    string     `json:"type"`
	Message *claudeMsg `json:"message,omitempty"`
	IsError bool       `json:"is_error,omitempty"`
	Error   string     `json:"error,omitempty"`
	// result 事件里携带完整回复文本（-p 模式下可能没有独立的 assistant 事件）
	Result string `json:"result,omitempty"`
}

type claudeMsg struct {
	Content []claudeContent `json:"content"`
}

type claudeContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func writeSSEEvent(w http.ResponseWriter, evt chatSSEEvent) {
	data, _ := json.Marshal(evt)
	fmt.Fprintf(w, "data: %s\n\n", data)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// buildToolsSection 将工具定义格式化为提示词追加段，仅在 system_context 未包含工具定义时使用
func buildToolsSection(tools []types.ToolDefinition) string {
	if len(tools) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n## 可用工具（数据查询）\n")
	sb.WriteString("当预取数据不足时，输出以下格式请求数据（回复内容必须只包含此标签）：\n")
	sb.WriteString("<tool_call>{\"name\": \"<工具名>\", \"args\": {<参数>}}</tool_call>\n\n")
	sb.WriteString("可用工具：\n")
	for _, t := range tools {
		sb.WriteString(fmt.Sprintf("• %s: %s\n", t.Name, t.Description))
		for _, p := range t.Parameters {
			sb.WriteString(fmt.Sprintf("  - %s: %s\n", p.Name, p.Description))
		}
	}
	return sb.String()
}

// buildPrompt 将多轮对话历史和可选系统上下文拼装成单个 prompt 字符串
func buildPrompt(req types.ChatRequest) string {
	var sb strings.Builder

	if req.SystemContext != "" {
		sb.WriteString(req.SystemContext)
		// 仅当 system_context 未自带工具定义时，从 Tools 字段补充
		if len(req.Tools) > 0 && !strings.Contains(req.SystemContext, "<tool_call>") {
			sb.WriteString(buildToolsSection(req.Tools))
		}
		sb.WriteString("\n\n")
	}

	if len(req.Messages) > 1 {
		sb.WriteString("以下是本次对话历史（请结合上下文回答最后一条用户消息）：\n\n")
		// 历史消息（不含最后一条）
		for _, m := range req.Messages[:len(req.Messages)-1] {
			switch m.Role {
			case "user":
				sb.WriteString("用户：")
			case "assistant":
				sb.WriteString("助手：")
			}
			sb.WriteString(m.Content)
			sb.WriteString("\n\n")
		}
		sb.WriteString("---\n\n")
	}

	// 最后一条用户消息
	last := req.Messages[len(req.Messages)-1]
	sb.WriteString(last.Content)

	return sb.String()
}

func (h *ChatHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	var req types.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{Code: http.StatusBadRequest, Message: "messages 参数必填"})
		return
	}

	// 检查 claude CLI 是否可用
	if _, err := exec.LookPath("claude"); err != nil {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		writeSSEEvent(w, chatSSEEvent{Type: "error", Error: "Claude CLI 未安装，请先安装 Claude Code（https://claude.ai/code）"})
		return
	}

	// SSE 响应头
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	prompt := buildPrompt(req)

	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--output-format", "stream-json", "--verbose")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		writeSSEEvent(w, chatSSEEvent{Type: "error", Error: "启动 Claude CLI 失败"})
		return
	}
	stderrPipe, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		writeSSEEvent(w, chatSSEEvent{Type: "error", Error: "启动 Claude CLI 失败: " + err.Error()})
		return
	}

	// 异步读取 stderr，用于鉴权/崩溃等错误诊断
	var stderrBuf strings.Builder
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		if stderrPipe != nil {
			io.Copy(&stderrBuf, stderrPipe)
		}
	}()

	var fullText strings.Builder
	scanner := bufio.NewScanner(stdout)
	// 扩大 buffer，应对长响应行
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	for scanner.Scan() {
		// 提前退出：客户端已断开
		if ctx.Err() != nil {
			break
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var evt claudeStreamLine
		if err := json.Unmarshal([]byte(line), &evt); err != nil {
			continue
		}

		switch evt.Type {
		case "assistant":
			if evt.Message != nil {
				for _, c := range evt.Message.Content {
					if c.Type == "text" && c.Text != "" {
						fullText.WriteString(c.Text)
						writeSSEEvent(w, chatSSEEvent{Type: "delta", Text: c.Text})
					}
				}
			}
		case "result":
			if evt.IsError && evt.Error != "" {
				writeSSEEvent(w, chatSSEEvent{Type: "error", Error: evt.Error})
				cmd.Wait()
				return
			}
			// -p 模式下可能没有独立的 assistant 流式事件，文本在 result.result 字段
			if fullText.Len() == 0 && evt.Result != "" {
				fullText.WriteString(evt.Result)
				writeSSEEvent(w, chatSSEEvent{Type: "delta", Text: evt.Result})
			}
		}
	}

	cmd.Wait()
	<-stderrDone

	// 若仍无文本，将 stderr 作为错误信息返回
	if fullText.Len() == 0 && stderrBuf.Len() > 0 {
		writeSSEEvent(w, chatSSEEvent{Type: "error", Error: "Claude CLI 错误: " + strings.TrimSpace(stderrBuf.String())})
		return
	}

	writeSSEEvent(w, chatSSEEvent{Type: "done", Text: fullText.String()})
	logger.Info(ctx, "[chat] 对话完成 | prompt_len=%d reply_len=%d", len(prompt), fullText.Len())
}
