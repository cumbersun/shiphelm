package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"
)

func TestMissionMembershipChanged(t *testing.T) {
	t.Parallel()
	owner := model.MissionMember{UserID: "u1", MemberType: "OWNER"}
	watcher := model.MissionMember{UserID: "u2", MemberType: "WATCHER"}
	if missionMembershipChanged([]model.MissionMember{owner}, []model.MissionMember{owner}) {
		t.Fatal("same members should be unchanged")
	}
	if !missionMembershipChanged([]model.MissionMember{owner}, []model.MissionMember{owner, watcher}) {
		t.Fatal("added watcher should be a change")
	}
}

func TestMissionMemberChangeLines(t *testing.T) {
	t.Parallel()
	before := []model.MissionMember{{UserID: "u1", MemberType: "OWNER"}}
	after := []model.MissionMember{
		{UserID: "u3", MemberType: "OWNER"},
		{UserID: "u2", MemberType: "WATCHER"},
	}
	got := missionMemberChangeLines(before, after)
	want := []string{"经办人已更新", "关注者已更新"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestCollectMissionNotifyUserIDs(t *testing.T) {
	t.Parallel()
	ids := collectMissionNotifyUserIDs(
		&model.Mission{CreatedBy: sql.NullString{String: "c1", Valid: true}},
		[]model.MissionMember{
			{UserID: "o1", MemberType: "OWNER"},
			{UserID: "w1", MemberType: "WATCHER"},
			{UserID: "p1", MemberType: "PARTICIPANT"},
			{UserID: "c1", MemberType: "WATCHER"},
		},
	)
	want := map[string]bool{"c1": true, "o1": true, "w1": true, "p1": true}
	if len(ids) != len(want) {
		t.Fatalf("got %v", ids)
	}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected id %q in %v", id, ids)
		}
	}
}

func TestFormatMissionStatusLabel(t *testing.T) {
	t.Parallel()
	if got := formatMissionStatusLabel("pending"); got != "待处理" {
		t.Fatalf("got %q", got)
	}
	if got := formatMissionStatusLabel("in_progress"); got != "处理中" {
		t.Fatalf("got %q", got)
	}
}

func TestNotifyMissionMembersIfChangedSendsOnWatcherAdd(t *testing.T) {
	t.Parallel()
	var sent *larknotify.MissionNotificationPush
	service := &MissionService{
		ctx: context.Background(),
		sendMissionNotification: func(_ *MissionService, push larknotify.MissionNotificationPush) {
			copyPush := push
			sent = &copyPush
		},
	}
	row := &model.Mission{
		ID:        "m-1",
		SpaceID:   "s-1",
		MissionNo: "8",
		Title:     "补齐飞书通知",
		Status:    "pending",
		CreatedBy: sql.NullString{String: "c1", Valid: true},
	}
	service.notifyMissionMembersIfChanged(
		row,
		[]model.MissionMember{{UserID: "o1", MemberType: "OWNER"}},
		[]model.MissionMember{
			{UserID: "o1", MemberType: "OWNER"},
			{UserID: "w1", MemberType: "WATCHER"},
		},
		map[string]types.LifecycleProjectRoleUser{
			"c1": {Username: "alice"},
			"o1": {Username: "bob"},
			"w1": {Username: "carol"},
		},
	)
	if sent == nil {
		t.Fatal("expected lark notification")
	}
	if sent.ActionLine != "关注者已更新" {
		t.Fatalf("ActionLine = %q", sent.ActionLine)
	}
	if sent.AssigneeNames != "bob" || sent.CreatorName != "alice" || sent.MissionNo != "MIS-0008" {
		t.Fatalf("push %+v", sent)
	}
}

func TestNotifyMissionMembersIfChangedSkipsUnchanged(t *testing.T) {
	t.Parallel()
	called := false
	service := &MissionService{
		sendMissionNotification: func(*MissionService, larknotify.MissionNotificationPush) {
			called = true
		},
	}
	members := []model.MissionMember{{UserID: "o1", MemberType: "OWNER"}}
	service.notifyMissionMembersIfChanged(&model.Mission{ID: "m-1"}, members, members, nil)
	if called {
		t.Fatal("unchanged members must not notify")
	}
}
