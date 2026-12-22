package handler

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"

	"go.mongodb.org/mongo-driver/bson"
)

func TestQualityReviewWhereUsesReviewCompletionTimeAndIgnoresRequirementStatus(t *testing.T) {
	from := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	where, args := (metricsFilter{RequirementStatus: "completed", From: &from, To: &to}).qualityReviewWhere(1)

	for _, fragment := range []string{"wi.completed_at >= $2", "wi.completed_at < $3"} {
		if !strings.Contains(where, fragment) {
			t.Fatalf("quality review where missing %q: %s", fragment, where)
		}
	}
	for _, fragment := range []string{"r.status", "r.completed_at", "r.created_at"} {
		if strings.Contains(where, fragment) {
			t.Fatalf("quality review where must not depend on %q: %s", fragment, where)
		}
	}
	if len(args) != 3 || args[1] != from || args[2] != to {
		t.Fatalf("quality review args = %#v, want excluded space plus from/to", args)
	}
}

func TestQualityReviewRoundFilterUsesRoundCreationTime(t *testing.T) {
	from := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	filter := qualityReviewRoundFilter([]string{"unit-1"}, &from, &to)

	createdAt, ok := filter["createdAt"].(bson.M)
	if !ok || createdAt["$gte"] != from || createdAt["$lt"] != to {
		t.Fatalf("createdAt filter = %#v, want [%s, %s)", filter["createdAt"], from, to)
	}
	unitIDs, ok := filter["unitId"].(bson.M)
	if !ok || len(unitIDs) != 1 {
		t.Fatalf("unitId filter = %#v, want all rounds for selected units", filter["unitId"])
	}
	if _, currentRoundOnly := filter["roundId"]; currentRoundOnly {
		t.Fatalf("round filter must not be limited to current round ids: %#v", filter)
	}
}

func TestQualityReviewDurationQueryUsesCompletedQualityReviewWorkItemsAndP95(t *testing.T) {
	query := qualityReviewDurationQuery("r.deleted_at is null", "$2")
	for _, fragment := range []string{
		"join requirements r on r.id::text = wi.requirement_id::text",
		"wi.extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW'",
		"wi.status = 'completed'",
		"wi.started_at is not null",
		"wi.completed_at is not null",
		"percentile_cont(0.5)",
		"percentile_cont(0.95)",
		"not (wi.id::text = any($2::text[]))",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("quality review duration query missing %q:\n%s", fragment, query)
		}
	}
}

func TestQualityReviewAutoPassFilterOnlySelectsCompletedAutoPassUnits(t *testing.T) {
	filter := qualityReviewAutoPassFilter()
	if filter["status"] != review.QualityPassed {
		t.Fatalf("status = %#v, want passed", filter["status"])
	}
	autoPass, ok := filter["autoPassReason"].(bson.M)
	if !ok || autoPass["$nin"] == nil {
		t.Fatalf("autoPassReason filter = %#v, want non-empty reasons", filter["autoPassReason"])
	}
}

func TestSummarizeQualityReviewRoundsCalculatesAdoptionAndCheckItemDistribution(t *testing.T) {
	rounds := []review.QualityReviewRound{{
		AIResult: review.QualityAIResult{Findings: []review.QualityFinding{
			{ID: "pd-1", Role: "PD", Status: review.QualityFindingPending},
			{ID: "rd-1", Role: "RD", Status: review.QualityFindingPending},
			{ID: "qc-1", Role: "QC", Status: review.QualityFindingPending},
			{ID: "design-1", Role: "DESIGN", Status: review.QualityFindingPending},
			{ID: "noise", Role: "PD", Status: review.QualityFindingWithdrawnFalsePositive},
		}},
		Resolutions: []review.QualityResolution{
			{FindingID: "pd-1", Action: review.QualityResolutionApplied},
			{FindingID: "rd-1", Action: review.QualityResolutionNotApplicable},
		},
	}}

	got := summarizeQualityReviewRounds(rounds)
	if !got.AIMetricsAvailable {
		t.Fatal("AI metrics must be marked available after Mongo rounds are summarized")
	}
	if got.SuggestionAdoption.Total != 5 || got.SuggestionAdoption.Valid != 3 || got.SuggestionAdoption.Adopted != 1 || got.SuggestionAdoption.AdoptionRate != rate(1, 3) {
		t.Fatalf("unexpected suggestion adoption: %+v", got.SuggestionAdoption)
	}
	if len(got.CheckItemDistribution) != 3 {
		t.Fatalf("distribution len = %d, want 3: %+v", len(got.CheckItemDistribution), got.CheckItemDistribution)
	}
	if got.CheckItemDistribution[0].Type != "PD" || got.CheckItemDistribution[0].Count != 1 || got.CheckItemDistribution[0].Rate != rate(1, 3) {
		t.Fatalf("unexpected first distribution item: %+v", got.CheckItemDistribution[0])
	}
	if got.CheckItemDistribution[1].Type != "QC" || got.CheckItemDistribution[1].Count != 1 || got.CheckItemDistribution[1].Rate != rate(1, 3) {
		t.Fatalf("unexpected second distribution item: %+v", got.CheckItemDistribution[1])
	}
	if got.CheckItemDistribution[2].Type != "DESIGN" || got.CheckItemDistribution[2].Label != "设计完整性" || got.CheckItemDistribution[2].Count != 1 || got.CheckItemDistribution[2].Rate != rate(1, 3) {
		t.Fatalf("unexpected DESIGN distribution item: %+v", got.CheckItemDistribution[2])
	}
}

func TestQualityReviewMetricsContractMarksMissingMongoUnavailable(t *testing.T) {
	payload, err := json.Marshal(metricsOverviewResp{QualityReview: qualityReviewMetricsDTO{CheckItemDistribution: []qualityCheckItemDistributionDTO{}}})
	if err != nil {
		t.Fatalf("marshal metrics response: %v", err)
	}
	if !strings.Contains(string(payload), `"aiMetricsAvailable":false`) {
		t.Fatalf("missing Mongo must be visible in response contract: %s", payload)
	}
}

func TestQualityReviewMetricsContractMarksSuccessfulMongoSummaryAvailable(t *testing.T) {
	summary := summarizeQualityReviewRounds(nil)
	response := metricsOverviewResp{QualityReview: qualityReviewMetricsDTO{
		AIMetricsAvailable:    summary.AIMetricsAvailable,
		SuggestionAdoption:    summary.SuggestionAdoption,
		CheckItemDistribution: summary.CheckItemDistribution,
	}}
	payload, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("marshal metrics response: %v", err)
	}
	if !strings.Contains(string(payload), `"aiMetricsAvailable":true`) {
		t.Fatalf("successful Mongo summary must be visible as available: %s", payload)
	}
}

func TestQualityReviewDurationDetailsQueryUsesTheOverviewScope(t *testing.T) {
	query := qualityReviewDurationDetailsQuery("r.deleted_at is null", metricsPage{Limit: 10, Offset: 20}, "$2")
	for _, fragment := range []string{
		"wi.id::text as work_item_id",
		"extract(epoch from (wi.completed_at - wi.started_at)) as duration_seconds",
		"count(*) over() as total_count",
		"REQUIREMENT_QUALITY_REVIEW",
		"not (wi.id::text = any($2::text[]))",
		"order by duration_seconds desc",
		"limit 10 offset 20",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("duration details query missing %q:\n%s", fragment, query)
		}
	}
}

func TestBuildQualityReviewFindingDetailsExplainsAdoptionAndFiltersType(t *testing.T) {
	reason := "本需求不涉及该质量标准"
	rounds := []review.QualityReviewRound{{
		RoundID: "round-1", UnitID: "unit-1", RoundNo: 2,
		CreatedAt: time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC),
		AIResult: review.QualityAIResult{Findings: []review.QualityFinding{
			{ID: "design-1", Title: "缺少交互说明", Role: "DESIGN", Status: review.QualityFindingPending, Suggestion: "补充交互"},
			{ID: "pd-1", Title: "误报", Role: "PD", Status: review.QualityFindingWithdrawnFalsePositive},
		}},
		Resolutions: []review.QualityResolution{
			{FindingID: "design-1", Action: review.QualityResolutionApplied},
			{FindingID: "pd-1", Action: review.QualityResolutionNotApplicable, Reason: "旧理由"},
			{FindingID: "pd-1", Action: review.QualityResolutionNotApplicable, Reason: reason},
		},
	}}
	units := map[string]qualityReviewDetailUnit{"unit-1": {RequirementID: "req-1", ReviewWorkItemID: "work-1"}}
	requirements := map[string]qualityReviewRequirementDetail{"req-1": {RequirementID: "req-1", RequirementNo: "REQ-1", Title: "测试需求"}}

	all := buildQualityReviewFindingDetails(rounds, units, requirements, "suggestion", "")
	if len(all) != 2 || !all[0].Valid || !all[0].Adopted || all[0].Action != review.QualityResolutionApplied {
		t.Fatalf("unexpected adoption details: %+v", all)
	}
	if all[1].Valid || all[1].ExclusionReason != "误报" {
		t.Fatalf("invalid finding must explain its exclusion: %+v", all[1])
	}
	if all[1].ResolutionReason != reason {
		t.Fatalf("not-adopted finding reason = %q, want %q", all[1].ResolutionReason, reason)
	}
	payload, err := json.Marshal(all[1])
	if err != nil || !strings.Contains(string(payload), `"resolutionReason":"本需求不涉及该质量标准"`) {
		t.Fatalf("resolution reason missing from API contract: payload=%s err=%v", payload, err)
	}

	design := buildQualityReviewFindingDetails(rounds, units, requirements, "check_item", "DESIGN")
	if len(design) != 1 || design[0].ItemType != "DESIGN" || design[0].ItemLabel != "设计完整性" {
		t.Fatalf("unexpected DESIGN details: %+v", design)
	}
}
