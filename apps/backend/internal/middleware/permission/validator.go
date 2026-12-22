package permission

import (
	"context"
	"net/http"
)

// ValidatorContext 校验器上下文
// 用于在校验器链之间传递数据和跳过控制
type ValidatorContext struct {
	// Data 校验器之间共享的数据
	Data map[string]interface{}
	
	// SkipAllSubsequent 是否跳过后续所有校验器
	// 当系统管理员校验通过后设置此标记
	SkipAllSubsequent bool
	
	// SkipReason 跳过原因（用于日志记录）
	SkipReason string
}

// PermissionValidator 权限校验器接口
// 所有权限校验器必须实现此接口
type PermissionValidator interface {
	// Name 返回校验器名称（用于日志和调试）
	Name() string
	
	// ShouldSkip 判断是否应跳过当前校验器
	// 支持基于已执行的校验结果进行条件跳过
	ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool
	
	// Validate 执行权限校验
	// 参数：
	//   - ctx: 请求上下文
	//   - r: HTTP 请求
	//   - userID: 当前用户 ID
	//   - vc: 校验器上下文（包含共享数据和跳过控制）
	// 返回：
	//   - bool: 校验是否通过
	//   - error: 错误信息
	Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error)
}
