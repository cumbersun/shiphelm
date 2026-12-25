package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

// trackedMethods lists HTTP methods that are logged by default.
var trackedMethods = map[string]struct{}{
	"POST":   {},
	"PATCH":  {},
	"DELETE": {},
	"PUT":    {},
}

// RequestEventMiddleware writes request events to request_events table
// after the handler returns (single-phase: always status='completed' or 'failed').
// Default: logs all POST/PATCH/DELETE/PUT requests.
// Configurable ignore list filters out specific routes.
type RequestEventMiddleware struct {
	svcCtx      *svc.ServiceContext
	env         string
	enabled     bool
	captureBody bool
	ignoreList  []IgnoreRoute
}

// IgnoreRoute is a route to skip logging (matches PermissionWhiteList pattern).
type IgnoreRoute struct {
	Path   string `yaml:"path"`
	Method string `yaml:"method"`
}

// NewRequestEventMiddleware creates the middleware.
func NewRequestEventMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return newRequestEventMiddleware(svcCtx, svcCtx.ConfPtr().RequestEventEnabled(), true, "outer")
}

func newRequestEventMiddleware(svcCtx *svc.ServiceContext, enabled, captureBody bool, scope string) rest.Middleware {
	cfg := svcCtx.Conf()
	mw := &RequestEventMiddleware{
		svcCtx:      svcCtx,
		env:         os.Getenv("AICP_ENV"),
		enabled:     enabled,
		captureBody: captureBody,
	}
	if mw.env == "" {
		mw.env = "default"
	}

	// Load ignore list from config.
	if len(cfg.RequestEvent.IgnoreList) > 0 {
		mw.ignoreList = make([]IgnoreRoute, len(cfg.RequestEvent.IgnoreList))
		for i, item := range cfg.RequestEvent.IgnoreList {
			mw.ignoreList[i] = IgnoreRoute{
				Path:   item.Path,
				Method: item.Method,
			}
		}
	}

	logx.Infof("[request_event] initialized (scope=%s, enabled=%v, capture_body=%v, env=%s, ignore_count=%d)", scope, mw.enabled, mw.captureBody, mw.env, len(mw.ignoreList))

	return mw.Handle
}

// Handle implements the middleware.
func (m *RequestEventMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		method := r.Method
		path := r.URL.Path

		// Inject method+path into context for DeprecatedRoutes matching.
		ctx := context.WithValue(r.Context(), ctxkey.HTTPMethodKey, method)
		ctx = context.WithValue(ctx, ctxkey.HTTPPathKey, path)
		r = r.WithContext(ctx)
		// Privileged BUG reads may contain cross-space descriptions. They are
		// observed as metadata by MCP, never captured as request/response events.
		if ctxkey.AgentBugReadAll(ctx) {
			next(w, r)
			return
		}

		// 总开关关闭时不记录。
		if !m.enabled {
			next(w, r)
			return
		}

		// Default: only track mutation methods.
		if _, ok := trackedMethods[method]; !ok {
			next(w, r)
			return
		}

		// Skip if in ignore list.
		if m.shouldIgnore(method, path) {
			next(w, r)
			return
		}

		captureWriter := &captureResponseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
			body:           bytes.Buffer{},
		}

		// Capture request body (can only read once). Multipart and raw binary
		// uploads are not buffered here: the response and persisted artifact row contain the ID
		// needed by event-consumer, while buffering the file would double memory.
		var reqBody []byte
		ct := r.Header.Get("Content-Type")
		if m.captureBody && !strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") && !strings.HasPrefix(strings.ToLower(ct), "application/octet-stream") && r.Body != nil && r.ContentLength > 0 {
			reqBody, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(reqBody))
		}

		// For non-JSON content types, extract lightweight form fields instead of raw body.
		var formFields map[string]string
		if strings.Contains(ct, "json") {
			// JSON body: store raw bytes as-is
		} else if strings.HasPrefix(ct, "multipart/form-data") && len(reqBody) > 0 {
			formFields = extractMultipartFields(reqBody, ct)
		} else if strings.HasPrefix(ct, "application/x-www-form-urlencoded") && len(reqBody) > 0 {
			formFields = parseFormURL(reqBody)
		}

		requestID := uuid.New().String()

		// Execute handler.
		next(captureWriter, r)

		// Capture user info from context (set by upstream auth middleware).
		userID := ""
		username := ""
		if uid := r.Context().Value(ctxkey.UserIDKey); uid != nil {
			userID = uid.(string)
		}
		if uname := r.Context().Value(ctxkey.SsoUsernameKey); uname != nil {
			username = uname.(string)
		}

		// Persist before returning from the middleware. A successful mutation must
		// not lose its event when the process is restarted immediately afterwards.
		m.recordRequestEvent(r, captureWriter, reqBody, formFields, requestID, userID, username)
	}
}

// shouldIgnore checks if the route should be skipped.
func (m *RequestEventMiddleware) shouldIgnore(method, path string) bool {
	// These responses or request bodies contain one-use authorization secrets.
	// Do not let deployment-level event settings opt them back into raw capture.
	if path == "/internal/v1/mcp-statistics" || path == "/api/agent/mcp-statistics" {
		return true
	}
	if path == "/api/mcp/tokens" || strings.HasPrefix(path, "/api/mcp/tokens/") {
		return true
	}
	if path == "/api/execution/local-gateway/install-token" ||
		path == "/api/execution/local-gateway/setup-ticket" ||
		path == "/api/execution/local-gateway/devices" ||
		strings.HasPrefix(path, "/api/execution/local-gateway/devices/") ||
		strings.HasPrefix(path, "/internal/v1/local-gateways/") {
		return true
	}
	// PMO commands contain unpublished role decisions and immutable private
	// audit receipts. They must never enter the generic downstream request
	// event stream; committed public task/source events use the domain outbox.
	if isPrivateAcceptanceManagementPath(path) {
		return true
	}
	for _, rule := range m.ignoreList {
		if matchIgnoreRule(rule, method, path) {
			return true
		}
	}
	return false
}

// matchIgnoreRule 判断一条忽略规则是否命中当前请求。
//
// 支持三种写法，前两种是历史写法，语义保持不变：
//  1. 路径完全相等：/api/gateway/config
//  2. 以 "/*" 结尾：/api/query/views/* —— 前缀匹配，可跨多段（历史行为）
//  3. 路径中段通配（REQ-3774 新增）：单个 "*" 匹配一个路径段，"**" 匹配任意剩余后缀；
//     "*" 也可以只通配一段里的一部分，例如 /api/agent/*:search 命中 /api/agent/bugs:search。
//     例如 /api/agent/work-items/*/artifact-uploads:prepare 能命中带 uuid 的真实路径。
//
// 第 3 种是为 Agent 写路由准备的：这类路径的变量在中段，用前两种写法配不出来，
// 退而求其次写成 /api/agent/work-items/* 会连同该资源的更新、删除一起误伤。
// 顺带救活忽略名单里既有的 /api/requirements/*/cards/start_1/complete ——
// 它一直是中段通配，在第 3 种写法之前永远不会命中。
func matchIgnoreRule(rule IgnoreRoute, method, path string) bool {
	// Method match: "*" means all methods.
	if rule.Method != "*" && rule.Method != method {
		return false
	}

	// 1) 精确相等。
	if rule.Path == path {
		return true
	}
	// 2) 历史的 "/*" 后缀写法：前缀匹配，可跨多段。放在中段通配之前，
	//    保证既有规则的命中面只增不减。
	if strings.HasSuffix(rule.Path, "/*") {
		prefix := rule.Path[:len(rule.Path)-1] // "/api/projects/"
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	// 3) 中段通配。
	return matchIgnorePathSegments(rule.Path, path)
}

// matchIgnorePathSegments 按路径段比对规则与真实路径。
// "**" 通配任意剩余后缀（含零段），只允许出现在末尾；其余每段交给 matchIgnoreSegment。
// 规则里不含通配符时退化为逐段相等，与精确匹配等价。
func matchIgnorePathSegments(rulePath, path string) bool {
	ruleParts := strings.Split(rulePath, "/")
	pathParts := strings.Split(path, "/")

	for i, part := range ruleParts {
		if part == "**" {
			// "**" 只在末尾有意义；写在中间时不做贪婪回溯，直接判定不命中，
			// 避免规则写法歧义导致忽略面被意外放大。
			return i == len(ruleParts)-1
		}
		if i >= len(pathParts) {
			return false
		}
		if !matchIgnoreSegment(part, pathParts[i]) {
			return false
		}
	}
	return len(ruleParts) == len(pathParts)
}

// matchIgnoreSegment 匹配单个路径段。整段就是 "*" 时通配整段；"*" 也可以带字面
// 前后缀，例如 "*:search" 命中 "bugs:search" —— Agent 侧"资源:动作"是既有路径形状，
// 只读检索接口全长这样，有了它三四条规则就能把整片只读接口挡在 request_events 之外，
// 不必给每个接口在三个环境各配一条。
//
// 通配部分必须至少吃掉一个字符：否则 "*:search" 会连 ":search" 这种空资源名一起收下。
// 一段里只允许出现一个 "*"，多个通配的语义没人写得清，直接判不命中。
func matchIgnoreSegment(pattern, actual string) bool {
	if pattern == actual {
		return true
	}
	prefix, suffix, found := strings.Cut(pattern, "*")
	if !found || strings.Contains(suffix, "*") {
		return false
	}
	if len(actual) <= len(prefix)+len(suffix) {
		return false
	}
	return strings.HasPrefix(actual, prefix) && strings.HasSuffix(actual, suffix)
}

// recordRequestEvent writes request events to request_events table.
func (m *RequestEventMiddleware) recordRequestEvent(r *http.Request, cw *captureResponseWriter, reqBody []byte, formFields map[string]string, requestID string, userID string, username string) {
	method := r.Method
	path := r.URL.Path

	statusCode := cw.statusCode
	status := requestEventCompletionStatus(statusCode)

	traceID := r.Header.Get("X-Trace-ID")
	if traceID == "" {
		traceID = uuid.New().String()
	}

	logx.Infof("[request_event] request_id=%s method=%s path=%s user=%s(%s) status=%s",
		requestID, method, path, username, userID, status)

	if m.svcCtx.DefaultDB == nil {
		return
	}

	var reqBodyVal, respBodyVal any
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "json") && len(reqBody) > 0 {
		reqBodyVal = redactSignedURLCredentials(string(reqBody))
	} else if formFields != nil && len(formFields) > 0 {
		b, _ := json.Marshal(formFields)
		reqBodyVal = redactSignedURLCredentials(string(b))
	}
	respBytes := cw.body.Bytes()
	if len(respBytes) > 0 {
		respBodyVal = redactSignedURLCredentials(string(respBytes))
	}

	var userIDVal, usernameVal any
	if userID != "" {
		userIDVal = userID
	}
	if username != "" {
		usernameVal = username
	}

	operationID := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if operationID == "" {
		operationID = strings.TrimSpace(r.Header.Get("X-Operation-Id"))
	}
	if operationID == "" {
		if value, ok := r.Context().Value(ctxkey.ActivityOperationIDKey).(string); ok {
			operationID = strings.TrimSpace(value)
		}
	}
	var operationIDVal any
	if operationID != "" && len(operationID) <= 128 {
		operationIDVal = operationID
	}
	err := m.svcCtx.DefaultDB.Exec(
		`INSERT INTO request_events (request_id, trace_id, env, method, path, user_id, username, operation_id, request_body, response_body, status_code, status, completed_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NOW())`,
		requestID,
		traceID,
		m.env,
		method,
		path,
		userIDVal,
		usernameVal,
		operationIDVal,
		reqBodyVal,
		respBodyVal,
		statusCode,
		status,
	).Error
	if err != nil {
		logx.Errorf("[request_event] insert failed: %v", err)
	}
}

// signedURLCredentialPattern 匹配预签名 URL 里的凭证类查询参数值。
// 覆盖两家对象存储：AWS S3 SigV4（pre / prod）与腾讯 COS（test），两边参数名不同，
// 只按其中一家写会在另一个环境失效。参数名大小写不敏感；值取到下一个 &、引号、
// 空白或反斜杠（JSON 转义）为止。q-signature 必须排在 signature 前面。
var signedURLCredentialPattern = regexp.MustCompile(`(?i)((?:X-Amz-Signature|X-Amz-Credential|X-Amz-Security-Token|q-signature|q-ak|signature)=)[^&"'\\\s]+`)

var bugAttachmentUploadSignaturePattern = regexp.MustCompile(`(?i)("X-Codrive-Upload-Signature"\s*:\s*")[0-9a-f]{64}(")`)

// redactSignedURLCredentials 抹掉请求体/响应体里的上传凭证。
//
// request_events 原样留存请求体与响应体，而 artifact 直传的 prepare 响应里就是一枚
// 预签名 PUT URL（含签名与访问密钥）。忽略名单能挡住 prepare 这一条路由，但那是一份
// 跑在配置中心里的名单：漏配、改完没重启、新增路由忘了加，任何一种都会让凭证被永久
// 写进数据库，而且不会报错。这里做的是与路由无关的兜底，两层都在，少一层也不至于泄露。
//
// 常态下请求体里根本没有这些参数，因此先做一次廉价的子串预检，命中才走正则。
// 预检用 "ignature" 这个片段同时覆盖 Signature / signature / q-signature 三种写法。
func redactSignedURLCredentials(body string) string {
	if body == "" {
		return body
	}
	body = mcptoken.Redact(body)
	if !strings.Contains(body, "ignature") && !strings.Contains(body, "X-Amz-") && !strings.Contains(body, "q-ak=") {
		return body
	}
	body = signedURLCredentialPattern.ReplaceAllString(body, "${1}<redacted>")
	return bugAttachmentUploadSignaturePattern.ReplaceAllString(body, "${1}<redacted>${2}")
}

func requestEventCompletionStatus(statusCode int) string {
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return "failed"
	}
	return "completed"
}

// extractMultipartFields parses multipart/form-data body and returns text form fields (excluding file fields).
func extractMultipartFields(body []byte, contentType string) map[string]string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil
	}
	boundary, ok := params["boundary"]
	if !ok {
		return nil
	}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	form, err := reader.ReadForm(32 << 20) // 32MB max memory
	if err != nil {
		return nil
	}
	fields := make(map[string]string)
	for k, vals := range form.Value {
		if len(vals) > 0 {
			fields[k] = vals[0]
		}
	}
	return fields
}

// parseFormURL parses application/x-www-form-urlencoded body and returns key-value pairs.
func parseFormURL(body []byte) map[string]string {
	values, err := url.ParseQuery(string(body))
	if err != nil {
		return nil
	}
	fields := make(map[string]string)
	for k, vals := range values {
		if len(vals) > 0 {
			fields[k] = vals[0]
		}
	}
	return fields
}
