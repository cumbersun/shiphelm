package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeDoneAllChatsScopeValidation(t *testing.T) {
	for _, env := range []string{"prod", "test"} {
		s := AbeeTodoDoneScope{Environment: env, AppID: "app", AllChats: true}
		if env == "test" {
			s.DebugRunID = "one"
		}
		if !s.valid() {
			t.Fatal("global rejected", env)
		}
		s.ChatIDs = []string{"oc_one"}
		if s.valid() {
			t.Fatal("ambiguous global+list accepted")
		}
	}
	if (AbeeTodoDoneScope{Environment: "pre", AppID: "app", AllChats: true}).valid() {
		t.Fatal("pre silently enabled")
	}
	if (AbeeTodoDoneScope{Environment: "test", AppID: "app", AllChats: true}).valid() {
		t.Fatal("test without campaign accepted")
	}
}

func TestAbeeTodoFormalTestDoneScopeRejectsUnboundedAndMixedModes(t *testing.T) {
	now := time.Now()
	good := AbeeTodoDoneScope{Environment: "test", AppID: "app", AllChats: true, FormalTestStart: now, FormalTestEnd: now.Add(time.Hour)}
	if !good.valid() || good.runKind() != "daily" {
		t.Fatal("bounded formal test rejected")
	}
	for _, change := range []func(*AbeeTodoDoneScope){
		func(s *AbeeTodoDoneScope) { s.Environment = "prod" },
		func(s *AbeeTodoDoneScope) { s.DebugRunID = "old" },
		func(s *AbeeTodoDoneScope) { s.FormalTestEnd = time.Time{} },
		func(s *AbeeTodoDoneScope) { s.FormalTestEnd = now.Add(145 * time.Hour) },
	} {
		bad := good
		change(&bad)
		if bad.valid() {
			t.Fatal("invalid scope accepted", bad)
		}
	}
}

func TestAbeeDoneAllChatsPostgresPaginationAndIsolation(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	if !strings.Contains(dsn, "127.0.0.1") && !strings.Contains(dsn, "localhost") {
		t.Fatal("localhost required")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	app := "done-global-" + uuid.NewString()
	ctx := context.Background()
	store := NewAbeeTodoRepository(db)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM lark_abee_group_todos WHERE app_id IN (?,?)`, app, app+"-other")
		db.Exec(`DELETE FROM lark_abee_group_todo_sources WHERE app_id IN (?,?)`, app, app+"-other")
		db.Exec(`DELETE FROM lark_abee_message_reaction_sources WHERE app_id IN (?,?)`, app, app+"-other")
	})
	for _, variant := range []string{"prod", "test", "formal-test"} {
		env := variant
		if variant == "formal-test" {
			env = "test"
		}
		scope := AbeeTodoDoneScope{Environment: env, AppID: app, AllChats: true}
		if variant == "test" {
			scope.DebugRunID = "campaign"
		}
		if variant == "formal-test" {
			scope.FormalTestStart = time.Now().Add(-time.Hour)
			scope.FormalTestEnd = time.Now().Add(time.Hour)
		}
		for i := 0; i < 22; i++ {
			target := app
			run := scope.DebugRunID
			if i == 20 {
				target += "-other"
			}
			if i == 21 {
				if env == "prod" {
					continue
				}
				run = "other-campaign"
			}
			chat := fmt.Sprintf("oc_global_%02d", i)
			msg := fmt.Sprintf("om_%s_%02d", variant, i)
			now := time.Now()
			kind := scope.runKind()
			if run != "" {
				kind = "debug"
			}
			item := AbeeTodoItem{Environment: env, AppID: target, ChatID: chat, SourceMessageID: msg, SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: kind, DebugRunID: run, Summary: "global Done fixture", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Hour)}
			if ok, e := store.Enqueue(ctx, item); e != nil || !ok {
				t.Fatal("enqueue", e)
			}
			reaction := larkopenapi.MessageReaction{ReactionID: "r", ActionTime: fmt.Sprint(now.UnixMilli())}
			reaction.Operator.OperatorID = "ou_owner"
			reaction.Operator.OperatorType = "user"
			reaction.ReactionType.EmojiType = "DONE"
			b, _ := json.Marshal([]larkopenapi.MessageReaction{reaction})
			if e := db.Exec(`INSERT INTO lark_abee_message_reaction_sources(environment,app_id,chat_id,message_id,generation,applied_generation,snapshot,snapshot_version,checked_at) VALUES (?,?,?,?,1,1,?::jsonb,?,now())`, env, target, chat, msg, string(b), strings.Repeat("a", 64)).Error; e != nil {
				t.Fatal(e)
			}
		}
		seen := map[string]bool{}
		chat, msg := "", ""
		for page := 0; page < 8; page++ {
			rows, e := store.ListDoneSources(ctx, scope, chat, msg, 4)
			if e != nil {
				t.Fatal(e)
			}
			if len(rows) == 0 {
				break
			}
			if len(rows) > 4 {
				t.Fatal("batch widened")
			}
			for _, r := range rows {
				if seen[r.MessageID] {
					t.Fatal("duplicate cursor")
				}
				seen[r.MessageID] = true
				items, e := store.ListDoneSourceItems(ctx, scope, r.ChatID, r.MessageID)
				if e != nil || len(items) != 1 || items[0].AppID != app || items[0].Environment != env || items[0].DebugRunID != scope.DebugRunID {
					t.Fatal("scope leak", e, items)
				}
				chat, msg = r.ChatID, r.MessageID
			}
		}
		if len(seen) != 20 {
			t.Fatalf("%s got %d groups, want 20", env, len(seen))
		}
		rows, e := store.ListDoneReconciliation(ctx, scope, "", 4)
		if e != nil || len(rows) != 0 {
			t.Fatal("reconciliation query", e)
		}
		pinned := scope
		pinned.AllChats = false
		pinned.ChatIDs = []string{"oc_global_00"}
		one, e := store.ListDoneSources(ctx, pinned, "", "", 4)
		if e != nil || len(one) != 1 {
			t.Fatal("pinned compatibility", e)
		}
	}
}

func TestAbeeReactionAllChatsRequiresExplicitOptIn(t *testing.T) {
	db := &gorm.DB{}
	if NewAbeeReactionRepository(db, "test", "app", nil).valid() {
		t.Fatal("implicit all-chat test accepted")
	}
	for _, env := range []string{"prod", "test"} {
		r := NewAbeeAllChatReactionRepository(db, env, "app")
		if !r.valid() || !r.allows("oc_new_group") {
			t.Fatal("explicit global scope rejected", env)
		}
		if r.allows("other") {
			t.Fatal("invalid chat accepted")
		}
	}
	if NewAbeeAllChatReactionRepository(db, "pre", "app").valid() {
		t.Fatal("pre enabled")
	}
}
