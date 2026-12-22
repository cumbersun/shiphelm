package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoRootMetadataReader struct{ *abeeDailyHistoryFake }

func (r todoRootMetadataReader) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	for _, m := range r.chatItems {
		if m.MessageID == id {
			return []larkopenapi.ChatMessage{m}, nil
		}
	}
	return nil, errors.New("missing source")
}

func TestTodoRootMetadataReceiptSurvivesPostgresRestart(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_root", "我来补齐月桂样例")
	m.UpdateTime = timeStringMillis(start.Add(61 * time.Minute))
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: m.ChatID, WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: m.ChatID, GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := evidence.Digest()
	run := repo.AbeeTodoRun{Environment: "test", AppID: "root-metadata", ChatID: m.ChatID, MembershipGeneration: 3, RunKind: "daily", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: strings.Repeat("b", 64), ResourcePartition: abeeTodoResourcePartitionJSON(evidence)}
	id, err := repo.NewAbeeTodoRunRepository(db).Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.NewAbeeTodoRunRepository(db).Load(ctx, id, run.Environment, run.AppID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodeAbeeTodoResourcePartition(loaded.ResourcePartition)
	if err != nil {
		t.Fatal(err)
	}
	saved := p.RootMetadata[m.MessageID]
	m.ThreadID, m.UpdateTime = "omt_new", timeStringMillis(end.Add(time.Minute))
	old, ok := canonicalAbeeTodoRoot(m, saved, run.ChatID)
	if !ok {
		t.Fatal("persisted exact root proof was lost after store reconstruction")
	}
	version, _ := abeeTodoMessageVersion(old)
	if version != evidence.Sources[0].Version || loaded.EvidenceDigest != digest {
		t.Fatal("receipt changed original version or digest")
	}
}

// Adding the first reply changes Lark's root thread_id/update_time without
// changing the reviewed assignment. Its exact original version still has to
// be proven, while the new reply must remain visible to the progress gate.
func TestTodoCreationRootReplyMetadataDoesNotBlockUnchangedSibling(t *testing.T) {
	for _, mode := range []string{"reply_metadata", "body_edited", "owner_edited", "recalled", "legacy_without_snapshot"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			start, end := todoEvidenceWindow()
			a := todoEvidenceMessage("om_healthy", "我明天补齐月桂联调样例")
			b := todoEvidenceMessage("om_finished", "我明天补齐月桂联调样例")
			b.Sender.ID = "ou_rina"
			for _, m := range []*larkopenapi.ChatMessage{&a, &b} {
				m.UpdateTime = timeStringMillis(start.Add(61 * time.Minute))
				m.ThreadMessagePosition = "-1"
				m.MessagePosition = "42"
			}
			reader := todoRootMetadataReader{&abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{a, b}, threadItems: map[string][]larkopenapi.ChatMessage{}}}
			membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
			group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
			clock := func() time.Time { return end.Add(time.Hour) }
			evidence, err := CollectAbeeTodoWindowEvidence(ctx, reader, membership, AbeeTodoWindowCollectionInput{Environment: "test", AppID: "app", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: time.Minute, ResourceFailures: abeeTodoReadOnlyResourceFailures{}}, clock)
			if err != nil {
				t.Fatal(err)
			}
			digest, _ := evidence.Digest()
			reviewed := end.Add(time.Minute)
			submitted := reviewed.Add(time.Second)
			run := repo.AbeeTodoRun{ID: "run", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "daily", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted, ResourcePartition: abeeTodoResourcePartitionJSON(evidence)}
			item := repo.AbeeTodoItem{ID: "healthy", RunID: run.ID, Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: "daily", SourceMessageID: a.MessageID, SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "PRECHECKING", AssigneeOpenID: a.Sender.ID}
			for _, s := range evidence.Sources {
				if s.Handle == a.MessageID {
					item.SourceVersion = s.Version
				}
			}
			reader.chatItems[1].ThreadID = "omt_finished"
			reader.chatItems[1].UpdateTime = timeStringMillis(end.Add(5 * time.Minute))
			reply := todoEvidenceMessage("om_done", "已完成")
			reply.Sender.ID = b.Sender.ID
			reply.RootID, reply.ParentID, reply.ThreadID = b.MessageID, b.MessageID, "omt_finished"
			reply.CreateTime = timeStringMillis(end.Add(5 * time.Minute))
			reader.threadItems[reply.ThreadID] = []larkopenapi.ChatMessage{reader.chatItems[1], reply}
			switch mode {
			case "body_edited":
				reader.chatItems[1].Body.Content = `{"text":"取消全部月桂安排"}`
			case "owner_edited":
				reader.chatItems[1].Sender.ID = "ou_someone_else"
			case "recalled":
				reader.chatItems[1].Deleted = true
			case "legacy_without_snapshot":
				run.ResourcePartition = `{"enabled":true,"review_isolation_version":1}`
			}
			fresh, err := RequireAbeeTodoCreationEvidence(ctx, item, abeeTodoPreflightRun{run}, membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, "contract", clock, time.Minute)
			if mode != "reply_metadata" {
				if err == nil {
					t.Fatalf("%s bypassed the original full-window digest", mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unchanged assignment blocked by sibling's reply metadata: %v", err)
			}
			got, _ := fresh.Digest()
			if got != digest {
				t.Fatal("original complete review digest was replaced")
			}
			if err := RequireAbeeTodoSourceFreshness(ctx, reader, fresh); err != nil {
				t.Fatal(err)
			}
			if _, err := fresh.SourceMessageURL(b.MessageID, "applink.larksuite.com"); err != nil {
				t.Fatalf("verified new root thread lost original group position: %v", err)
			}
			finished := item
			finished.ID, finished.SourceMessageID, finished.AssigneeOpenID = "finished", b.MessageID, b.Sender.ID
			for _, s := range fresh.Sources {
				if s.Handle == b.MessageID {
					finished.SourceVersion = s.Version
				}
			}
			agent := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"closed","progress_message_id":"om_done","evidence_quote":"已完成","reason":"负责人在原话题明确完成"}`}
			err = RequireAbeeTodoLatestProgress(ctx, finished, fresh, reader, agent, clock)
			var gate *abeeTodoProgressGateError
			if !errors.As(err, &gate) || gate.Code != "PROGRESS_REPORTED_COMPLETE" {
				t.Fatalf("new same-thread completion was hidden: %v", err)
			}
			reader.chatItems[1].UpdateTime = timeStringMillis(end.Add(6 * time.Minute))
			if err := RequireAbeeTodoSourceFreshness(ctx, reader, fresh); err == nil {
				t.Fatal("root changed after latest-progress read but creation freshness accepted it")
			}
		})
	}
}
