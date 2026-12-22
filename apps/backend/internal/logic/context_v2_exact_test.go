package logic

import (
	"sort"
	"strings"
	"testing"
)

func TestContextV2HardExactCandidateGate(t *testing.T) {
	t.Parallel()

	query := "MCPPROD_20260901_P02_DOCX_001_MIDDLE"
	matching := contextV2Candidate{
		Title:   "MCPPROD_20260901_P02_DOCX_001.docx",
		Content: "before MCPPROD_20260901_P02_DOCX_001_MIDDLE after",
	}
	unrelated := contextV2Candidate{
		Title:   "corrupted.xmind",
		Content: "MCPPROD 20260901 P02 DOCX 001 but not the complete marker",
	}

	if !contextV2CandidateMatchesHardExact(matching, query) {
		t.Fatal("candidate containing the complete structured marker must pass")
	}
	if contextV2CandidateMatchesHardExact(unrelated, query) {
		t.Fatal("candidate containing only recall tokens must not pass")
	}
}

func TestContextV2NaturalLanguageDoesNotEnableHardGate(t *testing.T) {
	t.Parallel()

	if contextV2QueryRequiresHardExact("评论附件为什么没有被解析") {
		t.Fatal("natural-language query must retain recall results")
	}
}

func TestContextV2PostgresHardExactUsesOnlyCompleteNeedle(t *testing.T) {
	t.Parallel()

	query := "MCPPROD_20260901_P02_DOCX_001_MIDDLE"
	needles := contextV2PostgresSearchNeedles(query, true)
	if len(needles) != 1 || needles[0] != strings.ToLower(query) {
		t.Fatalf("needles = %#v", needles)
	}
}

func TestContextV2NaturalLanguageExactPhraseRanksBeforeRecall(t *testing.T) {
	t.Parallel()

	exact := contextV2Candidate{Content: "评论附件没有进入解析链路", RRFScore: 0.01}
	recall := contextV2Candidate{Content: "评论中的文件可以预览，解析任务稍后执行", RRFScore: 0.99}
	exact.MatchTier = contextV2CandidateMatchTier(exact, "评论附件没有进入解析链路")
	recall.MatchTier = contextV2CandidateMatchTier(recall, "评论附件没有进入解析链路")

	candidates := []contextV2Candidate{recall, exact}
	sort.SliceStable(candidates, func(i, j int) bool {
		return contextV2CandidateRanksBefore(candidates[i], candidates[j])
	})
	if candidates[0].Content != exact.Content {
		t.Fatalf("first candidate = %q, want exact phrase match", candidates[0].Content)
	}
}

func TestContextV2RankAfterIncludesMatchTier(t *testing.T) {
	t.Parallel()

	if contextV2RankAfter(contextV2Candidate{MatchTier: 1, RRFScore: 0.01}, 0, 0.99, "comment\x00a") {
		t.Fatal("exact candidate must not sort after a recall cursor even with a lower fused score")
	}
	if !contextV2RankAfter(contextV2Candidate{MatchTier: 0, RRFScore: 0.99}, 1, 0.01, "comment\x00a") {
		t.Fatal("recall candidate must sort after an exact cursor even with a higher fused score")
	}
}

func TestContextV2MongoQueryPlanUsesRecallCandidatesForQuotedNaturalLanguage(t *testing.T) {
	t.Parallel()

	quoted := contextV2MongoQueryPlan(`"评论附件没有解析"`, "评论 附件 没有 解析", true)
	if !quoted.HardExact || quoted.ExactTerm != "" || quoted.TextSearch != "评论 附件 没有 解析" {
		t.Fatalf("quoted plan = %#v", quoted)
	}
	identifier := contextV2MongoQueryPlan("MCPPROD_20260901_DOCX_001", "mcpprod 20260901 docx 001", true)
	if !identifier.HardExact || identifier.ExactTerm != "mcpprod_20260901_docx_001" || identifier.TextSearch != "" {
		t.Fatalf("identifier plan = %#v", identifier)
	}
}

func TestContextV2ExactStrategyCanFallBackToRecall(t *testing.T) {
	t.Parallel()

	plan := contextV2MongoQueryPlan("MCPPROD_20260901_DOCX_001", "mcpprod 20260901 docx 001", false)
	if plan.HardExact || plan.ExactTerm != "" || plan.TextSearch != "mcpprod 20260901 docx 001" {
		t.Fatalf("disabled Exact plan = %#v", plan)
	}
	needles := contextV2PostgresSearchNeedles("MCPPROD_20260901_DOCX_001", false)
	if len(needles) < 2 {
		t.Fatalf("disabled Exact PostgreSQL needles = %#v, want recall expansion", needles)
	}
}

func TestContextV2SearchQueryHashIncludesExactStrategyToggle(t *testing.T) {
	t.Parallel()

	req := &normalizedContextV2SearchRequest{Query: "marker", Limit: 10}
	recallHash, err := contextV2SearchQueryHash(req, []string{"postgres"}, false)
	if err != nil {
		t.Fatal(err)
	}
	exactHash, err := contextV2SearchQueryHash(req, []string{"postgres"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if recallHash == exactHash {
		t.Fatal("search cursor plan hash must change when Exact strategy toggles")
	}
}
