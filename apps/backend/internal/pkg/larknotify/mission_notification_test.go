package larknotify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildMissionDetailURL(t *testing.T) {
	t.Parallel()
	cfg := testActivityURLConfig()
	got := buildMissionDetailURL(cfg, "m-1", "space-1")
	want := "https://gate-aicp-dev.gatexsecurity.com/project-space/tasks?spaceId=space-1&independentTask=m-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if buildMissionDetailURL(nil, "m-1", "space-1") != "" {
		t.Fatal("nil config should return empty url")
	}
	if buildMissionDetailURL(cfg, "", "space-1") != "" {
		t.Fatal("empty mission id should return empty url")
	}
}

func TestBuildMissionNotificationCard(t *testing.T) {
	t.Parallel()
	card := buildMissionNotificationCard(testActivityURLConfig(), MissionNotificationPush{
		MissionID:     "m-1",
		MissionNo:     "MIS-0008",
		MissionTitle:  "补齐飞书通知",
		CreatorName:   "alice",
		AssigneeNames: "bob",
		StatusLabel:   "待启动",
		ActionLine:    "关注者已更新",
		SpaceID:       "space-1",
	})
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"任务通知",
		"MIS-0008",
		"补齐飞书通知",
		"independentTask=m-1",
		"关注者已更新",
		"查看任务",
		"**经办人:** bob",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("card missing %q: %s", want, text)
		}
	}
}

func TestPrepareMissionNotificationPreservesOrdinaryCard(t *testing.T) {
	cfg := testActivityURLConfig()
	push := MissionNotificationPush{MissionID: "mission", MissionNo: "MIS-9", MissionTitle: "任务", AssigneeNames: "经办人", SpaceID: "space", ActionLine: "任务已创建"}
	prepared, err := PrepareMissionNotification(cfg, push)
	if err != nil {
		t.Fatal(err)
	}
	original, err := json.Marshal(buildMissionNotificationCard(cfg, push))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.MsgType != "interactive" || prepared.Content != string(original) {
		t.Fatalf("ordinary task card changed: %+v", prepared)
	}
}
