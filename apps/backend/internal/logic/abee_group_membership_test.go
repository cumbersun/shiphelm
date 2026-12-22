package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeGroupListerFake struct {
	chats []larkopenapi.ChatSummary
	err   error
}

func (f abeeGroupListerFake) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	return f.chats, f.err
}

type abeeGroupMembershipWriterFake struct {
	calls              int
	ids                []string
	environment, appID string
	at                 time.Time
}

func (f *abeeGroupMembershipWriterFake) ApplyCompleteSnapshot(_ context.Context, environment, appID string, ids []string, at time.Time) (bool, error) {
	f.calls++
	f.environment = environment
	f.appID = appID
	f.ids = append([]string(nil), ids...)
	f.at = at
	return true, nil
}

func TestRefreshAbeeGroupMembershipUsesCompleteAppScopedList(t *testing.T) {
	writer := &abeeGroupMembershipWriterFake{}
	now := time.Date(2026, 10, 19, 22, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	count, err := RefreshAbeeGroupMembership(context.Background(), abeeGroupListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_one"}, {ChatID: "oc_two"}}}, writer, "test", "abee-dev-app", now)
	if err != nil || count != 2 || writer.calls != 1 || writer.environment != "test" || writer.appID != "abee-dev-app" || len(writer.ids) != 2 || writer.ids[0] != "oc_one" || writer.ids[1] != "oc_two" || !writer.at.Equal(now) {
		t.Fatalf("count=%d writer=%+v err=%v", count, writer, err)
	}
}

func TestRefreshAbeeGroupMembershipCannotTreatPartialPageAsExit(t *testing.T) {
	writer := &abeeGroupMembershipWriterFake{}
	_, err := RefreshAbeeGroupMembership(context.Background(), abeeGroupListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_partial"}}, err: errors.New("next page failed")}, writer, "test", "abee-dev-app", time.Now())
	if err == nil || writer.calls != 0 {
		t.Fatalf("partial membership changed store: writer=%+v err=%v", writer, err)
	}
	_, err = RefreshAbeeGroupMembership(context.Background(), abeeGroupListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_one"}, {ChatID: "oc_one"}}}, writer, "test", "abee-dev-app", time.Now())
	if err == nil || writer.calls != 0 {
		t.Fatalf("duplicate membership changed store: writer=%+v err=%v", writer, err)
	}
}
