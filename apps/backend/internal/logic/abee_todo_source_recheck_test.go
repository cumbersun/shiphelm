package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type todoSourceRecheckFake struct {
	abeeTodoRecallStoreFake
	sources []repo.AbeeTodoSourceRecheck
	codes   []string
	deny    bool
}

func (f *todoSourceRecheckFake) CancelRecheckedSource(ctx context.Context, source repo.AbeeTodoSourceRecheck, _ time.Duration) (bool, error) {
	if f.deny {
		return false, nil
	}
	_, err := f.CancelSource(ctx, source.Environment, source.AppID, source.ChatID, source.SourceMessageID)
	return err == nil, err
}
func (f *todoSourceRecheckFake) ClaimSourceRechecks(context.Context, repo.AbeeTodoSourceRecheckScope) ([]repo.AbeeTodoSourceRecheck, error) {
	return f.sources, nil
}
func (f *todoSourceRecheckFake) FinishSourceRecheck(_ context.Context, _ repo.AbeeTodoSourceRecheck, code string) (bool, error) {
	f.codes = append(f.codes, code)
	return true, nil
}

type todoSourceReaderFake struct {
	messages []larkopenapi.ChatMessage
	err      error
}

func (f todoSourceReaderFake) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return f.messages, f.err
}
func TestAbeeTodoSourceRecheckPositiveEvidence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		messages []larkopenapi.ChatMessage
		err      error
		cancel   bool
		code     string
	}{
		{"recalled", []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a", Deleted: true}}, nil, true, ""},
		{"live", []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a"}}, nil, false, ""},
		{"api failure", nil, errors.New("not found or forbidden"), false, "SOURCE_READ_FAILED"},
		{"empty", nil, nil, false, "SOURCE_RESPONSE_INVALID"},
		{"wrong chat", []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_b", Deleted: true}}, nil, false, "SOURCE_RESPONSE_INVALID"},
		{"missing chat", []larkopenapi.ChatMessage{{MessageID: "om_one", Deleted: true}}, nil, false, "SOURCE_RESPONSE_INVALID"},
		{"wrong id", []larkopenapi.ChatMessage{{MessageID: "om_other", ChatID: "oc_a", Deleted: true}}, nil, false, "SOURCE_RESPONSE_INVALID"},
		{"multiple", []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a", Deleted: true}, {MessageID: "om_two"}}, nil, false, "SOURCE_RESPONSE_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &todoSourceRecheckFake{sources: []repo.AbeeTodoSourceRecheck{{Environment: "test", AppID: "app", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1}}}
			scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, MembershipMaxAge: 2 * time.Minute, Interval: time.Minute, Limit: 2}
			result, err := RunAbeeTodoSourceRecheckTick(context.Background(), store, todoSourceReaderFake{tc.messages, tc.err}, scope)
			if err != nil || (store.calls == 1) != tc.cancel || len(store.codes) != 1 || store.codes[0] != tc.code || (result.Recalled == 1) != tc.cancel {
				t.Fatalf("cancel=%d codes=%v result=%+v err=%v", store.calls, store.codes, result, err)
			}
		})
	}
}
func TestAbeeTodoSourceRecheckCancelFailure(t *testing.T) {
	store := &todoSourceRecheckFake{sources: []repo.AbeeTodoSourceRecheck{{Environment: "test", AppID: "app", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1}}}
	store.err = errors.New("database unavailable")
	scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, MembershipMaxAge: 2 * time.Minute, Interval: time.Minute, Limit: 1}
	result, err := RunAbeeTodoSourceRecheckTick(context.Background(), store, todoSourceReaderFake{messages: []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a", Deleted: true}}}, scope)
	if err != nil || result.Failed != 1 || result.Recalled != 0 || store.codes[0] != "SOURCE_CANCEL_FAILED" {
		t.Fatalf("%+v %v %v", result, err, store.codes)
	}
}
func TestAbeeTodoSourceRecheckConfig(t *testing.T) {
	conf := config.LarkAbeeConf{TodoTaskCleanupEnabled: true, TodoDebugChatIDs: []string{"oc_a", "oc_b"}}
	scope, err := resolveAbeeTodoSourceRecheckScope("test", "app", conf)
	if err != nil || scope.Limit != 20 || scope.Interval != time.Minute || len(scope.ChatIDs) != 2 {
		t.Fatalf("%+v %v", scope, err)
	}
	conf.TodoDebugChatIDs = nil
	if _, err = resolveAbeeTodoSourceRecheckScope("test", "app", conf); err == nil {
		t.Fatal("unbounded test source reads")
	}
	conf.TodoDebugEnabled = true
	if _, err = resolveAbeeTodoSourceRecheckScope("prod", "app", conf); err == nil {
		t.Fatal("debug in prod")
	}
	conf.TodoDebugEnabled = false
	if _, err = resolveAbeeTodoSourceRecheckScope("prod", "app", conf); err != nil {
		t.Fatal("cleanup-only rejected")
	}
	for _, v := range []int{-1, 1, 3601} {
		conf.TodoSourceRecheckIntervalSeconds = v
		if _, err = resolveAbeeTodoSourceRecheckScope("prod", "app", conf); err == nil {
			t.Fatal("invalid interval")
		}
	}
	conf.TodoSourceRecheckIntervalSeconds = 60
	conf.TodoSourceRecheckBatchSize = 51
	if _, err = resolveAbeeTodoSourceRecheckScope("prod", "app", conf); err == nil {
		t.Fatal("unbounded batch")
	}
}

func TestAbeeTodoSourceRecheckRejectsEscapedClaim(t *testing.T) {
	for _, source := range []repo.AbeeTodoSourceRecheck{
		{Environment: "prod", AppID: "app", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1},
		{Environment: "test", AppID: "other", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1},
		{Environment: "test", AppID: "app", ChatID: "oc_b", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1},
	} {
		store := &todoSourceRecheckFake{sources: []repo.AbeeTodoSourceRecheck{source}}
		scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, MembershipMaxAge: 2 * time.Minute, Interval: time.Minute, Limit: 1}
		if _, err := RunAbeeTodoSourceRecheckTick(context.Background(), store, todoSourceReaderFake{}, scope); err == nil || store.calls != 0 || len(store.codes) != 0 {
			t.Fatal("escaped claim consumed")
		}
	}
}

func TestAbeeTodoSourceRecheckScopeChangedAfterRead(t *testing.T) {
	store := &todoSourceRecheckFake{deny: true, sources: []repo.AbeeTodoSourceRecheck{{Environment: "test", AppID: "app", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1}}}
	scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, Interval: time.Minute, MembershipMaxAge: 2 * time.Minute, Limit: 1}
	result, err := RunAbeeTodoSourceRecheckTick(context.Background(), store, todoSourceReaderFake{messages: []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a", Deleted: true}}}, scope)
	if err != nil || result.Recalled != 0 || result.Failed != 1 || store.calls != 0 || len(store.codes) != 1 || store.codes[0] != "SOURCE_SCOPE_UNVERIFIED" {
		t.Fatalf("%+v %+v %v", result, store, err)
	}
}

func TestAbeeTodoSourceRecheckRoutesOnlyLiveOriginalSourceToEditor(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		store := &todoSourceRecheckFake{sources: []repo.AbeeTodoSourceRecheck{{Environment: "test", AppID: "app", ChatID: "oc_a", SourceMessageID: "om_one", MembershipGeneration: 1, Revision: 1}}}
		scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: "app", ChatIDs: []string{"oc_a"}, MembershipMaxAge: time.Minute, Interval: time.Minute, Limit: 1}
		calls := 0
		_, e := RunAbeeTodoSourceRecheckTick(context.Background(), store, todoSourceReaderFake{messages: []larkopenapi.ChatMessage{{MessageID: "om_one", ChatID: "oc_a", Deleted: deleted}}}, scope, func(_ context.Context, s repo.AbeeTodoSourceRecheck, m larkopenapi.ChatMessage) error {
			calls++
			if s.SourceMessageID != m.MessageID || s.ChatID != m.ChatID {
				t.Fatal("editor escaped original source")
			}
			return nil
		})
		if e != nil || calls != map[bool]int{false: 1, true: 0}[deleted] {
			t.Fatalf("editor route deleted=%v calls=%d err=%v", deleted, calls, e)
		}
	}
}
