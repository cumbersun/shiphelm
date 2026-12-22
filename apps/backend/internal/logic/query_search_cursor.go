package logic

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const querySearchCursorVersion = 1

// querySearchCursor 是 /query/search 深度翻页游标（opaque base64 JSON）。
type querySearchCursor struct {
	Version int               `json:"v"`
	Sorts   []queryCursorSort `json:"s"`
	Keys    []any             `json:"k"`
	ID      string            `json:"id"`
}

type queryCursorSort struct {
	Key string `json:"k"`
	Dir string `json:"d"` // ASC | DESC
}

type resolvedSearchSort struct {
	Key  string
	Expr string
	Dir  string // ASC | DESC
}

func encodeQuerySearchCursor(c *querySearchCursor) (string, error) {
	if c == nil {
		return "", nil
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeQuerySearchCursor(raw string) (*querySearchCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor encoding")
	}
	var c querySearchCursor
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, fmt.Errorf("invalid cursor payload")
	}
	if c.Version != querySearchCursorVersion {
		return nil, fmt.Errorf("unsupported cursor version")
	}
	if strings.TrimSpace(c.ID) == "" {
		return nil, fmt.Errorf("invalid cursor: id is required")
	}
	if len(c.Sorts) != len(c.Keys) {
		return nil, fmt.Errorf("invalid cursor: sort value count mismatch")
	}
	return &c, nil
}

func validateCursorSorts(cursor *querySearchCursor, sorts []resolvedSearchSort) error {
	if cursor == nil {
		return nil
	}
	if len(cursor.Sorts) != len(sorts) {
		return fmt.Errorf("cursor does not match current sort; restart from the first page")
	}
	for i, s := range sorts {
		if cursor.Sorts[i].Key != s.Key || cursor.Sorts[i].Dir != s.Dir {
			return fmt.Errorf("cursor does not match current sort; restart from the first page")
		}
	}
	return nil
}

func buildCursorFromRow(sorts []resolvedSearchSort, row map[string]interface{}) (*querySearchCursor, error) {
	id, ok := extractRowID(row)
	if !ok {
		return nil, fmt.Errorf("cannot build cursor: row id missing")
	}
	keys := make([]any, 0, len(sorts))
	snaps := make([]queryCursorSort, 0, len(sorts))
	for i, s := range sorts {
		alias := fmt.Sprintf("__qe_sort_%d", i)
		keys = append(keys, normalizeCursorValue(lookupRowValue(row, alias)))
		snaps = append(snaps, queryCursorSort{Key: s.Key, Dir: s.Dir})
	}
	return &querySearchCursor{
		Version: querySearchCursorVersion,
		Sorts:   snaps,
		Keys:    keys,
		ID:      id,
	}, nil
}

func normalizeCursorValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case time.Time:
		if val.IsZero() {
			return nil
		}
		return val.UTC().Format(time.RFC3339Nano)
	case *time.Time:
		if val == nil || val.IsZero() {
			return nil
		}
		return val.UTC().Format(time.RFC3339Nano)
	case []byte:
		if len(val) == 0 {
			return nil
		}
		return string(val)
	default:
		return val
	}
}

// bindCursorValue 把 cursor JSON 值尽量还原为更适合 SQL 绑定的类型。
func bindCursorValue(v any) any {
	if v == nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return v
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return s
}

// buildKeysetAfterClause 生成「排在 cursor 之后」的 WHERE 片段（NULLS LAST 口径）。
func buildKeysetAfterClause(sorts []resolvedSearchSort, idExpr string, cursor *querySearchCursor) (string, []any, error) {
	if cursor == nil {
		return "", nil, nil
	}
	if err := validateCursorSorts(cursor, sorts); err != nil {
		return "", nil, err
	}

	idDir := "ASC"
	if len(sorts) > 0 {
		idDir = sorts[len(sorts)-1].Dir
	}

	parts := make([]string, 0, len(sorts)+1)
	args := make([]any, 0, len(sorts)*2+1)

	for i := 0; i <= len(sorts); i++ {
		ands := make([]string, 0, i+1)
		andArgs := make([]any, 0, i+1)

		for j := 0; j < i; j++ {
			eqSQL, eqArgs := keysetEqualSQL(sorts[j].Expr, cursor.Keys[j])
			ands = append(ands, eqSQL)
			andArgs = append(andArgs, eqArgs...)
		}

		if i < len(sorts) {
			afterSQL, afterArgs, ok := keysetStrictAfterSQL(sorts[i].Expr, sorts[i].Dir, cursor.Keys[i])
			if !ok {
				continue
			}
			ands = append(ands, afterSQL)
			andArgs = append(andArgs, afterArgs...)
		} else {
			cmp := ">"
			if idDir == "DESC" {
				cmp = "<"
			}
			ands = append(ands, fmt.Sprintf("%s %s ?", idExpr, cmp))
			andArgs = append(andArgs, cursor.ID)
		}

		parts = append(parts, "("+strings.Join(ands, " AND ")+")")
		args = append(args, andArgs...)
	}

	if len(parts) == 0 {
		return "(FALSE)", nil, nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

func keysetEqualSQL(expr string, value any) (string, []any) {
	if value == nil {
		return fmt.Sprintf("(%s IS NULL)", expr), nil
	}
	return fmt.Sprintf("(%s IS NOT DISTINCT FROM ?)", expr), []any{bindCursorValue(value)}
}

// keysetStrictAfterSQL：在 ORDER BY expr DIR NULLS LAST 下，严格排在 value 之后。
// value 为 null 时（已处于 null 段），本列无法再前进，由后续 id 分支处理。
func keysetStrictAfterSQL(expr, dir string, value any) (string, []any, bool) {
	if value == nil {
		return "", nil, false
	}
	bound := bindCursorValue(value)
	if strings.EqualFold(dir, "DESC") {
		return fmt.Sprintf("((%s < ?) OR (%s IS NULL))", expr, expr), []any{bound}, true
	}
	return fmt.Sprintf("((%s > ?) OR (%s IS NULL))", expr, expr), []any{bound}, true
}
