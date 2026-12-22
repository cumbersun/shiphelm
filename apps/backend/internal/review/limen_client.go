package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/limensandbox"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	resultRecoveryReserve                = 30 * time.Second
	informationReviewFormatRepairEnabled = false
)

var errRunWaitResponseIncomplete = errors.New("Limen run/wait response body was incomplete")

type limenRunWaitResponse struct {
	Artifacts []string              `json:"artifacts"`
	Messages  []limenRunWaitMessage `json:"messages"`
}

type limenRunWaitMessage struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Content json.RawMessage `json:"content"`
}

type LimenConfig struct {
	SandboxBaseURL string
	BaseURL        string
	AssistantID    string
	ModelName      string
	// Token 「Codriver Agent」的 limen 接入令牌（GA-1887），随每个请求以 X-Limen-Token 带上；空则不发。
	Token            string
	GateUserID       string
	CodriveToken     string // X-Limen-Codrive-Token; request ctx overrides when set
	TimeoutSeconds   int
	DebugLogPayloads bool
}

type limenCodriveTokenCtxKey struct{}

// ContextWithLimenCodriveToken attaches a per-request Codrive session token for
// Limen calls. Empty token leaves ctx unchanged.
func ContextWithLimenCodriveToken(ctx context.Context, token string) context.Context {
	token = strings.TrimSpace(token)
	if token == "" || ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, limenCodriveTokenCtxKey{}, token)
}

func limenCodriveTokenFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	token, _ := ctx.Value(limenCodriveTokenCtxKey{}).(string)
	return strings.TrimSpace(token)
}

func (c LimenConfig) Validate() error {
	if strings.TrimSpace(c.BaseURL) == "" || strings.TrimSpace(c.AssistantID) == "" || strings.TrimSpace(c.ModelName) == "" {
		return fmt.Errorf("BaseURL, AssistantID and ModelName are required")
	}
	return nil
}

type LimenClient struct {
	config LimenConfig
	http   *http.Client
}

type LimenExecution struct {
	Suggestion            AISuggestion
	ThreadID              string
	FormatRepairMessageID string
	RunCount              int
	FormatRepairCount     int
}

type LimenExecutionError struct {
	Code                  string
	Message               string
	ThreadID              string
	FormatRepairMessageID string
	RunCount              int
	FormatRepairCount     int
}

func (e *LimenExecutionError) Error() string { return e.Code + ": " + e.Message }

type LimenThreadCreatedObserver func(threadID string) error

func NewLimenClient(config LimenConfig) *LimenClient {
	// The caller-owned context is the single overall execution deadline. A
	// second client deadline at the same duration makes provider and platform
	// timeouts race and prevents accurate user-facing error classification.
	return &LimenClient{config: config, http: &http.Client{}}
}

func (c *LimenClient) Execute(ctx context.Context, snapshot ReviewSourceSnapshot, traceID, messageID, gateUserID, workItemID string) (*LimenExecution, error) {
	return c.ExecuteWithThreadObserver(ctx, snapshot, traceID, messageID, gateUserID, workItemID, nil)
}

func (c *LimenClient) ExecuteWithThreadObserver(ctx context.Context, snapshot ReviewSourceSnapshot, traceID, messageID, gateUserID, workItemID string, observer LimenThreadCreatedObserver) (*LimenExecution, error) {
	if err := c.config.Validate(); err != nil {
		return nil, &LimenExecutionError{Code: "AI_CONFIG_ERROR", Message: err.Error()}
	}
	if strings.TrimSpace(gateUserID) == "" {
		return nil, &LimenExecutionError{Code: "AI_TRIGGER_USER_MISSING", Message: "triggering user id is required"}
	}
	threadID, err := c.createThread(ctx, traceID, gateUserID)
	if err != nil {
		if typed, ok := err.(*LimenExecutionError); ok && (typed.Code == "AI_LIMEN_REQUEST_TIMEOUT" || typed.Code == "AI_EXECUTION_TIMEOUT") {
			return nil, typed
		}
		return nil, &LimenExecutionError{Code: "AI_THREAD_CREATE_FAILED", Message: err.Error()}
	}
	// 放在整个业务调用的收尾，而非 run/wait 收到响应时：审查还要下载 Pod 内结果文件。
	// 失败/超时也只尝试非强制回收，远端仍在执行时由 Sandbox 拒绝并交空闲回收兜底。
	defer limensandbox.ReleaseAndLog(ctx, c.config.SandboxBaseURL, "codrive_req_check", limensandbox.Session{UserID: gateUserID, ThreadID: threadID})
	if observer != nil {
		if err := observer(threadID); err != nil {
			return nil, &LimenExecutionError{Code: "REVIEW_STORAGE_UNAVAILABLE", Message: err.Error(), ThreadID: threadID}
		}
	}
	outputPath := requirementInfoOutputPath(messageID, workItemID)
	prompt, err := buildReviewPrompt(snapshot, outputPath)
	if err != nil {
		return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "build review prompt failed", ThreadID: threadID}
	}
	content, timeoutRecovery, err := c.runWait(ctx, threadID, traceID, messageID, gateUserID, outputPath, prompt, "首次需求信息审查")
	if err != nil {
		return nil, enrichLimenError(err, threadID, "", 1, 0)
	}
	suggestion, parseErr := parseSuggestion(content)
	if parseErr == nil {
		return &LimenExecution{Suggestion: suggestion, ThreadID: threadID, RunCount: 1}, nil
	}
	c.logValidationFailure("首次需求信息审查", gateUserID, parseErr, content)
	if timeoutRecovery {
		logx.Errorf("[review-limen] timeout recovery artifact invalid; skipping format repair stage=%q user_id=%q thread=%q output_path=%q error=%q",
			"首次需求信息审查", gateUserID, threadID, outputPath, parseErr)
		return nil, enrichLimenError(platformExecutionTimeout(), threadID, "", 1, 0)
	}
	if !informationReviewFormatRepairEnabled {
		return nil, &LimenExecutionError{
			Code: "AI_RESULT_PARSE_FAILED", Message: "response was not valid JSON",
			ThreadID: threadID, RunCount: 1,
		}
	}

	repairMessageID, idErr := NewMessageID()
	if idErr != nil {
		return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: idErr.Error(), ThreadID: threadID, RunCount: 1}
	}
	repairOutputPath := requirementInfoOutputPath(repairMessageID, workItemID)
	repairPrompt := buildInformationRepairPrompt(content, parseErr, repairOutputPath)
	repaired, repairTimeoutRecovery, repairErr := c.runWait(ctx, threadID, traceID, repairMessageID, gateUserID, repairOutputPath, repairPrompt, "JSON 格式修复")
	if repairErr != nil {
		return nil, enrichLimenError(repairErr, threadID, repairMessageID, 2, 1)
	}
	suggestion, parseErr = parseSuggestion(repaired)
	if parseErr != nil {
		c.logValidationFailure("JSON 格式修复", gateUserID, parseErr, repaired)
		if repairTimeoutRecovery {
			return nil, enrichLimenError(platformExecutionTimeout(), threadID, repairMessageID, 2, 1)
		}
		return nil, &LimenExecutionError{
			Code: "AI_RESULT_PARSE_FAILED", Message: "response remained invalid after one format repair",
			ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 2, FormatRepairCount: 1,
		}
	}
	return &LimenExecution{
		Suggestion: suggestion, ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 2, FormatRepairCount: 1,
	}, nil
}

func (c *LimenClient) RecoverInformation(ctx context.Context, threadID, traceID, messageID, gateUserID, workItemID string) (*LimenExecution, error) {
	outputPath := requirementInfoOutputPath(messageID, workItemID)
	content, err := c.downloadThreadFile(ctx, threadID, gateUserID, outputPath, "需求信息审查历史结果恢复")
	if err != nil {
		return nil, enrichLimenError(err, threadID, "", 0, 0)
	}
	suggestion, parseErr := parseSuggestion(content)
	if parseErr == nil {
		return &LimenExecution{Suggestion: suggestion, ThreadID: threadID}, nil
	}
	c.logValidationFailure("需求信息审查历史结果恢复", gateUserID, parseErr, content)
	repairMessageID, idErr := NewMessageID()
	if idErr != nil {
		return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: idErr.Error(), ThreadID: threadID}
	}
	repairOutputPath := requirementInfoOutputPath(repairMessageID, workItemID)
	repairPrompt := buildInformationRepairPrompt(content, parseErr, repairOutputPath)
	repaired, _, repairErr := c.runWait(ctx, threadID, traceID, repairMessageID, gateUserID, repairOutputPath, repairPrompt, "需求信息审查历史结果 JSON 修复")
	if repairErr != nil {
		return nil, enrichLimenError(repairErr, threadID, repairMessageID, 1, 1)
	}
	suggestion, parseErr = parseSuggestion(repaired)
	if parseErr != nil {
		c.logValidationFailure("需求信息审查历史结果 JSON 修复", gateUserID, parseErr, repaired)
		return nil, &LimenExecutionError{
			Code: "AI_RESULT_PARSE_FAILED", Message: "recovered review result remained invalid after one format repair",
			ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 1, FormatRepairCount: 1,
		}
	}
	return &LimenExecution{Suggestion: suggestion, ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: 1, FormatRepairCount: 1}, nil
}

func enrichLimenError(err error, threadID, repairMessageID string, runs, repairs int) error {
	if typed, ok := err.(*LimenExecutionError); ok {
		typed.ThreadID = threadID
		typed.FormatRepairMessageID = repairMessageID
		typed.RunCount = runs
		typed.FormatRepairCount = repairs
		return typed
	}
	return &LimenExecutionError{Code: "AI_NETWORK_ERROR", Message: err.Error(), ThreadID: threadID, FormatRepairMessageID: repairMessageID, RunCount: runs, FormatRepairCount: repairs}
}

func (c *LimenClient) createThread(ctx context.Context, traceID, gateUserID string) (string, error) {
	body := map[string]any{"metadata": map[string]any{"x-gate-trace-id": traceID}}
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := c.postJSON(ctx, "/threads", "创建 Thread", gateUserID, body, &response); err != nil {
		return "", err
	}
	if strings.TrimSpace(response.ThreadID) == "" {
		return "", fmt.Errorf("Limen response did not include thread_id")
	}
	return response.ThreadID, nil
}

func (c *LimenClient) runWait(ctx context.Context, threadID, traceID, messageID, gateUserID, outputPath, text, stage string) (string, bool, error) {
	return c.runWaitBlocks(ctx, threadID, traceID, messageID, gateUserID, outputPath, []any{map[string]any{"type": "text", "text": text}}, stage)
}
func allowlistedExpertMode(mode string) (string, error) {
	switch strings.TrimSpace(mode) {
	case ExpertModeReqCheck, ExpertModeCollabNeedAssess:
		return strings.TrimSpace(mode), nil
	default:
		return "", &LimenExecutionError{Code: "AI_CONFIG_ERROR", Message: "unsupported expert_mode"}
	}
}

// runWaitInlineBlocks preserves direct-result execution for collaboration assessment.
// Requirement and quality reviews use the artifact-backed recovery path below.
func (c *LimenClient) runWaitInlineBlocks(ctx context.Context, threadID, traceID, messageID string, content []any, stage, expertMode string) (string, error) {
	mode, err := allowlistedExpertMode(expertMode)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"input": map[string]any{"messages": []any{map[string]any{
			"type": "human", "id": messageID,
			"content":           content,
			"additional_kwargs": map[string]any{"x_gate_trace_id": traceID},
		}}},
		"config": map[string]any{"configurable": map[string]any{
			"model_name": c.config.ModelName, "thinking_enabled": false, "debug_enabled": false,
			"expert_mode": []string{mode}, "sub_agent_event_level": "off",
			"is_insight_report": false, "fast_path_enabled": false, "enable_subagent": false,
			"title_enabled": false, "suggestions_enabled": false,
		}},
		"metadata":         map[string]any{"x-gate-trace-id": traceID},
		"stream_mode":      []string{"values"},
		"stream_subgraphs": false,
		"stream_resumable": false,
		"assistant_id":     c.config.AssistantID,
		"on_disconnect":    "continue",
	}
	var response struct {
		Messages []struct {
			Type             string          `json:"type"`
			Content          json.RawMessage `json:"content"`
			ResponseMetadata struct {
				FinishReason string `json:"finish_reason"`
			} `json:"response_metadata"`
		} `json:"messages"`
	}
	if err := c.postJSON(ctx, "/threads/"+threadID+"/runs/wait", stage, c.config.GateUserID, body, &response); err != nil {
		return "", err
	}
	for index := len(response.Messages) - 1; index >= 0; index-- {
		message := response.Messages[index]
		if message.Type != "ai" {
			continue
		}
		text := limenRunWaitMessageText(message.Content)
		if message.ResponseMetadata.FinishReason != "stop" {
			return "", &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "latest AI message did not finish normally: " + message.ResponseMetadata.FinishReason}
		}
		if strings.TrimSpace(text) == "" {
			return "", &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "final AI message content is empty"}
		}
		return text, nil
	}
	logx.Errorf("[review-limen] AI message missing stage=%q thread=%q trace=%q message_count=%d", stage, threadID, traceID, len(response.Messages))
	return "", &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "no AI message was returned"}
}

func (c *LimenClient) runWaitBlocks(ctx context.Context, threadID, traceID, messageID, gateUserID, outputPath string, content []any, stage string) (string, bool, error) {
	body := map[string]any{
		"input": map[string]any{"messages": []any{map[string]any{
			"type": "human", "id": messageID,
			"content":           content,
			"additional_kwargs": map[string]any{"x_gate_trace_id": traceID},
		}}},
		"config": map[string]any{"configurable": map[string]any{
			"model_name": c.config.ModelName, "thinking_enabled": false, "debug_enabled": false,
			"expert_mode": []string{"codrive_req_check"}, "sub_agent_event_level": "off",
			"is_insight_report": false, "fast_path_enabled": false, "enable_subagent": false,
			"title_enabled": false, "suggestions_enabled": false,
		}},
		"metadata":         map[string]any{"x-gate-trace-id": traceID},
		"stream_mode":      []string{"values"},
		"stream_subgraphs": false,
		"stream_resumable": false,
		"assistant_id":     c.config.AssistantID,
		"on_disconnect":    "continue",
	}
	waitCtx, cancelWait, recoveryWindow := runWaitContext(ctx)
	defer cancelWait()
	if recoveryWindow > 0 {
		logx.Infof("[review-limen] run wait budget stage=%q user_id=%q total_remaining_ms=%d recovery_reserve_ms=%d",
			stage, gateUserID, remainingContextDuration(ctx).Milliseconds(), recoveryWindow.Milliseconds())
	}
	waitErr := c.postRunWait(waitCtx, "/threads/"+threadID+"/runs/wait", stage, gateUserID, body)
	if waitErr == nil {
		content, err := c.downloadThreadFile(ctx, threadID, gateUserID, outputPath, stage)
		return content, false, err
	}
	waitBudgetExpired := recoveryWindow > 0 && errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	if !waitBudgetExpired && errors.Is(waitErr, errRunWaitResponseIncomplete) {
		logx.Infof("[review-limen] run wait body incomplete; trying known result path once stage=%q user_id=%q thread=%q output_path=%q remaining_ms=%d wait_error=%q",
			stage, gateUserID, threadID, outputPath, remainingContextDuration(ctx).Milliseconds(), waitErr)
		content, err := c.downloadThreadFile(ctx, threadID, gateUserID, outputPath, stage)
		return content, false, err
	}
	if !waitBudgetExpired {
		return "", false, waitErr
	}
	logx.Infof("[review-limen] entering result recovery stage=%q user_id=%q thread=%q output_path=%q remaining_ms=%d wait_error=%q",
		stage, gateUserID, threadID, outputPath, remainingContextDuration(ctx).Milliseconds(), waitErr)
	recoveredContent, err := c.recoverThreadFile(ctx, threadID, gateUserID, outputPath, stage)
	return recoveredContent, true, err
}

func runWaitContext(ctx context.Context) (context.Context, context.CancelFunc, time.Duration) {
	deadline, ok := ctx.Deadline()
	if !ok {
		child, cancel := context.WithCancel(ctx)
		return child, cancel, 0
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		child, cancel := context.WithCancel(ctx)
		return child, cancel, 0
	}
	reserve := resultRecoveryReserve
	if remaining <= 2*reserve {
		reserve = remaining / 2
	}
	waitCtx, cancel := context.WithDeadline(ctx, deadline.Add(-reserve))
	return waitCtx, cancel, reserve
}

func remainingContextDuration(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	remaining := time.Until(deadline)
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (c *LimenClient) recoverThreadFile(ctx context.Context, threadID, gateUserID, outputPath, stage string) (string, error) {
	content, err := c.downloadThreadFile(ctx, threadID, gateUserID, outputPath, stage)
	if err == nil || isLimenErrorCode(err, "AI_RESULT_FILE_FORBIDDEN") {
		return content, err
	}
	logx.Errorf("[review-limen] timeout recovery download failed; mapping to platform timeout stage=%q user_id=%q thread=%q output_path=%q original_error=%q",
		stage, gateUserID, threadID, outputPath, err)
	return "", platformExecutionTimeout()
}

func isLimenErrorCode(err error, code string) bool {
	typed, ok := err.(*LimenExecutionError)
	return ok && typed.Code == code
}

func platformExecutionTimeout() *LimenExecutionError {
	return &LimenExecutionError{Code: "AI_EXECUTION_TIMEOUT", Message: "review execution exceeded the platform deadline"}
}

func (c *LimenClient) postJSON(ctx context.Context, path, stage, gateUserID string, payload any, target any) error {
	return c.doPostJSON(ctx, path, stage, gateUserID, payload, target, false)
}

func (c *LimenClient) postRunWait(ctx context.Context, path, stage, gateUserID string, payload any) error {
	var response limenRunWaitResponse
	if err := c.doPostJSON(ctx, path, stage, gateUserID, payload, &response, true); err != nil {
		return err
	}
	if lastMessage, interrupted := response.busyInterruption(); interrupted {
		logx.Errorf("[review-limen] run interrupted stage=%q user_id=%q reason=system_busy artifact_count=%d last_message_id=%q",
			stage, gateUserID, len(response.Artifacts), lastMessage.ID)
		return &LimenExecutionError{Code: "AI_LIMEN_INTERRUPTED", Message: "Limen interrupted the review because the system is busy"}
	}
	return nil
}

func (r limenRunWaitResponse) busyInterruption() (limenRunWaitMessage, bool) {
	if len(r.Messages) == 0 {
		return limenRunWaitMessage{}, false
	}
	lastMessage := r.Messages[len(r.Messages)-1]
	if !strings.EqualFold(strings.TrimSpace(lastMessage.Type), "ai") {
		return lastMessage, false
	}
	content := strings.ToLower(limenRunWaitMessageText(lastMessage.Content))
	return lastMessage, strings.Contains(content, "your task was interrupted") && strings.Contains(content, "system is busy")
}

func limenRunWaitMessageText(content json.RawMessage) string {
	var text string
	if err := json.Unmarshal(content, &text); err == nil {
		return strings.TrimSpace(text)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &blocks); err != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.TrimSpace(block.Text))
		}
	}
	return strings.Join(parts, "\n")
}

func (c *LimenClient) doPostJSON(ctx context.Context, path, stage, gateUserID string, payload any, target any, tolerateSuccessBodyReadError bool) error {
	body, err := json.Marshal(payload)
	if err != nil {
		logLimenRequestFailure(stage, gateUserID, path, 0, 0, 0, 0, "REQUEST_ENCODE_ERROR", err)
		return err
	}
	startedAt := time.Now()
	requestURL := strings.TrimRight(c.config.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(body))
	if err != nil {
		logLimenRequestFailure(stage, gateUserID, path, 0, time.Since(startedAt), len(body), 0, "REQUEST_BUILD_ERROR", err)
		return err
	}
	request.Header.Set("content-type", "application/json")
	c.setLimenRequestHeaders(request.Header, ctx, gateUserID)
	setLimenIdentityHeaders(request.Header, gateUserID)
	setLimenTokenHeader(request.Header, c.config.Token)
	c.logRequest(stage, requestURL, request.Header, body)
	response, err := c.http.Do(request)
	if err != nil {
		c.logNetworkError(stage, gateUserID, requestURL, err)
		typed := classifyLimenRequestError(ctx, err, "AI_NETWORK_ERROR")
		logLimenRequestFailure(stage, gateUserID, path, 0, time.Since(startedAt), len(body), 0, typed.Code, err)
		return typed
	}
	defer response.Body.Close()
	responseBody, readErr := io.ReadAll(response.Body)
	c.logResponse(stage, gateUserID, requestURL, response.StatusCode, response.Header, responseBody, readErr)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		typed := classifyLimenHTTPStatus(response.StatusCode)
		failure := error(fmt.Errorf("Limen returned HTTP %d", response.StatusCode))
		if readErr != nil {
			failure = fmt.Errorf("Limen returned HTTP %d and its response body could not be read: %w", response.StatusCode, readErr)
		}
		logLimenRequestFailure(stage, gateUserID, path, response.StatusCode, time.Since(startedAt), len(body), len(responseBody), typed.Code, failure)
		return typed
	}
	if readErr != nil {
		if tolerateSuccessBodyReadError && response.StatusCode >= 200 && response.StatusCode < 300 {
			logx.Infof("[review-limen] response body read failed after successful run; continuing with known artifact path stage=%q user_id=%q path=%q http_status=%d duration_ms=%d response_bytes=%d error=%q",
				stage, gateUserID, path, response.StatusCode, time.Since(startedAt).Milliseconds(), len(responseBody), readErr)
			return fmt.Errorf("%w: %v", errRunWaitResponseIncomplete, readErr)
		}
		typed := classifyLimenRequestError(ctx, readErr, "AI_RESPONSE_INVALID")
		logLimenRequestFailure(stage, gateUserID, path, response.StatusCode, time.Since(startedAt), len(body), len(responseBody), typed.Code, readErr)
		return typed
	}
	if target != nil {
		if err := json.Unmarshal(responseBody, target); err != nil {
			logLimenRequestFailure(stage, gateUserID, path, response.StatusCode, time.Since(startedAt), len(body), len(responseBody), "AI_RESPONSE_DECODE_ERROR", err)
			return &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "Limen response JSON cannot be decoded: " + err.Error()}
		}
	}
	logx.Infof("[review-limen] request completed stage=%q user_id=%q path=%q http_status=%d duration_ms=%d request_bytes=%d response_bytes=%d content_type=%q",
		stage, gateUserID, path, response.StatusCode, time.Since(startedAt).Milliseconds(), len(body), len(responseBody), response.Header.Get("content-type"))
	return nil
}

func (c *LimenClient) downloadThreadFile(ctx context.Context, threadID, gateUserID, outputPath, stage string) (string, error) {
	startedAt := time.Now()
	query := url.Values{"path": []string{outputPath}}
	path := "/threads/" + threadID + "/files/download"
	requestURL := strings.TrimRight(c.config.BaseURL, "/") + path + "?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return "", &LimenExecutionError{Code: "AI_RESULT_FILE_READ_FAILED", Message: err.Error()}
	}
	c.setLimenRequestHeaders(request.Header, ctx, gateUserID)
	setLimenIdentityHeaders(request.Header, gateUserID)
	setLimenTokenHeader(request.Header, c.config.Token)
	c.logDownloadRequest(stage, request, query)
	response, err := c.http.Do(request)
	if err != nil {
		typed := classifyLimenRequestError(ctx, err, "AI_RESULT_FILE_READ_FAILED")
		logLimenRequestFailure(stage+"结果文件下载", gateUserID, path, 0, time.Since(startedAt), 0, 0, typed.Code, err)
		return "", typed
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var typed *LimenExecutionError
		switch response.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			typed = &LimenExecutionError{Code: "AI_RESULT_FILE_FORBIDDEN", Message: "Limen denied access to the review result artifact"}
		case http.StatusNotFound:
			typed = &LimenExecutionError{Code: "AI_RESULT_FILE_MISSING", Message: "expected review result file was not found"}
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			typed = &LimenExecutionError{Code: "AI_LIMEN_REQUEST_TIMEOUT", Message: fmt.Sprintf("Limen returned HTTP %d", response.StatusCode)}
		default:
			typed = &LimenExecutionError{Code: "AI_RESULT_FILE_READ_FAILED", Message: fmt.Sprintf("Limen file download returned HTTP %d", response.StatusCode)}
		}
		logLimenRequestFailure(stage+"结果文件下载", gateUserID, path, response.StatusCode, time.Since(startedAt), 0, 0, typed.Code, errors.New(typed.Message))
		return "", typed
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		typed := classifyLimenRequestError(ctx, err, "AI_RESULT_FILE_READ_FAILED")
		logLimenRequestFailure(stage+"结果文件下载", gateUserID, path, response.StatusCode, time.Since(startedAt), 0, len(body), typed.Code, err)
		return "", typed
	}
	logx.Infof("[review-limen] artifact downloaded stage=%q user_id=%q thread=%q output_path=%q http_status=%d duration_ms=%d response_bytes=%d content_type=%q", stage, gateUserID, threadID, outputPath, response.StatusCode, time.Since(startedAt).Milliseconds(), len(body), response.Header.Get("content-type"))
	return string(body), nil
}

// setLimenTokenHeader 带上业务接入令牌（GA-1887 Token 空间隔离）。空令牌不发头：
// limen 未开校验时行为不变，开了校验会 403，两种都不会把请求打到别人的模型空间去。
func setLimenTokenHeader(header http.Header, token string) {
	if token = strings.TrimSpace(token); token != "" {
		header.Set("X-Limen-Token", token)
	}
}

func setLimenIdentityHeaders(header http.Header, gateUserID string) {
	header.Set("x-gate-main-uid", "0")
	header.Set("x-gate-regtime", "1623548118")
	header.Set("x-gate-user-id", strings.TrimSpace(gateUserID))
	header.Set("x-gate-user-plan", "pro")
	header.Set("x-gate-user-tier", "3")
	header.Set("x-gate-user-type", "registered")
	header.Set("x-gate-user-verified", "1")
}

func (c *LimenClient) resolveCodriveToken(ctx context.Context) string {
	if token := limenCodriveTokenFromContext(ctx); token != "" {
		return token
	}
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.config.CodriveToken)
}

// setLimenRequestHeaders sets identity headers, X-Limen-Token (business), and
// X-Limen-Codrive-Token (session/debug) when available.
func (c *LimenClient) setLimenRequestHeaders(header http.Header, ctx context.Context, gateUserID string) {
	setLimenIdentityHeaders(header, gateUserID)
	if c != nil {
		setLimenTokenHeader(header, c.config.Token)
	}
	if token := c.resolveCodriveToken(ctx); token != "" {
		header.Set("X-Limen-Codrive-Token", token)
	}
}

func classifyLimenRequestError(ctx context.Context, err error, fallbackCode string) *LimenExecutionError {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return platformExecutionTimeout()
	}
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()) {
		return &LimenExecutionError{Code: "AI_LIMEN_REQUEST_TIMEOUT", Message: err.Error()}
	}
	return &LimenExecutionError{Code: fallbackCode, Message: err.Error()}
}

func classifyLimenHTTPStatus(statusCode int) *LimenExecutionError {
	message := fmt.Sprintf("Limen returned HTTP %d", statusCode)
	switch statusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &LimenExecutionError{Code: "AI_LIMEN_REQUEST_FORBIDDEN", Message: message}
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return &LimenExecutionError{Code: "AI_LIMEN_REQUEST_TIMEOUT", Message: message}
	case http.StatusTooManyRequests:
		return &LimenExecutionError{Code: "AI_LIMEN_RATE_LIMITED", Message: message}
	default:
		if statusCode >= 400 && statusCode < 500 {
			return &LimenExecutionError{Code: "AI_LIMEN_REQUEST_REJECTED", Message: message}
		}
		return &LimenExecutionError{Code: "AI_LIMEN_SERVICE_ERROR", Message: message}
	}
}

func logLimenRequestFailure(stage, gateUserID, path string, statusCode int, duration time.Duration, requestBytes, responseBytes int, code string, err error) {
	logx.Errorf("[review-limen] request failed stage=%q user_id=%q path=%q http_status=%d duration_ms=%d request_bytes=%d response_bytes=%d code=%s error=%q",
		stage, gateUserID, path, statusCode, duration.Milliseconds(), requestBytes, responseBytes, code, err)
}

func (c *LimenClient) logRequest(stage, requestURL string, headers http.Header, body []byte) {
	if !c.config.DebugLogPayloads {
		return
	}
	logx.Infof("\n====================【需求审查 AI 请求开始】====================\n【调用阶段】%s\n【用户 ID】%s\n【请求方法】POST\n【请求地址】%s\n【请求头 x-gate-*】%s\n【完整请求体】\n%s\n====================【需求审查 AI 请求结束】====================",
		stage, strings.TrimSpace(headers.Get("x-gate-user-id")), requestURL, mustJSON(limenDebugHeaders(headers)), string(body))
}

func (c *LimenClient) logDownloadRequest(stage string, request *http.Request, query url.Values) {
	logx.Infof("[review-limen]\n====================【需求审查结果文件下载请求开始】====================\n【调用阶段】%s\n【用户 ID】%s\n【请求方法】%s\n【请求地址】%s\n【查询参数】%s\n【完整请求头】%s\n====================【需求审查结果文件下载请求结束】====================",
		stage, strings.TrimSpace(request.Header.Get("x-gate-user-id")), request.Method, request.URL.String(), mustJSON(query), mustJSON(limenDebugRequestHeaders(request.Header)))
}

func (c *LimenClient) logResponse(stage, gateUserID, requestURL string, statusCode int, headers http.Header, body []byte, readErr error) {
	if !c.config.DebugLogPayloads {
		return
	}
	contentLabel, logBody := limenResponseLogBody(stage, body)
	logx.Infof("\n====================【需求审查 AI 响应开始】====================\n【调用阶段】%s\n【用户 ID】%s\n【请求地址】%s\n【HTTP 状态】%d\n【响应 Content-Type】%s\n【读取错误】%v\n【%s】\n%s\n====================【需求审查 AI 响应结束】====================",
		stage, gateUserID, requestURL, statusCode, headers.Get("content-type"), readErr, contentLabel, string(logBody))
}

func limenResponseLogBody(stage string, body []byte) (string, []byte) {
	if stage == "创建 Thread" {
		return "完整原始响应体", body
	}
	var response struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(body, &response); err != nil || len(response.Messages) == 0 {
		return "响应体（未能提取最后一条 Message）", body
	}
	return "最后一条 Message", response.Messages[len(response.Messages)-1]
}

func (c *LimenClient) logNetworkError(stage, gateUserID, requestURL string, err error) {
	if !c.config.DebugLogPayloads {
		return
	}
	logx.Errorf("\n!!!!!!!!!!!!!!!!!!!!【需求审查 AI 网络请求失败】!!!!!!!!!!!!!!!!!!!!\n【调用阶段】%s\n【用户 ID】%s\n【请求地址】%s\n【错误】%v\n!!!!!!!!!!!!!!!!!!!!【需求审查 AI 网络请求失败】!!!!!!!!!!!!!!!!!!!!",
		stage, gateUserID, requestURL, err)
}

func (c *LimenClient) logValidationFailure(stage, gateUserID string, err error, content string) {
	logx.Errorf("[review-limen] validation failed stage=%q user_id=%q error=%q content_bytes=%d", stage, gateUserID, err, len(content))
	if !c.config.DebugLogPayloads {
		return
	}
	logx.Errorf("\n!!!!!!!!!!!!!!!!!!!!【需求审查 AI 返回内容校验失败】!!!!!!!!!!!!!!!!!!!!\n【调用阶段】%s\n【用户 ID】%s\n【具体校验错误】%v\n【提取后的 AI 文本】\n%s\n!!!!!!!!!!!!!!!!!!!!【需求审查 AI 返回内容校验失败】!!!!!!!!!!!!!!!!!!!!",
		stage, gateUserID, err, content)
}

func (c *LimenClient) logQualityAcceptanceWarnings(stage, gateUserID string, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	logx.Infof("[quality-review] AI response accepted with warnings stage=%s user_id=%q warnings=%s", stage, gateUserID, strings.Join(warnings, "; "))
}

func limenDebugHeaders(headers http.Header) map[string]string {
	values := make(map[string]string)
	for key, items := range headers {
		if strings.HasPrefix(strings.ToLower(key), "x-gate-") {
			values[key] = strings.Join(items, ",")
		}
	}
	return values
}

func limenDebugRequestHeaders(headers http.Header) map[string]string {
	values := make(map[string]string, len(headers))
	for key, items := range headers {
		value := strings.Join(items, ",")
		switch strings.ToLower(key) {
		case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-limen-token", "x-limen-codrive-token":
			value = "[REDACTED]"
		}
		values[key] = value
	}
	return values
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("<JSON 序列化失败: %v>", err)
	}
	return string(encoded)
}

func requirementInfoOutputPath(messageID, workItemID string) string {
	return "/mnt/user-data/outputs/requirement-info-review-" + strings.ToLower(strings.TrimSpace(messageID)) + "-" + strings.ToLower(strings.TrimSpace(workItemID)) + ".json"
}

func reviewArtifactInstructions(outputPath string) string {
	return `
请将最终结果作为合法 JSON 写入：
` + outputPath + `

文件要求：
1. 文件内容只能是一个合法 JSON 对象，不能包含 Markdown 代码块、解释文字或第二个 JSON 值。
2. 必须使用 write_file 创建该 JSON 文件。
3. 写入完成后必须调用 present_files 发布该文件。
4. 最终聊天回复不承载审查结果，只需简短说明结果文件已经发布。`
}

func buildReviewPrompt(snapshot ReviewSourceSnapshot, outputPath string) (string, error) {
	input, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	return `请组合使用 codrive_req_check 中的四个需求信息审查 Skill，对下面的完整需求快照进行一次审查。
只依据输入内容，不得编造信息。
priority 只能是 P0、P1、P2、P3；complexity 只能是 L1、L2、L3、L4；clientTypes 只能从 web、APP、H5、BE 中选择且至少一个，其中 BE 表示服务端。clientTypes 必须返回上述机器枚举值，不得返回中文“服务端”。
requirementType 只能是以下值之一：链上/WEB3/钱包/合约交互、交易产品/订单/策略、页面/UI/内容/SEO/多语言、平台配置/研发基建/统一化、资产/资金/账户/支付/法币、增长/营销/触达/运营/活动、注册/登录/KYC/安全、行情/数据/币种上下架、合规/风控/用户治理/清退、AI/网关/成本中心/内部工具、其它。
description 必须保留输入的内容格式：原值是富文本 HTML 时，返回完整且合法的 HTML 片段，保留原有图片、链接、表格及其他非文本结构，只修改必要的文字内容；不得新增输入中不存在的图片。原值是纯文本时可以返回纯文本。HTML 属性中的双引号必须按 JSON 字符串规则转义。
JSON 必须严格包含：
{
  "title": "建议标题",
  "description": "建议描述",
  "priority": "P0|P1|P2|P3",
  "complexity": "L1|L2|L3|L4",
  "requirementType": "给定需求类型枚举之一",
  "clientTypes": ["web|APP|H5|BE，至少一个"],
  "reasons": {"title":"", "description":"", "priority":"", "complexity":"", "requirementType":"", "clientTypes":""},
  "signals": []
}
需求快照：
` + string(input) + reviewArtifactInstructions(outputPath), nil
}

func buildInformationRepairPrompt(invalidContent string, validationErr error, outputPath string) string {
	encodedInvalidContent, _ := json.Marshal(invalidContent)
	return `上一次发布的审查结果文件无法解析，请进行唯一一次自动修复。
校验错误：` + validationErr.Error() + `
请保留原审查语义，只修复 JSON 语法、根对象类型或字段约束。上一次文件内容以 JSON string literal 编码如下：
` + string(encodedInvalidContent) + reviewArtifactInstructions(outputPath)
}

type suggestionPayload struct {
	Title              string            `json:"title"`
	Description        string            `json:"description"`
	Priority           string            `json:"priority"`
	Complexity         string            `json:"complexity"`
	RequirementType    string            `json:"requirementType"`
	RequirementTypeAlt string            `json:"req_type"`
	ClientTypes        []string          `json:"clientTypes"`
	ClientTypesAlt     []string          `json:"platforms"`
	Reasons            map[string]string `json:"reasons"`
	Signals            []string          `json:"signals"`
}

func parseSuggestion(content string) (AISuggestion, error) {
	jsonObject, err := extractSingleJSONObject(content)
	if err != nil {
		return AISuggestion{}, err
	}
	var payload suggestionPayload
	if err := json.Unmarshal(jsonObject, &payload); err != nil {
		return AISuggestion{}, err
	}
	if payload.RequirementType == "" {
		payload.RequirementType = payload.RequirementTypeAlt
	}
	if len(payload.ClientTypes) == 0 {
		payload.ClientTypes = payload.ClientTypesAlt
	}
	values := ConfirmValues{
		Title: payload.Title, Description: payload.Description, Priority: payload.Priority,
		Complexity: payload.Complexity, RequirementType: payload.RequirementType, ClientTypes: payload.ClientTypes,
	}
	if err := ValidateConfirmValues(values); err != nil {
		return AISuggestion{}, err
	}
	for _, field := range []string{"title", "description", "priority", "complexity", "requirementType", "clientTypes"} {
		if strings.TrimSpace(payload.Reasons[field]) == "" {
			return AISuggestion{}, fmt.Errorf("reason for %s is required", field)
		}
	}
	if payload.Signals == nil {
		payload.Signals = []string{}
	}
	return AISuggestion{Values: values, Reasons: payload.Reasons, Signals: payload.Signals}, nil
}

func extractSingleJSONObject(content string) ([]byte, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, fmt.Errorf("result file must contain exactly one JSON object: content is empty")
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	var object json.RawMessage
	if err := decoder.Decode(&object); err != nil {
		return nil, fmt.Errorf("result file must contain exactly one JSON object: %w", err)
	}
	if len(object) == 0 || object[0] != '{' {
		return nil, fmt.Errorf("result file must contain exactly one JSON object: root value is not an object")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("result file must contain exactly one JSON object: trailing JSON value is not allowed")
		}
		return nil, fmt.Errorf("result file must contain exactly one JSON object: trailing content is not allowed: %w", err)
	}
	return object, nil
}
