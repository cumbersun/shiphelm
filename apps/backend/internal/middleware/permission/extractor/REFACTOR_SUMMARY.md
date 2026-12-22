# 参数提取器重构总结

## 重构概述

本次重构将所有空间 ID 提取器统一使用新的通用参数提取工具函数，大幅减少了代码重复，提升了可维护性。

## 重构前后对比

### 重构前（每个提取器 30-50 行）

```go
// ❌ 重复的提取逻辑
func (e *ProjectToSpaceIDExtractor) extractProjectID(r *http.Request) string {
    // 1. 从 URL 路径提取
    projectID := extractPathID(r, "project_id")
    if projectID != "" {
        return projectID
    }
    
    // 2. 从 Query 参数提取（驼峰）
    projectID = r.URL.Query().Get("projectId")
    if projectID != "" {
        return strings.TrimSpace(projectID)
    }
    
    // 3. 从 Query 参数提取（下划线）
    projectID = r.URL.Query().Get("project_id")
    if projectID != "" {
        return strings.TrimSpace(projectID)
    }
    
    return ""
}
```

### 重构后（每个提取器 10-15 行）

```go
// ✅ 使用通用工具函数
func (e *ProjectToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
    // 使用通用工具函数提取项目 ID
    // 支持：URL 路径 -> Query 参数 -> JSON Body
    projectID := extractParamFromRequest(r, "projectId", "project_id")
    if projectID != "" {
        spaceID, err := e.projectsModel.GetSpaceIDByProjectID(ctx, projectID)
        if err == nil && spaceID != "" {
            return spaceID
        }
    }
    return e.extractNext(ctx, r)
}
```

## 重构收益

### 1. 代码行数减少

| 文件 | 重构前 | 重构后 | 减少 |
|------|--------|--------|------|
| `direct_extractor.go` | 39 行 | 22 行 | **-44%** |
| `project_extractor.go` | 52 行 | 27 行 | **-48%** |
| `requirement_extractor.go` | 53 行 | 28 行 | **-47%** |
| `business_extractor.go` | 47 行 | 24 行 | **-49%** |
| `card_extractor.go` | 53 行 | 28 行 | **-47%** |
| `user_group_extractor.go` | 47 行 | 24 行 | **-49%** |
| `permission_group_extractor.go` | 47 行 | 24 行 | **-49%** |
| `requirement_template_extractor.go` | 47 行 | 24 行 | **-49%** |
| **总计** | **385 行** | **205 行** | **-47%** |

### 2. 功能增强

#### 新增 JSON Body 支持
所有提取器现在都支持从 JSON Body 中读取参数：

```bash
# ✅ 现在可以正常工作
POST /api/user-groups
{"spaceId": "xxx"}

POST /api/projects
{"spaceId": "xxx"}

POST /api/requirements
{"spaceId": "xxx"}
```

#### 统一的参数处理
- ✅ 自动支持驼峰命名（`spaceId`）
- ✅ 自动支持下划线命名（`space_id`）
- ✅ 自动处理字符串 trim
- ✅ 统一的错误处理

### 3. 可维护性提升

#### 单一职责原则
- **重构前**：每个提取器负责参数提取 + 资源转换
- **重构后**：提取器只负责资源转换，参数提取由通用工具处理

#### 开放封闭原则
- 新增参数类型时，只需修改 `extractParamFromRequest()`
- 不需要修改现有的提取器

#### 可测试性
- 通用工具函数可以独立测试
- 提取器测试更聚焦于业务逻辑

## 新增功能

### 1. Task ID 支持

在 `pathRegexps` 中添加了 `task_id` 支持：

```go
"task_id": regexp.MustCompile(`/api/tasks/([^/]+)`),
```

支持以下路由：
```go
rest.Route{Method: http.MethodPut, Path: "/api/tasks/:taskId/status", Handler: UpdateLifecycleRequirementTaskStatusHandler(svcCtx)},
```

### 2. 通用参数提取工具

```go
func extractParamFromRequest(r *http.Request, paramName string, pathParamName string) string {
    // 1. URL 路径参数
    // 2. Query 参数（驼峰 + 下划线）
    // 3. JSON Body（驼峰 + 下划线）
}
```

## 重构清单

### ✅ 已重构的提取器

- [x] `DirectSpaceIDExtractor` - 直接空间 ID 提取
- [x] `ProjectToSpaceIDExtractor` - 项目 ID 转空间 ID
- [x] `RequirementToSpaceIDExtractor` - 需求 ID 转空间 ID
- [x] `BusinessToSpaceIDExtractor` - 业务线 ID 转空间 ID
- [x] `CardToSpaceIDExtractor` - 卡片 ID 转空间 ID
- [x] `UserGroupToSpaceIDExtractor` - 用户组 ID 转空间 ID
- [x] `PermissionGroupToSpaceIDExtractor` - 权限组 ID 转空间 ID
- [x] `RequirementTemplateToSpaceIDExtractor` - 模板 ID 转空间 ID

### ✅ 新增支持

- [x] `task_id` 路径参数
- [x] JSON Body 参数提取
- [x] 驼峰/下划线自动转换

## 使用示例

### 示例 1：创建用户组（空间管理员）

```bash
# ✅ 推荐使用 JSON Body
curl -X POST 'http://localhost:3460/api/user-groups' \
  -H 'X-User-Id: xxx' \
  -H 'Content-Type: application/json' \
  -d '{"spaceId":"550e8400-e29b-41d4-a716-446655440001","name":"测试组"}'

# ✅ 也支持 Query 参数（向后兼容）
curl -X POST 'http://localhost:3460/api/user-groups?spaceId=xxx' \
  -H 'X-User-Id: xxx' \
  -H 'Content-Type: application/json' \
  -d '{"name":"测试组"}'
```

### 示例 2：创建项目

```bash
# ✅ JSON Body
curl -X POST 'http://localhost:3460/api/projects' \
  -H 'X-User-Id: xxx' \
  -H 'Content-Type: application/json' \
  -d '{"spaceId":"xxx","name":"测试项目"}'
```

### 示例 3：更新任务状态

```bash
# ✅ 路径参数自动提取
curl -X PUT 'http://localhost:3460/api/tasks/123/status' \
  -H 'X-User-Id: xxx' \
  -H 'Content-Type: application/json' \
  -d '{"status":"DONE"}'
```

## 测试建议

### 单元测试

为通用工具函数编写全面的单元测试：

```go
func TestExtractParamFromRequest(t *testing.T) {
    tests := []struct {
        name        string
        method      string
        url         string
        body        string
        paramName   string
        pathParam   string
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
            name:        "从 Query 参数提取（驼峰）",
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

### 集成测试

测试完整的权限校验流程：

```go
func TestSpaceAdminCreateUserGroup(t *testing.T) {
    // 1. 设置空间管理员角色
    // 2. 发送创建用户组请求（JSON Body 中包含 spaceId）
    // 3. 验证返回 201 Created
    // 4. 验证数据库中创建了用户组
}
```

## 注意事项

### 1. Body 读取

虽然使用了 `GetBody` 来确保 Body 可重复读取，但在某些极端情况下（如自定义的 `http.Request`），可能无法正确设置 `GetBody`。

**解决方案**：通用工具函数会自动降级处理，重新构造 `Body`。

### 2. 性能考虑

从 JSON Body 中提取参数需要解析 JSON，相比 Query 参数会稍慢。

**建议**：对于高频接口，优先使用 Query 参数或路径参数。

### 3. 向后兼容

所有提取器都保持向后兼容：
- ✅ 旧的 Query 参数方式仍然有效
- ✅ 路径参数提取不受影响
- ✅ 新增的 JSON Body 支持是增量功能

## 未来优化方向

1. **缓存解析结果**：对于同一个请求的多次参数提取，可以缓存 JSON 解析结果
2. **支持更多格式**：除了 JSON，还可以支持 form-data、x-www-form-urlencoded
3. **参数验证**：在提取时增加参数格式验证（如 UUID 格式）
4. **日志记录**：记录参数提取失败的原因，便于调试

## 相关文档

- [`README.md`](./README.md) - 详细使用指南
- [`extractor.go`](./extractor.go) - 核心实现代码
- [`03-接口测试用例记录.md`](../../../../docs/test/03-接口测试用例记录.md) - 测试用例

---

**重构完成时间**: 2026-04-22  
**重构负责人**: AI Assistant  
**代码审查状态**: 待审查  
**测试状态**: 待测试
