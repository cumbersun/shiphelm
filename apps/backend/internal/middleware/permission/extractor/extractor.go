package extractor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// 路径参数正则映射表
// key: 参数名，value: 正则表达式（捕获组为参数值）
var pathRegexps = map[string]*regexp.Regexp{
	"space_id":            regexp.MustCompile(`/api/(?:spaces|namespaces)/([^/]+)`),
	"business_id":         regexp.MustCompile(`/api/businesses/([^/]+)`),
	"project_id":          regexp.MustCompile(`/api/projects/([^/]+)`),
	"requirement_id":      regexp.MustCompile(`/api/requirements/([^/]+)`),
	"card_id":             regexp.MustCompile(`/api/requirements/[^/]+/cards/([^/]+)`),
	"user_group_id":       regexp.MustCompile(`/api/user-groups/([^/]+)`),
	"permission_group_id": regexp.MustCompile(`/api/permission-groups/([^/]+)`),
	"template_id":         regexp.MustCompile(`/api/requirement-templates/([^/]+)`),
	"task_id":             regexp.MustCompile(`/api/tasks/([^/]+)`),
}

// extractPathID 通用路径参数提取函数
// 从 URL 路径中提取指定参数的值，支持参数在任意位置
// 例：/api/businesses/:id -> extractPathID(r, "business_id") 返回 id
//
//	/tasks/:task_id/status -> extractPathID(r, "task_id") 返回 task_id
func extractPathID(r *http.Request, paramName string) string {
	re, exists := pathRegexps[paramName]
	if !exists {
		return ""
	}

	matches := re.FindStringSubmatch(r.URL.Path)
	if len(matches) == 2 {
		return matches[1]
	}
	return ""
}

// extractParamFromRequest 通用参数提取工具函数
// 支持从以下位置提取参数（按优先级）：
// 1. URL 路径参数（如 /api/spaces/:id）
// 2. Query 参数（如 ?spaceId=xxx 或 ?space_id=xxx）
// 3. JSON Body（如 {"spaceId": "xxx"} 或 {"space_id": "xxx"}）
//
// 参数说明：
//   - r: HTTP 请求
//   - paramName: 参数名（支持驼峰命名和下划线命名，如 "spaceId" 或 "space_id"）
//   - pathParamName: 路径参数名（用于正则匹配，如 "space_id"）
//
// 返回：
//   - 参数值（如果找到）
//   - 空字符串（如果未找到）
func extractParamFromRequest(r *http.Request, paramName string, pathParamName string) string {
	// 1. 优先从 URL 路径提取
	if pathParamName != "" {
		pathValue := extractPathID(r, pathParamName)
		if pathValue != "" {
			return pathValue
		}
	}

	// 2. 从 Query 参数获取（支持驼峰和下划线命名）
	// 优先检查驼峰命名
	queryValue := r.URL.Query().Get(paramName)
	if queryValue != "" {
		return strings.TrimSpace(queryValue)
	}

	// 检查下划线命名（将驼峰转为下划线）
	underscoreName := camelToUnderscore(paramName)
	if underscoreName != paramName {
		queryValue = r.URL.Query().Get(underscoreName)
		if queryValue != "" {
			return strings.TrimSpace(queryValue)
		}
	}

	// 3. 从 JSON Body 提取（支持 POST/PUT/PATCH 请求）
	if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
		bodyValue := extractParamFromBody(r, paramName)
		if bodyValue != "" {
			return bodyValue
		}
	}

	return ""
}

// extractParamFromBody 从 JSON Body 中提取参数
// 注意：此函数会读取请求 Body，但不影响后续处理（使用 GetBody 或重新构造）
func extractParamFromBody(r *http.Request, paramName string) string {
	// 确保请求体可重复读取
	var bodyBytes []byte
	var err error

	// 尝试使用 GetBody（如果可用）
	if r.GetBody != nil {
		body, err := r.GetBody()
		if err != nil {
			return ""
		}
		defer body.Close()
		bodyBytes, err = io.ReadAll(body)
		if err != nil {
			return ""
		}
	} else if r.Body != nil {
		// 降级：直接读取 Body（注意：这可能会影响后续读取）
		bodyBytes, err = io.ReadAll(r.Body)
		if err != nil {
			return ""
		}
		// 重新构造 Body 以便后续读取
		r.Body = io.NopCloser(strings.NewReader(string(bodyBytes)))
	} else {
		return ""
	}

	// 解析 JSON
	var data map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &data); err != nil {
		// JSON 解析失败，返回空
		return ""
	}

	// 尝试驼峰命名
	if val, ok := data[paramName]; ok {
		if strVal, ok := val.(string); ok && strVal != "" {
			return strVal
		}
	}

	// 尝试下划线命名
	underscoreName := camelToUnderscore(paramName)
	if underscoreName != paramName {
		if val, ok := data[underscoreName]; ok {
			if strVal, ok := val.(string); ok && strVal != "" {
				return strVal
			}
		}
	}

	// Agent MCP 的协议 envelope 将业务参数放在 arguments 下。仅对私有
	// /api/agent/* 路由读取这一层，避免改变现有前后端接口的通用 Body 语义。
	if strings.HasPrefix(r.URL.Path, "/api/agent/") {
		if arguments, ok := data["arguments"].(map[string]interface{}); ok {
			containers := []map[string]interface{}{arguments}
			if patch, ok := arguments["patch"].(map[string]interface{}); ok {
				containers = append(containers, patch)
			}
			for _, container := range containers {
				if value := stringValue(container, paramName); value != "" {
					return value
				}
				if underscoreName != paramName {
					if value := stringValue(container, underscoreName); value != "" {
						return value
					}
				}
			}
		}
	}

	return ""
}

func stringValue(data map[string]interface{}, key string) string {
	value, ok := data[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

// camelToUnderscore 将驼峰命名转换为下划线命名
// 例：spaceId -> space_id, userID -> user_id
func camelToUnderscore(s string) string {
	var result strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				result.WriteRune('_')
			}
			result.WriteRune(r + 32) // 转为小写
		} else {
			result.WriteRune(r)
		}
	}
	return result.String()
}

// SpaceIDExtractor 空间 ID 提取器接口
type SpaceIDExtractor interface {
	// Extract 提取空间 ID
	Extract(ctx context.Context, r *http.Request) string

	// SetNext 设置下一个提取器
	SetNext(extractor SpaceIDExtractor) SpaceIDExtractor
}

// baseExtractor 基础提取器（实现 SetNext）
type baseExtractor struct {
	next SpaceIDExtractor
}

// SetNext 设置下一个提取器
func (b *baseExtractor) SetNext(extractor SpaceIDExtractor) SpaceIDExtractor {
	b.next = extractor
	return extractor
}

// extractNext 执行下一个提取器
func (b *baseExtractor) extractNext(ctx context.Context, r *http.Request) string {
	if b.next != nil {
		return b.next.Extract(ctx, r)
	}
	return ""
}
