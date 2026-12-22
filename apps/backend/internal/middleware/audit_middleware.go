package middleware

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

// AuditMiddleware 配置驱动的审计中间件
// 匹配请求路由 -> 提取字段 -> 异步写入审计日志
type AuditMiddleware struct {
	svcCtx *svc.ServiceContext
	rules  []*model.AuditRules
	mu     sync.RWMutex
	stopCh chan struct{}
}

// NewAuditMiddleware 创建审计中间件
func NewAuditMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	mw := &AuditMiddleware{
		svcCtx: svcCtx,
		stopCh: make(chan struct{}),
	}

	// 启动时加载规则
	mw.loadRules()

	// 启动定时刷新 goroutine
	go mw.refreshLoop()

	return mw.Handle
}

// loadRules 从数据库加载所有启用的审计规则
func (m *AuditMiddleware) loadRules() {
	rules, err := m.svcCtx.AuditRulesModel.FindAllEnabled(context.Background())
	if err != nil {
		logx.Errorf("[audit] failed to load rules: %v", err)
		return
	}
	m.mu.Lock()
	m.rules = rules
	m.mu.Unlock()
	logx.Infof("[audit] loaded %d rules", len(rules))
}

// refreshLoop 每 5 分钟刷新一次规则缓存
func (m *AuditMiddleware) refreshLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.loadRules()
		case <-m.stopCh:
			return
		}
	}
}

// Stop 停止定时刷新
func (m *AuditMiddleware) Stop() {
	close(m.stopCh)
}

// Handle 中间件处理函数
func (m *AuditMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isPrivateAcceptanceManagementPath(r.URL.Path) {
			next(w, r)
			return
		}
		captureWriter := &captureResponseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
			body:           bytes.Buffer{},
		}

		// 在 handler 执行前捕获 request body（body 只能读取一次）
		var reqBody []byte
		if r.Body != nil && r.ContentLength > 0 {
			reqBody, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(reqBody))
		}

		// 执行后续 handler
		next(captureWriter, r)

		// 异步记录审计日志（传入已捕获的 reqBody）
		go m.recordAudit(r, captureWriter, reqBody)
	}
}

// recordAudit 匹配规则并记录审计日志
func (m *AuditMiddleware) recordAudit(r *http.Request, cw *captureResponseWriter, reqBody []byte) {
	if isPrivateAcceptanceManagementPath(r.URL.Path) {
		return
	}
	m.mu.RLock()
	rules := m.rules
	m.mu.RUnlock()

	if len(rules) == 0 {
		return
	}

	method := r.Method
	path := r.URL.Path

	var matchedRule *model.AuditRules
	for _, rule := range rules {
		if rule.Method != method {
			continue
		}
		if matchPathPattern(rule.PathPattern, path) {
			matchedRule = rule
			break
		}
	}

	if matchedRule == nil {
		return
	}

	// 解析 response body
	responseBody := cw.body.Bytes()
	if len(responseBody) == 0 {
		return
	}

	// 提取 context 字段
	ctxData := extractFieldExtractors(r, matchedRule.FieldExtractors, responseBody, reqBody)
	if len(ctxData) == 0 {
		return
	}
	ctxData = augmentAgentAuditContext(ctxData, reqBody, responseBody, cw.statusCode)

	// 获取操作人信息
	actorID := ""
	if uid := r.Context().Value(ctxkey.UserIDKey); uid != nil {
		actorID = uid.(string)
	}

	// 确定 resource_id
	resourceID := ""
	if rid, ok := ctxData["resource_id"].(string); ok {
		resourceID = rid
	}

	// 构建审计日志
	prevState := "{}" // 本期保留为空
	logx.WithContext(r.Context()).Infof("[audit] recording: resource_type=%s action_type=%s actor_id=%s",
		matchedRule.ResourceType, matchedRule.ActionType, actorID)

	ctxJSON, _ := json.Marshal(ctxData)
	log := &model.AuditLogs{
		ResourceType: matchedRule.ResourceType,
		ResourceId:   toNullString(resourceID),
		ActionType:   matchedRule.ActionType,
		ActorId:      toNullString(actorID),
		ActorName:    toNullString(""),
		ActorIp:      toNullString(getClientIP(r)),
		PrevState:    prevState,
		Context:      string(ctxJSON),
		CreatedAt:    time.Now(),
	}

	if _, err := m.svcCtx.AuditLogsModel.Insert(context.Background(), log); err != nil {
		logx.WithContext(r.Context()).Errorf("[audit] failed to insert log: %v", err)
	}
}

// captureResponseWriter 捕获 response body 的包装 Writer
type captureResponseWriter struct {
	http.ResponseWriter
	statusCode  int
	body        bytes.Buffer
	wroteHeader bool
}

func (w *captureResponseWriter) WriteHeader(statusCode int) {
	if !w.wroteHeader {
		w.statusCode = statusCode
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(statusCode)
	}
}

func (w *captureResponseWriter) Write(b []byte) (int, error) {
	w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

// matchPathPattern 将路径模式中的 :param 视为通配符进行匹配
func matchPathPattern(pattern, path string) bool {
	patternParts := splitPath(pattern)
	pathParts := splitPath(path)
	if len(patternParts) != len(pathParts) {
		return false
	}
	for i := range patternParts {
		if len(patternParts[i]) > 0 && patternParts[i][0] == ':' {
			continue
		}
		if patternParts[i] != pathParts[i] {
			return false
		}
	}
	return true
}

func splitPath(path string) []string {
	if len(path) == 0 {
		return []string{}
	}
	if path[0] == '/' {
		path = path[1:]
	}
	var parts []string
	start := 0
	for i := 0; i < len(path); i++ {
		if path[i] == '/' {
			parts = append(parts, path[start:i])
			start = i + 1
		}
	}
	parts = append(parts, path[start:])
	return parts
}

// extractFieldExtractors 从请求/响应中提取字段
func extractFieldExtractors(r *http.Request, extractorsJSON string, responseBody []byte, reqBody []byte) map[string]interface{} {
	var extractors []fieldExtractor
	if err := json.Unmarshal([]byte(extractorsJSON), &extractors); err != nil {
		return nil
	}

	result := make(map[string]interface{})

	// 解析 response body 为 JSON 以便提取
	var respMap map[string]interface{}
	_ = json.Unmarshal(responseBody, &respMap)

	for _, ext := range extractors {
		var val interface{}
		var found bool

		switch ext.Source {
		case "path":
			val, found = extractFromPath(r, ext.SourcePath)
		case "body":
			val, found = extractFromBody(r, ext.SourcePath, reqBody)
		case "response":
			val, found = extractFromJSON(respMap, ext.SourcePath)
		}

		if found {
			if valStr, ok := val.(string); ok && valStr == "" && ext.Required {
				continue
			}
			result[ext.FieldKey] = val
		} else if ext.Required {
			// 必填字段缺失，跳过此条审计
			return nil
		}
	}

	return result
}

type fieldExtractor struct {
	FieldKey   string `json:"field_key"`
	Source     string `json:"source"` // path / body / response
	SourcePath string `json:"source_path"`
	Required   bool   `json:"required"`
}

func extractFromPath(r *http.Request, sourcePath string) (interface{}, bool) {
	// go-zero 路由参数不会自动注入 r.Form，需要直接从 URL 路径提取
	// 先检查 r.Form
	if vals := r.Form[sourcePath]; len(vals) > 0 {
		return vals[0], true
	}
	// 从 URL.Path 直接提取（如 /api/requirements/:id/cards/:cardId）
	// 这里通过匹配 URL 路径段
	parts := splitPath(r.URL.Path)
	if sourcePath == "id" {
		for i, part := range parts {
			if part == "requirements" && i+1 < len(parts) {
				return parts[i+1], true
			}
		}
	}
	// 根据 sourcePath 推断对应的路径段
	// id -> 第 3 段 (requirements/:id/...)
	// cardId -> 第 5 段 (requirements/:id/cards/:cardId)
	pathParamMap := map[string]int{
		"cardId": 4, // /api/requirements/{id}/cards/{cardId} -> index 4
	}
	if idx, ok := pathParamMap[sourcePath]; ok && idx < len(parts) {
		return parts[idx], true
	}
	return "", false
}

// augmentAgentAuditContext copies only the approved Agent MCP fields into audit context.
func augmentAgentAuditContext(ctxData map[string]interface{}, reqBody, responseBody []byte, statusCode int) map[string]interface{} {
	if ctxData == nil {
		ctxData = make(map[string]interface{})
	}
	var request map[string]interface{}
	if json.Unmarshal(reqBody, &request) != nil {
		return ctxData
	}
	mcpContext, ok := request["mcp_context"].(map[string]interface{})
	if !ok {
		return ctxData
	}
	copyAgentString := func(source, target string) {
		if value, ok := mcpContext[source].(string); ok && value != "" {
			ctxData[target] = value
		}
	}
	copyAgentString("action_id", "actionId")
	copyAgentString("source_app", "sourceApp")
	copyAgentString("mcp_client_id", "mcpClientId")
	copyAgentString("mcp_tool", "mcpTool")
	copyAgentString("turn_id", "turnId")
	if _, ok := ctxData["actionId"]; !ok {
		return ctxData
	}
	ctxData["via"] = "agent"

	var response map[string]interface{}
	_ = json.Unmarshal(responseBody, &response)
	data, _ := response["data"].(map[string]interface{})
	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices && data != nil {
		if status, ok := data["status"].(string); ok && status != "" {
			ctxData["executionStatus"] = status
		} else {
			ctxData["executionStatus"] = "succeeded"
		}
		for source, target := range map[string]string{
			"result":         "result",
			"result_ref":     "resultRef",
			"change_records": "changeRecords",
		} {
			if value, ok := data[source]; ok {
				ctxData[target] = value
			}
		}
		return ctxData
	}

	ctxData["executionStatus"] = "failed"
	ctxData["error"] = map[string]interface{}{
		"code":    response["code"],
		"message": response["message"],
	}
	return ctxData
}

func extractFromBody(r *http.Request, sourcePath string, reqBody []byte) (interface{}, bool) {
	if len(reqBody) == 0 {
		return "", false
	}
	var bodyMap map[string]interface{}
	if err := json.Unmarshal(reqBody, &bodyMap); err != nil {
		return "", false
	}
	return extractFromJSON(bodyMap, sourcePath)
}

func extractFromJSON(data map[string]interface{}, sourcePath string) (interface{}, bool) {
	if data == nil || sourcePath == "" {
		return nil, false
	}
	parts := splitJSONPath(sourcePath)
	current := data
	for i, part := range parts {
		if i == len(parts)-1 {
			val, ok := current[part]
			if ok && val == nil {
				return model.JSONCleared, true
			}
			if ok {
				if s, ok := val.(string); ok && s == "" {
					return model.JSONCleared, true
				}
			}
			return val, ok
		}
		next, ok := current[part]
		if !ok {
			return nil, false
		}
		if m, ok := next.(map[string]interface{}); ok {
			current = m
		} else {
			return nil, false
		}
	}
	return nil, false
}

func splitJSONPath(path string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(path); i++ {
		if path[i] == '.' {
			if part := path[start:i]; part != "" {
				parts = append(parts, part)
			}
			start = i + 1
		}
	}
	if part := path[start:]; part != "" {
		parts = append(parts, part)
	}
	return parts
}

func toNullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func getClientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return ip
	}
	if ip := r.Header.Get("X-Real-Ip"); ip != "" {
		return ip
	}
	return r.RemoteAddr
}
