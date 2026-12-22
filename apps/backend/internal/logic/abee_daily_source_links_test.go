package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
)

func TestDailySourceLinkSurvivesReviewDraftAndFinalComposition(t *testing.T) {
	in := dailyFactsInput()
	in.sourceAppLinkHost = "applink.larksuite.com"
	in.Messages[0].MessagePosition = "2978"
	in.trustedObjectOrigin = "https://codrive.example"
	in.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: "https://codrive.example/project-space/requirements/verified"}}
	fact := dailyFact("follow", "todo", "请 Theta-RC-PRCM 补齐验收索引，CSV 不在本轮范围。")
	fact.Reference = "REQ-7266"
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	link := "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=2978"
	if !strings.Contains(result.CardBody, "[14:20]("+link+")") {
		t.Errorf("generated facts lost exact source: %s", result.CardBody)
	}
	publication, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result, map[string]string{"ou_theta": "Theta-RC-PRCM"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(publication.DisplayFacts)
	var facts []repo.AbeeDailyDisplayFact
	if err = json.Unmarshal(raw, &facts); err != nil {
		t.Fatal(err)
	}
	card, err := composeAbeeDailyFactsCard(publication.CardContent, facts, nil, nil, nil, map[string]string{"ou_theta": "Theta-RC-PRCM"})
	if err != nil {
		t.Fatal(err)
	}
	var final abeeDailyCard
	json.Unmarshal(card, &final)
	body := final.Elements[0].Text.Content
	for _, want := range []string{"[14:20](" + link + ")", "https://codrive.example/project-space/requirements/verified", `<at id="ou_theta">Theta-RC-PRCM</at>`, "CSV 不在本轮范围"} {
		if !strings.Contains(body, want) {
			t.Errorf("final recomposition lost %q: %s", want, body)
		}
	}
}

func TestDailySourceLinkNeverGuessesMissingOrForeignMessagePosition(t *testing.T) {
	for _, kind := range []string{"no position", "wrong chat", "thread without provider link", "unsupported host"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyFactsInput()
			in.sourceAppLinkHost = "applink.larksuite.com"
			in.Messages[0].MessagePosition = "2978"
			switch kind {
			case "no position":
				in.Messages[0].MessagePosition = ""
			case "wrong chat":
				in.Messages[0].ChatID = "oc_other"
			case "thread without provider link":
				in.Messages[0].ThreadID = "omt_thread"
			case "unsupported host":
				in.sourceAppLinkHost = "evil.invalid"
			}
			if got := abeeDailyFactSourceURL(in, "om_sync"); got != "" {
				t.Fatalf("guessed source link: %s", got)
			}
		})
	}
}

func TestDailySourceLinksPreserveIndependentCheckedStatusOrigins(t *testing.T) {
	in := dailyFactsInput()
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "仅本期范围。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result, nil)
	if err != nil {
		t.Fatal(err)
	}
	link := "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=2978"
	task := AbeeTodoStatusFact{ItemID: "task_other", SourceMessageID: "om_other", Summary: "仍待核对", Status: "todo", SourceURL: link, CheckedAt: in.WindowEnd}
	object := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_object", Reference: "REQ-1", ObjectType: "requirement", ObjectID: "object_other"}, Outcome: "verified", Status: "in_progress", CheckedAt: in.WindowEnd, SourceURL: strings.ReplaceAll(link, "2978", "2979"), BusinessStateChanged: true}
	card, err := composeAbeeDailyFactsCard(p.CardContent, p.DisplayFacts, nil, []AbeeTodoStatusFact{task}, []repo.AbeeDailyObjectFact{object})
	if err != nil {
		t.Fatal(err)
	}
	var final abeeDailyCard
	json.Unmarshal(card, &final)
	if !strings.Contains(final.Elements[0].Text.Content, "[原消息]("+link+")") || !strings.Contains(final.Elements[0].Text.Content, "position=2979") {
		t.Fatal(string(card))
	}
}

func TestDailyThreadReplyKeepsVerifiedRootNavigationThroughFinalCard(t *testing.T) {
	in := dailyFactsInput()
	in.sourceAppLinkHost = "applink.larksuite.com"
	root := in.Messages[0]
	root.MessageID = "om_root"
	root.ThreadID = "omt_topic"
	root.RootID, root.ParentID = "", ""
	root.MessagePosition = "3101"
	root.ThreadMessagePosition = "-1"
	in.Messages[0].RootID = root.MessageID
	in.Messages[0].ParentID = root.MessageID
	in.Messages[0].ThreadID = root.ThreadID
	in.Messages[0].MessagePosition = "-3"
	in.Messages[0].ThreadMessagePosition = "0"
	in.Messages = append(in.Messages, root)
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "外层分组不参与排序，只排序组内数据。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	link := "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=3101"
	if !strings.Contains(result.CardBody, "[原话题 14:20]("+link+")") {
		t.Fatalf("thread source lost or presented as exact reply: %s", result.CardBody)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result, nil)
	if err != nil {
		t.Fatal(err)
	}
	card, err := composeAbeeDailyFactsCard(p.CardContent, p.DisplayFacts, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var final abeeDailyCard
	if err = json.Unmarshal(card, &final); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(final.Elements[0].Text.Content, "[原话题 14:20]("+link+")") {
		t.Fatalf("final composition lost verified topic navigation: %s", card)
	}
}

func TestDailyTopicNavigationRejectsUnprovenRoots(t *testing.T) {
	for _, kind := range []string{"wrong chat", "wrong topic", "deleted", "recalled", "forwarded root", "root is reply", "duplicate root", "invalid position", "missing root"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyFactsInput()
			in.sourceAppLinkHost = "applink.larksuite.com"
			root := in.Messages[0]
			root.MessageID, root.ThreadID, root.MessagePosition, root.ThreadMessagePosition = "om_root", "omt_topic", "3101", "-1"
			in.Messages[0].RootID, in.Messages[0].ParentID, in.Messages[0].ThreadID = root.MessageID, root.MessageID, root.ThreadID
			in.Messages[0].MessagePosition = "-3"
			switch kind {
			case "wrong chat":
				root.ChatID = "oc_foreign"
			case "wrong topic":
				root.ThreadID = "omt_foreign"
			case "deleted":
				root.Deleted = true
			case "recalled":
				in.RecalledMessageIDs = []string{root.MessageID}
			case "forwarded root":
				root.UpperMessageID = "om_forward"
			case "root is reply":
				root.ParentID = "om_other"
			case "duplicate root":
				in.Messages = append(in.Messages, root)
			case "invalid position":
				root.MessagePosition = "-3"
			case "missing root":
				root.MessageID = "om_other"
			}
			in.Messages = append(in.Messages, root)
			if link, rootID := abeeDailyFactSourceNavigation(in, "om_sync"); link != "" || rootID != "" {
				t.Fatalf("unproven topic navigation accepted: %s %s", link, rootID)
			}
		})
	}
}

// A trusted frozen root in background is navigation metadata, never a new
// current fact. Both ordinary and requirement collectors split old roots here.
func TestDailyCrossWindowBackgroundRootSurvivesFinalComposition(t *testing.T) {
	for _, location := range []string{"context", "recent_context"} {
		t.Run(location, func(t *testing.T) {
			in := dailyFactsInput()
			in.sourceAppLinkHost = "applink.larksuite.com"
			root := in.Messages[0]
			root.MessageID, root.ThreadID, root.MessagePosition, root.ThreadMessagePosition = "om_root", "omt_topic", "3101", "-1"
			in.Messages[0].RootID, in.Messages[0].ParentID, in.Messages[0].ThreadID = root.MessageID, root.MessageID, root.ThreadID
			in.Messages[0].MessagePosition, in.Messages[0].ThreadMessagePosition = "-3", "7"
			if location == "context" {
				in.ContextMessages = append(in.ContextMessages, root)
			} else {
				in.RecentContextMessages = append(in.RecentContextMessages, root)
			}
			result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("follow", "todo", "提示仍需修改，改好后同步。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result, nil)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(p.DisplayFacts)
			var frozen []repo.AbeeDailyDisplayFact
			if err = json.Unmarshal(raw, &frozen); err != nil {
				t.Fatal(err)
			}
			card, err := composeAbeeDailyFactsCard(p.CardContent, frozen, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := "[原话题 14:20](https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=3101)"
			var final abeeDailyCard
			if err = json.Unmarshal(card, &final); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(final.Elements[0].Text.Content, want) || len(frozen) != 1 || frozen[0].SourceRootMessageID != root.MessageID {
				t.Fatalf("cross-window frozen root navigation lost or made new fact: %s", card)
			}
		})
	}
}

func TestDailyBackgroundNavigationDoesNotPromoteFactsOrRelaxRootIdentity(t *testing.T) {
	for _, location := range []string{"context", "recent_context"} {
		for _, kind := range []string{"wrong chat", "wrong topic", "deleted", "recalled", "forwarded", "reply root", "invalid position", "duplicate across partitions", "background sync"} {
			t.Run(location+"/"+kind, func(t *testing.T) {
				in := dailyFactsInput()
				in.sourceAppLinkHost = "applink.larksuite.com"
				root := in.Messages[0]
				root.MessageID, root.ThreadID, root.MessagePosition, root.ThreadMessagePosition = "om_root", "omt_topic", "3101", "-1"
				in.Messages[0].RootID, in.Messages[0].ParentID, in.Messages[0].ThreadID = root.MessageID, root.MessageID, root.ThreadID
				in.Messages[0].MessagePosition, in.Messages[0].ThreadMessagePosition = "-3", "7"
				switch kind {
				case "wrong chat":
					root.ChatID = "oc_other"
				case "wrong topic":
					root.ThreadID = "omt_other"
				case "deleted":
					root.Deleted = true
				case "recalled":
					in.RecalledMessageIDs = []string{root.MessageID}
				case "forwarded":
					root.UpperMessageID = "om_forward"
				case "reply root":
					root.ParentID = "om_parent"
				case "invalid position":
					root.MessagePosition = "-3"
				case "duplicate across partitions":
					in.Messages = append(in.Messages, root)
				}
				if location == "context" {
					in.ContextMessages = append(in.ContextMessages, root)
				} else {
					in.RecentContextMessages = append(in.RecentContextMessages, root)
				}
				sync := "om_sync"
				if kind == "background sync" {
					sync = root.MessageID
				}
				if link, rootID := abeeDailyFactSourceNavigation(in, sync); link != "" || rootID != "" {
					t.Fatalf("untrusted background navigation accepted: %s %s", link, rootID)
				}
			})
		}
	}
}
