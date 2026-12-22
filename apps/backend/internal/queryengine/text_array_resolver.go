package queryengine

import (
	"fmt"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// TextArrayResolver 处理 PostgreSQL text[] 多值字段（如 requirements.info_review_sites）。
//
// 分组按元素 unnest，一条记录可落入多个组；空数组与 NULL 进入空组。
// 筛选走 EXISTS / NOT EXISTS，避免 JOIN 放大后 not_equals / all_not_in 算错。
// 排序用下拉枚举位置拼出的定宽序号，文本比较即枚举顺序；空数组与 NULL 得到 NULL，由 NULLS LAST 留在末尾。不注入分组 JOIN。
type TextArrayResolver struct {
	Column     string   `json:"column"`
	TokenAlias string   `json:"tokenAlias,omitempty"`
	SortCodes  []string `json:"sortCodes,omitempty"`
}

var _ FieldResolver = TextArrayResolver{}
var _ FilterSQLResolver = TextArrayResolver{}

func (r TextArrayResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	expr, err := r.columnExpr(ctx)
	if err != nil {
		return nil, err
	}
	tokenAlias := strings.TrimSpace(r.TokenAlias)
	if tokenAlias == "" {
		tokenAlias = "text_array_token"
	}
	lateral := fmt.Sprintf(
		`LATERAL (
			SELECT u.x AS token
			FROM unnest(COALESCE(%s, ARRAY[]::text[])) AS u(x)
			WHERE btrim(u.x) <> ''
		)`,
		expr,
	)
	return &ResolvedField{
		Expression:     fmt.Sprintf("%s.token", tokenAlias),
		SortExpression: r.sortExpression(expr),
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

func (r TextArrayResolver) BuildFilterSQL(ctx ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	expr, err := r.columnExpr(ctx)
	if err != nil {
		return "", nil, err
	}
	source := fmt.Sprintf("unnest(COALESCE(%s, ARRAY[]::text[])) AS u(x)", expr)
	switch op {
	case operator.OpIsEmpty:
		return fmt.Sprintf("(%s IS NULL OR cardinality(%s) = 0)", expr, expr), nil, nil
	case operator.OpIsNotEmpty:
		return fmt.Sprintf("(%s IS NOT NULL AND cardinality(%s) > 0)", expr, expr), nil, nil
	case operator.OpEquals:
		token, err := textArrayToken(value)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(`EXISTS (SELECT 1 FROM %s WHERE u.x = ?)`, source), []any{token}, nil
	case operator.OpNotEquals:
		token, err := textArrayToken(value)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM %s WHERE u.x = ?)`, source), []any{token}, nil
	case operator.OpIn, operator.OpAllNotIn:
		tokens, err := textArrayTokens(value)
		if err != nil {
			return "", nil, err
		}
		placeholders := make([]string, len(tokens))
		args := make([]any, len(tokens))
		for i, token := range tokens {
			placeholders[i] = "?"
			args[i] = token
		}
		sql := fmt.Sprintf(`EXISTS (SELECT 1 FROM %s WHERE u.x IN (%s))`, source, strings.Join(placeholders, ", "))
		if op == operator.OpAllNotIn {
			sql = "NOT " + sql
		}
		return sql, args, nil
	default:
		return "", nil, fmt.Errorf("operator %s not supported by text array field", op)
	}
}

func (r TextArrayResolver) columnExpr(ctx ResolveContext) (string, error) {
	col := strings.TrimSpace(r.Column)
	if col == "" {
		return "", fmt.Errorf("text array resolver column is empty")
	}
	alias := strings.TrimSpace(ctx.ResourceAlias)
	if alias == "" || strings.Contains(col, ".") {
		return col, nil
	}
	return fmt.Sprintf("%s.%s", alias, col), nil
}

func (r TextArrayResolver) sortExpression(expr string) string {
	key := "u.x"
	if len(r.SortCodes) > 0 {
		width := len(strconv.Itoa(len(r.SortCodes)))
		var b strings.Builder
		b.WriteString("CASE u.x")
		for i, code := range r.SortCodes {
			fmt.Fprintf(&b, " WHEN '%s' THEN '%0*d'", strings.ReplaceAll(strings.TrimSpace(code), "'", ""), width, i)
		}
		fmt.Fprintf(&b, " ELSE '%0*d:' || u.x END", width, len(r.SortCodes))
		key = b.String()
	}
	return fmt.Sprintf(
		"(SELECT string_agg(%s, ',' ORDER BY %s) FROM unnest(COALESCE(%s, ARRAY[]::text[])) AS u(x) WHERE btrim(u.x) <> '')",
		key,
		key,
		expr,
	)
}

func textArrayToken(value any) (string, error) {
	if value == nil {
		return "", fmt.Errorf("token value is nil")
	}
	token := strings.TrimSpace(fmt.Sprint(value))
	if token == "" || token == "<nil>" {
		return "", fmt.Errorf("token value is empty")
	}
	return token, nil
}

func textArrayTokens(value any) ([]string, error) {
	if value == nil {
		return nil, fmt.Errorf("in expects non-empty array")
	}
	if token, ok := value.(string); ok {
		token = strings.TrimSpace(token)
		if token == "" {
			return nil, fmt.Errorf("in expects non-empty array")
		}
		return []string{token}, nil
	}
	raw, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("in expects non-empty array")
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("in expects non-empty array")
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		token, err := textArrayToken(item)
		if err != nil {
			return nil, err
		}
		out = append(out, token)
	}
	return out, nil
}
