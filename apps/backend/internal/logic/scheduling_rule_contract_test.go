package logic

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSchedulingPersistedActivity(t *testing.T) {
	for _, tc := range []struct{ before, after, mode, summary, reason string }{
		{"排期中", "", "live", "评估排期", schedulingReason},
		{"排期中", "发布中", "live", "发布中", schedulingReason},
		{"已终止", "已终止", "apply", "评估排期", "上线补全：" + schedulingReason},
	} {
		store := &activityEventTestStore{sequence: 1}
		command := schedulingActivity("req", "node", tc.before, tc.after, tc.mode, "op", time.Now())
		if err := newActivityEventService(nil, store).CreateActivityEvent(context.Background(), command); err != nil {
			t.Fatal(err)
		}
		doc := store.document
		if !strings.Contains(doc.Summary, tc.summary) || doc.Reason != tc.reason || doc.Actor.Type != activityActorSystem || doc.DetailTarget["objectId"] != "node" {
			t.Fatalf("invalid timeline event %+v", doc)
		}
	}
}

func TestSchedulingActivityUsesEffectiveNodeTitleWhenStatusTextMissing(t *testing.T) {
	sc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	ctx := context.Background()
	snapshot := func(status any, title string) string {
		t.Helper()
		mock.ExpectQuery("(?s)SELECT r.id, .*rn_visible.title AS node_title.*WHERE r.id IN").
			WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text", "node_title"}).AddRow("req", status, title))
		label, err := loadRequirementActivityStatusLabel(ctx, sc, "req")
		if err != nil {
			t.Fatal(err)
		}
		return label
	}
	before := snapshot("排期中", "评估排期")
	after := snapshot(nil, "预发验证")
	store := &activityEventTestStore{sequence: 1}
	cmd := schedulingActivity("req", "node", before, after, "live", "op", time.Now())
	if err := newActivityEventService(nil, store).CreateActivityEvent(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	doc := store.document
	if doc.Summary != "将需求状态从「排期中」变更为「预发验证」" || doc.Reason != schedulingReason {
		t.Fatalf("summary=%q reason=%q", doc.Summary, doc.Reason)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulingNotificationRecipients(t *testing.T) {
	extra := lifecycleRequirementExtra{Members: []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"developer"}}, {RoleKey: "PMO", MemberType: "WATCHER", Users: []string{"watcher"}},
		{RoleKey: "PMO", Users: []string{"pmo"}},
	}}
	node := &model.RequirementNodes{AssigneeUserId: sql.NullString{String: "one", Valid: true}, Extra: `{"lifecycle":{"schedules":[{"assigneeUserId":"one"},{"assigneeUserId":"two"}]}}`}
	got := schedulingRecipients(extra, node)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Users, []string{"one", "two"}) {
		t.Fatal(got)
	}
	got = schedulingRecipients(extra, &model.RequirementNodes{})
	if len(got) != 1 || !reflect.DeepEqual(got[0].Users, []string{"pmo"}) {
		t.Fatal(got)
	}
}

type schedulingNotifyUsers struct{ completionNotifyUsers }

func (u schedulingNotifyUsers) FindByIDs(ctx context.Context, ids []string) ([]*model.Users, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return u.completionNotifyUsers.FindByIDs(ctx, ids)
}

func TestSchedulingNotificationAfterRequestEnds(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		requestEnded, committed bool
		want                    int
	}{
		{"normal commit", false, true, 1},
		{"request ended before callback", true, true, 1},
		{"rollback", true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic, _, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			ctx, cancel := context.WithCancel(logic.ctx)
			defer cancel()
			logic.ctx = ctx
			logic.svcCtx.UsersModel = schedulingNotifyUsers{}
			sends := 0
			logic.lifecyclePushSenderOverride = func(_ *LifecycleAPILogic, p larknotify.LifecyclePush) {
				sends++
				if !p.SystemDirectMessage || p.CardTitle != "评估排期已由系统自动完成" || !reflect.DeepEqual(p.DMTargets, []string{"tester"}) {
					t.Errorf("unexpected scheduling card: %q targets=%v", p.CardTitle, p.DMTargets)
				}
			}
			extra := lifecycleRequirementExtra{Members: []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PMO", Users: []string{"actor"}}}}
			logic.notifySchedulingCompleted(&model.Requirements{}, extra, &model.RequirementNodes{Status: "pending"}, time.Now())
			if sends != 0 || len(*logic.afterCommit) != 1 {
				t.Fatalf("before commit: sends=%d callbacks=%d", sends, len(*logic.afterCommit))
			}
			if tc.requestEnded {
				cancel()
			}
			if tc.committed {
				(*logic.afterCommit)[0](logic)
			}
			if sends != tc.want {
				t.Fatalf("sent %d scheduling cards, want %d", sends, tc.want)
			}
		})
	}
}
