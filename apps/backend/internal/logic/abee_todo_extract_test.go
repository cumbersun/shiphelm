package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func todoEvidenceMessage(id, content string) larkopenapi.ChatMessage {
	message := larkopenapi.ChatMessage{MessageID: id, ChatID: "oc_group", CreateTime: "1792378800000", MsgType: "text"}
	message.Sender.ID = "ou_sender"
	message.Sender.SenderType = "user"
	message.Body.Content = `{"text":` + string(mustTodoJSON(content)) + `}`
	return message
}

func mustTodoJSON(value string) []byte {
	result, _ := json.Marshal(value)
	return result
}

func todoEvidenceWindow() (time.Time, time.Time) {
	return time.UnixMilli(1792375200000), time.UnixMilli(1792382400000)
}

func TestAbeeTodoMessageVersionIgnoresNavigationHints(t *testing.T) {
	message := todoEvidenceMessage("om_one", "我明天处理")
	base, err := abeeTodoMessageVersion(message)
	if err != nil {
		t.Fatal(err)
	}
	message.MessagePosition = "12.5"
	message.ThreadMessagePosition = "1"
	message.MessageAppLink = "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&position=12.5"
	withLink, err := abeeTodoMessageVersion(message)
	if err != nil || withLink != base {
		t.Fatalf("navigation-only metadata changed source version: base=%s linked=%s err=%v", base, withLink, err)
	}
}

func TestAbeeTodoEvidenceKeepsExactSourceNavigationOutsideDigest(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	build := func() AbeeTodoEvidence {
		evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{
			ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
			Messages: []larkopenapi.ChatMessage{message},
		})
		if err != nil {
			t.Fatal(err)
		}
		return evidence
	}
	without := build()
	if _, err := without.SourceMessageURL(message.MessageID, "applink.feishu.cn"); err == nil {
		t.Fatal("source without message position got a URL")
	}
	message.MessagePosition = "12"
	with := build()
	first, _ := without.Digest()
	second, _ := with.Digest()
	if first != second {
		t.Fatal("navigation hint changed reviewed message digest")
	}
	if link, err := with.SourceMessageURL(message.MessageID, "applink.feishu.cn"); err != nil || link != "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&position=12" {
		t.Fatalf("source link=%q err=%v", link, err)
	}
}

func TestAbeeTodoEvidenceDoesNotDeclareUnreadResourcesComplete(t *testing.T) {
	start, end := todoEvidenceWindow()
	for name, mutate := range map[string]func(*larkopenapi.ChatMessage){
		"image": func(m *larkopenapi.ChatMessage) {
			m.MsgType = "image"
			m.Body.Content = `{"image_key":"img-1"}`
		},
		"rich_image": func(m *larkopenapi.ChatMessage) {
			m.MsgType = "post"
			m.Body.Content = `{"content":[[{"tag":"img","image_key":"img-1"}]]}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			message := todoEvidenceMessage("om_one", "请整理登录问题")
			mutate(&message)
			if _, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{
				ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
				Messages: []larkopenapi.ChatMessage{message},
			}); err == nil {
				t.Fatal("unread resource became complete TODO evidence")
			}
		})
	}
	contextMessage := todoEvidenceMessage("om_old", "旧讨论")
	contextMessage.CreateTime = "1792292400000"
	contextMessage.MsgType = "file"
	contextMessage.Body.Content = `{"file_key":"file-1"}`
	if _, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages:        []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "这个我来处理")},
		ContextMessages: []larkopenapi.ChatMessage{contextMessage},
	}); err == nil {
		t.Fatal("unread old-topic attachment became complete context")
	}
}

func TestAbeeTodoEvidenceRejectsIncompleteOrWrongSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请处理登录问题")
	for name, mutate := range map[string]func(*AbeeTodoEvidenceInput){
		"incomplete":     func(in *AbeeTodoEvidenceInput) { in.Complete = false },
		"cross_group":    func(in *AbeeTodoEvidenceInput) { in.Messages[0].ChatID = "oc_other" },
		"duplicate":      func(in *AbeeTodoEvidenceInput) { in.Messages = append(in.Messages, in.Messages[0]) },
		"bad_content":    func(in *AbeeTodoEvidenceInput) { in.Messages[0].Body.Content = "not json" },
		"missing_sender": func(in *AbeeTodoEvidenceInput) { in.Messages[0].Sender.ID = "" },
		"future_edit":    func(in *AbeeTodoEvidenceInput) { in.Messages[0].UpdateTime = "1792386000000" },
	} {
		t.Run(name, func(t *testing.T) {
			in := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}
			mutate(&in)
			if _, err := BuildAbeeTodoEvidence(in); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}

func TestAbeeTodoExtractionRequiresFullCoverageAndGroundedCandidates(t *testing.T) {
	start, end := todoEvidenceWindow()
	first := todoEvidenceMessage("om_one", "@小李 请明天整理登录问题")
	first.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_lee","name":"小李"}`)}
	second := todoEvidenceMessage("om_two", "现在只是讨论，不要建任务")
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{first, second}})
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"},{"source_handle":"om_two","status":"none"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请明天整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"mention","assignee_ref":"@_user_1"}]}`
	result, err := ValidateAbeeTodoExtraction(evidence, []byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].AssigneeOpenID != "ou_lee" || result.Candidates[0].SourceSenderOpenID != "ou_sender" {
		t.Fatalf("trusted identity mapping failed: %+v", result)
	}
	withContext := strings.Replace(valid, `"action":"整理登录问题"`, `"action":"整理登录问题","due_text":"明天","object_reference":"登录问题"`, 1)
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(withContext)); err != nil {
		t.Fatalf("grounded due/object rejected: %v", err)
	}
	for name, payload := range map[string]string{
		"missing_coverage":  strings.Replace(valid, `,{"source_handle":"om_two","status":"none"}`, "", 1),
		"invented_source":   strings.Replace(valid, `"source_handle":"om_one","evidence_quote"`, `"source_handle":"om_fake","evidence_quote"`, 1),
		"invented_quote":    strings.Replace(valid, "请明天整理登录问题", "请明天上线生产", 1),
		"missing_mention":   strings.Replace(valid, `"@_user_1"`, `"@_user_9"`, 1),
		"invented_identity": strings.Replace(valid, `"assignee_ref":"@_user_1"`, `"assignee_ref":"@_user_1","assignee_open_id":"ou_admin"`, 1),
		"false_none":        strings.Replace(valid, `"status":"candidate"`, `"status":"none"`, 1),
		"trailing_data":     valid + ` {}`,
		"invented_object":   strings.Replace(valid, `"action":"整理登录问题"`, `"action":"整理登录问题","object_reference":"REQ-9999"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateAbeeTodoExtraction(evidence, []byte(payload)); err == nil {
				t.Fatal("unsupported extraction accepted")
			}
		})
	}
}

func TestAbeeTodoOldThreadContextExplainsReplyButCannotBecomeCandidate(t *testing.T) {
	start, end := todoEvidenceWindow()
	root := todoEvidenceMessage("om_root", "REQ-6493 登录问题")
	root.CreateTime = "1792292400000" // older than the recognition window
	root.ThreadID = "omt_old"
	reply := todoEvidenceMessage("om_reply", "这个我明天处理")
	reply.ThreadID = "omt_old"
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{reply}, ContextMessages: []larkopenapi.ChatMessage{root},
	})
	if err != nil || len(evidence.ContextSources) != 1 || evidence.ContextSources[0].Handle != "om_root" {
		t.Fatalf("old thread context=%+v err=%v", evidence, err)
	}
	proposal := `{"schema_version":"1","coverage":[{"source_handle":"om_root","status":"candidate"}],"candidates":[]}`
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(proposal)); err == nil {
		t.Fatal("old context was accepted as new candidate source")
	}
	root.ChatID = "oc_other"
	if _, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{reply}, ContextMessages: []larkopenapi.ChatMessage{root}}); err == nil {
		t.Fatal("cross-group old context accepted")
	}
}

func TestAbeeTodoForeignForwardNeedsCurrentChatEnvelope(t *testing.T) {
	start, end := todoEvidenceWindow()
	child := todoEvidenceMessage("om_child", "请明天处理")
	child.ChatID = "oc_other"
	child.CreateTime = "1792292400000"
	child.UpperMessageID = "om_forward"
	input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, ContextMessages: []larkopenapi.ChatMessage{child}}
	if _, err := BuildAbeeTodoEvidence(input); err == nil {
		t.Fatal("foreign forward without received envelope was accepted")
	}
	parent := todoEvidenceMessage("om_forward", "转发")
	parent.MsgType = "merge_forward"
	input.Messages = []larkopenapi.ChatMessage{parent}
	evidence, err := BuildAbeeTodoEvidence(input)
	if err != nil || len(evidence.ContextSources) != 1 || !evidence.ContextSources[0].FromOtherChat {
		t.Fatalf("received forward not marked as background: %+v %v", evidence, err)
	}
	proposal := `{"schema_version":"1","coverage":[{"source_handle":"om_forward","status":"none"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_child","evidence_quote":"请明天处理","action":"处理","decision":"create","assignee_kind":"absent"}]}`
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(proposal)); err == nil {
		t.Fatal("forwarded old instruction became candidate")
	}
}

func TestAbeeTodoExtractionKeepsUnresolvedAssigneeOutOfCreate(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请小李处理登录问题")
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	deferred := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请小李处理登录问题","action":"处理登录问题","decision":"defer","assignee_kind":"unresolved","assignee_ref":"小李"}]}`
	result, err := ValidateAbeeTodoExtraction(evidence, []byte(deferred))
	if err != nil || result.Candidates[0].AssigneeOpenID != "" {
		t.Fatalf("unresolved must remain deferred: %+v %v", result, err)
	}
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(strings.Replace(deferred, `"decision":"defer"`, `"decision":"create"`, 1))); err == nil {
		t.Fatal("unresolved assignee created task")
	}
	noTodo := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(noTodo)); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoEvidenceVersionIncludesMentionIdentity(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "@小李 请处理登录问题")
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_lee","name":"小李"}`)}
	input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}
	first, err := BuildAbeeTodoEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Messages[0].Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_other","name":"小李"}`)}
	second, err := BuildAbeeTodoEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Sources[0].Version == second.Sources[0].Version {
		t.Fatal("changed trusted mention identity did not change evidence version")
	}
}

func TestAbeeTodoEvidenceDigestIsStableAcrossHistoryPageOrder(t *testing.T) {
	start, end := todoEvidenceWindow()
	first := todoEvidenceMessage("om_a", "核对接口")
	second := todoEvidenceMessage("om_b", "检查验收")
	input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{second, first}}
	before, err := BuildAbeeTodoEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Messages = []larkopenapi.ChatMessage{first, second}
	after, err := BuildAbeeTodoEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	firstDigest, err := before.Digest()
	if err != nil {
		t.Fatal(err)
	}
	secondDigest, err := after.Digest()
	if err != nil || firstDigest != secondDigest || before.Sources[0].Handle != "om_a" {
		t.Fatalf("same frozen evidence changed with page order: %s %s %+v %v", firstDigest, secondDigest, before.Sources, err)
	}
}

func TestAbeeTodoEvidenceSeparatesGroupScopeFromRequirementGuess(t *testing.T) {
	start, end := todoEvidenceWindow()
	input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "这个需求我来整理")}}
	evidence, err := BuildAbeeTodoEvidence(input)
	if err != nil || evidence.GroupScope != "unbound" || evidence.GroupRequirement != nil {
		t.Fatalf("ordinary group got default requirement: %+v %v", evidence, err)
	}
	input.GroupScope = "auto_requirement"
	if _, err := BuildAbeeTodoEvidence(input); err == nil {
		t.Fatal("auto requirement group accepted without verified binding")
	}
	input.GroupScope = "auto_requirement_unresolved"
	evidence, err = BuildAbeeTodoEvidence(input)
	if err != nil || evidence.GroupRequirement != nil {
		t.Fatalf("ambiguous auto group should allow explicit TODO without default REQ: %+v %v", evidence, err)
	}
	input.GroupScope = "auto_requirement"
	input.GroupRequirement = &AbeeDailyGroupRequirement{ID: "req-id", No: "REQ-6493", Title: "群 TODO"}
	evidence, err = BuildAbeeTodoEvidence(input)
	if err != nil || evidence.GroupRequirement == nil || evidence.GroupRequirement.No != "REQ-6493" {
		t.Fatalf("verified binding lost: %+v %v", evidence, err)
	}
	input.GroupScope = "unbound"
	if _, err := BuildAbeeTodoEvidence(input); err == nil {
		t.Fatal("unbound group accepted forged requirement")
	}
}

func TestAbeeTodoEvidenceDoesNotShareMutableSourceInput(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "@小李 处理登录问题")
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_lee"}`)}
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	message.Mentions[0][0] = '['
	if string(evidence.Sources[0].Mentions[0]) != `{"key":"@_user_1","id":"ou_lee"}` {
		t.Fatal("frozen evidence mutated after source buffer changed")
	}
}

func TestAbeeTodoExtractionDoesNotCreateFromForwardedChild(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_child", "请小李处理登录问题")
	message.UpperMessageID = "om_forward"
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	if evidence.Sources[0].UpperMessageID != "om_forward" {
		t.Fatal("forward provenance lost")
	}
	created := `{"schema_version":"1","coverage":[{"source_handle":"om_child","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_child","evidence_quote":"请小李处理登录问题","action":"处理登录问题","decision":"create","assignee_kind":"unresolved","assignee_ref":"小李"}]}`
	// This is also an unresolved assignee, but even with no assignee ambiguity a
	// forwarded child is historical material, not a new instruction here.
	created = strings.Replace(created, `"assignee_kind":"unresolved","assignee_ref":"小李"`, `"assignee_kind":"absent"`, 1)
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(created)); err == nil {
		t.Fatal("forwarded old instruction created new task")
	}
}
