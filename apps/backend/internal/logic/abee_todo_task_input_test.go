package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestPrepareAbeeTodoTaskInputUsesFrozenIntentAndExactSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理")
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_group",
		SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version,
		MembershipGeneration: 3, Summary: "处理登录问题", Description: "核对接口",
		AssigneeOpenID: "ou_owner", DueDate: "2026-10-21", CreateToken: "token-one",
		Status: "PRECHECKING"}
	input, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.feishu.cn")
	if err != nil || input.Summary != item.Summary || input.Description != item.Description ||
		input.AssigneeOpenID != item.AssigneeOpenID || input.ClientToken != item.CreateToken ||
		input.Extra != item.ID || input.SourceURL != "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&position=12" ||
		input.DueUnixMillis != time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("task input=%+v err=%v", input, err)
	}
	item.AssigneeOpenIDs = repo.AbeeTodoOwners{"ou_owner", "ou_second"}
	shared, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.feishu.cn")
	if err != nil || strings.Join(shared.AssigneeOpenIDs, ",") != "ou_owner,ou_second" {
		t.Fatalf("shared owner set lost: %+v %v", shared, err)
	}
	item.SourceVersion = "other-version"
	if _, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.feishu.cn"); err == nil {
		t.Fatal("stale source version produced a task")
	}
	item.SourceVersion = evidence.Sources[0].Version
	item.DueDate = "2026-10-21T00:00:00"
	if _, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.feishu.cn"); err == nil {
		t.Fatal("non-date deadline produced a task")
	}
	item.DueDate = "2026-10-21"
	message.MessagePosition = ""
	noLink, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	chatOnly, err := PrepareAbeeTodoTaskInput(item, noLink, "applink.feishu.cn")
	if err != nil || chatOnly.SourceURL != "https://applink.feishu.cn/client/chat/open?openChatId=oc_group" || !strings.Contains(chatOnly.Description, "核对接口") || !strings.Contains(chatOnly.Description, "无法直接定位到原消息") || !strings.Contains(chatOnly.Description, "我明天处理") {
		t.Fatalf("positionless source lost its task: %+v %v", chatOnly, err)
	}
	if _, err := PrepareAbeeTodoTaskInput(item, noLink, "evil.example.com"); err == nil {
		t.Fatal("unapproved host produced a task")
	}
}

func TestPrepareAbeeTodoTaskInputPreservesTimedDeadline(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天中午前处理")
	message.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 21, 12, 0, 0, 0, abeeDailyZone)
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3, Summary: "处理", AssigneeOpenID: "ou_owner", DueDate: "2026-10-21", DueAt: &at, CreateToken: "intent", Status: "PRECHECKING"}
	in, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.larksuite.com")
	if err != nil || !in.DueHasTime || in.DueUnixMillis != at.UnixMilli() {
		t.Fatalf("input=%+v err=%v", in, err)
	}
	item.DueDate = "2026-10-22"
	if _, err := PrepareAbeeTodoTaskInput(item, evidence, "applink.larksuite.com"); err == nil {
		t.Fatal("conflicting local date and timestamp accepted")
	}
}

func TestPrepareAbeeTodoTaskInputThreadRootFallback(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: "om_reply", SourceVersion: "v1", MembershipGeneration: 3, Summary: "补验收用例", AssigneeOpenID: "ou_owner", DueDate: "2026-10-27", CreateToken: "token", Status: "PRECHECKING"}
	ev := AbeeTodoEvidence{ChatID: "oc_group", MembershipGeneration: 3, Sources: []AbeeTodoEvidenceSource{{Handle: "om_reply", Version: "v1", ThreadID: "omt_one", RootID: "om_root"}, {Handle: "om_root", ThreadID: "omt_one"}}, parts: map[string][]string{"om_reply": {"帮忙补验收用例"}}, sourceNavigation: map[string]larkopenapi.ChatMessage{"om_reply": {MessageID: "om_reply", ChatID: "oc_group", ThreadID: "omt_one", MessagePosition: "-3", ThreadMessagePosition: "0"}, "om_root": {MessageID: "om_root", ChatID: "oc_group", ThreadID: "omt_one", MessagePosition: "3101", ThreadMessagePosition: "-1"}}}
	in, err := PrepareAbeeTodoTaskInput(item, ev, "applink.larksuite.com")
	if err != nil || !strings.HasSuffix(in.SourceURL, "position=3101") || !strings.Contains(in.Description, "话题根消息") || !strings.Contains(in.Description, "帮忙补验收用例") {
		t.Fatalf("in=%+v err=%v", in, err)
	}
	live := func(e *AbeeTodoEvidence, change func(*larkopenapi.ChatMessage)) {
		m := e.sourceNavigation["om_reply"]
		change(&m)
		e.sourceNavigation["om_reply"] = m
	}
	for name, tc := range map[string]struct {
		change func(*AbeeTodoEvidence)
		group  bool
	}{
		"root missing":      {func(e *AbeeTodoEvidence) { delete(e.sourceNavigation, "om_root") }, true},
		"root other thread": {func(e *AbeeTodoEvidence) { e.Sources[1].ThreadID = "omt_other" }, true},
		"root other chat":   {func(e *AbeeTodoEvidence) { e.Sources[1].FromOtherChat = true }, true},
		"no reply text":     {func(e *AbeeTodoEvidence) { e.parts["om_reply"] = nil }, false},
		"source other chat": {func(e *AbeeTodoEvidence) { e.Sources[0].FromOtherChat = true }, false},
		"source deleted": {func(e *AbeeTodoEvidence) {
			delete(e.sourceNavigation, "om_root")
			live(e, func(m *larkopenapi.ChatMessage) { m.Deleted = true })
		}, false},
		"source wrong group": {func(e *AbeeTodoEvidence) {
			delete(e.sourceNavigation, "om_root")
			live(e, func(m *larkopenapi.ChatMessage) { m.ChatID = "oc_other" })
		}, false},
		"source unread": {func(e *AbeeTodoEvidence) {
			delete(e.sourceNavigation, "om_root")
			delete(e.sourceNavigation, "om_reply")
		}, false},
	} {
		copyEv := ev
		copyEv.Sources = append([]AbeeTodoEvidenceSource(nil), ev.Sources...)
		copyEv.sourceNavigation = map[string]larkopenapi.ChatMessage{}
		for k, v := range ev.sourceNavigation {
			copyEv.sourceNavigation[k] = v
		}
		copyEv.parts = map[string][]string{"om_reply": {"帮忙补验收用例"}}
		tc.change(&copyEv)
		in, err := PrepareAbeeTodoTaskInput(item, copyEv, "applink.larksuite.com")
		if tc.group != (err == nil) {
			t.Fatalf("%s: in=%+v err=%v", name, in, err)
		}
		if tc.group && (in.SourceURL != "https://applink.larksuite.com/client/chat/open?openChatId=oc_group" || !strings.Contains(in.Description, "帮忙补验收用例") || strings.Contains(in.Description, "话题根消息")) {
			t.Fatalf("%s: wrong group fallback %+v", name, in)
		}
	}
}

func TestPrepareAbeeTodoTaskReplyUsesNamesInsteadOfMentionTokens(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: "om_reply", SourceVersion: "v1", MembershipGeneration: 3, Summary: "处理阻塞的bug", AssigneeOpenID: "ou_jory", DueDate: "2026-10-28", CreateToken: "token", Status: "PRECHECKING"}
	mentions := []json.RawMessage{json.RawMessage(`{"key":"@_user_1","name":"Jory-AI","id":"ou_jory"}`), json.RawMessage(`{"key":"@_user_10","name":"Sally","id":"ou_sally"}`)}
	ev := AbeeTodoEvidence{ChatID: "oc_group", MembershipGeneration: 3, Sources: []AbeeTodoEvidenceSource{{Handle: "om_reply", Version: "v1", ThreadID: "omt_one", RootID: "om_root", Mentions: mentions}, {Handle: "om_root", ThreadID: "omt_one", Mentions: []json.RawMessage{json.RawMessage(`{"key":"@_user_1","name":"Other","id":"ou_other"}`)}}}, parts: map[string][]string{"om_reply": {"@_user_1 请与 @_user_10 核对，@_user_1 回报；@_user_100 补充"}}, sourceNavigation: map[string]larkopenapi.ChatMessage{"om_root": {MessageID: "om_root", ChatID: "oc_group", ThreadID: "omt_one", MessagePosition: "3233"}}}
	in, e := PrepareAbeeTodoTaskInput(item, ev, "applink.larksuite.com")
	if e != nil || strings.Contains(in.Description, "@_user_") || !strings.Contains(in.Description, "@Jory-AI 请与 @Sally 核对，@Jory-AI 回报") || strings.Contains(in.Description, "@Jory-AI0") || strings.Contains(in.Description, "Other") {
		t.Fatalf("unreadable/cross-source mention: %q err=%v", in.Description, e)
	}
	if ev.parts["om_reply"][0] != "@_user_1 请与 @_user_10 核对，@_user_1 回报；@_user_100 补充" {
		t.Fatal("changed frozen source evidence")
	}
	edited := sourceEditDescription(ev, larkopenapi.ChatMessage{MessageID: "om_reply", Mentions: mentions}, "")
	if strings.Contains(edited, "@_user_") || !strings.Contains(edited, "@Jory-AI 请与 @Sally") {
		t.Fatalf("source edit mention corrupted: %q", edited)
	}
}

func TestPrepareAbeeTodoTaskInputThreadRootWithChatPosition(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: "om_root", SourceVersion: "v1", MembershipGeneration: 3, Summary: "为需求排期", AssigneeOpenID: "ou_owner", DueDate: "2026-10-28", CreateToken: "token", Status: "PRECHECKING"}
	ev := AbeeTodoEvidence{ChatID: "oc_group", MembershipGeneration: 3, Sources: []AbeeTodoEvidenceSource{{Handle: "om_root", Version: "v1", ThreadID: "omt_one"}}, sourceNavigation: map[string]larkopenapi.ChatMessage{"om_root": {MessageID: "om_root", ChatID: "oc_group", ThreadID: "omt_one", MessagePosition: "3233", ThreadMessagePosition: "-1"}}}
	in, err := PrepareAbeeTodoTaskInput(item, ev, "applink.larksuite.com")
	if err != nil || !strings.HasSuffix(in.SourceURL, "position=3233") || strings.Contains(in.Description, "原回复") {
		t.Fatalf("real top-level thread root rejected: %+v err=%v", in, err)
	}
	for name, change := range map[string]func(*AbeeTodoEvidence){
		"reply":      func(e *AbeeTodoEvidence) { e.Sources[0].RootID = "om_other" },
		"parent":     func(e *AbeeTodoEvidence) { e.Sources[0].ParentID = "om_other" },
		"other_chat": func(e *AbeeTodoEvidence) { e.Sources[0].FromOtherChat = true },
		"missing_root_position_marker": func(e *AbeeTodoEvidence) {
			m := e.sourceNavigation["om_root"]
			m.ThreadMessagePosition = ""
			e.sourceNavigation["om_root"] = m
		},
		"reply_position_marker": func(e *AbeeTodoEvidence) {
			m := e.sourceNavigation["om_root"]
			m.ThreadMessagePosition = "0"
			e.sourceNavigation["om_root"] = m
		},
	} {
		t.Run(name, func(t *testing.T) {
			copyEv := ev
			copyEv.Sources = append([]AbeeTodoEvidenceSource(nil), ev.Sources...)
			copyEv.sourceNavigation = map[string]larkopenapi.ChatMessage{"om_root": ev.sourceNavigation["om_root"]}
			change(&copyEv)
			if _, err := PrepareAbeeTodoTaskInput(item, copyEv, "applink.larksuite.com"); err == nil {
				t.Fatal("unverified thread navigation accepted")
			}
		})
	}
}
