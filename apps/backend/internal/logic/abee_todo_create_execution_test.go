package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoCreateStoreFake struct {
	item        repo.AbeeTodoItem
	blocked     bool
	promote     bool
	requireLive bool
}

func (f *abeeTodoCreateStoreFake) RejectDeniedCreate(_ context.Context, item repo.AbeeTodoItem) (bool, error) {
	if f.item.TaskGUID != "" || (f.item.Status != "CREATING" && f.item.Status != "CANCEL_PENDING") {
		return false, nil
	}
	if f.item.Status == "CANCEL_PENDING" {
		f.item.Status = "CANCELLED"
	} else {
		f.item.Status = "PRECHECK_BLOCKED"
	}
	f.item.Revision++
	return true, nil
}

func (f *abeeTodoCreateStoreFake) BlockUnsentClaim(_ context.Context, item repo.AbeeTodoItem, _ string) (bool, error) {
	if f.item.Revision != item.Revision || f.item.Status != "PRECHECKING" {
		return false, nil
	}
	f.blocked = true
	f.item.Status = "PRECHECK_BLOCKED"
	f.item.Revision++
	return true, nil
}

func (f *abeeTodoCreateStoreFake) PromotePrecheckedClaim(_ context.Context, item repo.AbeeTodoItem, _ int, sourceURL string, recoveryTasklistGUID ...string) (repo.AbeeTodoItem, bool, error) {
	if !f.promote || f.item.Revision != item.Revision || f.item.Status != "PRECHECKING" {
		return repo.AbeeTodoItem{}, false, nil
	}
	f.item.Status = "CREATING"
	f.item.SourceURL = sourceURL
	if len(recoveryTasklistGUID) == 1 {
		f.item.RecoveryTasklistGUID = recoveryTasklistGUID[0]
	}
	f.item.Revision++
	return f.item, true, nil
}

func (f *abeeTodoCreateStoreFake) Load(ctx context.Context, _, _, _ string) (repo.AbeeTodoItem, bool, error) {
	if f.requireLive && ctx.Err() != nil {
		return repo.AbeeTodoItem{}, false, ctx.Err()
	}
	return f.item, true, nil
}

func (f *abeeTodoCreateStoreFake) UpdateLifecycle(ctx context.Context, _, _, _ string, revision int64, next repo.AbeeTodoLifecycleUpdate) (bool, error) {
	if f.requireLive && ctx.Err() != nil {
		return false, ctx.Err()
	}
	if f.item.Revision != revision {
		return false, nil
	}
	f.item.Status = next.Status
	if next.TaskGUID != "" {
		f.item.TaskGUID = next.TaskGUID
	}
	f.item.Revision++
	return true, nil
}

type abeeTodoTaskCreatorFake struct {
	calls  int
	input  larkopenapi.TodoTaskInput
	err    error
	onSend func()
}

func (f *abeeTodoTaskCreatorFake) CreateTodoTask(_ context.Context, input larkopenapi.TodoTaskInput) (*larktask.Task, error) {
	f.calls++
	f.input = input
	if f.onSend != nil {
		f.onSend()
	}
	if f.err != nil {
		return nil, f.err
	}
	guid := "guid-one"
	return &larktask.Task{Guid: &guid}, nil
}

func TestAbeeTodoClaimedCreateDistinguishesUnsentAndUnknown(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_group",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		Summary: "处理登录问题", AssigneeOpenID: "ou_owner", DueDate: "2026-10-21",
		CreateToken: "token-one", Status: "PRECHECKING", Revision: 1}
	preflight := func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil }
	for _, scenario := range []struct {
		name             string
		preflightErr     error
		linkAvailable    bool
		promote          bool
		sendErr          error
		cancelDuringSend bool
		wantStatus       string
		wantCalls        int
		wantAction       AbeeTodoAction
	}{
		{name: "preflight failed before request", preflightErr: errors.New("source changed"), promote: true, wantStatus: "PRECHECK_BLOCKED"},
		{name: "source link missing", linkAvailable: false, promote: true, wantStatus: "PRECHECK_BLOCKED"},
		{name: "recall wins promotion", linkAvailable: true, promote: false, wantStatus: "PRECHECKING"},
		{name: "created", linkAvailable: true, promote: true, wantStatus: "CREATED", wantCalls: 1},
		{name: "scope denial after concurrent cancel", linkAvailable: true, promote: true, sendErr: &larkopenapi.TodoTaskAPIError{Code: 99991672}, cancelDuringSend: true, wantStatus: "CANCELLED", wantCalls: 1},
		{name: "scope denial", linkAvailable: true, promote: true, sendErr: &larkopenapi.TodoTaskAPIError{Code: 99991672}, wantStatus: "PRECHECK_BLOCKED", wantCalls: 1},
		{name: "task access denial", linkAvailable: true, promote: true, sendErr: &larkopenapi.TodoTaskAPIError{Code: 1470403}, wantStatus: "PRECHECK_BLOCKED", wantCalls: 1},
		{name: "task access denial after cancel", linkAvailable: true, promote: true, sendErr: &larkopenapi.TodoTaskAPIError{Code: 1470403}, cancelDuringSend: true, wantStatus: "CANCELLED", wantCalls: 1},
		{name: "response unknown", linkAvailable: true, promote: true, sendErr: errors.New("connection reset"), wantStatus: "CREATE_UNKNOWN", wantCalls: 1, wantAction: AbeeTodoActionReconcile},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := &abeeTodoCreateStoreFake{item: item, promote: scenario.promote}
			sender := &abeeTodoTaskCreatorFake{err: scenario.sendErr}
			if scenario.cancelDuringSend {
				sender.onSend = func() { store.item.Status = "CANCEL_PENDING"; store.item.Revision++ }
			}
			check := preflight
			if scenario.preflightErr != nil {
				check = func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
					return AbeeTodoEvidence{}, scenario.preflightErr
				}
			} else if !scenario.linkAvailable {
				without := evidence
				without.sourceNavigation = nil
				check = func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return without, nil }
			}
			action, _ := RunAbeeTodoClaimedCreate(context.Background(), store, sender, item, check, "applink.feishu.cn", 120)
			if store.item.Status != scenario.wantStatus || sender.calls != scenario.wantCalls || action != scenario.wantAction {
				t.Fatalf("state=%s calls=%d action=%q", store.item.Status, sender.calls, action)
			}
		})
	}
	store := &abeeTodoCreateStoreFake{item: item, promote: true}
	sender := &abeeTodoTaskCreatorFake{onSend: func() {
		store.item.Status = "CANCEL_PENDING"
		store.item.Revision++
	}}
	action, err := RunAbeeTodoClaimedCreate(context.Background(), store, sender, item, preflight, "applink.feishu.cn", 120)
	if err != nil || action != AbeeTodoActionDelete || store.item.Status != "CANCEL_PENDING" || store.item.TaskGUID != "guid-one" || sender.calls != 1 {
		t.Fatalf("late cancellation: action=%q state=%+v calls=%d err=%v", action, store.item, sender.calls, err)
	}
	requestCtx, stop := context.WithCancel(context.Background())
	store = &abeeTodoCreateStoreFake{item: item, promote: true, requireLive: true}
	sender = &abeeTodoTaskCreatorFake{onSend: stop}
	action, err = RunAbeeTodoClaimedCreate(requestCtx, store, sender, item, preflight, "applink.feishu.cn", 120)
	if err != nil || action != AbeeTodoActionNone || store.item.Status != "CREATED" || store.item.TaskGUID != "guid-one" {
		t.Fatalf("cancelled request lost returned GUID: action=%q state=%+v err=%v", action, store.item, err)
	}
}
