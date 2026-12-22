package logic

import (
	"strings"
	"testing"
	"time"
)

func TestQuerySearchCursor_RoundTrip(t *testing.T) {
	in := &querySearchCursor{
		Version: querySearchCursorVersion,
		Sorts:   []queryCursorSort{{Key: "created_at", Dir: "DESC"}},
		Keys:    []any{"2024-01-02T03:04:05.006Z"},
		ID:      "11111111-1111-1111-1111-111111111111",
	}
	encoded, err := encodeQuerySearchCursor(in)
	if err != nil {
		t.Fatal(err)
	}
	if encoded == "" {
		t.Fatal("empty encoded cursor")
	}
	out, err := decodeQuerySearchCursor(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != in.ID || len(out.Keys) != 1 || out.Sorts[0].Key != "created_at" {
		t.Fatalf("roundtrip mismatch: %+v", out)
	}
}

func TestBuildKeysetAfterClause_DescNullsLast(t *testing.T) {
	sorts := []resolvedSearchSort{{Key: "created_at", Expr: "r.created_at", Dir: "DESC"}}
	cursor := &querySearchCursor{
		Version: querySearchCursorVersion,
		Sorts:   []queryCursorSort{{Key: "created_at", Dir: "DESC"}},
		Keys:    []any{"2024-01-02T00:00:00Z"},
		ID:      "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
	}
	sql, args, err := buildKeysetAfterClause(sorts, "r.id", cursor)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "r.created_at < ?") || !strings.Contains(sql, "r.created_at IS NULL") {
		t.Fatalf("sql=%s", sql)
	}
	if !strings.Contains(sql, "r.id < ?") {
		t.Fatalf("missing id tie-break: %s", sql)
	}
	if len(args) < 2 {
		t.Fatalf("args=%v", args)
	}
}

func TestBuildKeysetAfterClause_NullValueOnlyId(t *testing.T) {
	sorts := []resolvedSearchSort{{Key: "priority", Expr: "r.priority", Dir: "ASC"}}
	cursor := &querySearchCursor{
		Version: querySearchCursorVersion,
		Sorts:   []queryCursorSort{{Key: "priority", Dir: "ASC"}},
		Keys:    []any{nil},
		ID:      "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
	}
	sql, args, err := buildKeysetAfterClause(sorts, "r.id", cursor)
	if err != nil {
		t.Fatal(err)
	}
	// null 段只能靠 id 前进
	if !strings.Contains(sql, "r.priority IS NULL") || !strings.Contains(sql, "r.id > ?") {
		t.Fatalf("sql=%s", sql)
	}
	if len(args) != 1 || args[0] != cursor.ID {
		t.Fatalf("args=%v", args)
	}
}

func TestBuildKeysetAfterClause_SortMismatch(t *testing.T) {
	sorts := []resolvedSearchSort{{Key: "status", Expr: "r.status", Dir: "ASC"}}
	cursor := &querySearchCursor{
		Version: querySearchCursorVersion,
		Sorts:   []queryCursorSort{{Key: "created_at", Dir: "DESC"}},
		Keys:    []any{"x"},
		ID:      "cccccccc-cccc-cccc-cccc-cccccccccccc",
	}
	_, _, err := buildKeysetAfterClause(sorts, "r.id", cursor)
	if err == nil {
		t.Fatal("expected sort mismatch error")
	}
}

func TestBuildCursorFromRow(t *testing.T) {
	ts := time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)
	row := map[string]interface{}{
		"id":          "dddddddd-dddd-dddd-dddd-dddddddddddd",
		"__qe_sort_0": ts,
	}
	sorts := []resolvedSearchSort{{Key: "created_at", Expr: "r.created_at", Dir: "DESC"}}
	c, err := buildCursorFromRow(sorts, row)
	if err != nil {
		t.Fatal(err)
	}
	if c.Keys[0] != ts.Format(time.RFC3339Nano) {
		t.Fatalf("key=%v", c.Keys[0])
	}
}

func TestPageAndCursorRejectedBySearchContract(t *testing.T) {
	// 契约：请求层禁止混用；此处覆盖 decode / keyset 周边已测，混用在 Search 入口。
	l := &SearchQueryLogic{}
	_, err := l.Search(&QuerySearchRequest{
		Entity: "requirement",
		Page:   2,
		Cursor: "abc",
	})
	if err == nil || !strings.Contains(err.Error(), "page and cursor cannot be used together") {
		t.Fatalf("err=%v", err)
	}
}
