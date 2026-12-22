package productacceptance

import (
	"encoding/json"
	"testing"
)

func TestAcceptanceResultLegacyFingerprintEncoding(t *testing.T) {
	input := ResultInput{MissionID: "mission", ActorID: "actor", Result: Passed, ExpectedVersion: 2, IdempotencyKey: "key"}
	raw, err := json.Marshal(input)
	if err != nil || string(raw) != `{"MissionID":"mission","ActorID":"actor","Result":"passed","ExpectedVersion":2,"IdempotencyKey":"key"}` {
		t.Fatalf("legacy receipt fingerprint input changed: %s %v", raw, err)
	}
	version := int64(1)
	input.ExpectedMissionVersion = &version
	raw, err = json.Marshal(input)
	if err != nil || string(raw) != `{"MissionID":"mission","ActorID":"actor","Result":"passed","ExpectedVersion":2,"IdempotencyKey":"key","ExpectedMissionVersion":1}` {
		t.Fatal(err)
	}
}
