package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/google/uuid"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestJointConcurrentGroupsMessagesRunsAndIntents(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"add_lark_abee_group_todos.sql", "add_lark_abee_group_todo_owners.sql", "add_lark_abee_group_todo_runs.sql", "add_lark_abee_group_todo_run_links.sql", "add_lark_abee_group_todo_precheck_block.sql", "add_lark_abee_group_todo_prechecking.sql", "add_lark_abee_group_todo_deleting.sql", "add_lark_abee_group_todo_source_url.sql", "add_lark_abee_group_todo_recovery_tasklist.sql", "add_lark_abee_group_todo_due_at.sql", "add_lark_abee_group_todo_edits.sql", "add_lark_abee_group_todo_object_reference.sql", "add_lark_abee_message_reactions.sql", "add_lark_abee_group_todo_fulfilled.sql", "add_lark_abee_group_todo_completion_intents.sql"} {
		raw, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(raw)).Error; err != nil {
			t.Fatalf("migration %s: %v", name, err)
		}
	}
	ctx := context.Background()
	app := "isolation-app"
	now := time.Now().UTC().Truncate(time.Millisecond)
	chats := []string{"oc_matrix_a", "oc_matrix_b"}
	todo := NewAbeeTodoRepository(db)
	runs := NewAbeeTodoRunRepository(db)
	reactions := NewAbeeReactionRepository(db, "test", app, chats)
	errs := make(chan error, 32)
	var wg sync.WaitGroup
	for _, chat := range chats {
		chat := chat
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id) VALUES(?)`, chat).Error; err != nil {
				errs <- err
				return
			}
			for turn := 0; turn < 2; turn++ {
				run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "matrix", WindowStart: now.Add(-time.Hour), WindowEnd: now.Add(-time.Minute).Add(time.Duration(turn) * time.Second), EvidenceDigest: strings.Repeat(fmt.Sprint(turn+1), 64), ContractDigest: strings.Repeat("a", 64)}
				id, err := runs.Freeze(ctx, run)
				if err != nil {
					errs <- err
					return
				}
				submissions := []AbeeTodoSubmission{}
				for msg := 0; msg < 2; msg++ {
					item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, SourceMessageID: fmt.Sprintf("om_%s_%d", chat, msg), SourceVersion: "v1", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "matrix", Summary: "fixture", AssigneeOpenID: "ou_" + chat, DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
					submissions = append(submissions, AbeeTodoSubmission{CandidateHandle: fmt.Sprintf("handle-%d", msg), Item: item})
				}
				added, err := todo.SubmitReviewedRun(ctx, id, "test", app, run.EvidenceDigest, strings.Repeat("b", 64), submissions)
				if err != nil {
					errs <- err
					return
				}
				if turn == 0 {
					if len(added) != 2 {
						errs <- fmt.Errorf("initial items=%d", len(added))
						return
					}
					for _, item := range added {
						guid := uuid.NewString()
						if ok, err := todo.UpdateLifecycle(ctx, item.ID, "test", app, item.Revision, AbeeTodoLifecycleUpdate{Status: "CREATED", TaskGUID: guid}); err != nil || !ok {
							errs <- fmt.Errorf("GUID association: %v", err)
							return
						}
					}
				} else if len(added) != 0 {
					errs <- fmt.Errorf("cross-run duplicate tasks=%d", len(added))
					return
				}
			}
		}()
	}
	for _, chat := range chats {
		for msg := 0; msg < 2; msg++ {
			chat, msg := chat, msg
			wg.Add(1)
			go func() {
				defer wg.Done()
				message := fmt.Sprintf("om_%s_%d", chat, msg)
				for _, emoji := range []string{"DONE", "GET"} {
					e := AbeeReactionReceipt{EventID: message + emoji, ChatID: chat, MessageID: message, OperatorID: "ou_" + chat, OperatorType: "user", EmojiType: emoji, ActionTime: now}
					if ok, err := reactions.Observe(ctx, e); err != nil || !ok {
						errs <- fmt.Errorf("reaction observe: %v", err)
						return
					}
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		return
	}
	var items []AbeeTodoItem
	if err := db.Table("lark_abee_group_todos").Find(&items).Error; err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("expected four source items, got %d", len(items))
	}
	guids := map[string]bool{}
	tokens := map[string]bool{}
	for _, item := range items {
		if !strings.HasPrefix(item.SourceMessageID, "om_"+item.ChatID+"_") || item.AssigneeOpenID != "ou_"+item.ChatID || item.TaskGUID == "" || guids[item.TaskGUID] || tokens[item.CreateToken] {
			t.Fatal("todo scope/GUID/token mixed")
		}
		guids[item.TaskGUID] = true
		tokens[item.CreateToken] = true
	}
	claimed, err := reactions.Claim(ctx, 16, 60)
	if err != nil || len(claimed) != 4 {
		t.Fatalf("reaction claims=%d err=%v", len(claimed), err)
	}
	for _, claim := range claimed {
		snapshot := []larkopenapi.MessageReaction{}
		for _, emoji := range []string{"DONE", "GET"} {
			r := larkopenapi.MessageReaction{ReactionID: claim.MessageID + emoji, ActionTime: fmt.Sprint(now.UnixMilli())}
			r.Operator.OperatorID = "ou_" + claim.ChatID
			r.Operator.OperatorType = "user"
			r.ReactionType.EmojiType = emoji
			snapshot = append(snapshot, r)
		}
		raw, _ := json.Marshal(snapshot)
		if ok, err := reactions.Complete(ctx, claim, raw); err != nil || !ok {
			t.Fatal("complete reaction snapshot", err)
		}
	}
	type snapshotRow struct {
		ChatID, MessageID string
		Snapshot          json.RawMessage
	}
	var snapshots []snapshotRow
	if err := db.Table("lark_abee_message_reaction_sources").Find(&snapshots).Error; err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 4 {
		t.Fatal("missing reaction snapshots")
	}
	for _, row := range snapshots {
		var rs []larkopenapi.MessageReaction
		if json.Unmarshal(row.Snapshot, &rs) != nil || len(rs) != 2 {
			t.Fatal("incomplete reaction set")
		}
		for _, r := range rs {
			if r.Operator.OperatorID != "ou_"+row.ChatID || !strings.HasPrefix(r.ReactionID, row.MessageID) {
				t.Fatal("cross-source reaction set")
			}
		}
	}
	errs = make(chan error, 8)
	for _, chat := range chats {
		for turn := 0; turn < 2; turn++ {
			chat, turn := chat, turn
			wg.Add(1)
			go func() {
				defer wg.Done()
				runID := fmt.Sprintf("matrix-%d", turn)
				day := time.Date(2026, 10, 20+turn, 0, 0, 0, 0, time.UTC)
				j := AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: app, ChatID: chat, RunKind: "debug", DebugRunID: runID, LocalDate: day, WindowStart: day, WindowEnd: day.AddDate(0, 0, 1), AttemptCount: 1}
				if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status,attempt_count,locked_until)VALUES(?::uuid,?,?,?,?,?,?,?,?, 'CLAIMED',1,now()+interval '1 hour')`, j.ID, j.Environment, j.AppID, j.ChatID, day.Format(time.DateOnly), j.RunKind, j.DebugRunID, j.WindowStart, j.WindowEnd).Error; err != nil {
					errs <- err
					return
				}
				delivery := &abeeDailyQueuedDeliveryRepository{db: db, environment: "test", appID: app, chatID: chat, debugMode: true, debugRunID: runID}
				draft := AbeeDailyDeliveryDraft{Version: 1, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`)}
				if err := delivery.StageDraft(ctx, j, draft, time.Now().Add(-time.Minute)); err != nil {
					errs <- err
					return
				}
				claim, err := delivery.ClaimDraft(ctx)
				if err != nil || claim == nil || claim.Job.ID != j.ID {
					errs <- fmt.Errorf("draft scope claim: %v", err)
					return
				}
				content := fmt.Sprintf(`{"chat":%q,"run":%q}`, chat, runID)
				intent, err := delivery.FreezeDraft(ctx, *claim, content, []byte(`[]`), time.Now(), "")
				if err != nil || intent == nil || intent.JobID != j.ID || intent.ChatID != chat || intent.Content != content {
					errs <- fmt.Errorf("send intent scope: %v", err)
					return
				}
				if err := delivery.MarkSent(ctx, j.ID, "om_card_"+chat+runID); err != nil {
					errs <- err
					return
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var mixedTodos int64
	if err := db.Raw(`SELECT count(*) FROM lark_abee_group_todos t JOIN lark_abee_group_todo_runs r ON t.run_id=r.id WHERE t.chat_id<>r.chat_id OR t.app_id<>r.app_id OR t.environment<>r.environment OR t.debug_run_id<>r.debug_run_id`).Scan(&mixedTodos).Error; err != nil {
		t.Fatal(err)
	}
	if mixedTodos != 0 {
		t.Fatal("todo attached to another run scope")
	}
	var mixed int64
	db.Raw(`SELECT count(*) FROM lark_abee_daily_summary_send_intents i JOIN lark_abee_daily_summary_jobs j ON i.job_id=j.id WHERE i.chat_id<>j.chat_id OR i.intent_id<>j.id::text OR i.content::jsonb->>'chat'<>j.chat_id OR i.content::jsonb->>'run'<>j.debug_run_id OR i.status<>'SENT'`).Scan(&mixed)
	var count int64
	db.Table("lark_abee_daily_summary_send_intents").Count(&count)
	if mixed != 0 || count != 4 {
		t.Fatalf("intents count=%d mixed=%d", count, mixed)
	}
	t.Log("2 groups x 2 sources x 2 reviewed runs: 4 unique todos/GUIDs/tokens; 4 distinct DONE+GET sets; 2 groups x 2 daily runs: 4 isolated SENT intents")
}
