package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTodoExpertAndBoundSkillShareBusinessAmbiguityPolicy(t *testing.T) {
	var identityPolicy string
	for _, expert := range []string{"extract", "review"} {
		var canonical string
		skillPath := filepath.Join("..", "..", "..", "abee-expert", "group-todo", expert, "SKILL.md")
		skill, err := os.ReadFile(skillPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"system_prompt.md", "text_system_prompt.md", "SKILL.md"} {
			p := filepath.Join("..", "..", "..", "abee-expert", "group-todo", expert, name)
			raw, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			s := string(raw)
			if name != "SKILL.md" {
				// The expert loads the single complete Skill; test the effective
				// policy instead of requiring duplicate prose in both assets.
				if !strings.Contains(s, "abee-group-todo-"+expert) || !strings.Contains(s, "Skill 为唯一规则来源") {
					t.Fatal("expert does not bind the canonical business policy", p)
				}
				s += "\n\n" + string(skill)
			}
			start := strings.Index(s, "按每项行动分别确定负责人，不能为建单猜人或把他人任务改派给作者：")
			if start < 0 {
				t.Fatalf("bound asset retains a conflicting identity/defer policy: %s", p)
			}
			end := strings.Index(s[start:], "\n\n正例：")
			if end < 0 {
				t.Fatal("missing policy boundary: " + p)
			}
			policy := s[start : start+end]
			// The reviewer additionally validates the proposed shared-owner set;
			// this role-specific contract is not an identity-policy disagreement.
			sharedOwnerReview := "共同委派候选提供 assignee_refs 时，accept verdict 必须从完整原文独立核实并返回同一组 assignee_refs（顺序可不同），核齐全部执行人并排除cc。缺成员、混入旁观者、没有共同委派或无法确认身份时 defer；不擅自修改候选成员。单人 assignee_ref 旧合同保持，verdict 不添加该单数字段。\n"
			if expert == "review" {
				if strings.Count(policy, sharedOwnerReview) != 1 {
					t.Fatal("review loses independent shared-owner verification", p)
				}
				policy = strings.Replace(policy, sharedOwnerReview, "", 1)
			}
			boundary := strings.Index(policy, "已经完整读清")
			if boundary < 0 {
				t.Fatal("missing business ambiguity boundary", p)
			}
			if identityPolicy == "" {
				identityPolicy = policy[:boundary]
			}
			if identityPolicy != policy[:boundary] {
				t.Fatal("roles disagree about identity", p)
			}
			if expert == "extract" && strings.Contains(policy, "coverage.defer / needs_recheck / missing_action") {
				t.Fatal("extract emits reviewer-only coverage", p)
			}
			if expert == "review" && !strings.Contains(policy, "审查对该候选defer、对已读完整来源checked") {
				t.Fatal("review loses business no-send", p)
			}
			if canonical == "" {
				canonical = policy
			}
			if policy != canonical || strings.Contains(s, "资料、话题或身份还需查证用 needs_recheck") {
				t.Fatalf("expert and bound skill disagree about normal no-send: %s", p)
			}
		}
	}
}
