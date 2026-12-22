package logic

import (
	"errors"
	"testing"
)

func TestNormalizeTagNameLowercases(t *testing.T) {
	if got := normalizeTagName("  BUG "); got != "bug" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateTagName(t *testing.T) {
	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "bug", wantErr: nil},
		{name: "abcdefghij", wantErr: nil},
		{name: "abcdefghijk", wantErr: nil},
		{name: "abcdefghijklmnopqrst", wantErr: nil},
		{name: "abcdefghijklmnopqrstu", wantErr: ErrTagNameTooLong},
		{name: "缺陷", wantErr: nil},
		{name: "一二三四五", wantErr: nil},
		{name: "一二三四五六", wantErr: nil},
		{name: "一二三四五六七八九十", wantErr: nil},
		{name: "一二三四五六七八九十一", wantErr: ErrTagNameTooLong},
		{name: "中文abcdefgh", wantErr: nil},
		{name: "中文abcdefghi", wantErr: ErrTagNameTooLong},
		{name: "", wantErr: ErrTagNameRequired},
	}
	for _, tt := range tests {
		err := validateTagName(tt.name)
		if !errors.Is(err, tt.wantErr) {
			t.Fatalf("name=%q err=%v want %v", tt.name, err, tt.wantErr)
		}
	}
}

func TestNormalizeTagKind(t *testing.T) {
	kind, err := normalizeTagKind("")
	if err != nil || kind != tagKindCustom {
		t.Fatalf("empty kind=%q err=%v", kind, err)
	}
	kind, err = normalizeTagKind("system")
	if err != nil || kind != tagKindSystem {
		t.Fatalf("system kind=%q err=%v", kind, err)
	}
	if _, err := normalizeTagKind("WEB"); !errors.Is(err, ErrTagInvalidKind) {
		t.Fatalf("invalid kind err=%v", err)
	}
}
