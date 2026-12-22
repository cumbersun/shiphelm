package queryengine

import (
	"fmt"
	"strings"
)

// CommaSeparatedTextResolver 处理「单列存逗号分隔多值」字段（如 bug.client_type = "be,android"）。
//
// - 分组：LEFT JOIN LATERAL unnest，按 trim 后的 token 分组（一条记录可落入多个组）。
// - 筛选：不要用本 Resolve().Expression + equals（JOIN 放大后 not_equals/all_not_in 语义错误）；
//   Search 应对本类型走 EXISTS / NOT EXISTS（见 logic.buildCommaSeparatedTextCondition）。
// - 排序：SortExpression 用原始列整串，避免 JOIN 放大。
type CommaSeparatedTextResolver struct {
	// Column 相对资源别名的列名，如 "client_type" → "{alias}.client_type"。
	Column string `json:"column"`
	// RawExpression 可选；若非空则作为 CSV 文本表达式（可含标量子查询），忽略 Column。
	RawExpression string `json:"rawExpression,omitempty"`
	// TokenAlias LATERAL 子查询别名，默认 csv_token。
	TokenAlias string `json:"tokenAlias,omitempty"`
}

func (r CommaSeparatedTextResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	csvExpr, err := r.CSVExpression(ctx)
	if err != nil {
		return nil, err
	}
	tokenAlias := strings.TrimSpace(r.TokenAlias)
	if tokenAlias == "" {
		tokenAlias = "csv_token"
	}
	lateral := fmt.Sprintf(
		`LATERAL (
			SELECT btrim(u.x) AS token
			FROM unnest(string_to_array(COALESCE(%s, ''), ',')) AS u(x)
			WHERE btrim(u.x) <> ''
		)`,
		csvExpr,
	)
	return &ResolvedField{
		Expression:     fmt.Sprintf("%s.token", tokenAlias),
		SortExpression: csvExpr,
		Joins: []Join{
			{
				Type:  "LEFT",
				Table: lateral,
				Alias: tokenAlias,
				On:    "TRUE",
			},
		},
	}, nil
}

// CSVExpression 返回逗号串列/表达式，供筛选 EXISTS 与空值判断使用。
func (r CommaSeparatedTextResolver) CSVExpression(ctx ResolveContext) (string, error) {
	if raw := strings.TrimSpace(r.RawExpression); raw != "" {
		return raw, nil
	}
	col := strings.TrimSpace(r.Column)
	if col == "" {
		return "", fmt.Errorf("comma-separated text resolver column is empty")
	}
	alias := strings.TrimSpace(ctx.ResourceAlias)
	if alias == "" {
		return col, nil
	}
	if strings.Contains(col, ".") {
		return col, nil
	}
	return fmt.Sprintf("%s.%s", alias, col), nil
}
