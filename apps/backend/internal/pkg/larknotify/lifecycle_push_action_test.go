package larknotify

import "testing"

func TestAppendActionPostRows_SingleLine(t *testing.T) {
	t.Parallel()
	rows := appendActionPostRows(nil, "  单行说明  ")
	if len(rows) != 1 || rows[0][0].Text != "⚡ 操作：单行说明" {
		t.Fatalf("unexpected rows: %#v", rows)
	}
}

func TestAppendActionPostRows_Multiline(t *testing.T) {
	t.Parallel()
	rows := appendActionPostRows(nil, "1）第一\n2）第二\n")
	if len(rows) != 3 {
		t.Fatalf("want 3 rows got %d %#v", len(rows), rows)
	}
	if rows[0][0].Text != "⚡ 操作：" {
		t.Fatalf("row0: %q", rows[0][0].Text)
	}
	if rows[1][0].Text != "1）第一" || rows[2][0].Text != "2）第二" {
		t.Fatalf("rows: %#v", rows)
	}
}
