package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
)

func TestDailyFactsPreserveScopedBusinessLinksAcrossPersistedDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		other         bool
		want          bool
	}{
		{"markdown", `{"text":"请按[测试计划（6900）](https://app-apex.example/test-plan-groups/6900)验收。"}`, false, true},
		{"rich post", `{"zh_cn":{"content":[[{"tag":"a","text":"测试计划（6900）","href":"https://app-apex.example/test-plan-groups/6900"}]]}}`, false, true},
		{"same label different destinations", `{"text":"[测试计划（6900）](https://app-apex.example/test-plan-groups/6900) [测试计划（6900）](https://app-apex.example/test-plan-groups/9999)"}`, false, false},
		{"another source", `{"text":"[测试计划（6900）](https://app-apex.example/test-plan-groups/6900)"}`, true, false},
		{"unsafe rich post", `{"content":[[{"tag":"a","text":"测试计划（6900）","href":"javascript:alert(1)"}]]}`, false, false},
		{"unlabelled URL", `{"text":"https://app-apex.example/test-plan-groups/6900"}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := dailyFactsInput()
			if tc.other {
				m := in.Messages[0]
				m.MessageID = "om_other"
				m.Body.Content = tc.content
				in.Messages = append(in.Messages, m)
			} else {
				in.Messages[0].Body.Content = tc.content
			}
			f := dailyFact("plan", "todo", "请 Theta-RC-PRCM 按测试计划（6900）验收，仅 Android，iOS 待合包。")
			result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result, map[string]string{"ou_theta": "Theta-RC-PRCM"})
			if err != nil {
				t.Fatal(err)
			}
			// The draft survives process restart before the final GET/composer stage.
			raw, _ := json.Marshal(repo.AbeeDailyDeliveryDraft{BaseCard: pub.CardContent, DisplayFacts: pub.DisplayFacts, MentionNames: pub.MentionNames})
			var draft repo.AbeeDailyDeliveryDraft
			if err = json.Unmarshal(raw, &draft); err != nil {
				t.Fatal(err)
			}
			card, err := composeAbeeDailyFactsCard(draft.BaseCard, draft.DisplayFacts, nil, nil, nil, draft.MentionNames)
			if err != nil {
				t.Fatal(err)
			}
			var decoded abeeDailyCard
			if err = json.Unmarshal(card, &decoded); err != nil {
				t.Fatal(err)
			}
			body := decoded.Elements[0].Text.Content
			linked := strings.Contains(body, "[测试计划（6900）](https://app-apex.example/test-plan-groups/6900)")
			if linked != tc.want {
				t.Fatalf("link=%v want=%v: %s", linked, tc.want, body)
			}
			if !strings.Contains(body, `<at id="ou_theta">Theta-RC-PRCM</at>`) || !strings.Contains(body, "仅 Android，iOS 待合包") || !strings.Contains(body, "**行情范围**") {
				t.Fatal("existing rendering lost", body)
			}
			if strings.Contains(body, "javascript:") || strings.Contains(body, "9999") {
				t.Fatal("unsafe/ambiguous URL introduced", body)
			}
			if tc.want && !strings.Contains(result.CardBody, "[测试计划（6900）](") {
				t.Fatal("initial structured render also lost original business link")
			}
		})
	}
}

func TestDailyEvidenceLinkMetadataDoesNotBorrowIdentityOrInventLegacyLinks(t *testing.T) {
	links := []repo.AbeeDailyEvidenceLink{{Label: "Plan6900", URL: "https://plans.example/6900", SourceMessageID: "om_selected"}}
	if got := renderAbeeDailyEvidenceLinks("SuperPlan6900 and Plan6900-extra", links, []string{"om_selected"}); strings.Contains(got, "](") {
		t.Fatal("matched a different label", got)
	}
	if got := renderAbeeDailyEvidenceLinks("Plan6900", links, []string{"om_other"}); got != "Plan6900" {
		t.Fatal("borrowed unrelated source", got)
	}
	if got := renderAbeeDailyEvidenceLinks("Plan6900", nil, []string{"om_selected"}); got != "Plan6900" {
		t.Fatal("invented a link for legacy draft", got)
	}
	links[0].URL = "https://user:password@plans.example/6900"
	if got := renderAbeeDailyEvidenceLinks("Plan6900", links, []string{"om_selected"}); got != "Plan6900" {
		t.Fatal("credential URL rendered", got)
	}
}

func TestDailyEvidenceLinkShortBusinessLabel(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"按[PRD](https://docs.example/prd)验收。"}`
	links := abeeDailyEvidenceLinks(in, []string{"om_sync"})
	if got := renderAbeeDailyEvidenceLinks("按 PRD 验收", links, []string{"om_sync"}); got != "按 [PRD](https://docs.example/prd) 验收" {
		t.Fatal(got)
	}
}

func TestDailyEvidenceLinksKeepExplicitObjectCodeAfterTitleRewrite(t *testing.T) {
	links := []repo.AbeeDailyEvidenceLink{{Label: "REQ-4279 原来的长需求标题", URL: "https://codrive.example/project-space/requirements/object", SourceMessageID: "om_selected"}}
	got := renderAbeeDailyEvidenceLinks("REQ-4279 导出失败后直接重试", links, []string{"om_selected"})
	if !strings.Contains(got, "[REQ-4279](https://codrive.example/project-space/requirements/object)") {
		t.Fatal("explicit object code lost its source link", got)
	}
	for _, text := range []string{"REQ-42790", "XREQ-4279", "REQ-4279-extra"} {
		if got := renderAbeeDailyEvidenceLinks(text, links, []string{"om_selected"}); strings.Contains(got, "](") {
			t.Fatal("linked a different identity", got)
		}
	}
	links = append(links, repo.AbeeDailyEvidenceLink{Label: "REQ-4279 another title", URL: "https://codrive.example/project-space/requirements/other", SourceMessageID: "om_selected"})
	if got := renderAbeeDailyEvidenceLinks("REQ-4279", links, []string{"om_selected"}); strings.Contains(got, "](") {
		t.Fatal("ambiguous code linked", got)
	}
}

func TestDailyStandaloneObjectStatusKeepsExactSourceObjectLink(t *testing.T) {
	in := dailyFactsInput()
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "plan", "按原范围验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
	if err != nil {
		t.Fatal(err)
	}
	href := "https://codrive.example/project-space/requirements/762f9e48-60ce-4899-99d3-ad347285859d?spaceId=space"
	object := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{Reference: href, ObjectType: "requirement", ObjectID: "762f9e48-60ce-4899-99d3-ad347285859d", SourceMessageID: "om_object"}, Outcome: "verified", Status: "in_progress", CheckedAt: in.WindowEnd}
	object.BusinessStateChanged = true // A genuine transition, not an initial inventory.
	raw, err := composeAbeeDailyFactsCard(pub.CardContent, pub.DisplayFacts, nil, nil, []repo.AbeeDailyObjectFact{object})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err = json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.Elements[0].Text.Content, "[该需求]("+href+")") {
		t.Fatal("standalone object link lost", card.Elements[0].Text.Content)
	}
	object.Outcome = "source_invalid"
	if got := dailyFactsReferenceTitle(object); strings.Contains(got, "](") {
		t.Fatal("invalidated source linked", got)
	}
	object.Outcome = "verified"
	for _, bad := range []string{"https://codrive.example/project-space/requirements/another", "https://user:password@codrive.example/project-space/requirements/762f9e48-60ce-4899-99d3-ad347285859d", "https://codrive.example/project-space/requirements/762f9e48-60ce-4899-99d3-ad347285859d)bad"} {
		object.Reference = bad
		if got := dailyFactsReferenceTitle(object); strings.Contains(got, "](") {
			t.Fatal("invalid or mismatched source linked", got)
		}
	}
}
