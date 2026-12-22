package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

const projectActivityUserA = "11111111-1111-4111-8111-111111111111"
const projectActivityUserB = "22222222-2222-4222-8222-222222222222"

type projectActivityUsers struct {
	model.UsersModel
	activityEventTestUsers
}

func (m projectActivityUsers) FindOne(ctx context.Context, id string) (*model.Users, error) {
	return m.activityEventTestUsers.FindOne(ctx, id)
}

func projectActivityTestUsers() activityEventTestUsers {
	return activityEventTestUsers{users: map[string]*model.Users{
		projectActivityUserA: {Id: projectActivityUserA, Username: "成员甲", AvatarURL: sql.NullString{String: "https://example.com/a.png", Valid: true}},
		projectActivityUserB: {Id: projectActivityUserB, Username: "成员乙"},
	}}
}

func TestProjectActivityCreatesChineseStatusSnapshots(t *testing.T) {
	for code, label := range map[string]string{
		"pending_approval": "待立项", "approved": "已立项", "executing": "执行中",
		"verifying": "验证中", "pending_closure": "待结项", "closed": "已结项",
		"cancelled": "已取消", "terminated": "已终止", "future_status": "future_status",
	} {
		t.Run(code, func(t *testing.T) {
			store := &activityEventTestStore{sequence: 1}
			service := newActivityEventService(nil, store)
			err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
				ObjectType: "project", ObjectID: "project-1", EventType: "project_status_changed", ActionType: "status_flow",
				Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "web", DedupeKey: "status:" + code,
				Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "pending_approval", NewValue: code}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			change := store.document.Detail.Changes[0]
			if change.OldDisplay.Display != "待立项" || change.NewDisplay.Display != label || change.NewDisplay.Raw != code {
				t.Fatalf("unexpected status snapshots: %#v / %#v", change.OldDisplay, change.NewDisplay)
			}
			want := "将项目状态从「待立项」变更为「" + label + "」"
			if store.document.Summary != want {
				t.Fatalf("summary = %q, want %q", store.document.Summary, want)
			}
		})
	}
}

func TestProjectActivityCreatesMemberSnapshots(t *testing.T) {
	for _, tt := range []struct {
		event, value, want string
		count              int
	}{
		{"project_member_added", projectActivityUserA, "添加了项目成员「成员甲」", 1},
		{"project_member_added", projectActivityUserA + "、" + projectActivityUserB, "添加了项目成员「成员甲、成员乙」", 2},
	} {
		t.Run(tt.event+tt.value, func(t *testing.T) {
			store := &activityEventTestStore{sequence: 1}
			service := newActivityEventService(projectActivityTestUsers(), store)
			err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
				ObjectType: "project", ObjectID: "project-1", EventType: tt.event, ActionType: "update",
				Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "web", DedupeKey: tt.event,
				Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "members", Label: "成员", NewValue: tt.value}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if store.document.Summary != tt.want {
				t.Fatalf("summary = %q, want %q", store.document.Summary, tt.want)
			}
			snapshot := store.document.Detail.Changes[0].NewDisplay
			people := snapshot.Users
			if len(people) == 0 && snapshot.User != nil {
				people = []ActivityDisplayUser{*snapshot.User}
			}
			if len(people) != tt.count || people[0].ID != projectActivityUserA || people[0].AvatarURL != "https://example.com/a.png" {
				t.Fatalf("member chips = %#v", people)
			}
			if snapshot.Raw != tt.value {
				t.Fatalf("raw value changed: %#v", snapshot.Raw)
			}
		})
	}
}

func TestProjectActivityTimelineRepairsLegacyDisplaysAndMCPSummary(t *testing.T) {
	now := time.Date(2026, 10, 27, 3, 42, 2, 0, time.UTC)
	joined := projectActivityUserA + "、" + projectActivityUserB
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "broken snapshot", true: "missing snapshot"}[missing], func(t *testing.T) {
			statusChange := ActivityFieldChange{Field: "status", Label: "状态", OldValue: "pending_approval", NewValue: "executing"}
			memberChange := ActivityFieldChange{Field: "members", Label: "成员", NewValue: joined}
			if !missing {
				statusChange.OldDisplay = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: "pending_approval", Display: "pending_approval"}
				statusChange.NewDisplay = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: "executing", Display: "executing"}
				memberChange.NewDisplay = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeUser, Raw: joined, Display: joined}
			}
			store := &fakeActivityStore{events: []activityEventDocument{
				{EventID: "member-event", ObjectType: "project", ObjectID: "project-1", EventType: "project_member_added", Summary: "添加了项目成员「" + joined + "」", OccurredAt: now, Sequence: 2, Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{memberChange}}},
				{EventID: "status-event", ObjectType: "project", ObjectID: "project-1", EventType: "project_status_changed", Summary: "将项目状态从「pending_approval」变更为「executing」", OccurredAt: now.Add(-time.Minute), Sequence: 1, Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{statusChange}}},
			}}
			before, _ := json.Marshal(store.events)
			logic := newTestActivityLogic(store, "viewer", now)
			logic.svcCtx = &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: projectActivityUsers{activityEventTestUsers: projectActivityTestUsers()}}}
			response, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "project", ObjectID: "project-1", PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			if len(response.Items) != 2 {
				t.Fatalf("items = %#v", response.Items)
			}
			for i, want := range []string{"添加了项目成员「成员甲、成员乙」", "将项目状态从「待立项」变更为「执行中」"} {
				row := response.Items[i]
				if row.Summary != want {
					t.Errorf("timeline summary = %q, want %q", row.Summary, want)
				}
				if got := toAgentActivityItemFromTimeline(row).Content; got != want {
					t.Errorf("MCP content = %q, want %q", got, want)
				}
				detail := row.Detail.(*ActivityEventDetailInput)
				if strings.Contains(detail.Changes[0].NewDisplay.Display, "11111111") || detail.Changes[0].NewDisplay.Display == "executing" {
					t.Errorf("unresolved display: %#v", detail.Changes[0].NewDisplay)
				}
			}
			after, _ := json.Marshal(store.events)
			if string(before) != string(after) {
				t.Fatal("reading timeline mutated stored historical events")
			}
		})
	}
}

func TestProjectActivityPreservesNamedSnapshotsAndHandlesLookupFailure(t *testing.T) {
	joined := projectActivityUserA + "、" + projectActivityUserB
	frozen := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeUser, Raw: joined, Display: "历史甲、历史乙", Users: []ActivityDisplayUser{{ID: projectActivityUserA, Name: "历史甲"}, {ID: projectActivityUserB, Name: "历史乙"}}}
	detail := enrichActivityEventDetail(context.Background(), projectActivityTestUsers(), "project", "project_member_added", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "members", NewValue: joined, NewDisplay: frozen}}})
	if detail.Changes[0].NewDisplay != frozen {
		t.Fatal("valid historical names must stay frozen")
	}
	for _, users := range []activityEventTestUsers{
		{users: map[string]*model.Users{projectActivityUserA: {Id: projectActivityUserA, Username: "成员甲"}}},
		{err: errors.New("lookup unavailable")},
	} {
		detail = enrichActivityEventDetail(context.Background(), users, "project", "project_member_added", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "members", NewValue: joined}}})
		snapshot := detail.Changes[0].NewDisplay
		if len(snapshot.Users) != 2 || snapshot.Users[1].ID != projectActivityUserB {
			t.Fatalf("lookup failure dropped members: %#v", snapshot)
		}
	}
}
