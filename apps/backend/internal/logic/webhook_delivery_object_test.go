package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// 投递记录这一页存在的唯一理由是排查："我的服务收没收到 BUG-1198 那条"。
// 行上必须能分辨是哪一条——编号/标题/状态从事件快照里取，键名是实测各对象类型真有的。
func TestWebhookObjectSummaryReadsRealPayloadKeys(t *testing.T) {
	cases := map[string]struct {
		payload           string
		no, title, status string
	}{
		"bug 用 bugNo+title":      {`{"scope":{"spaceId":"sp"},"payload":{"bugNo":"BUG-1198","title":"超长","status":"reopened"}}`, "BUG-1198", "超长", "reopened"},
		"需求用 requirementNo+name": {`{"payload":{"requirementNo":"REQ-2497","name":"MCP改名验证","status":"in_progress"}}`, "REQ-2497", "MCP改名验证", "in_progress"},
		"任务用 taskNo":             {`{"payload":{"taskNo":"TASK-9","title":"t","status":"done"}}`, "TASK-9", "t", "done"},
		"工作项没编号只有 title":         {`{"payload":{"title":"M4-4.3","status":"completed"}}`, "", "M4-4.3", "completed"},
		"快照缺字段就空着，不编":            {`{"payload":{}}`, "", "", ""},
		"快照不是合法 JSON 也不炸":        {`not json`, "", "", ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := webhookObjectSummary(&repo.WebhookEventRecord{Payload: []byte(tc.payload)})
			if got.no != tc.no || got.title != tc.title || got.status != tc.status {
				t.Fatalf("got no=%q title=%q status=%q, want %q/%q/%q", got.no, got.title, got.status, tc.no, tc.title, tc.status)
			}
		})
	}
	if got := webhookObjectSummary(nil); got.no != "" || got.title != "" {
		t.Fatal("nil 事件（测试件）应全空")
	}
}

// 详情页链接沿用平台约定；WebBaseURL 没配就不给相对路径——贴在页面上点不开。
func TestUserWebhookObjectURL(t *testing.T) {
	withBase := &WebhookLogic{svcCtx: &svc.ServiceContext{Config: config.Config{}}}
	withBase.svcCtx.Config.Webhook.UserSubscriptions.WebBaseURL = "https://codrive.example.com/"

	if got := withBase.userWebhookObjectURL("bug", "b1", "sp 1", ""); got != "https://codrive.example.com/project-space/bugs/b1?spaceId=sp+1" {
		t.Fatalf("bug 链接不对：%q", got)
	}
	if got := withBase.userWebhookObjectURL("requirement", "r1", "", ""); got != "https://codrive.example.com/project-space/requirements/r1" {
		t.Fatalf("需求链接不对：%q", got)
	}
	// 工作项没有独立详情页，回落到归属需求
	if got := withBase.userWebhookObjectURL("work_item", "w1", "sp", "r1"); got != "https://codrive.example.com/project-space/requirements/r1?spaceId=sp" {
		t.Fatalf("工作项应回落到需求：%q", got)
	}
	if got := withBase.userWebhookObjectURL("artifact", "a1", "sp", ""); got != "" {
		t.Fatalf("既非需求/Bug 又没归属需求，不该硬拼一个：%q", got)
	}
	noBase := &WebhookLogic{svcCtx: &svc.ServiceContext{Config: config.Config{}}}
	if got := noBase.userWebhookObjectURL("bug", "b1", "sp", ""); got != "" {
		t.Fatalf("没配 WebBaseURL 不该给相对路径：%q", got)
	}
}
