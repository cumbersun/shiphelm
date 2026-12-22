package agentmcp

import (
	"errors"
	"testing"
	"time"
)

func TestParseActionIDIssuedAt(t *testing.T) {
	issuedAt, err := ParseActionIDIssuedAt("act_1720000000000_00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if issuedAt.UnixMilli() != 1720000000000 {
		t.Fatalf("issuedAt=%s", issuedAt)
	}
	for _, invalid := range []string{"", "act_bad_uuid", "act_1720000000000_not-a-uuid"} {
		if _, err := ParseActionIDIssuedAt(invalid); !errors.Is(err, ErrInvalidActionID) {
			t.Fatalf("id=%q err=%v", invalid, err)
		}
	}
	if !issuedAt.Equal(time.UnixMilli(1720000000000).UTC()) {
		t.Fatalf("timezone=%s", issuedAt.Location())
	}
}
