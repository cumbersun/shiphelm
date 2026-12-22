package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

// The durable review, existing-GUID PATCH and read-back use real repositories
// and the real Lark SDK, against disposable PG and a fake HTTP boundary only.
func TestExistingSupplementPostgresHTTPUpdatesOriginalAndKeepsIndependentWork(t *testing.T) {
	for _, mode := range []string{"normal", "accepted_response_lost", "bounded_context_lookup", "legacy_jsonb_mentions", "legacy_mentions_changed", "legacy_body_changed", "exact_bytes_changed"} {
		lost := mode == "accepted_response_lost"
		t.Run(mode, func(t *testing.T) {
			db := tasklistPipelineDB(t)
			for _, n := range []string{"group_memberships", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
				b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + n + ".sql")
				if e != nil {
					t.Fatal(e)
				}
				if e = db.Exec(string(b)).Error; e != nil {
					t.Fatal(e)
				}
			}
			now := time.Now().UTC().Truncate(time.Second)
			ctx := context.Background()
			app, chat := "existing-supplement", "oc_group"
			members := repo.NewAbeeGroupMembershipRepository(db)
			for _, at := range []time.Time{now.Add(-3 * time.Hour), now.Add(-12 * time.Minute)} {
				if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, at); e != nil {
					t.Fatal(e)
				}
			}
			items, runs := repo.NewAbeeTodoRepository(db), repo.NewAbeeTodoRunRepository(db)
			original := todoEvidenceMessage("om_original", "我负责约一场核对会")
			original.CreateTime = timeStringMillis(now.Add(-2 * time.Hour))
			original.MessagePosition = "11"
			original.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":{"open_id":"ou_sender"},"name":"本人"}`)}
			version, _ := abeeTodoMessageVersion(original)
			frozen := repo.AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-2 * time.Hour), WindowEnd: now.Add(-time.Hour), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			rid, e := runs.Freeze(ctx, frozen)
			if e != nil {
				t.Fatal(e)
			}
			old := repo.AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", SourceMessageID: original.MessageID, SourceVersion: version, Summary: "约一场核对会", Description: "原安排", AssigneeOpenID: "ou_sender", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-55 * time.Minute), CreateAfter: now.Add(-45 * time.Minute)}
			made, e := items.SubmitReviewedRun(ctx, rid, "test", app, frozen.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "old", Item: old}})
			if e != nil || len(made) != 1 {
				t.Fatal(e)
			}
			sourceURL := "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=11"
			if e = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid='guid-original',source_url=? WHERE id=?::uuid`, sourceURL, made[0].ID).Error; e != nil {
				t.Fatal(e)
			}
			before, _, e := items.Load(ctx, made[0].ID, "test", app)
			if e != nil {
				t.Fatal(e)
			}
			follow := todoEvidenceMessage("om_follow", "刚才那场核对会参会人补上Jory")
			follow.CreateTime = timeStringMillis(now.Add(-25 * time.Minute))
			follow.MessagePosition = "12"
			healthy := todoEvidenceMessage("om_healthy", "我另外整理一份核对记录")
			healthy.CreateTime = timeStringMillis(now.Add(-24 * time.Minute))
			healthy.MessagePosition = "13"
			ev, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: chat, WindowStart: now.Add(-30 * time.Minute), WindowEnd: now.Add(-20 * time.Minute), Complete: true, Messages: []larkopenapi.ChatMessage{follow, healthy}, ContextMessages: []larkopenapi.ChatMessage{original}}, AbeeTodoGroupContext{ChatID: chat, GroupScope: "unbound", MembershipGeneration: 1})
			if e != nil {
				t.Fatal(e)
			}
			ev.isolationEnabled = true
			update := map[string]string{"update_handle": "u1", "source_handle": "om_follow", "quote": "刚才那场核对会参会人补上Jory", "target_item_id": before.ID, "target_source_handle": "om_original"}
			proposal, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_follow", "status": "none"}, {"source_handle": "om_healthy", "status": "candidate"}}, "candidates": []map[string]string{{"candidate_handle": "c1", "source_handle": "om_healthy", "evidence_quote": "我另外整理一份核对记录", "action": "整理一份核对记录", "decision": "create", "assignee_kind": "absent"}}, "task_updates": []any{update}})
			audit, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_follow", "status": "checked"}, {"source_handle": "om_healthy", "status": "checked"}}, "verdicts": []map[string]string{{"candidate_handle": "c1", "decision": "accept", "evidence_quote": "我另外整理一份核对记录", "reason": "明确独立交付"}}, "task_update_verdicts": []map[string]string{{"update_handle": "u1", "decision": "accept", "quote": update["quote"], "target_item_id": before.ID, "target_source_handle": "om_original", "reason": "原委派人明确补同场会议，唯一持久回执匹配"}}})
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_original": {original}, "om_follow": {follow}, "om_healthy": {healthy}}}, members: []string{"ou_sender"}}
			if mode == "bounded_context_lookup" {
				// The original source is not a reply root: only the bounded
				// receipt query and real GET can introduce it as context.
				scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: app, ChatID: chat, RunKind: "debug", DebugRunID: "campaign", MembershipGeneration: 1, WindowStart: now.Add(-30 * time.Minute), WindowEnd: now.Add(-20 * time.Minute)}
				for n := 0; n < 130; n++ {
					noise := old
					noise.SourceMessageID = fmt.Sprintf("om_unrelated_%03d", n)
					noise.Summary = "无关既有交付"
					noise.RecognizedAt = now.Add(-40 * time.Minute)
					noise.SourceItemKey = "noise"
					noise.CreateAfter = now.Add(-30 * time.Minute)
					if _, err := items.Enqueue(ctx, noise); err != nil {
						t.Fatal(err)
					}
				}
				if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid='noise-'||id::text WHERE source_message_id LIKE 'om_unrelated_%'").Error; err != nil {
					t.Fatal(err)
				}
				scope.FailedSources = json.RawMessage(`{"om_follow":"TASK_CONTEXT_LOOKUP_REQUIRED"}`)
				selector := &abeeTodoAgentFake{reply: `{"source_handles":["om_original"],"reason":"读取核对会的真实原文"}`}
				contextMessages, directory, err := discoverAbeeTodoTaskContext(ctx, items, runs, reader, selector, scope, 200)
				if err != nil || len(directory) != 131 || len(contextMessages) != 1 {
					t.Fatalf("directory retrieval failed: %d %d %v", len(directory), len(contextMessages), err)
				}

				ev, err = BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: chat, WindowStart: scope.WindowStart, WindowEnd: scope.WindowEnd, Complete: true, Messages: []larkopenapi.ChatMessage{follow}, ContextMessages: contextMessages}, AbeeTodoGroupContext{ChatID: chat, GroupScope: "unbound", MembershipGeneration: 1})
				if err != nil {
					t.Fatal(err)
				}
				ev.isolationEnabled = true
				ev.TaskContextLookupComplete = true
				ev.TaskContextDirectory = directory
				proposal, _ = json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_follow", "status": "none"}}, "candidates": []any{}, "task_updates": []any{update}})
				audit, _ = json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_follow", "status": "checked"}}, "verdicts": []any{}, "task_update_verdicts": []map[string]string{{"update_handle": "u1", "decision": "accept", "quote": update["quote"], "target_item_id": before.ID, "target_source_handle": "om_original", "reason": "真实原文及唯一回执匹配同场会议"}}})
			}
			memberReader := members
			result, e := ProcessAbeeTodoEvidence(ctx, memberReader, reader, runs, items, &abeeTodoAgentFake{reply: string(proposal)}, &abeeTodoAgentFake{reply: string(audit)}, ev, AbeeTodoAgentRunInput{Environment: "test", AppID: app, RunKind: "debug", DebugRunID: "campaign", DebugCreateDelay: 10 * time.Minute, ContractDigest: frozen.ContractDigest, MembershipMaxAge: 2 * time.Hour}, func() time.Time { return now.Add(-11 * time.Minute) })
			expectedItems := 1
			if mode == "bounded_context_lookup" {
				expectedItems = 0
			}
			if e != nil || result.Disposition != "submitted" || len(result.Items) != expectedItems || (expectedItems == 1 && result.Items[0].SourceMessageID != "om_healthy") {
				t.Fatalf("mixed durable plan failed: %+v %v", result, e)
			}
			if strings.HasPrefix(mode, "legacy_") || mode == "exact_bytes_changed" {
				// Emulate an intent written before lossless evidence persistence.
				// A fresh repository/editor after reload must still verify its
				// original review digest, not approve merely equal JSON values.
				var row struct{ SupplementEvidence []byte }
				if err := db.Raw("SELECT supplement_evidence FROM lark_abee_group_todo_edits WHERE item_id=?::uuid", before.ID).Scan(&row).Error; err != nil {
					t.Fatal(err)
				}
				proof := row.SupplementEvidence
				var exact string
				if json.Unmarshal(proof, &exact) == nil {
					proof = []byte(exact)
				}
				if mode == "legacy_mentions_changed" {
					proof = []byte(strings.ReplaceAll(string(proof), "本人", "另一个人"))
				}
				if mode == "legacy_body_changed" || mode == "exact_bytes_changed" {
					proof = []byte(strings.ReplaceAll(string(proof), "我负责约一场核对会", "另一个不同的会议"))
				}
				if mode == "exact_bytes_changed" {
					proof, _ = json.Marshal(string(proof))
				}
				if err := db.Exec("UPDATE lark_abee_group_todo_edits SET supplement_evidence=?::jsonb WHERE item_id=?::uuid", string(proof), before.ID).Error; err != nil {
					t.Fatal(err)
				}
			}
			originalItem, _, _ := items.Load(ctx, before.ID, "test", app)
			if originalItem.Description != before.Description {
				t.Fatal("staging changed original before remote write")
			}
			_, _, fixture := todoEditFixture()
			remote := fixture.task
			remote.Guid = strPtr(before.TaskGUID)
			remote.Extra = strPtr(before.ID)
			remote.Summary = strPtr(before.Summary)
			remote.Description = strPtr(before.Description)
			remote.Origin.Href.Url = strPtr(before.SourceURL)
			remote.Members = []*larktask.Member{{Id: strPtr("ou_sender"), Role: strPtr("assignee"), Type: strPtr("user")}}
			due, _ := time.Parse(time.DateOnly, before.DueDate)
			remote.Due = &larktask.Due{Timestamp: strPtr(strconv.FormatInt(due.UnixMilli(), 10)), IsAllDay: ptrTodoBool(true)}
			var patches atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.Contains(r.URL.Path, "tenant_access_token"):
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-token","expire":7200}`)
				case r.Method == http.MethodGet && r.URL.Path == "/open-apis/task/v2/tasks/guid-original":
					json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"task": remote}})
				case r.Method == http.MethodPatch && r.URL.Path == "/open-apis/task/v2/tasks/guid-original":
					patches.Add(1)
					active, err := items.ActiveSourceEdit(ctx, before.ID, "test", app)
					if err != nil || active == nil || active.Status != "PATCH_UNKNOWN" {
						t.Error("PATCH sent before durable unknown marker")
					}
					var body struct {
						Task struct {
							Description *string `json:"description"`
							Summary     *string `json:"summary"`
						}
						UpdateFields []string `json:"update_fields"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if body.Task.Description == nil || body.Task.Summary != nil || len(body.UpdateFields) != 1 || body.UpdateFields[0] != "description" {
						t.Error("supplement escaped description-only PATCH")
					}
					remote.Description = body.Task.Description
					if lost {
						w.WriteHeader(503)
						fmt.Fprint(w, `{"code":500,"msg":"response lost after acceptance"}`)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"task": remote}})
				default:
					t.Errorf("unexpected remote call %s %s", r.Method, r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			api := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: app, AppSecret: "local-secret", TimeoutSeconds: 3})
			claims, e := items.ClaimSourceRechecks(ctx, repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 2 * time.Hour, Limit: 10})
			if e != nil {
				t.Fatal(e)
			}
			var claim repo.AbeeTodoSourceRecheck
			for _, c := range claims {
				if c.SourceMessageID == before.SourceMessageID {
					claim = c
				}
			}
			editor := abeeTodoSourceEditor{items: items, runs: runs, membership: members, reader: reader, api: api, contractDigest: frozen.ContractDigest, activation: now.Add(-24 * time.Hour), maxAge: 2 * time.Hour, now: func() time.Time { return now }}
			e = editor.recheck(ctx, claim, original)
			if strings.HasSuffix(mode, "_changed") {
				if e == nil || patches.Load() != 0 {
					t.Fatalf("modified evidence authorized PATCH: %v %d", e, patches.Load())
				}
				unchanged, _, err := items.Load(ctx, before.ID, "test", app)
				if err != nil || unchanged.Description != before.Description {
					t.Fatal("invalid proof changed original")
				}
				return
			}
			if lost {
				if e == nil {
					t.Fatal("lost accepted PATCH should remain unknown")
				}
				if e = editor.recheck(ctx, claim, original); e != nil {
					t.Fatalf("read-only reconciliation: %v", e)
				}
			} else if e != nil {
				t.Fatal(e)
			}
			after, _, e := items.Load(ctx, before.ID, "test", app)
			if e != nil {
				t.Fatal(e)
			}
			if after.TaskGUID != before.TaskGUID || after.SourceVersion != before.SourceVersion || after.SourceMessageID != before.SourceMessageID || after.AssigneeOpenID != before.AssigneeOpenID || after.DueDate != before.DueDate || !strings.Contains(after.Description, "参会人补上Jory") || patches.Load() != 1 {
				t.Fatalf("same-GUID append or unique PATCH failed: %+v patches=%d", after, patches.Load())
			}
			if e = editor.recheck(ctx, claim, original); e != nil || patches.Load() != 1 {
				t.Fatal("replay sent a second PATCH")
			}
			var count int64
			db.Table("lark_abee_group_todos").Count(&count)
			expectedTotal := 1 + expectedItems
			if mode == "bounded_context_lookup" {
				expectedTotal += 130
			}
			if count != int64(expectedTotal) {
				t.Fatalf("supplement created Task: %d", count)
			}
		})
	}
}
