package larkabee

import (
	"context"
	"errors"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"testing"
)

func TestWorkerRestrictedTodoOnlyForConfirmedUnmappedIdentity(t *testing.T) {
	for _, scenario := range []string{"unmapped", "outage", "mapped", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			resolver := &fakeUserIdentityResolver{err: ErrLarkUserNotMapped}
			if scenario == "outage" {
				resolver.err = errors.New("transport")
			}
			if scenario == "mapped" {
				resolver.err = nil
				resolver.identity = UserIdentity{UserID: "real-platform-user"}
			}
			w := NewWorker(newFakeChannel(), NewService(&stubAsker{reply: "normal"}, ServiceConfig{}), resolver)
			calls := 0
			if scenario != "disabled" {
				w.WithRestrictedTodoReply(func(_ context.Context, id, chat, actor string) (string, error) {
					calls++
					if id != "om_one" || chat != "oc_here" || actor != "ou_me" {
						t.Fatal("trusted transport identity lost")
					}
					return "restricted TODO", nil
				})
			}
			got, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_one", ChatID: "oc_here", UserID: "ou_me", ChatType: "group", Content: "查待办"}, "k", nil)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "unmapped" {
				if calls != 1 || got != "restricted TODO" {
					t.Fatalf("restricted route absent: calls=%d reply=%s", calls, got)
				}
			} else if calls != 0 {
				t.Fatal("outage or mapped user took restricted fallback")
			}
		})
	}
}
