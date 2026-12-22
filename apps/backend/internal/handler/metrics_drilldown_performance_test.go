package handler

import (
	"strings"
	"testing"
)

func TestDeliveryDetailsPaginateBeforeTaskExpansion(t *testing.T) {
	q := deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, true, metricsPage{Limit: 10, Offset: 20})
	if !strings.Contains(q, "paged_requirements as materialized") {
		t.Fatal("all-sample details must page valid samples before enrichment")
	}
	if !strings.Contains(q, "join paged_requirements sr on sr.id::text = wi.requirement_id::text") {
		t.Fatal("work item expansion must use only requested page")
	}
}
