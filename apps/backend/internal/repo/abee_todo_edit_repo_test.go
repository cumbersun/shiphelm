package repo

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoSourceEditPostgresSameTaskAndAudit(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"group_todo_runs", "group_todos", "group_todo_owners", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_recovery_tasklist", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatalf("migration %s: %v", name, e)
		}
	}
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	app := "edit-test"
	chat := "oc_edit"
	members := NewAbeeGroupMembershipRepository(db)
	if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now.Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now); e != nil {
		t.Fatal(e)
	}
	runs := NewAbeeTodoRunRepository(db)
	store := NewAbeeTodoRepository(db)
	frozen := AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "daily", WindowStart: now.Add(-10 * time.Minute), WindowEnd: now.Add(-9 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	oldRun, e := runs.Freeze(ctx, frozen)
	if e != nil {
		t.Fatal(e)
	}
	item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, SourceMessageID: "om_edit", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "整理回归记录", Description: "原范围", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-8 * time.Minute), CreateAfter: now.Add(-7 * time.Minute)}
	submitted, e := store.SubmitReviewedRun(ctx, oldRun, "test", app, frozen.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "old", Item: item}})
	if e != nil || len(submitted) != 1 {
		t.Fatalf("original submit %v", e)
	}
	id := submitted[0].ID
	if e = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid='guid-original',source_url=? WHERE id=?::uuid`, "https://applink.larksuite.com/client/chat/open?openChatId=oc_edit&message_position=1", id).Error; e != nil {
		t.Fatal(e)
	}
	before, found, e := store.Load(ctx, id, "test", app)
	if e != nil || !found {
		t.Fatal(e)
	}
	checks, e := store.ClaimSourceRechecks(ctx, AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 5 * time.Minute, Limit: 1})
	if e != nil || len(checks) != 1 {
		t.Fatalf("source claim %v", e)
	}
	frozen.WindowStart = now.Add(-time.Minute)
	frozen.WindowEnd = now.Add(-time.Second)
	frozen.EvidenceDigest = strings.Repeat("d", 64)
	frozen.SourceEditMessageID = item.SourceMessageID
	runID, e := runs.Freeze(ctx, frozen)
	if e != nil {
		t.Fatal(e)
	}
	after := before
	after.SourceVersion = "v2"
	after.Summary = "整理移动端回归记录"
	after.Description = "仅覆盖移动端，Web不纳入"
	after.DueDate = now.AddDate(0, 0, 2).Format(time.DateOnly)
	at := time.Date(now.Year(), now.Month(), now.Day()+2, 4, 30, 0, 0, time.UTC)
	after.DueAt = &at
	after.RecognizedAt = now
	foreign := after
	foreign.SourceMessageID = "om_other"
	if _, e := store.SubmitReviewedRun(ctx, runID, "test", app, frozen.EvidenceDigest, strings.Repeat("e", 64), []AbeeTodoSubmission{{CandidateHandle: "forged-new", Item: foreign}}); e == nil {
		t.Fatal("source-edit review could create a new local Task")
	}
	edit, e := store.StageSourceEdit(ctx, checks[0], runID, frozen.EvidenceDigest, strings.Repeat("e", 64), AbeeTodoSubmission{CandidateHandle: "edited", Item: after}, 5*time.Minute)
	if e != nil || edit.Status != "PREPARED" || edit.Before.ID != id || edit.After.ID != id || edit.After.TaskGUID != before.TaskGUID || edit.After.CreateToken != before.CreateToken {
		t.Fatalf("edit stage=%+v %v", edit, e)
	}
	replay, e := store.StageSourceEdit(ctx, checks[0], runID, frozen.EvidenceDigest, strings.Repeat("e", 64), AbeeTodoSubmission{CandidateHandle: "edited", Item: after}, 5*time.Minute)
	if e != nil || replay.ID != edit.ID {
		t.Fatalf("edit replay %v", e)
	}
	for _, field := range []string{"owner", "object", "candidate"} {
		altered := after
		candidate := "edited"
		switch field {
		case "owner":
			altered.AssigneeOpenID = "ou_other"
		case "object":
			altered.ObjectID = "different"
		case "candidate":
			candidate = "different"
		}
		if _, err := store.StageSourceEdit(ctx, checks[0], runID, frozen.EvidenceDigest, strings.Repeat("e", 64), AbeeTodoSubmission{CandidateHandle: candidate, Item: altered}, 5*time.Minute); err == nil {
			t.Fatalf("replay accepted changed %s", field)
		}
	}
	unchanged, _, _ := store.Load(ctx, id, "test", app)
	if unchanged.SourceVersion != "v1" || unchanged.Summary != before.Summary {
		t.Fatal("proposal changed task before remote receipt")
	}
	claimed, ok, e := store.ClaimSourceEdit(ctx, edit.ID, checks[0], 5*time.Minute)
	if e != nil || !ok {
		t.Fatalf("claim edit %v", e)
	}
	if _, again, e := store.ClaimSourceEdit(ctx, edit.ID, checks[0], 5*time.Minute); e != nil || again {
		t.Fatal("two workers claimed edit")
	}
	for _, kind := range []string{"lease_expired", "source_attempt_changed", "item_revision_changed", "source_recalled", "membership_left"} {
		t.Run(kind, func(t *testing.T) {
			rollback := errors.New("test rollback")
			err := db.Transaction(func(tx *gorm.DB) error {
				var mutation *gorm.DB
				switch kind {
				case "lease_expired":
					mutation = tx.Exec(`UPDATE lark_abee_group_todo_edits SET locked_until=now()-interval '1 second' WHERE id=?::uuid`, edit.ID)
				case "source_attempt_changed":
					mutation = tx.Exec(`UPDATE lark_abee_group_todo_sources SET source_check_revision=source_check_revision+1`)
				case "item_revision_changed":
					mutation = tx.Exec(`UPDATE lark_abee_group_todos SET revision=revision+1 WHERE id=?::uuid`, id)
				case "source_recalled":
					mutation = tx.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=now()`)
				case "membership_left":
					mutation = tx.Exec(`UPDATE lark_abee_group_memberships SET state='left'`)
				}
				if mutation.Error != nil {
					t.Fatal(mutation.Error)
				}
				if ok, err := NewAbeeTodoRepository(tx).MarkSourceEditDispatch(ctx, claimed, 5*time.Minute); err != nil || ok {
					t.Fatalf("unsafe dispatch %s ok=%v err=%v", kind, ok, err)
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
	if ok, e := store.MarkSourceEditDispatch(ctx, claimed, 5*time.Minute); e != nil || !ok {
		t.Fatalf("dispatch %v", e)
	}
	if _, again, e := store.ClaimSourceEdit(ctx, edit.ID, checks[0], 5*time.Minute); e != nil || again {
		t.Fatal("uncertain PATCH became retryable")
	}
	for _, kind := range []string{"cancelled", "source_recalled", "audit_write_failed"} {
		t.Run(kind, func(t *testing.T) {
			rollback := errors.New("test rollback")
			err := db.Transaction(func(tx *gorm.DB) error {
				var mutation *gorm.DB
				switch kind {
				case "cancelled":
					mutation = tx.Exec(`UPDATE lark_abee_group_todos SET status='CANCELLED',cancelled_at=now() WHERE id=?::uuid`, id)
				case "source_recalled":
					mutation = tx.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=now()`)
				case "audit_write_failed":
					mutation = tx.Exec(`ALTER TABLE lark_abee_group_todo_edits ADD CONSTRAINT test_reject_applied CHECK(status<>'APPLIED')`)
				}
				if mutation.Error != nil {
					t.Fatal(mutation.Error)
				}
				scoped := NewAbeeTodoRepository(tx)
				ok, finishErr := scoped.FinishSourceEdit(ctx, claimed, 5*time.Minute)
				if kind == "audit_write_failed" {
					if finishErr == nil {
						t.Fatal("audit failure accepted")
					}
				} else if finishErr != nil || ok {
					t.Fatalf("invalid scope finalized: %v %v", ok, finishErr)
				}
				got, found, loadErr := scoped.Load(ctx, id, "test", app)
				if loadErr != nil || !found || got.SourceVersion != "v1" || got.Summary != before.Summary {
					t.Fatalf("failed audit or recall changed local fields: %+v %v", got, loadErr)
				}
				if kind == "cancelled" && got.Status != "CANCELLED" {
					t.Fatal("cancelled task revived")
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
	if ok, e := store.FinishSourceEdit(ctx, claimed, 5*time.Minute); e != nil || !ok {
		t.Fatalf("verified remote commit %v", e)
	}
	saved, _, e := store.Load(ctx, id, "test", app)
	if e != nil || saved.SourceVersion != "v2" || saved.TaskGUID != before.TaskGUID || saved.CreateToken != before.CreateToken || saved.Summary != after.Summary || saved.DueAt == nil || !saved.DueAt.Equal(at) || saved.RunID != runID {
		t.Fatalf("saved=%+v %v", saved, e)
	}
	var count int64
	db.Table("lark_abee_group_todos").Count(&count)
	if count != 1 {
		t.Fatalf("task cloned count=%d", count)
	}
	var audit struct {
		Status                  string
		BeforeValue, AfterValue []byte
	}
	if e = db.Raw(`SELECT status,before_value,after_value FROM lark_abee_group_todo_edits WHERE id=?::uuid`, edit.ID).Scan(&audit).Error; e != nil || audit.Status != "APPLIED" || !strings.Contains(string(audit.BeforeValue), "原范围") || !strings.Contains(string(audit.AfterValue), "Web不纳入") {
		t.Fatalf("audit %v", e)
	}
	loaded, e := runs.Load(ctx, runID, "test", app)
	if e != nil || loaded.SourceEditMessageID != item.SourceMessageID || loaded.ReviewDisposition != "ready" || loaded.SubmittedAt == nil {
		t.Fatalf("edit review not atomically submitted %v", e)
	}
}
