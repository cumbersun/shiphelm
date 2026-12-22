package types

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAuthMeDataUsesSpaceScopedOwnerContract(t *testing.T) {
	payload, err := json.Marshal(AuthMeData{
		UserID:        "user-1",
		OwnerSpaceIDs: []string{"space-rina03"},
	})
	if err != nil {
		t.Fatal(err)
	}

	encoded := string(payload)
	if strings.Contains(encoded, `"is_owner"`) {
		t.Fatalf("legacy global owner field must not be returned: %s", encoded)
	}
	if !strings.Contains(encoded, `"owner_space_ids":["space-rina03"]`) {
		t.Fatalf("space-scoped owner field missing: %s", encoded)
	}
}
