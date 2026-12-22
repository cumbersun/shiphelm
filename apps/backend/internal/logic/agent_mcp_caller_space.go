package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

// pipedSpaceIDForRead 返回可安全用于**读工具收窄**的管道空间 ID（P1a）。
//
// 写路径与读路径对"管道空间不在授权范围内"的处置必须相反：
//   - 写路径（建单/建项目）要**硬报错**——落到别的空间是数据事故，见
//     resolveRequirementBatchSpaceID 里那条带可用空间列表的报错。
//   - 读路径只是收窄过滤条件。如果管道值不在 scope 内还硬塞进 WHERE，
//     结果是**静默返回空列表**：既违反 P0（读工具不得对未知/越权 ID 静默返空），
//     也是纯回归——注入前 space_id 为空时本来能查到全量可见数据。
//
// 因此这里只在管道值确实落在用户可访问空间内时才返回它；否则返回空串，
// 调用方沿用注入前的原有行为。这样读路径的改动只能收窄、不能致空。
//
// 没有 list scope（如管理员、或上游未注入 scope）时视为不受限，直接采用管道值。
func pipedSpaceIDForRead(ctx context.Context) string {
	piped := strings.TrimSpace(ctxkey.GetCallerSpaceID(ctx))
	if piped == "" {
		return ""
	}
	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope || len(scope.SpaceIDs) == 0 {
		return piped
	}
	for _, allowed := range scope.SpaceIDs {
		if strings.TrimSpace(allowed) == piped {
			return piped
		}
	}
	return ""
}
