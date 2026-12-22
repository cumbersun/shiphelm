package larknotify

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"strings"
	"testing"
)

func TestFeedbackNotificationCardSharesBugLayout(t *testing.T) {
	card := BuildFeedbackNotificationCard(FeedbackNotificationCard{FeedbackNo: "FB-228", Title: "通知回归", CreatorName: "Dorothy", AssigneeNames: "Black", StatusLabel: "已关闭", ActionLine: "已关闭", DetailURL: "https://gate-codriver-test.gatexsecurity.com/project-space/feedbacks/f?spaceId=s"})
	raw, _ := json.Marshal(card)
	text := string(raw)
	for _, want := range []string{"反馈通知", "blue", "FB-228", "通知回归", "创建者", "Dorothy", "当前状态", "已关闭", "经办人", "Black", "查看反馈", "https://gate-codriver-test.gatexsecurity.com"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s: %s", want, text)
		}
	}
	bug := buildBugNotificationCard(&config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://board.test"}}, BugNotificationPush{BugID: "bug", BugNo: "BUG-1", BugTitle: "原卡片", SpaceID: "s"})
	raw, _ = json.Marshal(bug)
	text = string(raw)
	for _, want := range []string{"🐛 Bug 通知", "Bug #BUG-1", "请及时处理该 Bug", "查看 Bug", "https://board.test/project-space/bugs/bug?spaceId=s"} {
		if !strings.Contains(text, want) {
			t.Errorf("legacy Bug card changed: %s", text)
		}
	}
}
