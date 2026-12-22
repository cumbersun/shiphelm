package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"testing"
	"time"
)

type todoRetryHandoffStore struct {
	items  []repo.AbeeTodoItem
	intent *repo.AbeeTodoEditIntent
	err    error
}

func (f todoRetryHandoffStore) SourceEditItems(_ context.Context, s repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error) {
	return f.items, f.err
}
func (f todoRetryHandoffStore) SourceEditForVersion(_ context.Context, _, _, _, _ string) (*repo.AbeeTodoEditIntent, error) {
	return f.intent, f.err
}

func TestTodoRetryStopsOnlyAfterVerifiedSameVersionEditHandoff(t *testing.T) {
	for _, mode := range []string{"applied", "pending", "unknown", "no_item", "ambiguous", "newer_remote", "wrong_scope", "wrong_campaign", "wrong_receipt", "wrong_after_scope", "recalled", "store_error", "ordinary_failure"} {
		t.Run(mode, func(t *testing.T) {
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_changed", "我负责明天18点提交记录")
			m.UpdateTime = timeStringMillis(end.Add(time.Minute))
			version, err := abeeTodoMessageVersion(m)
			if err != nil {
				t.Fatal(err)
			}
			item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", SourceMessageID: m.MessageID, SourceVersion: version, Status: "CREATED", TaskGUID: "task"}
			intent := repo.AbeeTodoEditIntent{ItemID: item.ID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, SourceMessageID: m.MessageID, SourceVersion: version, Status: "APPLIED", ReviewDigest: "review", EvidenceDigest: "evidence", After: item}
			store := todoRetryHandoffStore{items: []repo.AbeeTodoItem{item}, intent: &intent}
			failures := map[string]string{m.MessageID: "SOURCE_CHANGED_AFTER_WINDOW", "om_unknown": "AWAITING_CLARIFICATION", "om_network": "RESOURCE_UNAVAILABLE"}
			switch mode {
			case "pending":
				intent.Status = "PREPARED"
			case "unknown":
				intent.Status = "PATCH_UNKNOWN"
			case "no_item":
				store.items = nil
			case "ambiguous":
				store.items = append(store.items, item)
			case "newer_remote":
				m.Body.Content = `{"text":"这项取消"}`
			case "wrong_scope":
				store.items[0].ChatID = "oc_other"
			case "wrong_campaign":
				store.items[0].DebugRunID = "other"
			case "wrong_receipt":
				intent.SourceMessageID = "om_other"
			case "wrong_after_scope":
				intent.After.ChatID = "oc_other"
			case "recalled":
				m.Deleted = true
			case "store_error":
				store.err = errors.New("unavailable")
			case "ordinary_failure":
				failures[m.MessageID] = "RESOURCE_UNAVAILABLE"
			}
			raw, _ := json.Marshal(failures)
			claim := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: start, WindowEnd: end, FailedSources: raw}
			reader := &abeeTodoForwardReader{contents: []larkopenapi.ChatMessage{m}}
			got := abeeTodoSupersededRetrySources(context.Background(), claim, reader, store)
			if mode == "applied" {
				if len(got) != 1 || got[m.MessageID] != "SOURCE_VERSION_SUPERSEDED" {
					t.Fatalf("completed same-version handoff still retries: %v", got)
				}
			} else if len(got) != 0 {
				t.Fatalf("unproved handoff discarded work: %v", got)
			}
		})
	}
}

func TestTodoSupersededRetryPersistsHandoffWithoutLosingOtherFailures(t *testing.T) {
	for _, mode := range []string{"handoff", "mixed", "concurrent_failure", "lost_processing"} {
		t.Run(mode, func(t *testing.T) {
			db := tasklistPipelineDB(t)
			raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
			if err != nil {
				t.Fatal(err)
			}
			if err = db.Exec(string(raw)).Error; err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			store := repo.NewAbeeTodoThreadRepository(db)
			start, end := todoEvidenceWindow()
			scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: start, WindowEnd: end}
			failures := map[string]string{"om_changed": "SOURCE_CHANGED_AFTER_WINDOW", "om_unknown": repo.AbeeTodoAwaitingClarification}
			if mode == "mixed" {
				failures["om_network"] = "RESOURCE_UNAVAILABLE"
			}
			if err = store.RecordResourceFailures(ctx, scope, failures); err != nil {
				t.Fatal(err)
			}
			claim, err := store.ClaimResourceRetry(ctx, "test", "app", "debug", "campaign", []string{"oc_group"})
			if err != nil || claim == nil {
				t.Fatal("no first claim", err)
			}
			if mode == "concurrent_failure" {
				if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_changed": "NEW_VERSION_UNREAD"}); err != nil {
					t.Fatal(err)
				}
			}
			remaining := map[string]string{"om_changed": repo.AbeeTodoSourceVersionSuperseded}
			if mode == "mixed" {
				remaining["om_network"] = "RESOURCE_UNAVAILABLE"
			}
			if err = store.FinishResourceRetry(ctx, *claim, remaining, mode != "lost_processing"); err != nil {
				t.Fatal(err)
			}
			var row struct {
				FailedSources, FailureHistory json.RawMessage
				AttemptCount                  int
			}
			if err = db.Raw("SELECT failed_sources,failure_history,attempt_count FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", claim.ID).Scan(&row).Error; err != nil {
				t.Fatal(err)
			}
			var gaps, history map[string]string
			if json.Unmarshal(row.FailedSources, &gaps) != nil || json.Unmarshal(row.FailureHistory, &history) != nil {
				t.Fatal("bad persisted receipt")
			}
			if gaps["om_unknown"] != repo.AbeeTodoAwaitingClarification || history["om_changed"] == "" {
				t.Fatal("lost hold or history", gaps, history)
			}
			expected := repo.AbeeTodoSourceVersionSuperseded
			if mode == "concurrent_failure" {
				expected = "NEW_VERSION_UNREAD"
			}
			if mode == "lost_processing" {
				expected = "SOURCE_CHANGED_AFTER_WINDOW"
			}
			if gaps["om_changed"] != expected {
				t.Fatalf("handoff overwritten or discarded: %v", gaps)
			}
			if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET next_retry_at=now()-interval '1 minute' WHERE id=?::uuid", claim.ID).Error; err != nil {
				t.Fatal(err)
			}
			// Recreate the repository to verify the persisted decision, not a local cache.
			next, err := repo.NewAbeeTodoThreadRepository(db).ClaimResourceRetry(ctx, "test", "app", "debug", "campaign", []string{"oc_group"})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "handoff" {
				if next != nil {
					t.Fatal("completed old version reclaimed", next)
				}
			} else {
				if next == nil {
					t.Fatal("independent/unresolved technical failure lost")
				}
				var pending map[string]string
				json.Unmarshal(next.FailedSources, &pending)
				if pending["om_unknown"] != "" || (mode == "mixed" && (len(pending) != 1 || pending["om_network"] != "RESOURCE_UNAVAILABLE")) {
					t.Fatal("business hold occupied technical claim", pending)
				}
			}
		})
	}
}
