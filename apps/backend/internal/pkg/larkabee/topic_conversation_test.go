package larkabee

import (
	"context"
	"testing"
)

type topicConversationFake struct {
	fakeConversationRepo
	topics map[string]*fakeConversationRepo
}

func (f *topicConversationFake) ForTopic(id string) ConversationRepository { return f.topics[id] }

func TestTopicConversationHydratePersistAndPendingStayScoped(t *testing.T) {
	ctx := context.Background()
	repo := &topicConversationFake{topics: map[string]*fakeConversationRepo{"omt_a": {thread: "a-thread", pending: &PendingInterrupt{Kind: PendingConfirmation}}, "omt_b": {thread: "b-thread"}}}
	repo.thread = "ordinary-thread"
	store := newConversationStore()
	store.repo = repo
	a := conversationKey{"oc_group\x00ou_user\x00omt_a", "platform-user"}
	b := conversationKey{"oc_group\x00ou_user\x00omt_b", "platform-user"}
	for key, want := range map[conversationKey]string{a: "a-thread", b: "b-thread", {"oc_group\x00ou_user", "platform-user"}: "ordinary-thread"} {
		entry, release, e := store.acquire(ctx, key)
		if e != nil {
			t.Fatal(e)
		}
		store.hydrate(ctx, key, entry)
		if entry.threadID != want {
			t.Fatal("loaded wrong topic", entry.threadID)
		}
		store.persist(ctx, key, entry)
		release()
	}
	if store.pendingFor(a) == nil || store.pendingFor(b) != nil {
		t.Fatal("confirmation leaked across topics")
	}
	for _, f := range repo.topics {
		if f.lastKey != [3]string{"oc_group", "ou_user", "platform-user"} {
			t.Fatal("real scope changed", f.lastKey)
		}
	}
}
