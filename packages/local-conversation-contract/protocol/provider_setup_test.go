package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProviderSetupCapabilityIsOptionalAndContainsOnlySummary(t *testing.T) {
	var cap ProviderCapability
	input := `{"provider":"codex","installed":true,"available":true,"setup":{"protocol_version":1,"actions":["prepare","login","check"],"installation_state":"installed","authentication_state":"unknown","readiness":"unknown"}}`
	if err := json.Unmarshal([]byte(input), &cap); err != nil {
		t.Fatal(err)
	}
	if cap.Setup == nil || cap.Setup.AuthenticationState != "unknown" || !cap.Installed || !cap.Available {
		t.Fatalf("new summary changed legacy semantics: %+v", cap)
	}
	data, _ := json.Marshal(cap)
	for _, field := range []string{"binary_path", "authorization", "token", "job"} {
		if strings.Contains(string(data), `"`+field+`"`) {
			t.Fatal("local-only data in platform summary")
		}
	}
	cap.Setup = nil
	data, _ = json.Marshal(cap)
	if strings.Contains(string(data), `"setup"`) {
		t.Fatal("legacy capability unexpectedly includes setup")
	}
	if !ErrProviderSetupBusy.Valid() {
		t.Fatal("setup busy rejection is not a valid wire error")
	}
}
