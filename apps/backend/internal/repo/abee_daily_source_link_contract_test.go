package repo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDailySourceLinkDraftRoundTripAndScope(t *testing.T) {
	d := AbeeDailyDeliveryDraft{Version: 2, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySourcesComplete: true, BodySources: []AbeeDailyBodySource{{MessageID: "om_sync", ChatID: "oc_group", Version: strings.Repeat("a", 64)}}, DisplayFacts: []AbeeDailyDisplayFact{{Key: "a", Category: "todo", Title: "索引", Conclusion: "仍待核对。", SourceMessageIDs: []string{"om_sync"}, SyncedMessageID: "om_sync", SourceURL: "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=2978", SyncedAt: time.Now()}}}
	raw, _ := json.Marshal(d)
	var got AbeeDailyDeliveryDraft
	json.Unmarshal(raw, &got)
	if err := validateDailyDeliveryDraft(got); err != nil || got.DisplayFacts[0].SourceURL != d.DisplayFacts[0].SourceURL {
		t.Fatalf("source did not survive draft: %v", err)
	}
	for _, kind := range []string{"wrong chat", "unknown source", "missing position", "foreign host"} {
		t.Run(kind, func(t *testing.T) {
			var bad AbeeDailyDeliveryDraft
			json.Unmarshal(raw, &bad)
			switch kind {
			case "wrong chat":
				bad.DisplayFacts[0].SourceURL = strings.ReplaceAll(bad.DisplayFacts[0].SourceURL, "oc_group", "oc_other")
			case "unknown source":
				bad.DisplayFacts[0].SyncedMessageID = "om_other"
			case "missing position":
				bad.DisplayFacts[0].SourceURL = "https://applink.larksuite.com/client/chat/open?openChatId=oc_group"
			case "foreign host":
				bad.DisplayFacts[0].SourceURL = strings.ReplaceAll(bad.DisplayFacts[0].SourceURL, "applink.larksuite.com", "evil.invalid")
			}
			if validateDailyDeliveryDraft(bad) == nil {
				t.Fatal("untrusted source link accepted")
			}
		})
	}
}

func TestDailyTopicSourceDraftPersistsAndRequiresFrozenRoot(t *testing.T) {
	_, store, job, d := dailyTwoPhaseFixture(t)
	d.Version = 2
	d.PreviousStateSnapshot = json.RawMessage(`[]`)
	d.BodySourcesComplete = true
	d.BodySources = []AbeeDailyBodySource{{MessageID: "om_sync", ChatID: job.ChatID, Version: strings.Repeat("a", 64)}, {MessageID: "om_root", ChatID: job.ChatID, Version: strings.Repeat("b", 64)}}
	d.DisplayFacts = []AbeeDailyDisplayFact{{Key: "a", Category: "todo", Title: "复测", Conclusion: "只验空值倒序。", SourceMessageIDs: []string{"om_sync"}, SyncedMessageID: "om_sync", SourceRootMessageID: "om_root", SourceURL: "https://applink.larksuite.com/client/chat/open?openChatId=" + job.ChatID + "&position=3101", SyncedAt: time.Now()}}
	if err := validateDailyDeliveryDraft(d); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(d)
	for _, kind := range []string{"missing root", "wrong root chat", "self root", "missing URL"} {
		var bad AbeeDailyDeliveryDraft
		json.Unmarshal(raw, &bad)
		switch kind {
		case "missing root":
			bad.BodySources = bad.BodySources[:1]
		case "wrong root chat":
			bad.BodySources[1].ChatID = "oc_other"
		case "self root":
			bad.DisplayFacts[0].SourceRootMessageID = "om_sync"
		case "missing URL":
			bad.DisplayFacts[0].SourceURL = ""
		}
		if validateDailyDeliveryDraft(bad) == nil {
			t.Fatalf("unproven persisted topic source accepted: %s", kind)
		}
	}
	c := dailyTwoPhaseClaim(t, store, job, d)
	if len(c.Draft.DisplayFacts) != 1 || c.Draft.DisplayFacts[0].SourceRootMessageID != "om_root" || c.Draft.DisplayFacts[0].SourceURL != d.DisplayFacts[0].SourceURL {
		t.Fatal("topic source provenance lost through database")
	}
}
