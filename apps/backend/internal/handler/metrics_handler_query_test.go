package handler

import (
	"strings"
	"testing"
	"time"
)

func TestMetricsFilterDefaultsToExcludingTestSpace(t *testing.T) {
	where, args := (metricsFilter{}).baseWhere(1)

	if !strings.Contains(where, "not exists (select 1 from projects metrics_project") ||
		!strings.Contains(where, "metrics_project.space_id = $1") {
		t.Fatalf("default metrics filter should exclude the test space, got %q", where)
	}
	if len(args) != 1 || args[0] != metricsExcludedTestSpaceID {
		t.Fatalf("default metrics filter args = %#v, want test space id", args)
	}
}

func TestMetricsFilterExcludesEvenExplicitTestSpaceSelection(t *testing.T) {
	where, args := (metricsFilter{SpaceID: metricsExcludedTestSpaceID}).baseWhere(1)

	if !strings.Contains(where, "not exists (select 1 from projects metrics_project") {
		t.Fatalf("explicit space filter must still apply the exclusion, got %q", where)
	}
	if !strings.Contains(where, "space_id = $1") {
		t.Fatalf("explicit space filter should query the selected space, got %q", where)
	}
	if len(args) != 2 || args[0] != metricsExcludedTestSpaceID || args[1] != metricsExcludedTestSpaceID {
		t.Fatalf("explicit metrics filter args = %#v, want selected space id", args)
	}
}

func TestMetricsExclusionsUseTheSameTimeColumnAsTheSelectedRequirementScope(t *testing.T) {
	from := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)

	completedWhere, _ := (metricsFilter{RequirementStatus: "completed", From: &from}).exclusionWhere(1)
	if !strings.Contains(completedWhere, "r.completed_at >=") {
		t.Fatalf("completed exclusions should filter by completed_at, got %q", completedWhere)
	}

	allWhere, _ := (metricsFilter{RequirementStatus: "all", From: &from}).exclusionWhere(1)
	if !strings.Contains(allWhere, "r.created_at >=") || strings.Contains(allWhere, "coalesce(r.completed_at, r.created_at)") {
		t.Fatalf("all-scope exclusions should filter by created_at, got %q", allWhere)
	}
}

func TestNodeDwellAggregateQueryUsesAdditiveDeliveryIntervals(t *testing.T) {
	query := nodeDwellAggregateQuery("r.deleted_at is null", false)

	expectedFragments := []string{
		"r.status = 'DONE' and r.completed_at is not null",
		"valid_delivery_requirements",
		"cross join stage_catalog",
		"count(requirement_stage_sample.requirement_id) as cnt",
		"avg(requirement_stage_sample.dwell_seconds)",
		"stage_catalog(stage_order, node_code)",
		"delivery_started_at",
		"effective_stage_end",
		"lag(monotonic_stage_end) over (partition by requirement_id order by stage_order)",
		"greatest(0, extract(epoch from (stage_end - stage_start)))",
		"least(greatest(0, extract(epoch from (stage_end - stage_start))), coalesce(node_execution.execution_seconds, 0))",
		"greatest(0, extract(epoch from (stage_end - stage_start))) - least",
		"sum(case\n\t\t\t\twhen n.started_at is null or n.completed_at is null or n.completed_at <= n.started_at then 0",
		"avg(requirement_stage_sample.execution_seconds)",
		"avg(requirement_stage_sample.waiting_seconds)",
		"count(valid_requirement.id) as scope_count",
	}
	for _, fragment := range expectedFragments {
		if !strings.Contains(query, fragment) {
			t.Fatalf("node dwell query should contain %q", fragment)
		}
	}
	if !strings.Contains(query, ") = 'product'") {
		t.Fatal("stage dwell query must be limited to product requirements")
	}
	if strings.Contains(query, "avg(extract(epoch from (n.completed_at - n.started_at)))") {
		t.Fatal("node dwell average must be based on additive delivery intervals, not raw node execution intervals")
	}
	if !strings.Contains(query, "rows between unbounded preceding and 1 preceding") ||
		!strings.Contains(query, "when stage_order = (select max(stage_order) from stage_catalog) then requirement_completed_at") {
		t.Fatal("missing stages must keep the preceding boundary and the final stage must reach requirement completion")
	}
	if strings.Contains(query, metricsExcludedTestSpaceID) {
		t.Fatal("node dwell query must rely on the shared metrics filter instead of always excluding the test space")
	}
}

func TestNodeDwellLatestQueriesUseExplicitDevelopmentAndTestingPredecessors(t *testing.T) {
	queries := map[string]string{
		"details": nodeDwellDetailsQuery("r.deleted_at is null", "development", "included", "latest", 1, true, metricsPage{Limit: 10}),
	}

	for name, query := range queries {
		for _, fragment := range []string{
			"coalesce(stage_completion.ui_design_completed_at, stage_completion.solution_design_completed_at, ordered_node.adjacent_previous_completed_at)",
			"then stage_completion.development_completed_at",
			"as previous_completed_at",
			"as stage_completion_rank",
			"ordered_node.stage_completion_rank = 1",
		} {
			if !strings.Contains(query, fragment) {
				t.Fatalf("%s node dwell query should contain %q", name, fragment)
			}
		}
	}
}

func TestNodeDwellAdditiveDetailsUseTheSameStageSamplesAsAggregate(t *testing.T) {
	query := nodeDwellAdditiveDetailsQuery("r.deleted_at is null", "development", 2, true, metricsPage{Limit: 10, Offset: 20})
	for _, fragment := range []string{
		"from valid_delivery_requirements r",
		"join requirement_stage_samples sample",
		"sample.previous_node_completed_at",
		"sample.node_completed_at",
		"true as included",
		"limit 10 offset 20",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("additive node dwell details should contain %q", fragment)
		}
	}
}

func TestDeliveryStageOutlierCohortUsesTheSameExplicitPredecessors(t *testing.T) {
	query := nodeDwellDetailsQuery("r.deleted_at is null", "development", "included", "latest", 1, true, metricsPage{Limit: 10})

	for _, fragment := range []string{
		"delivery_stage_completion",
		"coalesce(delivery_stage_completion.ui_design_completed_at, delivery_stage_completion.solution_design_completed_at, ordered_delivery_node.adjacent_previous_completed_at)",
		"then delivery_stage_completion.development_completed_at",
		"ordered_delivery_node.stage_completion_rank = 1",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("delivery outlier cohort should contain %q", fragment)
		}
	}
}

func TestNodeDwellAggregateQueryUsesDeliveryCycleOutlierCohort(t *testing.T) {
	query := nodeDwellAggregateQuery("r.deleted_at is null", true)

	for _, fragment := range []string{
		"abnormal_delivery_stage_waits",
		"between 8640 and 2678400",
		"> interval '31 days'",
		"where abnormal_wait.requirement_id = r.id",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("node dwell query should reuse delivery-cycle cohort condition %q", fragment)
		}
	}
}

func TestNodeDwellAggregateQueryKeepsNodeOutliersWhenExclusionIsDisabled(t *testing.T) {
	query := nodeDwellAggregateQuery("r.deleted_at is null", false)

	if strings.Contains(query, "requirement_stage_sample.dwell_seconds >= 8640 and requirement_stage_sample.waiting_seconds <= 2678400") {
		t.Fatal("additive node dwell must not drop individual stages, otherwise stage averages cannot add back to delivery cycle")
	}
}

func TestNodeDwellLegacyAggregateQueryUsesNodeExecutionInterval(t *testing.T) {
	query := nodeDwellLegacyAggregateQuery("r.deleted_at is null", false)

	for _, fragment := range []string{
		"extract(epoch from (n.completed_at - n.started_at))",
		"n.started_at is not null and n.completed_at is not null",
		"n.completed_at > n.started_at",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("legacy node dwell query should contain %q", fragment)
		}
	}
	if strings.Contains(query, "lag(n.completed_at)") {
		t.Fatal("legacy node dwell query must not use the latest adjacent-completion metric")
	}
}

func TestNodeDwellAggregateQueriesExposeScopeCounts(t *testing.T) {
	latest := nodeDwellAggregateQuery("r.deleted_at is null", true)
	legacy := nodeDwellLegacyAggregateQuery("r.deleted_at is null", true)

	for name, query := range map[string]string{"latest": latest, "legacy": legacy} {
		for _, fragment := range []string{
			"scope_count",
			"excluded_count",
		} {
			if !strings.Contains(query, fragment) {
				t.Fatalf("%s node dwell query should expose %q", name, fragment)
			}
		}
	}
}

func TestNodeDwellDetailsQueryClassifiesLatestSamples(t *testing.T) {
	query := nodeDwellDetailsQuery("r.deleted_at is null", "solution_design", "excluded", "latest", 1, true, metricsPage{Limit: 10, Offset: 20})

	for _, fragment := range []string{
		"valid_delivery_requirements",
		"requirement_stage_samples",
		"min(previous_completed_at) as previous_node_completed_at",
		"min(started_at) as node_started_at",
		"max(completed_at) as node_completed_at",
		"requirement_stage_sample.node_code = $1",
		"node_missing_or_incomplete",
		"node_dwell_too_short",
		"node_wait_too_long",
		"where not included",
		"count(*) over() as total_count",
		"limit 10 offset 20",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("latest node dwell details query should contain %q", fragment)
		}
	}
}

func TestNodeDwellLegacyDetailsExposeNodeStartAndCompletionTimes(t *testing.T) {
	query := nodeDwellDetailsQuery("r.deleted_at is null", "testing", "included", "legacy", 1, false, metricsPage{Limit: 10})

	for _, fragment := range []string{
		"min(started_at) as node_started_at",
		"max(completed_at) as node_completed_at",
		"null::timestamptz as previous_node_completed_at",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("legacy node details should contain %q", fragment)
		}
	}
}

func TestNodeDwellDetailsQuerySupportsAllScopesAndLegacyMode(t *testing.T) {
	for _, scope := range []string{"all", "included", "excluded"} {
		query := nodeDwellDetailsQuery("r.deleted_at is null", "testing", scope, "legacy", 3, false, metricsPage{Limit: 25})
		if !strings.Contains(query, "extract(epoch from (n.completed_at - n.started_at))") {
			t.Fatalf("legacy details must use execution interval for scope %s", scope)
		}
		if !strings.Contains(query, "requirement_stage_sample.node_code = $3") {
			t.Fatalf("legacy details should bind node code for scope %s", scope)
		}
	}
}

func TestDeliveryCycleQueriesUseInclusiveScheduleDaysAndActualCycleEnd(t *testing.T) {
	queries := map[string]string{
		"segments":   deliveryCycleSegmentsQuery("r.deleted_at is null", true),
		"details":    deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, true, metricsPage{Limit: 10}),
		"exclusions": deliveryCycleExclusionsQuery("r.deleted_at is null", true, metricsPage{Limit: 10}),
	}
	for name, query := range queries {
		for _, fragment := range []string{
			"generate_series(wi.planned_start_at::date, wi.planned_end_at::date, interval '1 day')",
			"wi.planned_end_at::date >= wi.planned_start_at::date",
		} {
			if !strings.Contains(query, fragment) {
				t.Fatalf("%s query should contain %q", name, fragment)
			}
		}
		if strings.Contains(query, "wi.planned_end_at::date - 1") {
			t.Fatalf("%s query must include the planned end date", name)
		}
	}
	if query := queries["details"]; !strings.Contains(query, "r.completed_at as completed_at") {
		t.Fatal("delivery details must display the same cycle endpoint used by delivery_days")
	}
}

func TestDeliveryCycleExclusionsDoNotPresentPartialProgressAsDeliveryCycle(t *testing.T) {
	query := deliveryCycleExclusionsQuery("r.deleted_at is null", true, metricsPage{Limit: 10})

	if !strings.Contains(query, "when r.status = 'DONE' and r.completed_at is not null then") {
		t.Fatal("excluded incomplete requirements must not expose partial progress as a completed delivery cycle")
	}
	if !strings.Contains(query, "else null") {
		t.Fatal("excluded incomplete requirements should have null delivery days and finish time")
	}
}

func TestDeliveryCycleBoundsHaveOneCanonicalDefinition(t *testing.T) {
	condition := deliveryCycleBoundsCondition()
	if !strings.Contains(condition, "between 8640 and 2678400") {
		t.Fatalf("unexpected delivery-cycle bounds: %q", condition)
	}
}

func TestDeliveryCycleQueriesExcludeRequirementsWithCoreStageWaitOver31Days(t *testing.T) {
	queries := map[string]string{
		"segments":     deliveryCycleSegmentsQuery("r.deleted_at is null", true),
		"roles":        deliveryCycleRoleSegmentsQuery("r.deleted_at is null", true),
		"priorities":   deliveryCyclePrioritySegmentsQuery("r.deleted_at is null", true),
		"complexities": deliveryCycleComplexitySegmentsQuery("r.deleted_at is null", true),
		"details":      deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, true, metricsPage{Limit: 10}),
		"exclusions":   deliveryCycleExclusionsQuery("r.deleted_at is null", true, metricsPage{Limit: 10}),
		"business":     businessDeliveryAggregateQuery("r.deleted_at is null", "r.deleted_at is null", "true", true),
	}

	for name, query := range queries {
		for _, fragment := range []string{
			"lag(n.completed_at) over",
			"abnormal_delivery_stage_waits",
			"> interval '31 days'",
		} {
			if !strings.Contains(query, fragment) {
				t.Fatalf("%s query should contain %q", name, fragment)
			}
		}
	}

	if query := queries["exclusions"]; !strings.Contains(query, "then 'stage_wait_too_long'") {
		t.Fatal("delivery exclusions should identify the 31-day stage-wait reason")
	}
}

func TestDeliveryCyclePrioritySegmentsGroupByNormalizedPriority(t *testing.T) {
	query := deliveryCyclePrioritySegmentsQuery("r.deleted_at is null", true)
	for _, fragment := range []string{
		"coalesce(nullif(upper(trim(r.priority)), ''), '未设置') as segment",
		"group by segment",
		"when 'P0' then 0",
		"avg(cycle_seconds)",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("priority delivery query should contain %q", fragment)
		}
	}
}

func TestDeliveryCycleComplexitySegmentsGroupByL1ToL4(t *testing.T) {
	query := deliveryCycleComplexitySegmentsQuery("r.deleted_at is null", true)
	for _, fragment := range []string{
		deliveryComplexityExpr + " as segment",
		"upper(trim(r.info_review_complexity)) in ('L1', 'L2', 'L3', 'L4')",
		"group by segment",
		"when 'L1' then 1",
		"when 'L4' then 4",
		"avg(cycle_seconds)",
		"abnormal_delivery_stage_waits",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("complexity delivery query should contain %q", fragment)
		}
	}
}

func TestDeliveryCycleDetailsFilterByL1ToL4Complexity(t *testing.T) {
	query := deliveryCycleDetailsQuery("r.deleted_at is null", "L3", 1, true, metricsPage{Limit: 10})

	if !strings.Contains(query, deliveryComplexityExpr+" as segment") {
		t.Fatal("L1-L4 delivery details should use the confirmed requirement classification")
	}
	if !strings.Contains(query, "where segment = $1") {
		t.Fatal("L1-L4 delivery details should filter by the requested segment")
	}
}

func TestDeliveryCycleDetailsFilterByPriority(t *testing.T) {
	for _, segment := range []string{"P0", "P4", "未设置"} {
		query := deliveryCycleDetailsQuery("r.deleted_at is null", segment, 1, true, metricsPage{Limit: 10})
		if !strings.Contains(query, "coalesce(nullif(upper(trim(r.priority)), ''), '未设置') as segment") {
			t.Fatalf("%s delivery details should use normalized requirement priority", segment)
		}
		if !strings.Contains(query, "where segment = $1") {
			t.Fatalf("%s delivery details should filter by the requested segment", segment)
		}
	}
}

func TestNormalizeDeliveryCycleSegmentSupportsPriority(t *testing.T) {
	for input, want := range map[string]string{
		"p0":   "P0",
		" P4 ": "P4",
		"未设置":  "未设置",
	} {
		if got := normalizeDeliveryCycleSegment(input); got != want {
			t.Fatalf("normalizeDeliveryCycleSegment(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDeliveryCycleQueriesKeepStageWaitsWhenOutlierExclusionIsDisabled(t *testing.T) {
	query := deliveryCycleSegmentsQuery("r.deleted_at is null", false)
	if strings.Contains(query, "abnormal_delivery_stage_waits") || strings.Contains(query, "interval '31 days'") {
		t.Fatal("stage-wait filtering must follow the delivery outlier switch")
	}
}

func TestMetricsOtherTaskCountKeepsStatusDistributionEqualToTotal(t *testing.T) {
	if got := metricsOtherTaskCount(12, 4, 2, 1, 1, 1); got != 3 {
		t.Fatalf("other task count = %d, want 3", got)
	}
	if got := metricsOtherTaskCount(1, 2); got != 0 {
		t.Fatalf("negative other task count should clamp to zero, got %d", got)
	}
}

func TestBusinessDeliveryQueryRestrictsRowsToSelectedBusinessScope(t *testing.T) {
	condition := `(bs.business_id = $1
		or bs.parent_business_id = $1
		or (bs.level = 'parent' and bs.business_id = (
			select coalesce(scope_business.parent_id, scope_business.id)::text
			from business scope_business
			where scope_business.id::text = $1 and scope_business.deleted_at is null
		)))`
	query := businessDeliveryAggregateQuery("r.deleted_at is null", "r.deleted_at is null", condition, true)

	if !strings.Contains(query, "where ("+condition+") and ") {
		t.Fatalf("business delivery rows should stay inside the selected parent/child scope, got %q", query)
	}
	if !strings.Contains(query, "coalesce(scope_business.parent_id, scope_business.id)") {
		t.Fatal("selecting a child business should retain its parent row so the hierarchical response is not empty")
	}
}

func TestBusinessDeliveryRequirementDetailsMatchAggregateBusinessScope(t *testing.T) {
	query := businessDeliveryRequirementDetailsQuery(
		"r.deleted_at is null and r.project_id = $1",
		"$2",
		"all",
		metricsPage{Limit: 10, Offset: 20},
	)

	for _, fragment := range []string{
		"join business_scope selected_business",
		"selected_business.business_id = $2",
		"left join projects owner_project on owner_project.id = br.project_id",
		"b.id = coalesce(br.lead_business_id, owner_project.lead_business_id)",
		"'__UNASSIGNED__' as business_id",
		"when r.status = 'DONE' and r.completed_at is null",
		"order by has_data_issue desc",
		"limit 10 offset 20",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("business delivery detail query should contain %q, got %q", fragment, query)
		}
	}
	if strings.Contains(query, "requirement_business") {
		t.Fatal("business delivery details must not attribute requirements to collaboration businesses")
	}
}

func TestBusinessDeliveryAggregateUsesSingleLeadBusinessOwnership(t *testing.T) {
	query := businessDeliveryAggregateQuery("r.deleted_at is null", "r.deleted_at is null", "true", true)

	for _, fragment := range []string{
		"left join projects owner_project on owner_project.id = br.project_id",
		"b.id = coalesce(br.lead_business_id, owner_project.lead_business_id)",
		"'__UNASSIGNED__' as business_id",
		"'未归属' as business_name",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("business delivery aggregate should use single lead-business ownership via %q, got %q", fragment, query)
		}
	}
	if strings.Contains(query, "requirement_business") {
		t.Fatal("business delivery aggregate must not attribute requirements to collaboration businesses")
	}
}

func TestMetricsBusinessFilterUsesSingleLeadBusinessOwnership(t *testing.T) {
	filter := metricsFilter{BusinessID: "business-1"}
	query, _ := filter.baseWhere(1)

	for _, fragment := range []string{
		"r.lead_business_id",
		"owner_project.lead_business_id",
		"coalesce",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("business filter should use lead-business ownership via %q, got %q", fragment, query)
		}
	}
	if strings.Contains(query, "requirement_business") || strings.Contains(query, "fallback_project.business_id") {
		t.Fatalf("business filter must exclude initiator and collaboration business ownership, got %q", query)
	}
	if strings.Contains(query, "bscope.status = 'ACTIVE'") {
		t.Fatalf("business filter must retain non-deleted child ownership regardless of active status, got %q", query)
	}
}

func TestMetricsBusinessFilterSupportsUnassignedOwnership(t *testing.T) {
	filter := metricsFilter{BusinessID: metricsUnassignedBusinessID}
	query, _ := filter.baseWhere(1)

	for _, fragment := range []string{
		"not exists",
		"ownership_business.id = coalesce(r.lead_business_id, owner_project.lead_business_id)",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("unassigned business filter should detect missing valid ownership via %q, got %q", fragment, query)
		}
	}
}

func TestDeliveryDrilldownsDisplayTheSameLeadBusinessOwnership(t *testing.T) {
	queries := map[string]string{
		"valid samples": deliveryCycleDetailsQuery("r.deleted_at is null", "all", 1, true, metricsPage{Limit: 10}),
		"exclusions":    deliveryCycleExclusionsQuery("r.deleted_at is null", true, metricsPage{Limit: 10}),
	}
	for name, query := range queries {
		if !strings.Contains(query, "b.id = coalesce(r.lead_business_id, p.lead_business_id)") {
			t.Fatalf("%s should display the same lead-business ownership as its filter, got %q", name, query)
		}
		if strings.Contains(query, "b.id = r.business_id") {
			t.Fatalf("%s must not display the initiator business as delivery ownership, got %q", name, query)
		}
	}
}

func TestBusinessDeliveryRequirementDetailsCompletedScopeMatchesProgressNumerator(t *testing.T) {
	query := businessDeliveryRequirementDetailsQuery(
		"r.deleted_at is null",
		"$1",
		"completed",
		metricsPage{Limit: 10},
	)

	if !strings.Contains(query, "r.status = 'DONE' and r.completed_at is not null") {
		t.Fatalf("completed scope must use the same completed requirement definition as the aggregate, got %q", query)
	}
}

func TestMetricsTimePreservesExplicitOffsets(t *testing.T) {
	for _, raw := range []string{"2026-09-01T00:00:00+08:00", "2026-09-01T00:00:00Z", "2026-09-01T00:00:00-05:00"} {
		expected, _ := time.Parse(time.RFC3339, raw)
		for _, upper := range []bool{false, true} {
			got, ok := parseMetricsTime(raw, upper)
			if !ok || !got.Equal(expected) {
				t.Fatalf("%s upper=%v got=%v", raw, upper, got)
			}
		}
	}
}
