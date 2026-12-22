package handler

import (
	"strings"
	"testing"
)

func TestTaskDeliveryExcludesTestSpaceAndItsBusinesses(t *testing.T) {
	sql, args := taskDeliveryTestSpaceExclusion()

	compact := strings.Join(strings.Fields(sql), " ")
	if !strings.Contains(compact, "not exists ( select 1 from projects metrics_project") ||
		!strings.Contains(compact, "metrics_project.space_id = ?") {
		t.Fatalf("task delivery must exclude projects in the test space, got %q", sql)
	}
	if !strings.Contains(sql, "space_business") || !strings.Contains(sql, metricsExcludedTestSpaceID) {
		t.Fatalf("task delivery must exclude businesses linked to the test space, got %q", sql)
	}
	if len(args) != 1 || args[0] != metricsExcludedTestSpaceID {
		t.Fatalf("exclusion args = %#v, want test space id", args)
	}
}
