package handler

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type inboxUsersModel struct {
	model.UsersModel
	ids   []string
	calls int
	err   error
}

func (m *inboxUsersModel) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	m.ids = ids
	m.calls++
	return []*model.Users{{Id: "current", Username: "当前执行人"}, {Id: "historical", Username: "历史处理人"}}, m.err
}

func TestWorkbenchAbeePresentationPreservesProgressAndResolvesHandlers(t *testing.T) {
	users := &inboxUsersModel{}
	ctx := &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}}
	key := activityMentionObjectKey("task", "task-1")
	hydration := map[string]activityMentionHydration{key: {ObjectType: "task", ObjectID: "task-1", ObjectTitle: "联调", AssigneeUserID: "current"}}
	items := []logic.ActivityMentionInboxItem{
		{ID: "old", ObjectType: "task", ObjectID: "task-1", Origin: &types.ActivityOrigin{Type: "task_progress_comment"}, TaskProgress: &types.TaskProgressActivityData{Urgency: "RED", NextHandlerUserID: "historical", ReasonText: "等待接口", EvidenceCommentIDs: []string{"evidence-1"}}},
		{ID: "fixture", ObjectType: "task", ObjectID: "task-1", TaskProgress: &types.TaskProgressActivityData{Urgency: "GREEN"}},
		{ID: "hidden", ObjectType: "task", ObjectID: "task-hidden", TaskProgress: &types.TaskProgressActivityData{NextHandlerUserID: "hidden-user"}},
	}
	if err := hydrateActivityProgressHandlers(context.Background(), ctx, items, hydration); err != nil {
		t.Fatal(err)
	}
	if users.calls != 1 || !reflect.DeepEqual(users.ids, []string{"historical", "current"}) {
		t.Fatalf("must batch visible users only: %#v", users)
	}
	response := &workbench.MentionsResponse{}
	mergeActivityMentions(response, items, map[string]bool{key: true}, hydration)
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		List []struct {
			TaskProgress *types.TaskProgressActivityData `json:"taskProgress"`
			Origin       *types.ActivityOrigin           `json:"origin"`
			HandlerName  string                          `json:"taskProgressHandlerName"`
		} `json:"list"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.List) != 2 || payload.List[0].TaskProgress == nil || payload.List[0].TaskProgress.ReasonText != "等待接口" || payload.List[0].Origin.Type != "task_progress_comment" || payload.List[0].HandlerName != "历史处理人" || payload.List[1].HandlerName != "当前执行人" {
		t.Fatalf("missing structured inbox contract: %s", encoded)
	}
	if items[1].TaskProgress.NextHandlerUserID != "" {
		t.Fatal("presentation fallback must not mutate historical comment")
	}
}

func TestWorkbenchAbeeHandlerLookupFailure(t *testing.T) {
	failure := errors.New("users unavailable")
	users := &inboxUsersModel{err: failure}
	items := []logic.ActivityMentionInboxItem{{ObjectType: "task", ObjectID: "task-1", TaskProgress: &types.TaskProgressActivityData{NextHandlerUserID: "historical"}}}
	err := hydrateActivityProgressHandlers(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}}, items,
		map[string]activityMentionHydration{activityMentionObjectKey("task", "task-1"): {ObjectType: "task"}})
	if !errors.Is(err, failure) {
		t.Fatalf("expected lookup failure, got %v", err)
	}
}

func TestWorkbenchBugAbeePresentationContract(t *testing.T) {
	var item logic.ActivityMentionInboxItem
	if err := json.Unmarshal([]byte(`{"ID":"bug-comment","ObjectType":"bug","ObjectID":"bug-1","Origin":{"type":"bug_progress"},"BugProgress":{"resultId":"bug-result","urgency":"RED","nextHandlerUserIds":["historical","current"],"actionText":"修复缺陷","reasonText":"已超期"}}`), &item); err != nil {
		t.Fatal(err)
	}
	items := []logic.ActivityMentionInboxItem{item}
	key := activityMentionObjectKey("bug", "bug-1")
	hydration := map[string]activityMentionHydration{key: {ObjectType: "bug", ObjectID: "bug-1", ObjectTitle: "登录失败", AssigneeUserID: "current"}}
	users := &inboxUsersModel{}
	if err := hydrateActivityProgressHandlers(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: users}}, items, hydration); err != nil {
		t.Fatal(err)
	}
	response := &workbench.MentionsResponse{}
	mergeActivityMentions(response, items, map[string]bool{key: true}, hydration)
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		List []struct {
			BugProgress *types.BugProgressActivityData `json:"bugProgress"`
			HandlerName string                         `json:"bugProgressHandlerName"`
		} `json:"list"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.List) != 1 || payload.List[0].BugProgress == nil || payload.List[0].BugProgress.ReasonText != "已超期" || payload.List[0].HandlerName != "历史处理人、当前执行人" || response.UnreadCount != 1 {
		t.Fatalf("bug inbox contract lost: %s", encoded)
	}
}
