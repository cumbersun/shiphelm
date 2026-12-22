package repo

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoUnchangedSingleSourceAcrossRunsKeepsFirstIntent(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"unchanged", "source_edited", "owner_changed", "deadline_changed", "object_changed", "multiple_candidates", "recalled"} {
		t.Run(scenario, func(t *testing.T) {
			app := "cross-run-" + uuid.NewString()
			ctx := context.Background()
			store := NewAbeeTodoRepository(db)
			runs := NewAbeeTodoRunRepository(db)
			t.Cleanup(func() {
				for _, table := range []string{"lark_abee_group_todos", "lark_abee_group_todo_sources", "lark_abee_group_todo_runs"} {
					db.Exec("DELETE FROM "+table+" WHERE app_id=?", app)
				}
			})
			now := time.Now().UTC().Truncate(time.Second)
			due := now.Add(24 * time.Hour)
			run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 2, RunKind: "debug", DebugRunID: "same-campaign", WindowStart: now.Add(-time.Hour), WindowEnd: now.Add(-10 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			firstID, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			base := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_group", SourceMessageID: "om_one", SourceVersion: "v1", MembershipGeneration: 2, RunKind: "debug", DebugRunID: run.DebugRunID, Summary: "核对验收记录", Description: "原冻结范围", AssigneeOpenID: "ou_owner", DueDate: due.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly), DueAt: &due, RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
			first, err := store.SubmitReviewedRun(ctx, firstID, "test", app, run.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "first-handle", Item: base}})
			if err != nil || len(first) != 1 {
				t.Fatal("first", err)
			}
			guid := uuid.NewString()
			if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE id=?::uuid", guid, first[0].ID).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "recalled" {
				if _, err := store.CancelSource(ctx, "test", app, "oc_group", "om_one"); err != nil {
					t.Fatal(err)
				}
			}
			before, _, err := store.Load(ctx, first[0].ID, "test", app)
			if err != nil {
				t.Fatal(err)
			}
			next := run
			next.WindowEnd = run.WindowEnd.Add(time.Second)
			next.EvidenceDigest = strings.Repeat("d", 64)
			nextID, err := runs.Freeze(ctx, next)
			if err != nil || nextID == firstID {
				t.Fatal("new frozen run", err)
			}
			proposal := base
			proposal.RecognizedAt = now.Add(time.Minute)
			proposal.Summary = "验收记录核对"
			proposal.Description = "重述同一来源"
			switch scenario {
			case "source_edited":
				proposal.SourceVersion = "v2"
			case "owner_changed":
				proposal.AssigneeOpenID = "ou_other"
			case "deadline_changed":
				later := due.Add(time.Hour)
				proposal.DueAt = &later
				proposal.DueDate = later.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly)
			case "object_changed":
				proposal.ObjectType = "requirement"
				proposal.ObjectID = uuid.NewString()
				proposal.ObjectReference = "REQ-1"
				proposal.ObjectVerifiedAt = &now
			}
			submissions := []AbeeTodoSubmission{{CandidateHandle: "different-handle", Item: proposal}}
			if scenario == "multiple_candidates" {
				submissions = append(submissions, AbeeTodoSubmission{CandidateHandle: "another", Item: proposal})
			}
			added, err := store.SubmitReviewedRun(ctx, nextID, "test", app, next.EvidenceDigest, strings.Repeat("e", 64), submissions)
			state, stateErr := runs.LoadReviewState(ctx, nextID, "test", app, next.EvidenceDigest)
			if scenario == "unchanged" {
				if err != nil || len(added) != 0 || stateErr != nil || state.Disposition != "ready" || state.SubmittedAt == nil {
					t.Fatalf("unchanged source failed replay audit: new=%+v state=%+v err=%v/%v", added, state, err, stateErr)
				}
			} else if err == nil || stateErr != nil || state.Disposition != "" || state.SubmittedAt != nil {
				t.Fatalf("changed/ambiguous/recalled source silently accepted: %+v %v/%v", state, err, stateErr)
			}
			after, _, loadErr := store.Load(ctx, before.ID, "test", app)
			var count int64
			db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE app_id=?", app).Scan(&count)
			if loadErr != nil || count != 1 || after.ID != before.ID || after.RunID != before.RunID || after.TaskGUID != before.TaskGUID || after.CreateToken != before.CreateToken || after.Revision != before.Revision || after.Status != before.Status || after.Summary != before.Summary || after.Description != before.Description || after.SourceVersion != before.SourceVersion {
				t.Fatalf("replay mutated or duplicated first intent: before=%+v after=%+v count=%d err=%v", before, after, count, loadErr)
			}
		})
	}
}
