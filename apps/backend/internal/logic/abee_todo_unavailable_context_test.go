package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// Failure of an ancestor's media is not proof that its textual reply is
// unreadable. Semantic dependency belongs in source-grounded independent review.
func TestTodoUnavailableVideoParentRetainsReadableReplyForReview(t *testing.T) {
	video := todoResourceMessage("om_video", "media", `{"file_key":"fixture_video","file_name":"fixture.mp4","duration":1000}`)
	reply := todoEvidenceMessage("om_reply", "我来补不可读附件的文字降级验收清单，11月2日12:00前提交；只核对文字中的责任人、截止时间和原消息链接。")
	reply.ParentID, reply.RootID = video.MessageID, video.MessageID
	got, resources, failures := isolateAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{}, []larkopenapi.ChatMessage{reply}, []larkopenapi.ChatMessage{video})
	if len(got) != 1 || got[0].MessageID != reply.MessageID || failures[reply.MessageID] != "" || failures[video.MessageID] == "" || len(resources) != 0 {
		t.Fatalf("readable reply discarded with opaque video: sources=%v failure=%v resources=%d", got, failures, len(resources))
	}
}

func TestTodoUnavailableMaterialDoesNotHideOtherBrokenFamilyMessages(t *testing.T) {
	video := todoResourceMessage("om_video", "media", `{"file_key":"fixture_video"}`)
	reply := todoEvidenceMessage("om_reply", "我来交检查清单")
	reply.RootID, reply.ParentID = video.MessageID, video.MessageID
	broken := todoResourceMessage("om_broken", "post", `{"content":[[{"tag":"img","image_key":"bad"}]]}`)
	broken.RootID = video.MessageID
	got, _, failed := isolateAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{failKey: "bad"}, []larkopenapi.ChatMessage{reply, broken}, []larkopenapi.ChatMessage{video})
	if len(got) != 0 || failed[reply.MessageID] == "" {
		t.Fatalf("another unread family source was hidden: %+v %v", got, failed)
	}
}

func TestTodoFrozenUnavailableMaterialDoesNotExpandWhenDownloadRecovers(t *testing.T) {
	e, in, reader, collection := todoUnavailableContextEvidence(t, "我来交文字检查清单")
	image := collection.ContextMessages[0]
	image.MsgType = "image"
	image.Body.Content = `{"image_key":"bad"}`
	collection.ContextMessages[0] = image
	reader.contents[1] = image
	in.ResourceLookup = abeeTodoResourceLookupFake{failKey: "bad"}
	e, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodeAbeeTodoResourcePartition(abeeTodoResourcePartitionJSON(e))
	if err != nil {
		t.Fatal(err)
	}
	in.ResourceLookup = abeeTodoResourceLookupFake{}
	in.FrozenIsolationVersion = p.ReviewIsolationVersion
	in.FrozenUnavailableContext = p.UnavailableContextIDs
	in.FrozenResourceFailures = p.UnavailableSources
	in.FrozenReadOnlySources = p.ReadOnlySourceHandles
	fresh, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
	a, _ := e.Digest()
	b, _ := fresh.Digest()
	if err != nil || a != b || len(fresh.Resources) != 0 {
		t.Fatalf("recovered download expanded approved context: %v %s/%s", err, a, b)
	}
}

func todoUnavailableContextEvidence(t *testing.T, text string) (AbeeTodoEvidence, AbeeTodoWindowCollectionInput, *abeeTodoForwardReader, AbeeDailyCollection) {
	t.Helper()
	start, end := todoEvidenceWindow()
	video := todoResourceMessage("om_video", "media", `{"file_key":"fixture_video","file_name":"fixture.mp4","duration":1000}`)
	video.CreateTime = fmtTodoMillis(start.Add(-time.Minute))
	reply := todoEvidenceMessage("om_reply", text)
	reply.MessagePosition = "12"
	reply.ParentID, reply.RootID = video.MessageID, video.MessageID
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{}, contents: []larkopenapi.ChatMessage{reply, video}}
	collection := AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{reply}, ContextMessages: []larkopenapi.ChatMessage{video}}
	in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, ResourceFailures: &todoFailureRecorderFake{}}
	e, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	return e, in, reader, collection
}

func TestTodoUnavailableContextDurableRestartAndCreationPreflight(t *testing.T) {
	for _, tc := range []struct{ name, text, action string }{
		{"independent-delivery", "我来补文字降级验收清单", "补文字降级验收清单"},
		{"video-commitment", "这个我负责。", "跟进所回复视频中的事项"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTodoUnavailableContextDurableRestart(t, tc.text, tc.action) })
	}
}

func checkTodoUnavailableContextDurableRestart(t *testing.T, text, action string) {
	t.Helper()
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	e, in, reader, collection := todoUnavailableContextEvidence(t, text)
	reader.chatItems = collection.Messages
	reader.chats = []larkopenapi.ChatSummary{{ChatID: in.Group.ChatID}}
	start, end := todoEvidenceWindow()
	clock := func() time.Time { return end.Add(time.Minute) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	proposal := fmt.Sprintf(`{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_reply","evidence_quote":%q,"context_independence_quote":%q,"action":%q,"decision":"create","assignee_kind":"absent"}]}`, text, text, action)
	receipt := fmt.Sprintf(`{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"checked"}],"verdicts":[{"candidate_handle":"c1","evidence_quote":%q,"context_independence_quote":%q,"decision":"accept","reason":"可记录文字承诺，不解读材料"}]}`, text, text)
	input := AbeeTodoAgentRunInput{Environment: in.Environment, AppID: in.AppID, RunKind: in.RunKind, DebugRunID: in.DebugRunID, DebugCreateDelay: abeeTodoRollingCreateDelay, ContractDigest: strings.Repeat("c", 64), MembershipMaxAge: 5 * time.Minute}
	// Preserve the original empty legacy receipt. Recovery must create a new
	// evidence revision, without resetting or promoting that old no_todo run.
	legacyInput := in
	legacyInput.FrozenIsolationVersion = 1
	legacy, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, legacyInput, collection.Messages, collection, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	old, err := ProcessAbeeTodoEvidence(context.Background(), membership, reader, repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db), nil, nil, legacy, input, clock)
	if err != nil || old.Disposition != "no_todo" {
		t.Fatalf("legacy failure receipt: %+v %v", old, err)
	}
	var runID string
	for pass := 0; pass < 2; pass++ {
		result, err := ProcessAbeeTodoEvidence(context.Background(), membership, reader, repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db), &abeeTodoAgentFake{reply: proposal}, &abeeTodoAgentFake{reply: receipt}, e, input, clock)
		if err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		if pass == 0 {
			runID = result.RunID
			if runID == old.RunID {
				t.Fatal("recovery overwrote old no_todo receipt")
			}
			if result.Disposition != "submitted" {
				t.Fatal(result)
			}
		} else if result.RunID != runID || result.Disposition != "already_submitted" {
			t.Fatalf("restart duplicated run: %+v", result)
		}
	}
	var items []repo.AbeeTodoItem
	if err := db.Table("lark_abee_group_todos").Where("run_id = ?", runID).Find(&items).Error; err != nil || len(items) != 1 {
		t.Fatalf("items=%d %v", len(items), err)
	}
	item := items[0]
	item.Status = "PRECHECKING"
	if item.SourceMessageID != "om_reply" || item.Summary != action {
		t.Fatal("material commitment lost reply identity or invented action")
	}
	sourceURL, err := e.SourceMessageURL(item.SourceMessageID, "applink.larksuite.com")
	if err != nil || !strings.Contains(sourceURL, "position=12") || strings.Contains(sourceURL, "om_video") {
		t.Fatalf("intent does not locate the text reply: %s %v", sourceURL, err)
	}
	check := func() error {
		_, err := RequireAbeeTodoCreationEvidence(context.Background(), item, repo.NewAbeeTodoRunRepository(db), membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, input.ContractDigest, clock, 5*time.Minute)
		return err
	}
	if err := check(); err != nil {
		t.Fatalf("frozen unavailable context not reconstructed: %v", err)
	}
	reader.contents[1].Body.Content = `{"file_key":"changed-video"}`
	if err := check(); err == nil {
		t.Fatal("changed parent authorized creation")
	}
	preserved, err := repo.NewAbeeTodoRunRepository(db).Load(context.Background(), old.RunID, in.Environment, in.AppID)
	if err != nil || preserved.ReviewDisposition != "no_todo" || preserved.SubmittedAt != nil {
		t.Fatalf("old failure history changed: %+v %v", preserved, err)
	}
}

func fmtTodoMillis(at time.Time) string { return fmt.Sprintf("%d", at.UnixMilli()) }

func TestTodoUnavailableContextRequiresTwoIndependentGroundedJudgments(t *testing.T) {
	text := "我来补文字降级验收清单"
	e, _, _, _ := todoUnavailableContextEvidence(t, text)
	if len(e.Sources) != 1 || len(e.ContextSources) != 1 || e.ContextSources[0].ResourceAvailability != "unavailable" || len(e.Resources) != 0 {
		t.Fatalf("unavailable material was omitted or claimed as read: %+v", e)
	}
	candidate := map[string]any{"candidate_handle": "c1", "source_handle": "om_reply", "evidence_quote": text, "action": "补文字降级验收清单", "decision": "create", "assignee_kind": "absent"}
	proposal := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_reply", "status": "candidate"}}, "candidates": []any{candidate}}
	marshal := func(v any) []byte { b, _ := json.Marshal(v); return b }
	if _, err := ValidateAbeeTodoExtraction(e, marshal(proposal)); err == nil {
		t.Fatal("create without explicit independent-text evidence accepted")
	}
	candidate["context_independence_quote"] = "fixture.mp4"
	if _, err := ValidateAbeeTodoExtraction(e, marshal(proposal)); err == nil {
		t.Fatal("unread filename used as action evidence")
	}
	candidate["context_independence_quote"] = text
	extraction, err := ValidateAbeeTodoExtraction(e, marshal(proposal))
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]any{"candidate_handle": "c1", "evidence_quote": text, "decision": "accept", "reason": "完整文字独立交付"}
	receipt := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_reply", "status": "checked"}}, "verdicts": []any{v}}
	if _, err := ValidateAbeeTodoReview(e, extraction, marshal(receipt)); err == nil {
		t.Fatal("review silently inherited extractor independence")
	}
	v["context_independence_quote"] = "我来补"
	if _, err := ValidateAbeeTodoReview(e, extraction, marshal(receipt)); err == nil {
		t.Fatal("disagreeing independent quote accepted")
	}
	v["context_independence_quote"] = text
	review, err := ValidateAbeeTodoReview(e, extraction, marshal(receipt))
	if err != nil || !review.Ready || len(review.Accepted) != 1 {
		t.Fatalf("independent text not accepted: %+v %v", review, err)
	}
}

func TestTodoUnavailableContextAmbiguousReplyRemainsDeferred(t *testing.T) {
	e, _, _, _ := todoUnavailableContextEvidence(t, "这个我负责")
	extract := `{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_reply","evidence_quote":"这个我负责","action":"待核材料中的交付","decision":"defer","assignee_kind":"absent"}]}`
	x, err := ValidateAbeeTodoExtraction(e, []byte(extract))
	if err != nil {
		t.Fatal(err)
	}
	r, err := ValidateAbeeTodoReview(e, x, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"needs_recheck"}],"verdicts":[{"candidate_handle":"c1","evidence_quote":"这个我负责","decision":"defer","reason":"缺失材料无法确定行动"}]}`))
	if err != nil || r.Ready || len(r.Accepted) != 0 || r.PendingSources["om_reply"] == "" {
		t.Fatalf("dependent action escaped deferral: %+v %v", r, err)
	}
}

func TestTodoUnavailableContextFreshnessAndLegacyIsolation(t *testing.T) {
	e, in, reader, collection := todoUnavailableContextEvidence(t, "我来补文字降级验收清单")
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, e); err != nil {
		t.Fatal(err)
	}
	reader.contents[1].Body.Content = `{"file_key":"changed"}`
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, e); err == nil {
		t.Fatal("changed unread material escaped version gate")
	}
	reader.contents[1].Body.Content = collection.ContextMessages[0].Body.Content
	in.FrozenIsolationVersion = 1
	old, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
	if err != nil || len(old.Sources) != 0 || len(old.ContextSources) != 0 || old.ReviewIsolationVersion != 1 {
		t.Fatalf("legacy approval expanded: %+v %v", old, err)
	}
	in.FrozenIsolationVersion = e.ReviewIsolationVersion
	replayed, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
	a, _ := e.Digest()
	b, _ := replayed.Digest()
	if err != nil || a != b {
		t.Fatalf("new preflight changed partition: %v %s %s", err, a, b)
	}
	for _, mutate := range []func(*larkopenapi.ChatMessage){
		func(m *larkopenapi.ChatMessage) { m.Deleted = true },
		func(m *larkopenapi.ChatMessage) { m.ChatID = "oc_foreign" },
		func(m *larkopenapi.ChatMessage) { m.UpperMessageID = "om_envelope" },
		func(m *larkopenapi.ChatMessage) { m.Body.Content = "bad json" },
	} {
		m := collection.ContextMessages[0]
		mutate(&m)
		if m.ChatID != in.Group.ChatID {
			_, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: in.Group.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd, Complete: true, Messages: collection.Messages, ContextMessages: []larkopenapi.ChatMessage{m}, UnavailableContextIDs: map[string]string{m.MessageID: "RESOURCE_UNAVAILABLE"}})
			if err == nil {
				t.Fatal("foreign unread context entered evidence")
			}
			continue
		}
		if abeeTodoOpaqueMaterial(m, "RESOURCE_UNAVAILABLE") {
			t.Fatal("untrusted material labeled as safe context")
		}
	}
	if strings.Contains(e.ContextSources[0].ContentJSON, "文字降级验收清单") {
		t.Fatal("text fabricated inside material")
	}
}
