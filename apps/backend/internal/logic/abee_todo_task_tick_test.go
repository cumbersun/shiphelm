package logic

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoTaskTickStoreFake struct {
	abeeTodoDeleteStoreFake
	abeeTodoCreateStoreFake
	due          []repo.AbeeTodoItem
	deletes      []repo.AbeeTodoItem
	claimedRunID string
	createClaims int
	deleteClaims int
	recoveries   int
	finished     bool
}

func (f *abeeTodoTaskTickStoreFake) ReleaseExpiredPrechecks(context.Context, string, string) (int64, error) {
	f.recoveries++
	return 0, nil
}
func (f *abeeTodoTaskTickStoreFake) MarkExpiredCreatesUnknown(context.Context, string, string) (int64, error) {
	f.recoveries++
	return 0, nil
}
func (f *abeeTodoTaskTickStoreFake) MarkExpiredDeletesUnknown(context.Context, string, string) (int64, error) {
	f.recoveries++
	return 0, nil
}
func (f *abeeTodoTaskTickStoreFake) ReconcileRecalledSources(context.Context, string, string) ([]repo.AbeeTodoItem, error) {
	f.recoveries++
	return nil, nil
}
func (f *abeeTodoTaskTickStoreFake) ClaimPendingDeletes(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error) {
	f.deleteClaims++
	return f.deletes, nil
}
func (f *abeeTodoTaskTickStoreFake) FinishClaimedDelete(_ context.Context, _ repo.AbeeTodoItem, confirmed bool) (bool, error) {
	f.finished = confirmed
	return true, nil
}
func (f *abeeTodoTaskTickStoreFake) ClaimDue(_ context.Context, _, _ string, _, _ int, debugRunID ...string) ([]repo.AbeeTodoItem, error) {
	f.createClaims++
	if len(debugRunID) == 1 {
		f.claimedRunID = debugRunID[0]
	}
	return f.due, nil
}

type abeeTodoTaskTickSenderFake struct {
	created   int
	deleted   int
	deleteErr error
}

func (f *abeeTodoTaskTickSenderFake) CreateTodoTask(context.Context, larkopenapi.TodoTaskInput) (*larktask.Task, error) {
	f.created++
	guid := "task-guid"
	return &larktask.Task{Guid: &guid}, nil
}
func (f *abeeTodoTaskTickSenderFake) DeleteTodoTask(context.Context, string) error {
	f.deleted++
	return f.deleteErr
}

func TestAbeeTodoTaskTickKeepsCleanupWhenCreationDisabled(t *testing.T) {
	store := &abeeTodoTaskTickStoreFake{deletes: []repo.AbeeTodoItem{{ID: "item", Environment: "test", AppID: "abee-dev", Status: "DELETING", TaskGUID: "task-guid", Revision: 4}}}
	sender := &abeeTodoTaskTickSenderFake{}
	_, err := RunAbeeTodoTaskTick(context.Background(), store, sender, nil, AbeeTodoTaskTickInput{
		Environment: "test", AppID: "abee-dev", CleanupEnabled: true, LeaseSeconds: 120,
	})
	if err != nil || store.recoveries != 4 || store.deleteClaims != 1 || !store.finished ||
		store.createClaims != 0 || sender.created != 0 || sender.deleted != 1 {
		t.Fatalf("cleanup-only: store=%+v sender=%+v err=%v", store, sender, err)
	}
}

func TestAbeeTodoTaskTickBlocksUnlistedDebugGroupBeforeRemoteCreate(t *testing.T) {
	windowStart := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	windowEnd := windowStart.Add(5 * time.Minute)
	item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "abee-dev", ChatID: "oc_unlisted",
		Status: "PRECHECKING", Revision: 1, CreateAfter: windowEnd.Add(5 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	preflightCalls := 0
	_, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
			preflightCalls++
			return AbeeTodoEvidence{}, nil
		}, AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: windowStart, DebugWindowEnd: windowEnd, DebugCreateAfter: item.CreateAfter,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err == nil || preflightCalls != 0 || sender.created != 0 || store.claimedRunID != "run-one" ||
		store.item.Status != "PRECHECK_BLOCKED" {
		t.Fatalf("unlisted debug group: store=%+v sender=%+v checks=%d err=%v", store, sender, preflightCalls, err)
	}
}

func TestAbeeTodoTaskTickRefusesCreateWithoutCleanup(t *testing.T) {
	store := &abeeTodoTaskTickStoreFake{}
	sender := &abeeTodoTaskTickSenderFake{}
	if _, err := RunAbeeTodoTaskTick(context.Background(), store, sender, nil,
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, LeaseSeconds: 120}); err == nil ||
		store.recoveries != 0 || sender.created != 0 {
		t.Fatalf("creation without compensation was accepted: store=%+v err=%v", store, err)
	}
}

func TestAbeeTodoTaskTickCreatesOnlyReviewedAllowedItem(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		CreateAfter: end.Add(5 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start, DebugWindowEnd: end, DebugCreateAfter: item.CreateAfter,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err != nil || result.CreateClaims != 1 || result.DeleteClaims != 0 || sender.created != 1 ||
		store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
		t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

func TestAbeeTodoTaskTickContinuesIndependentClaimsAfterDeleteFailure(t *testing.T) {
	windowStart := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	windowEnd := windowStart.Add(5 * time.Minute)
	store := &abeeTodoTaskTickStoreFake{deletes: []repo.AbeeTodoItem{{ID: "cancel-one", Environment: "test",
		AppID: "abee-dev", Status: "DELETING", TaskGUID: "guid-one", Revision: 4}}}
	sender := &abeeTodoTaskTickSenderFake{deleteErr: errors.New("delete response lost")}
	_, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return AbeeTodoEvidence{}, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: windowStart, DebugWindowEnd: windowEnd, DebugCreateAfter: windowEnd.Add(5 * time.Minute),
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err == nil || store.createClaims != 1 || sender.created != 0 || sender.deleted != 1 || store.finished {
		t.Fatalf("failed compensation suppressed independent queue: store=%+v sender=%+v err=%v", store, sender, err)
	}
}

func TestAbeeTodoTaskTickBlocksReusedDebugRunWindow(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "old-item", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "reused-run", Summary: "旧任务", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "old-token", Status: "PRECHECKING", Revision: 1,
		CreateAfter: end.Add(5 * time.Minute)}
	currentStart, currentEnd := start.Add(time.Hour), end.Add(time.Hour)
	item.CreateAfter = currentEnd.Add(5 * time.Minute)
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	_, err = RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "reused-run",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: currentStart, DebugWindowEnd: currentEnd, DebugCreateAfter: currentEnd.Add(5 * time.Minute),
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err == nil || sender.created != 0 || store.item.Status != "PRECHECK_BLOCKED" {
		t.Fatalf("old run was dispatched: store=%+v sender=%+v err=%v", store, sender, err)
	}
}

func (f *abeeTodoTaskTickSenderFake) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	status := "todo"
	return &larktask.Task{Guid: &guid, Status: &status}, nil
}

func (f *abeeTodoTaskTickStoreFake) ClaimTasklistUnknownCreates(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error) {
	return nil, nil
}

func TestAbeeTodoRollingTickCreatesReviewedBatchWithinCampaign(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		RecognizedAt: end.Add(3 * time.Minute), CreateAfter: end.Add(8 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start.Add(-5 * time.Minute), DebugWindowEnd: end.Add(30 * time.Minute), DebugRolling: true, DebugCreateDelay: 5 * time.Minute,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err != nil || result.CreateClaims != 1 || result.DeleteClaims != 0 || sender.created != 1 ||
		store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
		t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

func TestAbeeTodoRollingTickCreatesAfterProgressRetryBackoff(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		RecognizedAt: end.Add(3 * time.Minute), CreateAfter: end.Add(10 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start.Add(-5 * time.Minute), DebugWindowEnd: end.Add(30 * time.Minute), DebugRolling: true, DebugCreateDelay: 5 * time.Minute,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err != nil || result.CreateClaims != 1 || result.DeleteClaims != 0 || sender.created != 1 ||
		store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
		t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

func TestAbeeTodoRollingTickBlocksShortenedCreationDelay(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		RecognizedAt: end.Add(3 * time.Minute), CreateAfter: end.Add(7 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start.Add(-5 * time.Minute), DebugWindowEnd: end.Add(30 * time.Minute), DebugRolling: true, DebugCreateDelay: 5 * time.Minute,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err == nil || result.CreateClaims != 1 || sender.created != 0 || store.item.Status != "PRECHECK_BLOCKED" {
		t.Fatalf("changed rolling schedule escaped preflight: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

type abeeTodoMixedPermissionSender struct{ abeeTodoTaskTickSenderFake }

func (s *abeeTodoMixedPermissionSender) CreateTodoTask(ctx context.Context, in larkopenapi.TodoTaskInput) (*larktask.Task, error) {
	if in.AssigneeOpenID == "ou_denied" {
		s.created++
		return nil, &larkopenapi.TodoTaskAPIError{Code: 1470403}
	}
	return s.abeeTodoTaskTickSenderFake.CreateTodoTask(ctx, in)
}
func TestAbeeTodoTaskTickPermissionDeniedDoesNotBlockNextAssignee(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "我明天处理")
	m.ChatID = "oc_allowed"
	m.MessagePosition = "12"
	evidence, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if e != nil {
		t.Fatal(e)
	}
	first := repo.AbeeTodoItem{ID: "denied", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed", SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "run-one", Summary: "核对登录", AssigneeOpenID: "ou_denied", DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1, CreateAfter: end.Add(5 * time.Minute)}
	second := first
	second.ID = "normal"
	second.AssigneeOpenID = "ou_owner"
	second.CreateToken = "token-two"
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{promote: true}, due: []repo.AbeeTodoItem{first, second}}
	sender := &abeeTodoMixedPermissionSender{}
	deniedStatus := ""
	result, e := RunAbeeTodoTaskTick(context.Background(), store, sender, func(_ context.Context, item repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
		if item.ID == "normal" {
			deniedStatus = store.item.Status
		}
		store.item = item
		return evidence, nil
	}, AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one", AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true, DebugWindowStart: start, DebugWindowEnd: end, DebugCreateAfter: first.CreateAfter, AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if e == nil || result.CreateClaims != 2 || sender.created != 2 || deniedStatus != "PRECHECK_BLOCKED" || store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" {
		t.Fatalf("permission error leaked to next item: claims=%d calls=%d denied=%s final=%+v err=%v", result.CreateClaims, sender.created, deniedStatus, store.item, e)
	}
}

func TestAbeeTodoRollingTenMinuteTickCreatesReviewedBatchWithinCampaign(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(10 * time.Minute)
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		RecognizedAt: end.Add(3 * time.Minute), CreateAfter: end.Add(13 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
	sender := &abeeTodoTaskTickSenderFake{}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start.Add(-10 * time.Minute), DebugWindowEnd: end.Add(30 * time.Minute), DebugRolling: true, DebugCreateDelay: 10 * time.Minute, DebugWindowSize: 10 * time.Minute,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err != nil || result.CreateClaims != 1 || result.DeleteClaims != 0 || sender.created != 1 ||
		store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
		t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

type concurrentTickRejectStore struct{ abeeTodoTaskTickStoreFake }

func (*concurrentTickRejectStore) BlockUnsentClaim(context.Context, repo.AbeeTodoItem, string) (bool, error) {
	return true, nil
}

func TestTodoTaskTickHungPreflightDoesNotBlockHealthyClaims(t *testing.T) {
	store := &concurrentTickRejectStore{}
	for i := 0; i < 40; i++ {
		store.due = append(store.due, repo.AbeeTodoItem{ID: fmt.Sprintf("i%d", i), Environment: "test", AppID: "a", Status: "PRECHECKING"})
	}
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var healthy atomic.Int32
	_, err := RunAbeeTodoTaskTick(parent, store, &abeeTodoTaskTickSenderFake{}, func(ctx context.Context, item repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
		if item.ID == "i0" {
			<-ctx.Done()
			return AbeeTodoEvidence{}, ctx.Err()
		}
		healthy.Add(1)
		return AbeeTodoEvidence{}, errors.New("injected preflight rejection")
	}, AbeeTodoTaskTickInput{Environment: "test", AppID: "a", RunKind: "daily", CreateEnabled: true, CleanupEnabled: true, AppLinkHost: "applink.larksuite.com", LeaseSeconds: 120, Concurrency: 30, ItemTimeout: 20 * time.Millisecond})
	if err == nil || healthy.Load() != 39 || parent.Err() != nil {
		t.Fatalf("healthy=%d parent=%v err=%v", healthy.Load(), parent.Err(), err)
	}
}

func TestAbeeTodoTaskTickCreatesHealthyItemDespiteIndependentDeleteFailure(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.ChatID = "oc_allowed"
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_allowed", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
		RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
		DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
		CreateAfter: end.Add(5 * time.Minute)}
	store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}, deletes: []repo.AbeeTodoItem{{ID: "failed-delete", Environment: "test", AppID: "abee-dev", Status: "DELETING", TaskGUID: "old-guid", Revision: 4}}}
	sender := &abeeTodoTaskTickSenderFake{deleteErr: errors.New("injected deletion failure")}
	result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
		func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
		AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
			AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
			DebugWindowStart: start, DebugWindowEnd: end, DebugCreateAfter: item.CreateAfter,
			AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
	if err == nil || result.CreateClaims != 1 || result.DeleteClaims != 1 || sender.created != 1 ||
		store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
		t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
	}
}

func TestAbeeTodoRollingAttestedPartialMembershipWindowDispatch(t *testing.T) {
	for _, mode := range []string{"valid", "missing attestation", "wrong attestation", "wrong end", "short buffer"} {
		t.Run(mode, func(t *testing.T) {
			start := time.UnixMilli(1792378800000).Add(-time.Minute)
			end := start.Add(10 * time.Minute)
			message := todoEvidenceMessage("om_one", "我明天处理")
			message.ChatID = "oc_allowed"
			message.MessagePosition = "12"
			evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
				ChatID: "oc_allowed", WindowStart: start.Add(31 * time.Second), WindowEnd: end, Complete: true,
				Messages: []larkopenapi.ChatMessage{message},
			}, AbeeTodoGroupContext{ChatID: "oc_allowed", GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			digestBefore, _ := evidence.Digest()
			evidence.membershipBaseline = start.Add(31 * time.Second)
			if mode == "missing attestation" {
				evidence.membershipBaseline = time.Time{}
			}
			if mode == "wrong attestation" {
				evidence.membershipBaseline = start.Add(32 * time.Second)
			}
			if mode == "wrong end" {
				evidence.WindowEnd = end.Add(-time.Second).Format(time.RFC3339)
			}
			if mode != "wrong end" {
				after, _ := evidence.Digest()
				if after != digestBefore {
					t.Fatal("private preflight attestation changed frozen JSON evidence")
				}
			}
			item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_allowed",
				SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
				RunKind: "debug", DebugRunID: "run-one", Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
				DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
				RecognizedAt: end.Add(3 * time.Minute), CreateAfter: end.Add(13 * time.Minute)}
			if mode == "short buffer" {
				item.CreateAfter = item.RecognizedAt.Add(9 * time.Minute)
			}
			store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
			sender := &abeeTodoTaskTickSenderFake{}
			result, err := RunAbeeTodoTaskTick(context.Background(), store, sender,
				func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
				AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "run-one",
					AllowedChatIDs: []string{"oc_allowed"}, CreateEnabled: true, CleanupEnabled: true,
					DebugWindowStart: start.Add(-10 * time.Minute), DebugWindowEnd: end.Add(30 * time.Minute), DebugRolling: true, DebugCreateDelay: 10 * time.Minute, DebugWindowSize: 10 * time.Minute,
					AppLinkHost: "applink.feishu.cn", LeaseSeconds: 120})
			if mode != "valid" {
				if err == nil || sender.created != 0 || store.item.Status != "PRECHECK_BLOCKED" {
					t.Fatalf("invalid partial window escaped guard mode=%s err=%v created=%d", mode, err, sender.created)
				}
				return
			}
			if err != nil || result.CreateClaims != 1 || result.DeleteClaims != 0 || sender.created != 1 ||
				store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" || store.item.SourceURL == "" {
				t.Fatalf("allowed item: result=%+v store=%+v sender=%+v err=%v", result, store, sender, err)
			}

		})
	}
}
