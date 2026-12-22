package repo

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"

	"gorm.io/gorm"
)

// ScopeAuthorizedBusiness 为用例域列表/聚合查询统一叠加业务线隔离（技术方案 §4.0-4）。
// 过滤条件 = ctx 注入的 authorized_business_ids（灰度开关已下线，不再与试点白名单取交集）。
// 本域 repo 查询必须经此 helper，禁止手抄 business_id WHERE（评审 #22/#53）。
// scope 未注入（如 Inner 运维调用）时不加业务线条件，由调用方自行约束。
func ScopeAuthorizedBusiness(ctx context.Context, db *gorm.DB) *gorm.DB {
	scope, ok := ctxkey.GetListScope(ctx)
	if !ok {
		return db
	}
	ids := scope.BusinessIDs
	if len(ids) == 0 {
		// 授权为空：返回恒假条件而非放行，避免误读全量。
		return db.Where("1 = 0")
	}
	return db.Where("business_id in ?", ids)
}

// NilIfEmpty 空串转 nil：uuid 外键列（created_by/updated_by）不接受空字符串。
func NilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// escapeLike 转义 PostgreSQL LIKE/ILIKE 的元字符（\ % _），
// 配合 `escape '\'` 使用户输入按字面匹配（用例集名称搜索，TC_M01_033）。
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
