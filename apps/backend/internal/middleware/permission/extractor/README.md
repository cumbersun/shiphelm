# 参数提取器使用指南

## 概述

本目录包含权限校验系统中的参数提取器，负责从 HTTP 请求中提取各种资源 ID（空间 ID、业务线 ID、用户组 ID 等）。

## 核心功能

### 通用参数提取工具

`extractParamFromRequest()` 函数支持从以下位置提取参数（按优先级）：

1. **URL 路径参数**（如 `/api/spaces/:id`）
2. **Query 参数**（如 `?spaceId=xxx` 或 `?space_id=xxx`）
3. **JSON Body**（如 `{"spaceId": "xxx"}` 或 `{"space_id": "xxx"}`）

## 使用示例

### 示例 1：在提取器中使用通用工具

```go
// DirectSpaceIDExtractor 使用示例
func (e *DirectSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
    // 使用通用参数提取工具函数
    // 参数说明：
    //   - r: HTTP 请求
    //   - "spaceId": 参数名（支持驼峰和下划线命名）
    //   - "space_id": 路径参数名（用于正则匹配）
    spaceID := extractParamFromRequest(r, "spaceId", "space_id")
    if spaceID != "" {
        return spaceID
    }
    
    // 降级：尝试从下一个提取器获取
    return e.extractNext(ctx, r)
}
```

### 示例 2：为其他资源创建提取器

假设需要创建一个 `BusinessIDExtractor`：

```go
// BusinessIDExtractor 业务线 ID 提取器
type BusinessIDExtractor struct {
    baseExtractor
}

func (e *BusinessIDExtractor) Extract(ctx context.Context, r *http.Request) string {
    // 使用通用工具函数提取 businessId
    businessID := extractParamFromRequest(r, "businessId", "business_id")
    if businessID != "" {
        return businessID
    }
    
    // 降级：尝试从下一个提取器获取
    return e.extractNext(ctx, r)
}
```

### 示例 3：支持多种参数命名

通用工具函数自动支持驼峰和下划线命名：

```go
// 以下请求都能正确提取参数：

// 1. Query 参数 - 驼峰命名
GET /api/resources?spaceId=xxx

// 2. Query 参数 - 下划线命名
GET /api/resources?space_id=xxx

// 3. JSON Body - 驼峰命名
POST /api/resources
{"spaceId": "xxx"}

// 4. JSON Body - 下划线命名
POST /api/resources
{"space_id": "xxx"}
```

## 支持的参数类型

### 路径参数正则映射

在 `extractor.go` 中定义了以下路径参数正则：

| 参数名 | 路径模式 | 示例 |
|--------|---------|------|
| `space_id` | `/api/(?:spaces\|namespaces)/([^/]+)` | `/api/spaces/xxx` |
| `business_id` | `/api/businesses/([^/]+)` | `/api/businesses/xxx` |
| `project_id` | `/api/projects/([^/]+)` | `/api/projects/xxx` |
| `requirement_id` | `/api/requirements/([^/]+)` | `/api/requirements/xxx` |
| `card_id` | `/api/requirements/[^/]+/cards/([^/]+)` | `/api/requirements/xxx/cards/yyy` |
| `user_group_id` | `/api/user-groups/([^/]+)` | `/api/user-groups/xxx` |
| `permission_group_id` | `/api/permission-groups/([^/]+)` | `/api/permission-groups/xxx` |
| `template_id` | `/api/requirement-templates/([^/]+)` | `/api/requirement-templates/xxx` |
| `task_id` | `/api/tasks/([^/]+)` | `/api/tasks/xxx` |

## Body 读取机制

### 可重复读取 Body

`extractParamFromBody()` 函数使用以下策略确保 Body 可重复读取：

1. **优先使用 `GetBody`**：如果 `r.GetBody != nil`，使用它来获取 Body 的副本
2. **降级处理**：如果 `GetBody` 不可用，直接读取 `r.Body` 并重新构造

```go
// 使用 GetBody（推荐）
if r.GetBody != nil {
    body, err := r.GetBody()
    defer body.Close()
    bodyBytes, _ := io.ReadAll(body)
}

// 降级：重新构造 Body
r.Body = io.NopCloser(strings.NewReader(string(bodyBytes)))
```

### 注意事项

- ⚠️ 只有在使用 `GetBody` 时才能保证 Body 完全可重复读取
- ⚠️ 在降级模式下，后续读取 Body 的代码应该能处理已读取的情况
- ✅ go-zero 框架通常会自动设置 `GetBody`

## 错误处理

通用工具函数在以下情况返回空字符串：

1. 参数不存在
2. JSON 解析失败
3. Body 读取失败
4. 参数值不是字符串类型

```go
// 安全的错误处理
bodyValue := extractParamFromBody(r, paramName)
if bodyValue != "" {
    return bodyValue
}
// 自动降级到下一个提取器
```

## 驼峰转下划线转换

`camelToUnderscore()` 函数自动将驼峰命名转换为下划线命名：

```go
camelToUnderscore("spaceId")      // "space_id"
camelToUnderscore("userID")       // "user_id"
camelToUnderscore("businessLine") // "business_line"
```

这确保了参数命名的向后兼容性。

## 责任链模式

所有提取器都实现了责任链模式：

```go
// 构建责任链
direct := &DirectSpaceIDExtractor{}
project := &ProjectToSpaceIDExtractor{...}
requirement := &RequirementToSpaceIDExtractor{...}

direct.SetNext(project).SetNext(requirement)

// 执行提取
spaceID := direct.Extract(ctx, r)
// 如果 direct 提取失败，自动尝试 project，再尝试 requirement
```

## 测试建议

### 单元测试示例

```go
func TestExtractParamFromRequest(t *testing.T) {
    tests := []struct {
        name       string
        method     string
        url        string
        body       string
        paramName  string
        pathParam  string
        expectValue string
    }{
        {
            name:        "从 URL 路径提取",
            method:      "GET",
            url:         "/api/spaces/123",
            paramName:   "spaceId",
            pathParam:   "space_id",
            expectValue: "123",
        },
        {
            name:        "从 Query 参数提取",
            method:      "GET",
            url:         "/api/spaces?spaceId=456",
            paramName:   "spaceId",
            pathParam:   "space_id",
            expectValue: "456",
        },
        {
            name:        "从 JSON Body 提取",
            method:      "POST",
            url:         "/api/user-groups",
            body:        `{"spaceId": "789"}`,
            paramName:   "spaceId",
            pathParam:   "space_id",
            expectValue: "789",
        },
    }
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            req := httptest.NewRequest(tt.method, tt.url, strings.NewReader(tt.body))
            result := extractParamFromRequest(req, tt.paramName, tt.pathParam)
            if result != tt.expectValue {
                t.Errorf("expected %s, got %s", tt.expectValue, result)
            }
        })
    }
}
```

## 最佳实践

1. ✅ **优先使用通用工具函数**：不要重复实现参数提取逻辑
2. ✅ **保持向后兼容**：同时支持 Query 参数和 JSON Body
3. ✅ **支持多种命名**：同时支持驼峰和下划线命名
4. ✅ **使用责任链**：确保提取失败时能降级到下一个提取器
5. ✅ **错误处理**：提取失败返回空字符串，不要抛出异常

## 相关文件

- `extractor.go` - 基础接口和通用工具函数
- `direct_extractor.go` - 直接参数提取器（使用通用工具）
- `space_extractor_chain.go` - 空间 ID 提取链管理器
- `*_extractor.go` - 其他专用提取器

## 更新日志

### 2026-04-22 - 重大重构
- ✅ 添加 `extractParamFromRequest()` 通用工具函数
- ✅ 支持从 JSON Body 中提取参数
- ✅ 自动支持驼峰和下划线命名
- ✅ 修复空间管理员创建用户组 403 错误
- ✅ 重构所有提取器使用通用工具函数
  - `DirectSpaceIDExtractor`
  - `ProjectToSpaceIDExtractor`
  - `RequirementToSpaceIDExtractor`
  - `BusinessToSpaceIDExtractor`
  - `CardToSpaceIDExtractor`
  - `UserGroupToSpaceIDExtractor`
  - `PermissionGroupToSpaceIDExtractor`
  - `RequirementTemplateToSpaceIDExtractor`
- ✅ 添加 `task_id` 路径参数支持

### 2026-04-22 - 初始版本
- ✅ 基础提取器框架
- ✅ 责任链模式实现
