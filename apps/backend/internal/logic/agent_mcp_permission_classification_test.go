package logic

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestAgentMCPSpacePermissionClassification(t *testing.T) {
	for _, err := range []error{ErrPermUserGroupSpace, fmt.Errorf("view access: %w", ErrPermUserGroupSpace)} {
		got := ClassifyAgentMCPError(err)
		if got.Status != http.StatusForbidden || got.Code != "PERMISSION_DENIED" {
			t.Fatalf("permission classification = %+v", got)
		}
	}
	got := ClassifyAgentMCPError(errors.New("database unavailable"))
	if got.Status != http.StatusInternalServerError || got.Code != "PLATFORM_5XX" {
		t.Fatalf("internal error classification = %+v", got)
	}
}
