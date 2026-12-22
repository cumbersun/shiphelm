package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"os"
	"testing"
)

var _ larkabee.VersionedConversationRepository = larkAbeeConversationRepo{}
var _ larkabee.TopicConversationRepository = larkAbeeConversationRepo{}

func TestLarkTopicConversationPostgresIsolationAndRestart(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, name := range []string{"add_lark_abee_conversations.sql", "20261117_lark_abee_topic_conversations.sql"} {
		b, e := os.ReadFile("../../sql/migrations/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
		// Additive migration remains idempotent and leaves ordinary mappings intact.
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	base := larkAbeeConversationRepo{db: db}
	if e := base.Save(ctx, "chat", "lark-user", "platform-user", "ordinary-thread", nil); e != nil {
		t.Fatal(e)
	}
	a := base.ForTopic("omt_a").(larkabee.VersionedConversationRepository)
	b := base.ForTopic("omt_b").(larkabee.VersionedConversationRepository)
	pending := &larkabee.PendingInterrupt{Kind: larkabee.PendingConfirmation, Confirmations: []larkabee.ConfirmationTicket{{Tool: "fixture", ConfirmToken: "topic-a-only"}}}
	v, e := a.SaveVersion(ctx, "chat", "lark-user", "platform-user", "a-thread", pending)
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Save(ctx, "chat", "lark-user", "platform-user", "b-thread", nil); e != nil {
		t.Fatal(e)
	}
	for _, other := range []struct {
		repo                     larkabee.ConversationRepository
		chat, author, user, want string
	}{
		{base, "chat", "lark-user", "platform-user", "ordinary-thread"},
		{b, "chat", "lark-user", "platform-user", "b-thread"},
		{a, "other-chat", "lark-user", "platform-user", ""},
		{a, "chat", "other-author", "platform-user", ""},
		{a, "chat", "lark-user", "other-platform", ""},
	} {
		thread, p, e := other.repo.Load(ctx, other.chat, other.author, other.user)
		if e != nil || thread != other.want || p != nil {
			t.Fatal("cross-scope state", thread, e)
		}
	}
	// A fresh repository/Pod resumes only the exact topic and actor's ticket.
	fresh := larkAbeeConversationRepo{db: db}.ForTopic("omt_a").(larkabee.VersionedConversationRepository)
	thread, p, v2, e := fresh.LoadVersion(ctx, "chat", "lark-user", "platform-user")
	if e != nil || thread != "a-thread" || p == nil || p.Confirmations[0].ConfirmToken != "topic-a-only" || v2 != v {
		t.Fatal("topic restart lost state", e)
	}
	if ok, e := b.ClearInterruptedThread(ctx, "chat", "lark-user", "platform-user", "a-thread", v); e != nil || ok {
		t.Fatal("topic b cleared a", e)
	}
	if ok, e := fresh.ClearInterruptedThread(ctx, "chat", "lark-user", "platform-user", "a-thread", v); e != nil || !ok {
		t.Fatal("exact cleanup failed", e)
	}
}

func TestLarkConversationPostgresInterruptedCleanupPreservesSuccessor(t *testing.T) {
	db := tasklistPipelineDB(t)
	schema, e := os.ReadFile("../../sql/migrations/add_lark_abee_conversations.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(string(schema)).Error; e != nil {
		t.Fatal(e)
	}
	repository := larkAbeeConversationRepo{db: db}
	ctx := context.Background()
	thread, pending, version, e := repository.LoadVersion(ctx, "chat", "lark-user", "platform-user")
	if e != nil || thread != "" || pending != nil || version != "" {
		t.Fatal("absent conversation not empty", e)
	}
	old := &larkabee.PendingInterrupt{Kind: larkabee.PendingConfirmation, Confirmations: []larkabee.ConfirmationTicket{{Tool: "read-test", ConfirmToken: "fixture-old"}}}
	v1, e := repository.SaveVersion(ctx, "chat", "lark-user", "platform-user", "same-thread", old)
	if e != nil || v1 == "" {
		t.Fatal(e)
	}
	next := &larkabee.PendingInterrupt{Kind: larkabee.PendingConfirmation, Confirmations: []larkabee.ConfirmationTicket{{Tool: "read-test", ConfirmToken: "fixture-new"}}}
	v2, e := repository.SaveVersion(ctx, "chat", "lark-user", "platform-user", "same-thread", next)
	if e != nil || v1 == v2 {
		t.Fatal("no fresh database version", e)
	}
	if _, e = repository.SaveVersion(ctx, "chat", "other-user", "platform-user", "same-thread", next); e != nil {
		t.Fatal(e)
	}
	if ok, e := repository.ClearInterruptedThread(ctx, "chat", "lark-user", "platform-user", "same-thread", v1); e != nil || ok {
		t.Fatal("old turn cleared newer ticket on same thread", e)
	}
	if ok, e := repository.ClearInterruptedThread(ctx, "chat", "lark-user", "other-platform", "same-thread", v2); e != nil || ok {
		t.Fatal("cross-user cleanup", e)
	}
	if ok, e := repository.ClearInterruptedThread(ctx, "chat", "lark-user", "platform-user", "wrong-thread", v2); e != nil || ok {
		t.Fatal("wrong thread cleanup", e)
	}
	thread, pending, version, e = repository.LoadVersion(ctx, "chat", "lark-user", "platform-user")
	if e != nil || thread != "same-thread" || version != v2 || pending == nil || pending.Confirmations[0].ConfirmToken != "fixture-new" {
		t.Fatal("successor changed", e)
	}
	if ok, e := repository.ClearInterruptedThread(ctx, "chat", "lark-user", "platform-user", "same-thread", v2); e != nil || !ok {
		t.Fatal("exact interrupted mapping not cleared", e)
	}
	thread, pending, version, e = repository.LoadVersion(ctx, "chat", "lark-user", "platform-user")
	if e != nil || thread != "" || pending != nil || version == v2 {
		t.Fatal("clear did not persist", e)
	}
	thread, _, _, e = repository.LoadVersion(ctx, "chat", "other-user", "platform-user")
	if e != nil || thread != "same-thread" {
		t.Fatal("other author mapping lost", e)
	}
	// Original methods remain compatible for callers without the optional protocol.
	if e = repository.Save(ctx, "chat", "legacy", "platform-user", "legacy-thread", nil); e != nil {
		t.Fatal(e)
	}
	thread, _, e = repository.Load(ctx, "chat", "legacy", "platform-user")
	if e != nil || thread != "legacy-thread" {
		t.Fatal(e)
	}
}
