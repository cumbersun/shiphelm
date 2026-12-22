package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type existingSupplementRuns struct {
	abeeTodoRunStoreFake
	abeeTodoPreflightRun
}

func TestExistingSupplementUpdatesSameGUIDWithoutEditingOriginalMessage(t *testing.T) {
	for _, variant := range []string{"valid", "buffer", "followup_changed", "followup_recalled", "target_disagrees", "unknown_reconcile"} {
		t.Run(variant, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			original := todoEvidenceMessage("om_source", "我负责约一场核对会")
			original.CreateTime = timeStringMillis(now.Add(-2 * time.Hour))
			follow := todoEvidenceMessage("om_follow", "刚才那场核对会参会人补上Jory")
			follow.CreateTime = timeStringMillis(now.Add(-15 * time.Minute))
			ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: now.Add(-20 * time.Minute), WindowEnd: now.Add(-12 * time.Minute), Complete: true, Messages: []larkopenapi.ChatMessage{follow}, ContextMessages: []larkopenapi.ChatMessage{original}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			digest, _ := ev.Digest()
			proof, _ := json.Marshal(ev)
			beforeVersion, _ := abeeTodoMessageVersion(original)
			followVersion, _ := abeeTodoMessageVersion(follow)
			intent, _, api := todoEditFixture()
			intent.Before.SourceVersion = beforeVersion
			intent.Before.MembershipGeneration = 3
			intent.Before.RunID = "original-run"
			intent.ChatID = "oc_group"
			intent.SourceMessageID = "om_source"
			intent.SourceVersion = beforeVersion
			intent.MembershipGeneration = 3
			intent.After = intent.Before
			intent.After.Description += "\n补充原文：刚才那场核对会参会人补上Jory"
			intent.MutationKind = "supplement"
			intent.MutationKey = "operation"
			intent.RunID = "supplement-run"
			intent.Status = "PREPARED"
			intent.EvidenceDigest = digest
			intent.ReviewDigest = strings.Repeat("c", 64)
			intent.SupplementEvidence = proof
			gate := now.Add(-time.Minute)
			if variant == "buffer" {
				gate = now.Add(time.Minute)
			}
			intent.ExecuteAfter = &gate
			intent.SupplementParameters, _ = json.Marshal(repo.AbeeTodoSupplementParameters{SourceMessageID: "om_follow", SourceVersion: followVersion, SourceSenderOpenID: "ou_sender", DescriptionAddition: "补充原文：刚才那场核对会参会人补上Jory"})
			submitted := now.Add(-11 * time.Minute)
			run := repo.AbeeTodoRun{ID: intent.RunID, Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, EvidenceDigest: digest, ContractDigest: strings.Repeat("b", 64), ReviewDigest: intent.ReviewDigest, ReviewDisposition: "ready", SubmittedAt: &submitted}
			store := &sourceEditCoordinatorStoreFake{todoEditStoreFake: todoEditStoreFake{allow: true}, item: intent.Before, intent: &intent}
			api.store = &store.todoEditStoreFake
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_source": {original}, "om_follow": {follow}}}, members: []string{"ou_sender", "ou_owner"}}
			if variant == "followup_changed" {
				m := follow
				m.Body.Content = `{"text":"这场会议取消"}`
				reader.items["om_follow"] = []larkopenapi.ChatMessage{m}
			}
			if variant == "followup_recalled" {
				m := follow
				m.Deleted = true
				reader.items["om_follow"] = []larkopenapi.ChatMessage{m}
			}
			if variant == "target_disagrees" {
				intent.After.Summary = "另一个任务"
			}
			if variant == "unknown_reconcile" {
				intent.Status = "PATCH_UNKNOWN"
				api.task.Description = &intent.After.Description
			}
			editor := abeeTodoSourceEditor{items: store, runs: &existingSupplementRuns{abeeTodoPreflightRun: abeeTodoPreflightRun{run: run}}, membership: abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: now.Add(-3 * time.Hour)}}, reader: reader, api: api, contractDigest: run.ContractDigest, activation: now.Add(-24 * time.Hour), maxAge: time.Minute, now: func() time.Time { return now }}
			claim := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_source", MembershipGeneration: 3, Revision: 1}
			err = editor.recheck(context.Background(), claim, original)
			switch variant {
			case "valid":
				if err != nil || api.patches != 1 || store.finished != 1 || store.item.TaskGUID != intent.Before.TaskGUID || store.item.SourceVersion != beforeVersion || api.patch.Summary != nil || api.patch.DueUnixMillis != nil {
					t.Fatalf("same Task append failed: err=%v patches=%d finished=%d", err, api.patches, store.finished)
				}
			case "unknown_reconcile":
				if err != nil || api.patches != 0 || store.finished != 1 {
					t.Fatalf("unknown PATCH was not read-only: %v", err)
				}
			case "buffer":
				if err != nil || api.patches != 0 {
					t.Fatalf("buffer bypass: %v", err)
				}
			default:
				if err == nil || api.patches != 0 || store.finished != 0 {
					t.Fatalf("unsafe supplement changed remote Task: err=%v patches=%d", err, api.patches)
				}
			}
		})
	}
}
