package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func dailyFactsInput() AbeeDailySummaryInput {
	start := time.Date(2026, 10, 21, 0, 0, 0, 0, abeeDailyZone)
	m := larkopenapi.ChatMessage{MessageID: "om_sync", ChatID: "oc_group", CreateTime: fmt.Sprint(start.Add(14*time.Hour + 20*time.Minute).UnixMilli())}
	m.Sender.SenderType = "user"
	return AbeeDailySummaryInput{ChatID: "oc_group", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{m}}
}
func dailyFact(key, kind, text string) abeeDailyFact {
	return abeeDailyFact{Key: key, Category: kind, Title: "行情范围", Conclusion: text, SourceMessageIDs: []string{"om_sync"}, SyncedMessageID: "om_sync"}
}
func dailyFactsReply(facts []abeeDailyFact) string {
	b, _ := json.Marshal(map[string]any{"decision": "publish", "markdown": "", "facts": facts})
	return string(b)
}
func TestDailyFactsPRDLayoutAndSourceTime(t *testing.T) {
	input := dailyFactsInput()
	facts := []abeeDailyFact{dailyFact("scope", "important_change", "本期只覆盖 BTCUSDT 永续，其他币对不纳入。"), dailyFact("plan", "plan", "提测周四改到周五，验收范围不变。"), dailyFact("follow", "todo", "App 排期仍待确认。")}
	r, err := parseAbeeDailyMarkdown(dailyFactsReply(facts), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.CardBody, "【") || strings.Count(r.CardBody, "14:20") != 3 || strings.Contains(r.CardBody, "by:") {
		t.Fatal(r.CardBody)
	}
	if !strings.Contains(r.CardBody, "其他币对不纳入") {
		t.Fatal("scope boundary lost")
	}
	facts = append(facts, dailyFact("block", "blocker", "联调数据未到，QA 无法开始回归。"))
	r, err = parseAbeeDailyMarkdown(dailyFactsReply(facts), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	labels := []string{"【重要变化】", "【计划】", "【待办】", "【阻塞】"}
	last := -1
	for _, label := range labels {
		n := strings.Index(r.CardBody, label)
		if n <= last {
			t.Fatal(r.CardBody)
		}
		last = n
	}
	if strings.Contains(r.CardBody, "【阶段结果】") {
		t.Fatal("empty column rendered")
	}
	facts[3].StrongBlocker = true
	r, err = parseAbeeDailyMarkdown(dailyFactsReply(facts), input, nil)
	if err != nil || !strings.HasPrefix(r.CardBody, "**【阻塞】**") {
		t.Fatalf("%s %v", r.CardBody, err)
	}
}
func TestDailyFactsRejectInvalidProvenanceAndDuplicateFact(t *testing.T) {
	tests := map[string]func(*abeeDailyFact, *AbeeDailySummaryInput){
		"unknown sync":  func(f *abeeDailyFact, i *AbeeDailySummaryInput) { f.SyncedMessageID = "om_unknown" },
		"context only":  func(f *abeeDailyFact, i *AbeeDailySummaryInput) { i.ContextMessages = i.Messages; i.Messages = nil },
		"foreign group": func(f *abeeDailyFact, i *AbeeDailySummaryInput) { i.Messages[0].ChatID = "oc_other" },
		"deleted":       func(f *abeeDailyFact, i *AbeeDailySummaryInput) { i.Messages[0].Deleted = true },
		"old source": func(f *abeeDailyFact, i *AbeeDailySummaryInput) {
			i.Messages[0].CreateTime = fmt.Sprint(i.WindowStart.Add(-time.Minute).UnixMilli())
		},
		"unknown category": func(f *abeeDailyFact, i *AbeeDailySummaryInput) { f.Category = "progress" },
		"embedded source link": func(f *abeeDailyFact, i *AbeeDailySummaryInput) {
			f.Conclusion = "参见 https://applink.larksuite.com/client/message/link"
		},
	}
	for name, modify := range tests {
		t.Run(name, func(t *testing.T) {
			i := dailyFactsInput()
			f := dailyFact("a", "todo", "由 QA 完成回归。")
			modify(&f, &i)
			if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), i, nil); err == nil {
				t.Fatal("invalid fact accepted")
			}
		})
	}
	a := dailyFact("a", "important_change", "本期仅支持手动开关。")
	b := a
	b.Key = "b"
	b.Category = "todo"
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{a, b}), dailyFactsInput(), nil); err == nil {
		t.Fatal("same fact repeated across columns")
	}
}
func TestDailyFactsRequireUnambiguousDelivery(t *testing.T) {
	for _, reply := range []string{`{"decision":"publish","markdown":"","facts":[]}`, `{"decision":"skip","markdown":"","facts":[{}]}`, `{"decision":"publish","markdown":"另一份正文","facts":[{}]}`} {
		if _, err := parseAbeeDailyMarkdown(reply, dailyFactsInput(), nil); err == nil {
			t.Fatal("ambiguous facts accepted")
		}
	}
}

func TestDailyFactsPublicationKeepsProvenanceAndPRDHeader(t *testing.T) {
	input := dailyFactsInput()
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "本期仅支持手动开关，自动切换延后。")}), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", input.ChatID, nil, r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(p.CardContent), "昨日讨论总结 · 10-21") || strings.Contains(string(p.CardContent), "by:") {
		t.Fatal(string(p.CardContent))
	}
	var rows []AbeeDailySummaryItem
	if json.Unmarshal(p.StateSnapshot, &rows) != nil || len(rows) != 2 || rows[1].Change != "updated" || rows[1].SyncedMessageID != "om_sync" || len(rows[1].SourceMessageIDs) != 1 {
		t.Fatal(string(p.StateSnapshot))
	}
}

func TestDailyFactsTimeSupportsEditedConclusionAndPlanClock(t *testing.T) {
	input := dailyFactsInput()
	input.Messages[0].Updated = false
	input.Messages[0].UpdateTime = fmt.Sprint(input.WindowStart.Add(16 * time.Hour).UnixMilli())
	f := dailyFact("plan", "plan", "明天 10:30 提测。\n范围仍限手动开关，自动切换不纳入。")
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil)
	if err != nil || !strings.HasSuffix(r.CardBody, "16:00") || !strings.Contains(r.CardBody, "10:30") || !strings.Contains(r.CardBody, "自动切换不纳入") {
		t.Fatalf("%s %v", r.CardBody, err)
	}
}

func TestDailyFactsLinkRequiresThisFactsVerifiedObject(t *testing.T) {
	input := dailyFactsInput()
	input.trustedObjectOrigin = "https://codrive.example"
	link := "https://codrive.example/project-space/requirements-v2?requirementId=verified"
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: link}}
	input.GroupRequirement = &AbeeDailyGroupRequirement{ID: "verified", Title: "Abee 日报优化", URL: link}
	f := dailyFact("follow", "todo", "请 QA 完成 App 路径回归。")
	f.Reference = "REQ-7266"
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil)
	if err != nil || !strings.Contains(r.CardBody, "[行情范围]("+link+")") || strings.Contains(r.CardBody, "本需求：") {
		t.Fatalf("%s %v", r.CardBody, err)
	}
	input.VerifiedReferences[0].SourceMessageID = "om_foreign"
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil); err == nil {
		t.Fatal("borrowed object from another source")
	}
	input.VerifiedReferences[0].SourceMessageID = "om_sync"
	input.VerifiedReferences[0].URL = "https://evil.example/project-space/requirements-v2"
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil); err == nil {
		t.Fatal("foreign origin link accepted")
	}
}

func TestDailyFactsVerifiedReferenceWithoutLinkKeepsPlainTitle(t *testing.T) {
	input := dailyFactsInput()
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "BUG-101"}}
	fact := dailyFact("recurred", "todo", "平台已关闭，但本窗口回归失败，需重新排查。")
	fact.Reference = "BUG-101"
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), input, nil)
	if err != nil || !strings.Contains(result.CardBody, "行情范围") || strings.Contains(result.CardBody, "](") || len(result.displayFacts) != 1 || result.displayFacts[0].Reference != "BUG-101" || result.displayFacts[0].ObjectURL != "" {
		t.Fatalf("verified reference without URL lost its fact: body=%s err=%v", result.CardBody, err)
	}
	for _, reference := range []AbeeDailyReference{
		{SourceMessageID: "om_other", Reference: "BUG-101"},
		{SourceMessageID: "om_sync", Reference: "BUG-102"},
		{SourceMessageID: "om_sync", Reference: "BUG-101", URL: "https://evil.example/forged"},
	} {
		input.VerifiedReferences = []AbeeDailyReference{reference}
		if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), input, nil); err == nil {
			t.Fatalf("unverified source/reference/URL accepted: %+v", reference)
		}
	}
}

func TestDailyFactsPromptDelegatesEditorialRulesToBoundSkill(t *testing.T) {
	for _, expected := range []string{"统一按本轮绑定的日报 Skill 执行", "source_message_ids", "synced_message_id", "reference"} {
		if !strings.Contains(abeeDailyFactsInstruction, expected) {
			t.Fatalf("missing stage-result boundary: %s", expected)
		}
	}
}

func TestDailyFactsOrdinaryContractKeepsReadOnlyIdentity(t *testing.T) {
	input := dailyFactsInput()
	input.Environment = "test"
	input.LocalDate = "2026-10-21"
	input.Environment = "test"
	input.GroupScope = "unbound"
	reply := dailyFactsReply([]abeeDailyFact{dailyFact("plan", "plan", "周五提测，原验收范围不变。")})
	asker := &ordinaryDailyAskerFake{reply: reply, snapshot: []map[string]any{{"type": "ai", "content": reply}}}
	r, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input)
	if err != nil || r.SchemaVersion != abeeDailyFactsVersion || asker.input.UserID != "" || asker.input.SessionToken != "" {
		t.Fatalf("ordinary facts failed: %v", err)
	}
	if !strings.Contains(asker.input.Prompt, "执行 abee-daily-ordinary-summary Skill") || strings.Contains(asker.input.Prompt, "按 abee-daily-summary Skill 执行") {
		t.Fatal("ordinary summary must use its own bound Skill throughout the delivery contract")
	}
	bad := strings.Replace(reply, `"synced_message_id":"om_sync"`, `"synced_message_id":"om_sync","synced_at":"22:30"`, 1)
	if _, err := parseAbeeDailyMarkdown(bad, input, nil); err == nil {
		t.Fatal("model-chosen sync timestamp accepted")
	}
}

func TestDailyFactsRejectPublishedDuplicateAndStageResultWithoutNewEvidence(t *testing.T) {
	input := dailyFactsInput()
	input.PreviousItems = []AbeeDailySummaryItem{{
		Key: "fact:scope", Summary: "本期仅支持手动开关。", SourceMessageIDs: []string{"om_sync"},
	}}
	duplicate := dailyFact("scope", "important_change", " 本期仅支持手动开关 ")
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{duplicate}), input, nil); err == nil || !strings.Contains(err.Error(), "repeats published") {
		t.Fatalf("published duplicate accepted: %v", err)
	}

	stage := dailyFact("stage", "stage_result", "联调完成，QA 可开始回归。")
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{stage}), input, nil); err == nil || !strings.Contains(err.Error(), "requires new evidence") {
		t.Fatalf("stage result without new evidence accepted: %v", err)
	}

	newMessage := larkopenapi.ChatMessage{MessageID: "om_new", ChatID: "oc_group", CreateTime: fmt.Sprint(input.WindowStart.Add(15 * time.Hour).UnixMilli())}
	input.Messages = append(input.Messages, newMessage)
	stage.SourceMessageIDs = []string{"om_new"}
	stage.SyncedMessageID = "om_new"
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{stage}), input, nil); err != nil {
		t.Fatalf("stage result with new evidence rejected: %v", err)
	}
}

func TestDailyFactsGenerationContract(t *testing.T) {
	input := dailyFactsInput()
	input.LocalDate = "2026-10-21"
	input.Environment = "test"
	input.Environment = "test"
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"decision、markdown、facts", "synced_message_id", "strong_blocker", "markdown 为空字符串"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("summary delivery prompt missing %q", required)
		}
	}
	reply := dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "本期仅支持手动开关。")})
	asker := &ordinaryDailyAskerFake{reply: reply, snapshot: []map[string]any{{"type": "ai", "content": reply}}}
	input.GroupScope = "unbound"
	result, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input)
	if err != nil || result.SchemaVersion != "facts_v1" {
		t.Fatalf("ordinary facts result=%+v err=%v", result, err)
	}
	for _, required := range []string{"decision、markdown、facts", "synced_message_id", "strong_blocker"} {
		if !strings.Contains(asker.input.Prompt, required) {
			t.Errorf("ordinary delivery prompt missing %q", required)
		}
	}
	if strings.Contains(asker.input.Prompt, "最终调用 codrive.abee.daily.submit") {
		t.Fatal("ordinary borrowed MCP delivery")
	}
}

func TestDailyFactsFinalCardPreservesEmphasisAndTrustedLinks(t *testing.T) {
	input := dailyFactsInput()
	input.trustedObjectOrigin = "https://codrive.example"
	link := "https://codrive.example/project-space/requirements-v2?requirementId=verified"
	input.GroupRequirement = &AbeeDailyGroupRequirement{ID: "verified", Title: "Abee 日报优化", URL: link}
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: link}}
	for _, linked := range []bool{false, true} {
		fact := dailyFact("scope", "important_change", "仅自研账户生效，MT5 不变。")
		if linked {
			fact.Reference = "REQ-7266"
		}
		result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), input, nil)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := PrepareAbeeDailyPublication("2026-10-21", input.ChatID, nil, result)
		if err != nil {
			t.Fatal(err)
		}
		var card abeeDailyCard
		if err = json.Unmarshal(pub.CardContent, &card); err != nil {
			t.Fatal(err)
		}
		body := card.Elements[0].Text.Content
		title := "**行情范围**"
		if linked {
			title = "**[行情范围](" + link + ")**"
		}
		for _, want := range []string{title, "仅自研账户生效，MT5 不变。", "14:20"} {
			if !strings.Contains(body, want) {
				t.Errorf("final card missing %q: %s", want, body)
			}
		}
	}
}

func TestDailyFactsResourceFailuresKeepKnownFactsAndVisibleLimit(t *testing.T) {
	for _, scenario := range []string{"denied", "timeout", "not_read", "partial", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			input := dailyFactsInput()
			input.LocalDate = "2026-10-21"
			input.Environment = "test"
			input.Messages[0].Body.Content = `{"text":"本期仅自研账户启用，MT5不变。补充方案 https://example.larksuite.com/docx/doc-token-123456"}`
			fake := &dailySummaryAskerFake{reply: dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "本期仅自研账户启用，MT5 不变。")})}
			fake.snapshot = successfulDocumentReadSnapshot("doc-token-123456")
			switch scenario {
			case "not_read":
				fake.snapshot = nil
			case "denied", "timeout":
				fake.snapshot[1]["structuredContent"] = map[string]any{"ok": false, "status": "failed", "error": map[string]any{"code": scenario}}
			case "partial":
				fake.snapshot[1]["structuredContent"] = map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{"has_more": true, "page_token": "next"}}
			}
			result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
			if err != nil || result.Outcome != "changes" {
				t.Fatalf("known facts erased: outcome=%s err=%v", result.Outcome, err)
			}
			pub, err := PrepareAbeeDailyPublication(input.LocalDate, input.ChatID, nil, result)
			if err != nil {
				t.Fatal(err)
			}
			body := string(pub.CardContent)
			if !strings.Contains(body, "本期仅自研账户启用，MT5 不变。") {
				t.Fatal("scope lost")
			}
			warned := strings.Contains(body, "信息范围")
			if warned != (scenario != "complete") {
				t.Fatalf("visible limit=%v scenario=%s", warned, scenario)
			}
			if (len(result.InputWarnings) > 0) != (scenario != "complete") {
				t.Fatal("audit warning lost")
			}
		})
	}
}

func TestDailyFactsSameStatusDifferentVerifiedObjects(t *testing.T) {
	input := dailyFactsInput()
	input.trustedObjectOrigin = "https://codrive.example"
	a := dailyFact("a", "todo", "当前需求为进行中。")
	b := dailyFact("b", "todo", "当前需求为进行中。")
	a.Reference, b.Reference = "REQ-1", "REQ-2"
	input.VerifiedReferences = []AbeeDailyReference{
		{SourceMessageID: "om_sync", Reference: "REQ-1", URL: "https://codrive.example/project-space/requirements/one"},
		{SourceMessageID: "om_sync", Reference: "REQ-2", URL: "https://codrive.example/project-space/requirements/two"},
	}
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{a, b}), input, nil)
	if err != nil || !strings.Contains(r.CardBody, "requirements/one") || !strings.Contains(r.CardBody, "requirements/two") {
		t.Fatalf("different objects lost: %s %v", r.CardBody, err)
	}
	input.VerifiedReferences[1].URL = input.VerifiedReferences[0].URL
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{a, b}), input, nil); err == nil {
		t.Fatal("same object aliases bypass duplicate guard")
	}
	b.Reference = ""
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{a, b}), input, nil); err == nil {
		t.Fatal("unattributed duplicate bypasses guard")
	}
}

func TestDailyFactsCompactLayoutOmitsGroupRequirement(t *testing.T) {
	for _, n := range []int{1, 3, 4} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			input := dailyFactsInput()
			input.trustedObjectOrigin = "https://codrive.example"
			input.GroupRequirement = &AbeeDailyGroupRequirement{ID: "verified", Title: "群需求", URL: "https://codrive.example/project-space/requirements/verified"}
			facts := []abeeDailyFact{}
			for i := 0; i < n; i++ {
				facts = append(facts, dailyFact(fmt.Sprint(i), "plan", fmt.Sprintf("确认第%d项交付。", i)))
			}
			r, err := parseAbeeDailyMarkdown(dailyFactsReply(facts), input, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(r.CardBody, "本需求：") != (n >= 4) {
				t.Fatalf("wrong group header for %d facts: %s", n, r.CardBody)
			}
			p, err := PrepareAbeeDailyPublication("2026-10-21", input.ChatID, nil, r)
			if err != nil {
				t.Fatal(err)
			}
			finalFacts := p.DisplayFacts
			if n == 4 {
				full, fullErr := composeAbeeDailyFactsCard(p.CardContent, finalFacts, nil, nil, nil)
				if fullErr != nil || !strings.Contains(string(full), "本需求：") {
					t.Fatalf("four-item header lost: %s %v", full, fullErr)
				}
				finalFacts = finalFacts[:3]
			}
			raw, err := composeAbeeDailyFactsCard(p.CardContent, finalFacts, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			var card abeeDailyCard
			if err = json.Unmarshal(raw, &card); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(card.Elements[0].Text.Content, "本需求：") {
				t.Fatalf("compact final card retained group header: %s", raw)
			}
			if !strings.Contains(card.Elements[0].Text.Content, "14:20") {
				t.Fatal("source time removed")
			}
		})
	}
}

func TestDailyFactsAcceptExactSourceVerifiedDestination(t *testing.T) {
	canonical := "https://codrive.example/project-space/requirements-v2?spaceId=s&previewRequirementId=one"
	for _, kind := range []string{"canonical", "foreign_source", "changed_uuid", "untrusted_destination"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyFactsInput()
			in.trustedObjectOrigin = "https://codrive.example"
			ref := AbeeDailyReference{SourceMessageID: "om_sync", Reference: "REQ-4427", URL: canonical}
			f := dailyFact("scope", "todo", "核对空结果说明，今天交付。")
			f.Reference = canonical
			switch kind {
			case "foreign_source":
				ref.SourceMessageID = "om_other"
			case "changed_uuid":
				f.Reference = strings.Replace(canonical, "=one", "=two", 1)
			case "untrusted_destination":
				ref.URL = strings.Replace(canonical, "codrive.example", "evil.example", 1)
				f.Reference = ref.URL
			}
			in.VerifiedReferences = []AbeeDailyReference{ref}
			got, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), in, nil)
			if (err == nil) != (kind == "canonical") {
				t.Fatalf("kind=%s err=%v", kind, err)
			}
			if err == nil && !strings.Contains(got.CardBody, "]("+canonical+")") {
				t.Fatal("trusted destination not retained")
			}
		})
	}
}
