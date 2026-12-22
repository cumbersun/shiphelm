package larkabee

import "testing"

func TestDailyCardSelectionSharesStrictModelJSONEnvelope(t *testing.T) {
	for _, language := range []string{"json", "JSON", ""} {
		raw := "```" + language + "\r\n" + `{"published_daily_card_message_id":"om_verified"}` + "\r\n```"
		ids, matched, err := dailyCardSelection(raw)
		if err != nil || !matched || len(ids) != 1 || ids[0] != "om_verified" {
			t.Fatalf("valid model envelope not recognized: matched=%v ids=%v err=%v", matched, ids, err)
		}
	}
	for _, raw := range []string{
		"```json\n" + `{"published_daily_card_message_id":"om_a","extra":true}` + "\n```",
		"```json\n" + `{"published_daily_card_message_id":"om_a"} {}` + "\n```",
		"```json\n" + `{"published_daily_card_message_id":"om_a"}` + "\n```\n解释",
		"```json\n" + `{"published_daily_card_message_ids":["om_a","om_a"]}` + "\n```",
	} {
		if _, matched, err := dailyCardSelection(raw); !matched || err == nil {
			t.Fatal("malformed control reply escaped validation", matched, err)
		}
	}
	if _, matched, err := dailyCardSelection("普通文字解释，没有回放选择"); matched || err != nil {
		t.Fatal("ordinary prose became a replay")
	}
}
