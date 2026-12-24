package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoPolicyRoleFixture struct {
	SkillPolicy    string            `json:"skill_policy"`
	PromptBindings map[string]string `json:"prompt_bindings"`
}

type abeeTodoPolicyBundleFixture struct {
	Extract abeeTodoPolicyRoleFixture `json:"extract"`
	Review  abeeTodoPolicyRoleFixture `json:"review"`
}

const (
	abeeTodoIdentityPolicyHeader = "按每项行动分别确定负责人，不能为建单猜人或把他人任务改派给作者："
	abeeTodoSharedOwnerReview    = "共同委派候选提供 assignee_refs 时，accept verdict 必须从完整原文独立核实并返回同一组 assignee_refs（顺序可不同），核齐全部执行人并排除cc。缺成员、混入旁观者、没有共同委派或无法确认身份时 defer；不擅自修改候选成员。单人 assignee_ref 旧合同保持，verdict 不添加该单数字段。\n"
)

func validateAbeeTodoBusinessAmbiguityPolicyBundle(bundle abeeTodoPolicyBundleFixture) error {
	roles := []struct {
		name string
		role abeeTodoPolicyRoleFixture
	}{
		{name: "extract", role: bundle.Extract},
		{name: "review", role: bundle.Review},
	}
	var identityPolicy string
	for _, entry := range roles {
		var canonical string
		docs := []struct {
			name string
			body string
		}{
			{name: "system_prompt", body: entry.role.PromptBindings["system_prompt"]},
			{name: "text_system_prompt", body: entry.role.PromptBindings["text_system_prompt"]},
			{name: "skill_policy", body: entry.role.SkillPolicy},
		}
		for _, doc := range docs {
			s := doc.body
			if doc.name != "skill_policy" {
				if !strings.Contains(s, "abee-group-todo-"+entry.name) || !strings.Contains(s, "Skill 为唯一规则来源") {
					return fmt.Errorf("expert does not bind the canonical business policy: %s/%s", entry.name, doc.name)
				}
				s += "\n\n" + entry.role.SkillPolicy
			}
			start := strings.Index(s, abeeTodoIdentityPolicyHeader)
			if start < 0 {
				return fmt.Errorf("bound asset retains a conflicting identity/defer policy: %s/%s", entry.name, doc.name)
			}
			end := strings.Index(s[start:], "\n\n正例：")
			if end < 0 {
				return fmt.Errorf("missing policy boundary: %s/%s", entry.name, doc.name)
			}
			policy := s[start : start+end]
			if entry.name == "review" {
				if strings.Count(policy, abeeTodoSharedOwnerReview) != 1 {
					return fmt.Errorf("review loses independent shared-owner verification: %s/%s", entry.name, doc.name)
				}
				policy = strings.Replace(policy, abeeTodoSharedOwnerReview, "", 1)
			}
			boundary := strings.Index(policy, "已经完整读清")
			if boundary < 0 {
				return fmt.Errorf("missing business ambiguity boundary: %s/%s", entry.name, doc.name)
			}
			if identityPolicy == "" {
				identityPolicy = policy[:boundary]
			}
			if identityPolicy != policy[:boundary] {
				return fmt.Errorf("roles disagree about identity: %s/%s", entry.name, doc.name)
			}
			if entry.name == "extract" && strings.Contains(policy, "coverage.defer / needs_recheck / missing_action") {
				return fmt.Errorf("extract emits reviewer-only coverage: %s/%s", entry.name, doc.name)
			}
			if entry.name == "review" && !strings.Contains(policy, "审查对该候选defer、对已读完整来源checked") {
				return fmt.Errorf("review loses business no-send: %s/%s", entry.name, doc.name)
			}
			if canonical == "" {
				canonical = policy
			}
			if policy != canonical || strings.Contains(s, "资料、话题或身份还需查证用 needs_recheck") {
				return fmt.Errorf("expert and bound skill disagree about normal no-send: %s/%s", entry.name, doc.name)
			}
		}
	}
	return nil
}

func TestTodoExpertAndBoundSkillShareBusinessAmbiguityPolicy(t *testing.T) {
	fixturePath := filepath.Join("testdata", "abee_todo_business_ambiguity_policy.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read self-contained public policy fixture %s: %v", fixturePath, err)
	}
	var bundle abeeTodoPolicyBundleFixture
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatalf("decode policy fixture: %v", err)
	}
	if err := validateAbeeTodoBusinessAmbiguityPolicyBundle(bundle); err != nil {
		t.Fatalf("canonical public policy fixture failed validation: %v", err)
	}

	t.Run("detects_policy_drift_between_extract_and_review", func(t *testing.T) {
		driftCases := []struct {
			name    string
			mutate  func(*abeeTodoPolicyBundleFixture)
			wantErr string
		}{
			{
				name: "identity_disagreement",
				mutate: func(b *abeeTodoPolicyBundleFixture) {
					b.Review.SkillPolicy = strings.Replace(b.Review.SkillPolicy, "不猜 ID、不改派作者", "默认改派给消息作者", 1)
				},
				wantErr: "roles disagree about identity",
			},
			{
				name: "missing_shared_owner_review",
				mutate: func(b *abeeTodoPolicyBundleFixture) {
					b.Review.SkillPolicy = strings.Replace(b.Review.SkillPolicy, abeeTodoSharedOwnerReview, "", 1)
				},
				wantErr: "review loses independent shared-owner verification",
			},
			{
				name: "extract_emits_reviewer_only_coverage",
				mutate: func(b *abeeTodoPolicyBundleFixture) {
					b.Extract.SkillPolicy = strings.Replace(b.Extract.SkillPolicy, "正常不建单", "coverage.defer / needs_recheck / missing_action", 1)
				},
				wantErr: "extract emits reviewer-only coverage",
			},
			{
				name: "review_loses_business_no_send",
				mutate: func(b *abeeTodoPolicyBundleFixture) {
					b.Review.SkillPolicy = strings.Replace(b.Review.SkillPolicy, "审查对该候选defer、对已读完整来源checked", "审查直接报错重试", 1)
				},
				wantErr: "review loses business no-send",
			},
			{
				name: "conflated_needs_recheck_for_identity",
				mutate: func(b *abeeTodoPolicyBundleFixture) {
					b.Review.SkillPolicy += "\n资料、话题或身份还需查证用 needs_recheck"
				},
				wantErr: "disagree about normal no-send",
			},
		}
		for _, tc := range driftCases {
			t.Run(tc.name, func(t *testing.T) {
				var mutated abeeTodoPolicyBundleFixture
				if err := json.Unmarshal(raw, &mutated); err != nil {
					t.Fatal(err)
				}
				tc.mutate(&mutated)
				err := validateAbeeTodoBusinessAmbiguityPolicyBundle(mutated)
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("drift %s error = %v, want substring %q", tc.name, err, tc.wantErr)
				}
			})
		}
	})

	t.Run("runtime_enforces_unresolved_assignee_defer_policy", func(t *testing.T) {
		start, end := todoEvidenceWindow()
		msg := todoEvidenceMessage("om_ambiguous", "找人把发布清单补齐")
		evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{
			ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
			Messages: []larkopenapi.ChatMessage{msg},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Runtime contract must reject creating a task when assignee identity is unresolved.
		badCreate := []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_ambiguous","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_ambiguous","evidence_quote":"找人把发布清单补齐","action":"补齐发布清单","decision":"create","assignee_kind":"unresolved","assignee_ref":"找人"}]}`)
		if _, err := validateAbeeTodoFreshExtraction(evidence, badCreate); err == nil {
			t.Fatal("unresolved assignee with decision=create must be rejected by runtime contract")
		}

		// Valid business-ambiguity defer on complete sources must complete cleanly with zero writes and checked coverage.
		validDeferExtract := `{"schema_version":"1","coverage":[{"source_handle":"om_ambiguous","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_ambiguous","evidence_quote":"找人把发布清单补齐","action":"补齐发布清单","decision":"defer","assignee_kind":"unresolved","assignee_ref":"找人"}]}`
		validDeferReview := `{"schema_version":"1","coverage":[{"source_handle":"om_ambiguous","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"defer","evidence_quote":"找人把发布清单补齐","reason":"负责人身份不明确，保持不建单"}]}`
		extractor := &abeeTodoAgentFake{reply: validDeferExtract}
		reviewer := &abeeTodoAgentFake{reply: validDeferReview}
		result, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, evidence)
		if err != nil {
			t.Fatalf("valid business-ambiguity defer failed: %v", err)
		}
		if result.Ready || len(result.Accepted) != 0 {
			t.Fatalf("business-ambiguity defer must not be ready or accept writes, got %+v", result)
		}
		if len(result.DeferredCandidates) != 1 || result.DeferredCandidates[0].CandidateHandle != "c1" ||
			result.PendingSources["om_ambiguous"] != "AWAITING_CLARIFICATION" {
			t.Fatalf("business-ambiguity defer lost clarification state: %+v", result)
		}
		if len(result.Coverage) != 1 || result.Coverage[0].SourceHandle != "om_ambiguous" || result.Coverage[0].Status != "checked" {
			t.Fatalf("complete source with deferred candidate must stay checked: %+v", result.Coverage)
		}
		if !strings.Contains(extractor.prompt, "abee-group-todo-extract") || !strings.Contains(reviewer.prompt, "abee-group-todo-review") {
			t.Fatalf("runtime agent prompts lost bound skill identifiers: extract=%q review=%q", extractor.prompt, reviewer.prompt)
		}
	})
}
