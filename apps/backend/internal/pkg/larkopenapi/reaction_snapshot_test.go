package larkopenapi

import (
	"encoding/json"
	"testing"
)

func TestReactionSnapshotCanonicalOrderAndActorEvidence(t *testing.T) {
	var rows []MessageReaction
	if err := json.Unmarshal([]byte(`[{"reaction_id":"r2","operator":{"operator_type":"app","operator_id":"cli_bot"},"reaction_type":{"emoji_type":"UNKNOWN_CUSTOM"},"action_time":"1792567393490"},{"reaction_id":"r1","operator":{"operator_type":"user","operator_id":"ou_B"},"reaction_type":{"emoji_type":"OK"},"action_time":"1792567325446"}]`), &rows); err != nil {
		t.Fatal(err)
	}
	first, err := CanonicalMessageReactions(rows)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CanonicalMessageReactions([]MessageReaction{rows[1], rows[0]})
	if err != nil || string(first) != string(second) {
		t.Fatalf("API order changed version: %s %s %v", first, second, err)
	}
	if rows[0].ReactionID != "r2" {
		t.Fatal("snapshot normalized input in place")
	}
	rows[0].Operator.OperatorID = "ou_C"
	third, _ := CanonicalMessageReactions(rows)
	if string(first) == string(third) {
		t.Fatal("actor substitution did not change snapshot")
	}
	rows[0].Operator.OperatorType = "unknown"
	if _, err := CanonicalMessageReactions(rows); err == nil {
		t.Fatal("unknown actor accepted")
	}
	empty, err := CanonicalMessageReactions(nil)
	if err != nil || string(empty) != "[]" {
		t.Fatalf("explicit successful empty set: %s %v", empty, err)
	}
}
