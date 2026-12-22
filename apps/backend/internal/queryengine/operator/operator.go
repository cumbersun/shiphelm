package operator

import (
	"fmt"
	"reflect"
	"strings"
)

type OperatorType string

const (
	OpEquals           OperatorType = "equals"
	OpNotEquals        OperatorType = "not_equals"
	OpContains         OperatorType = "contains"
	OpNotContains      OperatorType = "not_contains"
	OpContainsAll      OperatorType = "contains_all"
	OpNotContainsAll   OperatorType = "not_contains_all"
	OpSetEquals        OperatorType = "set_equals"
	OpIn               OperatorType = "in"
	OpAllNotIn         OperatorType = "all_not_in"
	OpBetween          OperatorType = "between"
	OpDateRangeOverlap OperatorType = "date_range_overlap"
	OpGt               OperatorType = "gt"
	OpGte              OperatorType = "gte"
	OpLt               OperatorType = "lt"
	OpLte              OperatorType = "lte"
	OpIsEmpty          OperatorType = "is_empty"
	OpIsNotEmpty       OperatorType = "is_not_empty"
)

type OperatorMeta struct {
	Operator    OperatorType `json:"operator"`
	DisplayName string       `json:"displayName"`
	Predicate   string       `json:"predicate"`
}

var (
	OpContainsAllMeta    = OperatorMeta{Operator: OpContainsAll, DisplayName: "包含全部", Predicate: "containsAll(field, values)"}
	OpNotContainsAllMeta = OperatorMeta{Operator: OpNotContainsAll, DisplayName: "不包含全部", Predicate: "notContainsAll(field, values)"}
	OpSetEqualsMeta      = OperatorMeta{Operator: OpSetEquals, DisplayName: "集合相等", Predicate: "setEquals(field, values)"}
	OpEqualsMeta         = OperatorMeta{
		Operator: OpEquals, DisplayName: "等于", Predicate: "equals(field, value)",
	}
	OpNotEqualsMeta = OperatorMeta{
		Operator: OpNotEquals, DisplayName: "不等于", Predicate: "notEquals(field, value)",
	}
	OpContainsMeta = OperatorMeta{
		Operator: OpContains, DisplayName: "包含", Predicate: "contains(field, value)",
	}
	OpNotContainsMeta = OperatorMeta{
		Operator: OpNotContains, DisplayName: "不包含", Predicate: "notContains(field, value)",
	}
	OpInMeta = OperatorMeta{
		Operator: OpIn, DisplayName: "存在选项属于", Predicate: "anyIn(field, values)",
	}
	OpAllNotInMeta = OperatorMeta{
		Operator: OpAllNotIn, DisplayName: "全部选项均不属于", Predicate: "allNotIn(field, values)",
	}
	OpBetweenMeta = OperatorMeta{
		Operator: OpBetween, DisplayName: "介于", Predicate: "between(field, [from, to])",
	}
	OpDateRangeOverlapMeta = OperatorMeta{
		Operator: OpDateRangeOverlap, DisplayName: "时间区间交叉", Predicate: "dateRangeOverlap(startCol, endCol, [from, to])",
	}
	OpGtMeta = OperatorMeta{
		Operator: OpGt, DisplayName: "大于", Predicate: "gt(field, value)",
	}
	OpGteMeta = OperatorMeta{
		Operator: OpGte, DisplayName: "大于等于", Predicate: "gte(field, value)",
	}
	OpLtMeta = OperatorMeta{
		Operator: OpLt, DisplayName: "小于", Predicate: "lt(field, value)",
	}
	OpLteMeta = OperatorMeta{
		Operator: OpLte, DisplayName: "小于等于", Predicate: "lte(field, value)",
	}
	OpIsEmptyMeta = OperatorMeta{
		Operator: OpIsEmpty, DisplayName: "为空", Predicate: "isEmpty(field)",
	}
	OpIsNotEmptyMeta = OperatorMeta{
		Operator: OpIsNotEmpty, DisplayName: "不为空", Predicate: "isNotEmpty(field)",
	}
)

var OperatorMetas = map[OperatorType]OperatorMeta{
	OpContainsAll: OpContainsAllMeta, OpNotContainsAll: OpNotContainsAllMeta, OpSetEquals: OpSetEqualsMeta,
	OpEquals:           OpEqualsMeta,
	OpNotEquals:        OpNotEqualsMeta,
	OpContains:         OpContainsMeta,
	OpNotContains:      OpNotContainsMeta,
	OpIn:               OpInMeta,
	OpAllNotIn:         OpAllNotInMeta,
	OpBetween:          OpBetweenMeta,
	OpDateRangeOverlap: OpDateRangeOverlapMeta,
	OpGt:               OpGtMeta,
	OpGte:              OpGteMeta,
	OpLt:               OpLtMeta,
	OpLte:              OpLteMeta,
	OpIsEmpty:          OpIsEmptyMeta,
	OpIsNotEmpty:       OpIsNotEmptyMeta,
}

type Operator interface {
	Build(expr string, value any) (string, []any, error)
}

var operatorRegistry = map[OperatorType]Operator{
	OpEquals:           EqualsOperator{},
	OpNotEquals:        NotEqualsOperator{},
	OpContains:         ContainsOperator{},
	OpNotContains:      NotContainsOperator{},
	OpIn:               InOperator{},
	OpAllNotIn:         AllNotInOperator{},
	OpBetween:          BetweenOperator{},
	OpDateRangeOverlap: DateRangeOverlapOperator{},
	OpGt:               GtOperator{},
	OpGte:              GteOperator{},
	OpLt:               LtOperator{},
	OpLte:              LteOperator{},
	OpIsEmpty:          IsEmptyOperator{},
	OpIsNotEmpty:       IsNotEmptyOperator{},
}

func GetOperator(op OperatorType) (Operator, bool) {
	operator, ok := operatorRegistry[op]
	return operator, ok
}

type EqualsOperator struct{}

func (EqualsOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " = ?", []any{value}, nil
}

type NotEqualsOperator struct{}

func (NotEqualsOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " <> ?", []any{value}, nil
}

type ContainsOperator struct{}

func (ContainsOperator) Build(expr string, value any) (string, []any, error) {
	keyword, ok := value.(string)
	if !ok {
		return "", nil, fmt.Errorf("contains expects string value")
	}
	return expr + " ILIKE ?", []any{"%" + keyword + "%"}, nil
}

type NotContainsOperator struct{}

func (NotContainsOperator) Build(expr string, value any) (string, []any, error) {
	keyword, ok := value.(string)
	if !ok {
		return "", nil, fmt.Errorf("not_contains expects string value")
	}
	return expr + " NOT ILIKE ?", []any{"%" + keyword + "%"}, nil
}

type InOperator struct{}

func (InOperator) Build(expr string, value any) (string, []any, error) {
	values, err := asAnySlice(value)
	if err != nil {
		return "", nil, err
	}
	if len(values) == 0 {
		return "", nil, fmt.Errorf("in expects non-empty array")
	}

	placeholders := make([]string, 0, len(values))
	for range values {
		placeholders = append(placeholders, "?")
	}
	return expr + " IN (" + strings.Join(placeholders, ", ") + ")", values, nil
}

type AllNotInOperator struct{}

func (AllNotInOperator) Build(expr string, value any) (string, []any, error) {
	values, err := asAnySlice(value)
	if err != nil {
		return "", nil, err
	}
	if len(values) == 0 {
		return "", nil, fmt.Errorf("all_not_in expects non-empty array")
	}

	placeholders := make([]string, 0, len(values))
	for range values {
		placeholders = append(placeholders, "?")
	}
	return expr + " NOT IN (" + strings.Join(placeholders, ", ") + ")", values, nil
}

// WrapNullInclusiveInequality 将标准不等于 / all_not_in 条件扩展为「NULL OR 原条件」。
// 用于可空外键字段：未关联视为「不等于指定值」。其它操作符原样返回。
func WrapNullInclusiveInequality(expr string, op OperatorType, condition string) string {
	switch op {
	case OpNotEquals, OpAllNotIn:
		return "(" + expr + " IS NULL OR " + condition + ")"
	default:
		return condition
	}
}

type BetweenOperator struct{}

func (BetweenOperator) Build(expr string, value any) (string, []any, error) {
	pair, err := asAnySlice(value)
	if err != nil {
		return "", nil, err
	}
	if len(pair) != 2 {
		return "", nil, fmt.Errorf("between expects exactly two values")
	}
	return expr + " BETWEEN ? AND ?", []any{pair[0], pair[1]}, nil
}

// DateRangeOverlapOperator 判断任务区间 [startCol, endCol] 与筛选区间 [from, to] 是否存在交集。
// 交集条件：startCol <= to AND endCol >= from。
// expr 格式为 "startCol:endCol"（如 "wi.planned_start_at:wi.planned_end_at"）。
type DateRangeOverlapOperator struct{}

func (DateRangeOverlapOperator) Build(expr string, value any) (string, []any, error) {
	parts := strings.SplitN(expr, ":", 2)
	if len(parts) != 2 {
		return "", nil, fmt.Errorf("date_range_overlap expects expr in 'startCol:endCol' format, got %q", expr)
	}
	pair, err := asAnySlice(value)
	if err != nil {
		return "", nil, err
	}
	if len(pair) != 2 {
		return "", nil, fmt.Errorf("date_range_overlap expects exactly two values")
	}
	startCol := strings.TrimSpace(parts[0])
	endCol := strings.TrimSpace(parts[1])
	return "(" + startCol + "::date <= ?::date AND " + endCol + "::date >= ?::date)", []any{pair[1], pair[0]}, nil
}

type GtOperator struct{}

func (GtOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " > ?", []any{value}, nil
}

type GteOperator struct{}

func (GteOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " >= ?", []any{value}, nil
}

type LtOperator struct{}

func (LtOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " < ?", []any{value}, nil
}

type LteOperator struct{}

func (LteOperator) Build(expr string, value any) (string, []any, error) {
	return expr + " <= ?", []any{value}, nil
}

type IsEmptyOperator struct{}

func (IsEmptyOperator) Build(expr string, value any) (string, []any, error) {
	// 默认按文本空值处理（含 ''）；date/timestamptz/uuid 等请走 BuildEmptyCheck。
	return BuildEmptyCheck(expr, OpIsEmpty, value, true)
}

type IsNotEmptyOperator struct{}

func (IsNotEmptyOperator) Build(expr string, value any) (string, []any, error) {
	return BuildEmptyCheck(expr, OpIsNotEmpty, value, true)
}

// BuildEmptyCheck 生成 is_empty / is_not_empty 条件。
// treatBlankString=true 时把 ” 也视为空（文本列）；false 时仅判断 NULL
// （date / timestamptz / uuid 等非文本列不能写 = ”，否则 PostgreSQL 22007）。
func BuildEmptyCheck(expr string, op OperatorType, value any, treatBlankString bool) (string, []any, error) {
	if value != nil {
		switch op {
		case OpIsEmpty:
			return "", nil, fmt.Errorf("is_empty does not accept value")
		case OpIsNotEmpty:
			return "", nil, fmt.Errorf("is_not_empty does not accept value")
		default:
			return "", nil, fmt.Errorf("unsupported empty operator: %s", op)
		}
	}
	switch op {
	case OpIsEmpty:
		if treatBlankString {
			return "(" + expr + " IS NULL OR " + expr + " = '')", nil, nil
		}
		return expr + " IS NULL", nil, nil
	case OpIsNotEmpty:
		if treatBlankString {
			return "(" + expr + " IS NOT NULL AND " + expr + " <> '')", nil, nil
		}
		return expr + " IS NOT NULL", nil, nil
	default:
		return "", nil, fmt.Errorf("unsupported empty operator: %s", op)
	}
}

func asAnySlice(value any) ([]any, error) {
	if value == nil {
		return nil, fmt.Errorf("array value is nil")
	}

	if values, ok := value.([]any); ok {
		return values, nil
	}

	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fmt.Errorf("value is not array")
	}

	result := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		result[i] = rv.Index(i).Interface()
	}
	return result, nil
}

// Collection operators need a collection source, never a scalar column.
func IsCollectionOperator(op OperatorType) bool {
	return op == OpContainsAll || op == OpNotContainsAll || op == OpSetEquals
}
