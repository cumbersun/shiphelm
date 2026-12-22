package logic

import (
	"errors"
	"strings"
	"testing"
)

// T28：批次号既要收完整 UUID，也要收界面上被截断显示的 ≥8 位前缀——用户手上往往只有后者，
// 原先 uuid.Parse 硬闸导致模型只能退化去按关键词重构批次（4-10 拿错成员的成因）。
func TestParseAgentBatchIDLookupAcceptsFullUUIDAndPrefix(t *testing.T) {
	full := "6755b012-1a2b-4c3d-8e4f-5a6b7c8d9e0f"

	lookup, err := parseAgentBatchIDLookup("  " + full + "  ")
	if err != nil || lookup.Exact != full || lookup.Prefix != "" {
		t.Fatalf("full uuid: lookup=%+v err=%v", lookup, err)
	}

	lookup, err = parseAgentBatchIDLookup("6755B012")
	if err != nil || lookup.Prefix != "6755b012" || lookup.Exact != "" {
		t.Fatalf("8-char prefix should be accepted and lowercased: lookup=%+v err=%v", lookup, err)
	}

	lookup, err = parseAgentBatchIDLookup("6755b012-1a2b")
	if err != nil || lookup.Prefix != "6755b012-1a2b" {
		t.Fatalf("longer partial prefix: lookup=%+v err=%v", lookup, err)
	}
}

func TestParseAgentBatchIDLookupRejectsUnusableInput(t *testing.T) {
	tests := []struct{ name, raw string }{
		{name: "empty", raw: "   "},
		{name: "too short", raw: "6755b0"},
		// LIKE 通配符必须挡住：放过去会变成"匹配任意批次"，比报错危险得多。
		{name: "like wildcard percent", raw: "6755b012%"},
		{name: "like wildcard underscore", raw: "6755b012_"},
		{name: "non hex", raw: "batch-zzzzzzzz"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseAgentBatchIDLookup(test.raw); err == nil {
				t.Fatalf("expected rejection for %q", test.raw)
			} else if !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("want validation error, got %v", err)
			}
		})
	}
}

// 前缀撞多条时不许猜：报歧义并把候选批次号列出来，让模型回去问用户。
func TestFindAgentBatchAuditRowByLookupReportsAmbiguousPrefix(t *testing.T) {
	err := ambiguousPrefixError("6755b012", []string{
		"6755b012-1111-4c3d-8e4f-5a6b7c8d9e0f",
		"6755b012-2222-4c3d-8e4f-5a6b7c8d9e0f",
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("want validation error, got %v", err)
	}
	for _, want := range []string{"6755b012", "matches 2 batches", "1111", "2222"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
}
