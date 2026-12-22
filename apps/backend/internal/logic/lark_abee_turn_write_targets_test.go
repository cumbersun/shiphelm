package logic

import (
	"strings"
	"testing"
)

// 每个用例的 result 都照抄 test 库 audit_logs 里的真实形状（2026-09-25 复盘）。
// 关键事实：BUG / WORK_ITEM / PROJECT 的 result 里**从来没有 url 字段**
// （近 60 天 709/709、231/231、29/29 全无），所以兜底拼路由是它们能不能点开的唯一依靠。
func TestTurnWritesFromAuditCoversEveryObjectType(t *testing.T) {
	cases := []struct {
		name         string
		resourceType string
		resourceID   string
		result       string
		wantNumber   string
		wantTitle    string
		wantURL      string
	}{
		{
			name: "需求-工具给了url就用它（带 spaceId 更准）", resourceType: "REQUIREMENT", resourceID: "r1",
			result:     `{"requirement_no":"REQ-3707","title":"验证A5","url":"/project-space/requirements/r1?spaceId=s1"}`,
			wantNumber: "REQ-3707", wantTitle: "验证A5", wantURL: "/project-space/requirements/r1?spaceId=s1",
		},
		{
			name: "需求-没有url时兜底拼", resourceType: "REQUIREMENT", resourceID: "r2",
			result:     `{"requirement_no":"REQ-1","title":"无url"}`,
			wantNumber: "REQ-1", wantTitle: "无url", wantURL: "/project-space/requirements/r2",
		},
		{
			name: "Bug-result 里永远没有 url，必须兜底", resourceType: "BUG", resourceID: "b1",
			result:     `{"bug_no":"BUG-3070","title":"描述内嵌图","id":"b1"}`,
			wantNumber: "BUG-3070", wantTitle: "描述内嵌图", wantURL: "/project-space/bugs/b1",
		},
		{
			name: "工作项-挂在需求下，要两个 id", resourceType: "WORK_ITEM", resourceID: "w1",
			result:     `{"work_item_no":"WI-22901","title":"发布","work_item_id":"w1","requirement_id":"r9"}`,
			wantNumber: "WI-22901", wantTitle: "发布", wantURL: "/project-space/requirements/r9/work-items/w1",
		},
		{
			name: "项目-只有 project_key，没有 title 也没有 url", resourceType: "PROJECT", resourceID: "p1",
			result:     `{"project_key":"UUU-3CC2FE","id":"p1"}`,
			wantNumber: "UUU-3CC2FE", wantTitle: "", wantURL: "/project-space/projects/p1",
		},
		{
			name: "节点-没有自己的页面，指向所属需求", resourceType: "NODE", resourceID: "n1",
			result:     `{"node_id":"n1","requirement_id":"r5","current_phase_code":"dev"}`,
			wantNumber: "", wantTitle: "dev", wantURL: "/project-space/requirements/r5",
		},
		{
			name: "动态-评论指向宿主需求", resourceType: "ACTIVITY", resourceID: "a1",
			result:     `{"id":"a1","object_type":"requirement","object_id":"r7","item_type":"comment"}`,
			wantNumber: "", wantTitle: "评论", wantURL: "/project-space/requirements/r7",
		},
		{
			name: "产物-只有 work_item_id 拼不出完整路由，宁可不给链接", resourceType: "ARTIFACT", resourceID: "f1",
			result:     `{"artifact_id":"f1","file_name":"设计稿.pdf","work_item_id":"w3"}`,
			wantNumber: "", wantTitle: "设计稿.pdf", wantURL: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := turnWritesFromAudit(tc.resourceType, tc.resourceID, []byte(tc.result))
			if len(got) != 1 {
				t.Fatalf("got %d writes, want 1: %+v", len(got), got)
			}
			if got[0].Number != tc.wantNumber {
				t.Errorf("number = %q, want %q", got[0].Number, tc.wantNumber)
			}
			if got[0].Title != tc.wantTitle {
				t.Errorf("title = %q, want %q", got[0].Title, tc.wantTitle)
			}
			if got[0].URL != tc.wantURL {
				t.Errorf("url = %q, want %q", got[0].URL, tc.wantURL)
			}
		})
	}
}

// 批量建单是一次产出 N 条，必须逐条列出来——这正是最需要链接回去的场景。
// 改造前这类记录一条都列不出来（SQL 只 coalesce 四个编号字段，
// 而对象全在 result->'created' 数组里）。
func TestTurnWritesFromAuditExpandsBatches(t *testing.T) {
	result := `{"total":2,"import_batch_id":"ib1","created":[
		{"id":"c1","title":"探针 Bug A","bug_no":"BUG-2793"},
		{"id":"c2","title":"探针 Bug B","bug_no":"BUG-2794"}]}`

	got := turnWritesFromAudit("BUG_BATCH", "", []byte(result))
	if len(got) != 2 {
		t.Fatalf("got %d writes, want 2 (批量建单要逐条展开)", len(got))
	}
	if got[0].Number != "BUG-2793" || got[0].URL != "/project-space/bugs/c1" {
		t.Errorf("first = %+v, want BUG-2793 linked to /project-space/bugs/c1", got[0])
	}
	if got[1].ObjectType != "BUG" {
		t.Errorf("objectType = %q, want the child type BUG (不是 BUG_BATCH)", got[1].ObjectType)
	}

	reqBatch := `{"total":1,"created":[{"id":"q1","title":"批量需求","requirement_no":"REQ-2458"}]}`
	got = turnWritesFromAudit("REQUIREMENT_BATCH", "", []byte(reqBatch))
	if len(got) != 1 || got[0].URL != "/project-space/requirements/q1" {
		t.Fatalf("got %+v, want the requirement child linked", got)
	}
}

// result 解析不了 / 全空时不要造出一行空记录。
func TestTurnWritesFromAuditDropsEmptyAndSurvivesBadJSON(t *testing.T) {
	if got := turnWritesFromAudit("REQUIREMENT", "", []byte(`{}`)); len(got) != 0 {
		t.Fatalf("got %+v, want nothing for an empty result", got)
	}
	if got := turnWritesFromAudit("BUG", "b1", []byte(`not json`)); len(got) != 1 || got[0].URL != "/project-space/bugs/b1" {
		t.Fatalf("got %+v, want a degraded-but-linkable entry from resource_id", got)
	}
	if got := turnWritesFromAudit("SOMETHING_NEW", "x1", []byte(`{"title":"未知类型"}`)); len(got) != 1 || got[0].Title != "未知类型" {
		t.Fatalf("got %+v, want unknown types to still surface their title", got)
	}
}

// 兜底路由必须和前端实际路径一致，写死在这里当契约。
func TestTurnWriteRoutesMatchFrontend(t *testing.T) {
	for _, want := range []string{
		"/project-space/requirements/%s",
		"/project-space/bugs/%s",
		"/project-space/projects/%s",
		"/project-space/requirements/%s/work-items/%s",
	} {
		if !strings.Contains(routeRequirement+routeBug+routeProject+routeWorkItem, want) {
			t.Fatalf("route %q 不在常量里了——前端路由改了就要同步改这里", want)
		}
	}
}
