package queryengine

import (
	"fmt"
	"strings"
)

// IterationColumnResolver 解析所属迭代字段。
// 筛选/分组按 iteration_id；排序不按 UUID，而按 iterations 语义字段打成单一 SortExpression，
// 沿用 Search 原有「一条 ORDER BY + 跟随请求方向」路径，不改底层多段排序。
//
// 排序规则（备注）：
//  1. 优先按年份（跟随请求 ASC/DESC）；
//  2. 同一年内 week 固定在前、Sprint(biweek) 在后（不随请求翻转）；
//  3. 同类型按迭代序号（跟随请求 ASC/DESC）。
//
// 例（desc）：2027week01 → 2027sprint1 → 2026week34 → 2026sprint17 → 2026sprint16
//
// 编码：year * 1_000_000 + type_rank * 10_000 + sequence。
// type_rank：ASC 时 week=0、其它=1；DESC 时取反（week=1、其它=0），
// 使整键跟随 DESC 时 week 仍排在 Sprint 前面。
type IterationColumnResolver struct {
	Expression string `json:"expression"` // 如 r.iteration_id / b.iteration_id
}

func (r IterationColumnResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	col := strings.TrimSpace(r.Expression)
	if col == "" {
		return nil, fmt.Errorf("iteration column expression is empty")
	}
	typeRank := "CASE WHEN i.iteration_type = 'week' THEN 0 ELSE 1 END"
	if strings.EqualFold(strings.TrimSpace(ctx.SortDirection), "desc") {
		typeRank = "CASE WHEN i.iteration_type = 'week' THEN 1 ELSE 0 END"
	}
	sortExpr := fmt.Sprintf(
		`(SELECT (i.year::bigint * 1000000 + (%s) * 10000 + i.sequence) FROM iterations i WHERE i.id = %s AND i.deleted_at IS NULL)`,
		typeRank, col,
	)
	return &ResolvedField{
		Expression:     col,
		SortExpression: sortExpr,
	}, nil
}
