package middleware

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

// PermissionMiddleware 统一权限中间件
// 基于责任链模式，按顺序执行多个权限校验器
type PermissionMiddleware struct {
	validators []permission.PermissionValidator // 校验器链
	logger     logx.Logger
	svcCtx     *svc.ServiceContext
}

// NewPermissionMiddleware 创建统一权限中间件
func NewPermissionMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	// 初始化所有校验器（按执行顺序）
	validators := newPlatformPermissionValidators(svcCtx)

	pm := &PermissionMiddleware{
		validators: validators,
		logger:     logx.WithContext(context.Background()),
		svcCtx:     svcCtx,
	}
	return pm.Handle
}

func newPlatformPermissionValidators(svcCtx *svc.ServiceContext) []permission.PermissionValidator {
	return []permission.PermissionValidator{
		permission.NewIdentityValidator(svcCtx),
		permission.NewRoleValidator(svcCtx),
		permission.NewAPIPermissionValidator(svcCtx),
		permission.NewResourceAccessValidator(svcCtx),
		permission.NewBusinessIsolationValidator(svcCtx),
		permission.NewSpaceListScopeValidator(),
	}
}

// NewAgentMCPPermissionMiddleware keeps the existing platform middleware order
// untouched while ensuring Agent resource checks consume the calculated scope.
func NewAgentMCPPermissionMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	pm := &PermissionMiddleware{
		validators: newAgentMCPPermissionValidators(svcCtx),
		svcCtx:     svcCtx,
		logger:     logx.WithContext(context.Background()),
	}
	return pm.Handle
}

func newAgentMCPPermissionValidators(svcCtx *svc.ServiceContext) []permission.PermissionValidator {
	return []permission.PermissionValidator{
		permission.NewIdentityValidator(svcCtx),
		permission.NewRoleValidator(svcCtx),
		permission.NewAPIPermissionValidator(svcCtx),
		permission.NewBusinessIsolationValidator(svcCtx),
		permission.NewResourceAccessValidator(svcCtx),
		permission.NewSpaceListScopeValidator(),
	}
}

// Handle 中间件处理函数
func (pm *PermissionMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		// The preceding credential middleware grants only exact BUG read routes.
		// Keep this request-local capability separate from platform role/scope data.
		if ctxkey.AgentBugReadAll(ctx) {
			next(w, r)
			return
		}

		if pm.svcCtx != nil && pm.svcCtx.Conf().Auth.DisableMiddleware {
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
				"is_system_admin": true,
				"is_space_admin":  true,
				"is_owner":        true,
			})
			next(w, r.WithContext(ctx))
			return
		}

		// Step 0: 从 Auth Middleware 获取用户 ID（已注入到 Context）
		userID := ctx.Value(ctxkey.UserIDKey)
		if userID == nil || userID.(string) == "" {
			pm.logger.Errorf("[permission] user not authenticated")
			lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "user not authenticated")
			return
		}
		userIDStr := userID.(string)

		// Step 1: 初始化校验上下文
		vc := &permission.ValidatorContext{
			Data:              make(map[string]interface{}),
			SkipAllSubsequent: false,
			SkipReason:        "",
		}

		// Step 2: 执行校验器链
		for _, validator := range pm.validators {
			// 检查是否已标记跳过所有后续
			if vc.SkipAllSubsequent {
				pm.logger.Infof("[permission] validator=%s skipped, reason=%s",
					validator.Name(), vc.SkipReason)
				continue
			}

			// 检查当前校验器是否应跳过
			if validator.ShouldSkip(ctx, r, vc) {
				pm.logger.Debugf("[permission] validator=%s skipped by ShouldSkip", validator.Name())
				continue
			}

			// 执行校验
			passed, err := validator.Validate(ctx, r, userIDStr, vc)
			if err != nil {
				pm.logger.Errorf("[permission] validator=%s failed, err=%v", validator.Name(), err)
				if isAcceptancePermissionErrorPath(r.URL.Path) {
					lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "internal server error")
				} else {
					lifecyclehttp.WriteErrorCause(w, r, http.StatusInternalServerError, err)
				}
				return
			}
			if !passed {
				logx.WithContext(ctx).Errorf("[permission] validator=%s denied access", validator.Name())
				if status, code, msg, ok := caseDomainDenyResponse(r, vc); ok {
					lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, msg)
					return
				}
				lifecyclehttp.WriteError(w, r, http.StatusForbidden, "您没有权限执行此操作")
				return
			}
		}

		// Step 3: 注入权限数据到 Context（供业务逻辑使用）
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, vc.Data)
		next(w, r.WithContext(ctx))
	}
}

// caseDomainDenyResponse 用例域拒绝口径（§18）：GET 或无 CASE_VIEW → 404 CASE_NOT_FOUND
// （不区分不存在/无权/未放量）；持 VIEW 的写拒绝 → 403 CASE_PERMISSION_DENIED。
func caseDomainDenyResponse(r *http.Request, vc *permission.ValidatorContext) (int, string, string, bool) {
	if r == nil || !strings.HasPrefix(r.URL.Path, "/api/case") {
		return 0, "", "", false
	}
	hasView := false
	if vc != nil {
		hasView, _ = vc.Data["case_has_view"].(bool)
	}
	if r.Method == http.MethodGet || !hasView {
		return http.StatusNotFound, "CASE_NOT_FOUND", "对象不存在", true
	}
	return http.StatusForbidden, "CASE_PERMISSION_DENIED", "缺少该操作所需的用例权限", true
}
