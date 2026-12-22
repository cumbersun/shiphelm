package repo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDailyDisplayFactsDraftRoundTrip(t *testing.T) {
	d := AbeeDailyDeliveryDraft{MentionNames: map[string]string{"ou_theta": "Theta-RC-PRCM"}, Version: 2, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySourcesComplete: true, BodySources: []AbeeDailyBodySource{{MessageID: "om_source", ChatID: "oc_group", Version: strings.Repeat("a", 64)}}, DisplayFacts: []AbeeDailyDisplayFact{{Key: "scope", Category: "important_change", Title: "范围", Conclusion: "仅本期范围。", SourceMessageIDs: []string{"om_source"}, SyncedAt: time.Now().UTC()}}}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var got AbeeDailyDeliveryDraft
	if json.Unmarshal(raw, &got) != nil || validateDailyDeliveryDraft(got) != nil || got.MentionNames["ou_theta"] != "Theta-RC-PRCM" || len(got.DisplayFacts) != 1 || got.DisplayFacts[0].Conclusion != d.DisplayFacts[0].Conclusion {
		t.Fatal("facts draft did not survive persistence contract")
	}
	for _, scenario := range []string{"unknown source", "missing time", "unknown category", "duplicate fact", "legacy version", "markup url"} {
		t.Run(scenario, func(t *testing.T) {
			var bad AbeeDailyDeliveryDraft
			_ = json.Unmarshal(raw, &bad)
			switch scenario {
			case "unknown source":
				bad.DisplayFacts[0].SourceMessageIDs = []string{"om_other"}
			case "missing time":
				bad.DisplayFacts[0].SyncedAt = time.Time{}
			case "unknown category":
				bad.DisplayFacts[0].Category = "other"
			case "duplicate fact":
				bad.DisplayFacts = append(bad.DisplayFacts, bad.DisplayFacts[0])
			case "legacy version":
				bad.Version = 1
			case "markup url":
				bad.DisplayFacts[0].ObjectURL = "https://evil.invalid/) injected"
			}
			if validateDailyDeliveryDraft(bad) == nil {
				t.Fatal("unsafe display metadata accepted")
			}
		})
	}
}

func TestDailyForwardSnapshotDraftContract(t *testing.T) {
	d := AbeeDailyDeliveryDraft{Version: 2, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySourcesComplete: true, BodySources: []AbeeDailyBodySource{
		{MessageID: "om_forward_a", ChatID: "oc_group", Version: strings.Repeat("a", 64)},
		{MessageID: "om_forward_b", ChatID: "oc_group", Version: strings.Repeat("a", 64)},
		{ContainerMessageID: "om_forward_a", MessageID: "om_child", ChatID: "oc_origin", Version: strings.Repeat("b", 64)},
		{ContainerMessageID: "om_forward_b", MessageID: "om_child", ChatID: "oc_origin", Version: strings.Repeat("c", 64)},
	}}
	if err := validateDailyDeliveryDraft(d); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(d)
	var got AbeeDailyDeliveryDraft
	json.Unmarshal(raw, &got)
	if got.BodySources[2].ContainerMessageID != "om_forward_a" || got.BodySources[3].Version != strings.Repeat("c", 64) {
		t.Fatal("forward snapshot identity lost")
	}
	for _, kind := range []string{"orphan", "duplicate", "self"} {
		t.Run(kind, func(t *testing.T) {
			var bad AbeeDailyDeliveryDraft
			json.Unmarshal(raw, &bad)
			switch kind {
			case "orphan":
				bad.BodySources[2].ContainerMessageID = "om_missing"
			case "duplicate":
				bad.BodySources[3].ContainerMessageID = "om_forward_a"
			case "self":
				bad.BodySources[2].ContainerMessageID = "om_child"
			}
			if validateDailyDeliveryDraft(bad) == nil {
				t.Fatal("invalid forward snapshot accepted")
			}
		})
	}
}
