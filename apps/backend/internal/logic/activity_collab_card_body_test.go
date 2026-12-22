package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestActivityCollabCardBody(t *testing.T) {
	const nested = "1. 打开需求\n    - 确认群名\n    - 核对成员\n        1. 查看群主\n2. 点击重试"
	for _, tc := range []struct{ name, format, raw, want string }{
		{"Markdown列表", "markdown", "1. 打开需求\n   - 确认群名\n   - 核对成员\n     1. 查看群主\n2. 点击重试", nested},
		{"历史HTML列表", "html", "<ol><li><p>打开需求</p><ul><li>确认群名</li><li>核对成员<ol><li>查看群主</li></ol></li></ul></li><li>点击重试</li></ol>", nested},
		{"不同起始编号及续行", "html", "<ul><li>准备<ol start='3'><li>开机<br>等待启动</li><li>验收</li></ol></li><li>结束</li></ul>", "- 准备\n    3. 开机\n        等待启动\n    4. 验收\n- 结束"},
		{"格式和待办", "markdown", "**进度**\n\n> 请核对\n\n- [x] 已部署\n- [ ] 查 `state`\n\n```go\n  return true\n```", "**进度**\n\n│ 请核对\n\n- ☑ 已部署\n- ☐ 查 `state`\n\n```go\n  return true\n```"},
		{"提及链接图片", "markdown", "[@小王](#activity-mention-id) [需求](https://example.test/private) ![截图](https://example.test/signed)", "@小王 需求"},
		{"历史HTML不解释用户标签", "html", "<p>&lt;at id=all&gt;全员&lt;/at&gt; <a href='https://example.test'>说明</a></p><script>隐藏</script><img src='https://example.test'>", "&lt;at id=all&gt;全员&lt;/at&gt; 说明"},
		{"code identifier", "markdown", "检查 `order_id()`", "检查 `order_id()`"},
		{"nested list without parent text", "html", "<ul><li><ol><li>检查</li></ol></li></ul>", "- \n    1. 检查"},
		{"HTML code skips hidden content", "html", "<pre><code>safe<script>hidden</script></code></pre>", "```\nsafe\n```"},

		{"图片独占", "markdown", "![截图](https://example.test/signed)", "详情见 Codrive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := readCollabCardBody(t, tc.format, tc.raw)
			if got != tc.want {
				t.Fatalf("正文 = %q\n  期望 %q", got, tc.want)
			}
		})
	}
}

func readCollabCardBody(t *testing.T, format, raw string) string {
	t.Helper()
	l := newActivityNotifyLogic()
	card, err := l.buildCollabCommentCard(activityCommentDocument{ObjectType: "requirement", ObjectID: "test-req", Content: activityContentDocument{Format: format, Raw: raw}})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Elements []struct {
			Tag, Content string
			Text         struct{ Content string }
		}
	}
	if err := json.Unmarshal([]byte(card), &got); err != nil {
		t.Fatal(err)
	}
	body := got.Elements[0]
	if body.Tag != "markdown" {
		t.Fatalf("正文组件 = %s，原正文 = %q", body.Tag, body.Text.Content)
	}
	return body.Content
}

func TestActivityCollabLongCodeBody(t *testing.T) {
	body := readCollabCardBody(t, "markdown", "```\n"+strings.Repeat("    一整行代码\n", 450)+"```")
	if utf8.RuneCountInString(body) > 3000 || !strings.HasPrefix(body, "```\n    一整行代码\n") || !strings.HasSuffix(body, "一整行代码\n```\n…") {
		t.Fatalf("代码截断错误，长度 %d", utf8.RuneCountInString(body))
	}
}

func TestActivityCollabBodyTruncatesWithinFormatting(t *testing.T) {
	for _, raw := range []string{strings.Repeat("字", 2998) + "\n\n尾段测试", "**" + strings.Repeat("字", 3200) + "**"} {
		body := readCollabCardBody(t, "markdown", raw)
		if utf8.RuneCountInString(body) > 3000 || !strings.HasSuffix(body, "…") || strings.Count(body, "**")%2 != 0 {
			t.Fatal("truncated body has incomplete markup or exceeds the limit")
		}
	}
}

func TestActivityCollabNativeTables(t *testing.T) {
	for _, tc := range []struct{ format, raw string }{
		{"markdown", "之前\n\n| 1 | 4 | 7 |\n|---|---|---|\n| 2 | 5 | 8 |\n| 3 | 6 | 9 |\n\n之后"},
		{"html", "<div><p>之前</p><table><tr><th>1</th><th>4</th><th>7</th></tr><tr><td>2</td><td>5</td><td>8</td></tr><tr><td>3</td><td>6</td><td>9</td></tr></table><p>之后</p></div>"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			l := newActivityNotifyLogic()
			card, err := l.buildCollabCommentCard(activityCommentDocument{ObjectType: "requirement", ObjectID: "test-req", Content: activityContentDocument{Format: tc.format, Raw: tc.raw}})
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Elements []struct {
					Tag, Content string
					Columns      []struct {
						Name  string
						Title string `json:"display_name"`
					}
					Rows []map[string]string
				}
			}
			if err := json.Unmarshal([]byte(card), &got); err != nil {
				t.Fatal(err)
			}
			e := got.Elements
			if len(e) != 4 || e[0].Content != "之前" || e[1].Tag != "table" || e[2].Content != "之后" || e[3].Tag != "action" {
				t.Fatalf("unexpected card order: %s", card)
			}
			table := e[1]
			if len(table.Columns) != 3 || len(table.Rows) != 2 {
				t.Fatalf("unexpected dimensions: %+v", table)
			}
			for i, want := range []string{"123", "456", "789"} {
				c := table.Columns[i]
				if c.Title+table.Rows[0][c.Name]+table.Rows[1][c.Name] != want {
					t.Fatalf("column %d: %+v", i, table)
				}
			}
		})
	}
}

func TestActivityCollabHistoricalTableCells(t *testing.T) {
	body := collabCommentBody(activityContentDocument{Format: "html", Raw: `<table><tr><td rowspan="2">原样 &amp; 文本</td><td colspan="2"><a href="https://private.example">说明</a></td></tr><tr><td><span>ht</span>tps://private.example</td><td>末格<script>隐藏</script></td></tr></table>`})
	if len(body) != 1 || body[0]["tag"] != "table" {
		t.Fatal(body)
	}
	columns := body[0]["columns"].([]map[string]string)
	rows := body[0]["rows"].([]map[string]string)
	if len(columns) != 3 || len(rows) != 2 || columns[0]["display_name"] != "" || rows[0]["c1"] != "原样 & 文本" || rows[0]["c2"] != "说明" || rows[1]["c2"] != "" || rows[1]["c3"] != "末格" {
		t.Fatal(body)
	}
}

func TestActivityCollabTableLimitKeepsFollowingText(t *testing.T) {
	body := collabCommentBody(activityContentDocument{Format: "html", Raw: strings.Repeat("<table><tr><td>值</td></tr></table>", 6) + "<p>表后结论</p>"})
	if len(body) != 6 || body[5]["content"] != "表格详情见 Codrive\n\n表后结论" {
		t.Fatal(body)
	}
	for _, e := range body[:5] {
		if e["tag"] != "table" {
			t.Fatal(e)
		}
	}
}

func TestActivityCollabWideTable(t *testing.T) {
	raw := "|一·起点|二·需求|三·开发|四·审查|五·测试|六·验收|七·发布|八·终点|\n" +
		"|---|---|---|---|---|---|---|---|\n|A1|B2|C3|D4|E5|F6|G7|H8-最后一列|"
	body := collabCommentBody(activityContentDocument{Format: "markdown", Raw: raw})
	if len(body) != 1 || body[0]["tag"] != "table" {
		t.Fatal(body)
	}
	columns := body[0]["columns"].([]map[string]string)
	rows := body[0]["rows"].([]map[string]string)
	if len(columns) != 8 || len(rows) != 1 || rows[0][columns[7]["name"]] != "H8-最后一列" {
		t.Fatal(body)
	}
	for _, col := range columns {
		if col["width"] != "120px" {
			t.Fatal(col)
		}
	}
}
