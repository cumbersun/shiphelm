package larknotify

import "testing"

func TestActivityMarkdownPreview_MentionAndTruncate(t *testing.T) {
	got := activityMarkdownPreview("  [@张三](#activity-mention-id) hello world  ", 8)
	want := "@张三 hell..."
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_ImageURLConvertedToLink(t *testing.T) {
	got := activityMarkdownPreview("请看 ![截图](https://s3.example.com/a.png)", 500)
	want := "请看 [截图](https://s3.example.com/a.png)"
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_ImageNonHTTPDowngraded(t *testing.T) {
	got := activityMarkdownPreview("见图 ![草稿](img_abc123)", 500)
	want := "见图 🖼️ 草稿"
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_StrictSyntaxDowngrade(t *testing.T) {
	raw := "# 标题\n- [x] 完成\n- [ ] 待办\n1. 第一项\n2. 第二项\n```go\nfmt.Println(1)\n```\n---"
	got := activityMarkdownPreview(raw, 500)
	want := "【H1】 标题\n☑ 完成\n☐ 待办\n1. 第一项\n2. 第二项\n【代码块 go】\nfmt.Println(1)\n——"
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_UnsafeLinkAndHTMLTag(t *testing.T) {
	got := activityMarkdownPreview("点击 [这里](javascript:alert(1)) <script>alert(1)</script>", 500)
	want := "点击 这里（链接已省略） &lt;script&gt;alert(1)&lt;/script&gt;"
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_TableDowngrade(t *testing.T) {
	raw := "| 1 | 2 | 3 |\n\n| 1 | 2 | 3 |\n| 12 | 33 | 33 |"
	got := activityMarkdownPreview(raw, 500)
	want := "1 ｜ 2 ｜ 3\n\n1 ｜ 2 ｜ 3\n12 ｜ 33 ｜ 33"
	if got != want {
		t.Fatalf("preview mismatch\\nwant: %q\\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_TableHeaderBlockDowngrade(t *testing.T) {
	raw := "| A | B |\n|---|---|\n| 1 | 2 |"
	got := activityMarkdownPreview(raw, 500)
	want := "A ｜ B\n1 ｜ 2"
	if got != want {
		t.Fatalf("preview mismatch\\nwant: %q\\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_DetailsTagNormalized(t *testing.T) {
	raw := "<details open>\n<summary>折叠标题</summary>\n正文\n</details>"
	got := activityMarkdownPreview(raw, 500)
	want := "详情：折叠标题\n正文"
	if got != want {
		t.Fatalf("preview mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestActivityMarkdownPreview_EmptyFallback(t *testing.T) {
	got := activityMarkdownPreview("   ", 500)
	if got != "（无文字内容）" {
		t.Fatalf("unexpected empty fallback: %q", got)
	}
}
