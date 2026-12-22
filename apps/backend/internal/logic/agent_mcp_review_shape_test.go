package logic

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/review"
)

func qualityViewFixture() *review.QualityReviewViewResponse {
	score := 62
	return &review.QualityReviewViewResponse{
		WorkItemID:     "wi-review-1",
		ReviewType:     review.TypeRequirementQuality,
		Status:         "pending_actions",
		CycleID:        "cycle-1",
		CurrentRoundID: "round-1",
		CurrentRoundNo: 2,
		WorkingArtifact: &review.QualityArtifactRef{
			ArtifactID: "art-1",
			Checksum:   "sha256-abc",
		},
		Review: &review.QualityAIResult{
			Score: &review.QualityScore{Percentage: score},
			Findings: []review.QualityFinding{
				{
					ID: "f-1", Title: "验收标准缺失", Severity: "major",
					LocationLabel: "§3 验收标准", Suggestion: "补齐可验证的验收条件",
					Status:    "pending",
					WritePlan: review.QualityWritePlan{Mode: review.QualityWriteStructured, Changes: []review.QualityPatchChange{{ChangeID: "c-1"}}},
				},
				{
					ID: "f-2", Title: "术语不一致", Severity: "minor",
					Status:    "pending",
					WritePlan: review.QualityWritePlan{Mode: "manual"},
				},
			},
		},
		Resolutions: []review.QualityResolution{
			{FindingID: "f-2", Action: review.QualityResolutionNotApplicable},
		},
	}
}

// PRD 验收 18：review.get 绝不能把乐观锁四字段交出去。
//
// 它们是人工前端用的，模型既猜不出也不该拿——一旦出现在返回体里，模型下一步就会试着
// 把它们回填进写请求，而它们每轮都在变，抄过去就是抄旧的。这正是本子需求要消掉的东西。
func TestAgentReviewViewNeverLeaksMutationGuard(t *testing.T) {
	t.Parallel()
	encoded, err := json.Marshal(shapeAgentQualityReview(qualityViewFixture()))
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, forbidden := range []string{
		"cycleId", "cycle_id", "roundId", "round_id",
		"expectedArtifactId", "expected_artifact_id",
		"expectedChecksum", "expected_checksum",
		"sha256-abc", "art-1", "cycle-1", "round-1",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("审查返回体泄露了乐观锁线索 %q：%s", forbidden, body)
		}
	}
}

func TestAgentQualityReviewShape(t *testing.T) {
	t.Parallel()
	shaped := shapeAgentQualityReview(qualityViewFixture())

	if shaped.Kind != "quality" || shaped.WorkItemID != "wi-review-1" {
		t.Fatalf("kind/work_item 错：%+v", shaped)
	}
	if shaped.Round.RoundNo != 2 || shaped.Round.Score == nil || *shaped.Round.Score != 62 {
		t.Fatalf("轮次信息错：%+v", shaped.Round)
	}
	if shaped.Round.StatusLabel == "" {
		t.Fatalf("状态必须带中文标签：%+v", shaped.Round)
	}
	if len(shaped.Findings) != 2 {
		t.Fatalf("findings 数量错：%+v", shaped.Findings)
	}
	// write_mode 要如实给出：只有结构化补丁能被 apply_finding 应用，
	// 先告诉模型好过让它试一次再吃 409。
	if shaped.Findings[0].WriteMode != review.QualityWriteStructured {
		t.Fatalf("第一条应当是结构化补丁：%+v", shaped.Findings[0])
	}
	// 已经处理过的那条要标出来，否则模型会再处理一遍。
	if shaped.Findings[1].Status != "resolved" || shaped.Findings[1].ResolvedAs == "" {
		t.Fatalf("已处理的问题项没标出来：%+v", shaped.Findings[1])
	}
}

// 信息审查摊成逐字段的检查项：AI 对该字段有意见就是没过，意见本身就是 message。
func TestAgentInfoReviewShapeFlattensFieldReasons(t *testing.T) {
	t.Parallel()
	shaped := shapeAgentInfoReview("wi-info-1", &review.CurrentReviewResponse{
		ReviewStatus: "pending",
		CurrentRound: &review.ReviewRoundResponse{RoundNo: 1},
		AISuggestion: &review.AISuggestionResponse{
			Reasons: review.ReviewSuggestionReasons{
				Title:       "标题没体现出用户价值",
				Description: "",
			},
		},
	})

	if shaped.Kind != "info" || len(shaped.Items) != 6 {
		t.Fatalf("信息审查形状错：%+v", shaped)
	}
	byItem := map[string]bool{}
	for _, item := range shaped.Items {
		byItem[item.Item] = item.Passed
	}
	if byItem["title"] {
		t.Fatalf("AI 有意见的字段应当算没过：%+v", shaped.Items)
	}
	if !byItem["description"] {
		t.Fatalf("AI 没意见的字段应当算通过：%+v", shaped.Items)
	}
	// 信息审查没有 findings，但字段要给空数组而不是 null。
	if shaped.Findings == nil {
		t.Fatal("findings 必须是空数组而不是 null")
	}
}

// guard 由服务端从刚读到的视图现算——这是 E 的核心：模型不传、也传不了。
func TestAgentQualityGuardIsComputedFromTheSameRead(t *testing.T) {
	t.Parallel()
	guard := agentQualityGuard(qualityViewFixture())
	if guard.CycleID != "cycle-1" || guard.RoundID != "round-1" ||
		guard.ExpectedArtifactID != "art-1" || guard.ExpectedChecksum != "sha256-abc" {
		t.Fatalf("guard 现算错误：%+v", guard)
	}
	// 没有可改产物时四字段留空，交给人工那套 logic 去拒——
	// 不在这里自己造一个假的守卫值。
	empty := agentQualityGuard(&review.QualityReviewViewResponse{})
	if empty.ExpectedArtifactID != "" || empty.ExpectedChecksum != "" {
		t.Fatalf("无产物时不该编造 guard：%+v", empty)
	}
}

// 轮次或产物在读与写之间变了，人工路径抛 QUALITY_SUBMIT_STALE，
// 这里必须翻成 Agent 契约里的 REVIEW_STALE，模型才知道该重新 get 再来一次。
func TestAgentReviewErrorMapsStaleRound(t *testing.T) {
	t.Parallel()
	stale := review.NewError(409, "QUALITY_SUBMIT_STALE", "审查轮次或最终产物已发生变化，请刷新", true)
	if !errors.Is(agentReviewError(stale), ErrAgentReviewStale) {
		t.Fatal("QUALITY_SUBMIT_STALE 应当映射成 REVIEW_STALE")
	}
	// 其它错误原样透传，不要一股脑吞成 stale。
	other := review.NewError(409, "QUALITY_WRITE_MODE_MISMATCH", "该问题不支持结构化写入", false)
	if errors.Is(agentReviewError(other), ErrAgentReviewStale) {
		t.Fatal("只有轮次失配才是 REVIEW_STALE")
	}
}

// 幂等：已经处理过的 finding 不重复写第二遍。
func TestAgentResolvedFindingDetectsRepeatWork(t *testing.T) {
	t.Parallel()
	view := qualityViewFixture()
	if agentResolvedFinding(view, "f-2") == "" {
		t.Fatal("f-2 已被标记不适用，应当认得出来")
	}
	if agentResolvedFinding(view, "f-1") != "" {
		t.Fatal("f-1 还没处理过")
	}
}

// 补丁只来自审查阶段算好的 writePlan，不由模型构造——让模型自己拼 changes[]
// 等于让它自由改写 PRD 正文。
func TestAgentFindingWritePlanChangesComeFromTheReview(t *testing.T) {
	t.Parallel()
	changes, err := agentFindingWritePlanChanges(qualityViewFixture(), "f-1")
	if err != nil || len(changes) != 1 || changes[0].ChangeID != "c-1" {
		t.Fatalf("补丁应当原样取自 writePlan：%v %v", changes, err)
	}
	if _, err := agentFindingWritePlanChanges(qualityViewFixture(), "f-missing"); err == nil {
		t.Fatal("不存在的 finding 应当报错")
	}
}

// 两个新错误码的 HTTP 映射：REVIEW_STALE 是 409（重读一次再来是有意义的），
// NOT_A_REVIEW_WORK_ITEM 是 422（工作项存在也看得见，只是它压根不是审查类工作项——
// 回 404 会让模型以为 ID 抄错，然后一遍遍换 ID 重试）。
func TestAgentReviewErrorClassification(t *testing.T) {
	t.Parallel()
	if got := ClassifyAgentMCPError(ErrAgentReviewStale); got.Status != 409 || got.Code != "REVIEW_STALE" {
		t.Fatalf("REVIEW_STALE 分类错：%+v", got)
	}
	if got := ClassifyAgentMCPError(ErrAgentNotAReviewWorkItem); got.Status != 422 || got.Code != "NOT_A_REVIEW_WORK_ITEM" {
		t.Fatalf("NOT_A_REVIEW_WORK_ITEM 分类错：%+v", got)
	}
}

// 错误必须带上"下一步该做什么"。2026-09-14 pre 实测：review.act 传一个对不上的
// finding_id，模型拿到的只有 "agent request validation failed"——它无从判断是入参
// 拼错了、轮次过期了还是这条压根不存在，只会换个 id 盲目重试。这与子需求 A 要治的
// 是同一类病（那边是"拿错对象种类却报 OBJECT_NOT_FOUND"）。
//
// 这里钉住的是**信息量**不是措辞：断言错误里要出现能让模型改对的关键词，
// 允许后续调整具体文案。
func TestAgentReviewErrorsCarryActionableDetail(t *testing.T) {
	view := qualityViewFixture()

	t.Run("finding 不在本轮时说清该重新 review.get", func(t *testing.T) {
		_, err := agentFindingWritePlanChanges(view, "f-does-not-exist")
		if err == nil {
			t.Fatal("期望报错，实际为 nil")
		}
		if !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("错误类别应仍是 ErrAgentValidation，实际 %v", err)
		}
		message := err.Error()
		for _, want := range []string{"f-does-not-exist", "current review round", "codrive.review.get"} {
			if !strings.Contains(message, want) {
				t.Errorf("错误信息缺少 %q，实际：%s", want, message)
			}
		}
	})

	t.Run("还没有审查轮次时说清没东西可操作", func(t *testing.T) {
		empty := &review.QualityReviewViewResponse{WorkItemID: "wi-review-2"}
		_, err := agentFindingWritePlanChanges(empty, "f-1")
		if err == nil {
			t.Fatal("期望报错，实际为 nil")
		}
		if !strings.Contains(err.Error(), "no review round") {
			t.Errorf("错误信息应说明尚无审查轮次，实际：%s", err.Error())
		}
	})
}
