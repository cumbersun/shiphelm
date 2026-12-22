# Permission 目录结构说明

## 📁 目录组织

```
internal/middleware/
├── auth_middleware.go          # 认证中间件（原有）
├── permission_middleware.go    # 统一权限中间件（入口）
└── permission/                 # 权限校验器子包
    ├── README.md               # 本文件
    ├── validator.go            # 校验器接口和上下文定义
    ├── identity_validator.go   # 身份解析校验器
    ├── role_validator.go       # 角色判定校验器
    ├── api_permission_validator.go  # 接口权限校验器
    ├── resource_access_validator.go # 资源访问校验器
    └── business_isolation_validator.go # 业务线隔离校验器

internal/repo/
├── ...                         # 其他 Repo
└── permission/                 # 权限相关 Repo 子包
    ├── role_repo.go            # 角色 Repo 接口
    ├── permission_repo.go      # 权限 Repo 接口
    └── business_repo.go        # 业务线 Repo 接口
```

## 🎯 分层设计原则

### 1. **中间件层（middleware）**
- **职责**：HTTP 请求拦截和预处理
- **文件**：`permission_middleware.go`
- **功能**：
  - 组织校验器链
  - 执行校验流程
  - 处理校验结果（通过/拒绝）

### 2. **校验器层（middleware/permission）**
- **职责**：具体的权限校验逻辑
- **包名**：`permission`
- **校验器**：
  - `IdentityValidator` - 身份解析
  - `RoleValidator` - 角色判定
  - `APIPermissionValidator` - 接口权限
  - `ResourceAccessValidator` - 资源访问
  - `BusinessIsolationValidator` - 业务线隔离

### 3. **数据访问层（repo/permission）**
- **职责**：数据库查询和缓存
- **包名**：`permission`
- **Repo**：
  - `RoleRepo` - 角色数据访问
  - `PermissionRepo` - 权限数据访问
  - `BusinessRepo` - 业务线数据访问

## 📦 包依赖关系

```
middleware (主包)
    ↓
middleware/permission (校验器子包)
    ↓
repo/permission (数据访问子包)
    ↓
database / redis
```

## 🔧 使用方式

### 在 routes.go 中使用

```go
import (
    "gateai_aicp/apps/backend/internal/middleware"
)

func RegisterRoutes(server *rest.Server, svcCtx *svc.ServiceContext) {
    authMw := middleware.NewAuthMiddleware(svcCtx)
    permMw := middleware.NewPermissionMiddleware(svcCtx)
    
    // 合并中间件
    combinedMw := func(next http.HandlerFunc) http.HandlerFunc {
        authMwNext := permMw(next)
        return authMw(authMwNext)
    }
    
    server.AddRoutes(rest.WithMiddleware(combinedMw,
        // 需要权限校验的路由
        rest.Route{Method: http.MethodGet, Path: "/api/requirements", Handler: ...},
    ))
}
```

### 在业务逻辑中使用

```go
func (s *Service) List(ctx context.Context) ([]T, error) {
    // 从 Context 获取权限数据（由中间件注入）
    permissionData := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
    
    // 获取业务线 ID 列表
    businessIDs := permissionData["authorized_business_ids"].([]string)
    
    // 使用业务线 ID 过滤查询
    return db.Where("business_id IN ?", businessIDs).Find()
}
```

## 📝 扩展指南

### 添加新校验器

1. 在 `middleware/permission/` 目录下创建新文件：
```go
// custom_validator.go
package permission

type CustomValidator struct {
    svcCtx *svc.ServiceContext
}

func NewCustomValidator(svcCtx *svc.ServiceContext) *CustomValidator {
    return &CustomValidator{svcCtx: svcCtx}
}

func (v *CustomValidator) Name() string { return "custom" }

func (v *CustomValidator) ShouldSkip(...) bool {
    // 实现跳过逻辑
}

func (v *CustomValidator) Validate(...) (bool, error) {
    // 实现校验逻辑
}
```

2. 在 `permission_middleware.go` 中注册：
```go
validators := []permission.PermissionValidator{
    // ... 现有校验器
    permission.NewCustomValidator(svcCtx),
}
```

### 添加新 Repo

1. 在 `repo/permission/` 目录下创建新文件：
```go
// custom_repo.go
package permission

type CustomRepo interface {
    GetData(ctx context.Context, id string) (interface{}, error)
}

type customRepoImpl struct {
    db *gorm.DB
}

func (r *customRepoImpl) GetData(ctx context.Context, id string) (interface{}, error) {
    // 实现数据库查询
}
```

## 🎯 设计优势

### 1. **清晰的职责分离**
- 中间件层：流程控制
- 校验器层：业务逻辑
- Repo 层：数据访问

### 2. **易于测试**
- 每个校验器可独立单元测试
- Repo 层可 Mock
- 中间件层可集成测试

### 3. **易于扩展**
- 新增校验器不影响现有代码
- 支持校验器动态组合
- Repo 层统一接口

### 4. **代码组织清晰**
- 相关文件集中存放
- 包名语义明确
- 便于查找和维护

## 📖 相关文档

- **架构设计**：[docs/permission-middleware/README.md](../../../docs/permission-middleware/README.md)
- **实现清单**：[docs/permission-middleware/IMPLEMENTATION.md](../../../docs/permission-middleware/IMPLEMENTATION.md)
- **快速开始**：[docs/permission-middleware/QUICKSTART.md](../../../docs/permission-middleware/QUICKSTART.md)
