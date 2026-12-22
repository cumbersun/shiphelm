package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

type dailyUncheckedAuditFake struct{ calls int }

func (f *dailyUncheckedAuditFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	if !strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		return dailySourceRewriteFixture("已请采购确认交期，尚未回复。"), []map[string]any{{"type": "ai"}}, nil
	}
	return `{"verdict":"approve","issues":[]}`, []map[string]any{{"type": "ai"}}, nil
}

func TestDailyAuditReceiptCoverageQuotesAndChanges(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"**已请采购确认交期**，尚未回复。"}`
	fact := dailyFact("a", "todo", "已请采购确认交期，尚未回复。")
	fact.Title = "采购交期"
	facts := []abeeDailyFact{fact}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	const valid = `{"coverage":[{"unit_id":0,"use":"kept","fact_keys":["a"]}],"claims":[{"claim_id":"a:0","verdict":"supported","purpose":"active_action","quote":"采购确认交期"},{"claim_id":"a:1","verdict":"supported","purpose":"active_action","quote":"已请采购确认交期"},{"claim_id":"a:2","verdict":"supported","purpose":"active_action","quote":"尚未回复"}]}`
	for _, tc := range []struct {
		name   string
		change func(*abeeDailyAuditReceipt)
		ok     bool
	}{
		{"format-only normalization", func(*abeeDailyAuditReceipt) {}, true},
		{"missing clause", func(r *abeeDailyAuditReceipt) { r.Claims = r.Claims[:2] }, false},
		{"duplicate clause", func(r *abeeDailyAuditReceipt) { r.Claims = append(r.Claims, r.Claims[0]) }, false},
		{"missing source unit", func(r *abeeDailyAuditReceipt) { r.Coverage = nil }, false},
		{"unknown unit", func(r *abeeDailyAuditReceipt) { r.Coverage[0].ID = 1 }, false},
		{"duplicate unit", func(r *abeeDailyAuditReceipt) { r.Coverage = append(r.Coverage, r.Coverage[0]) }, false},
		{"foreign final key", func(r *abeeDailyAuditReceipt) { r.Coverage[0].Keys = []string{"other"} }, false},
		{"discarded final fact", func(r *abeeDailyAuditReceipt) { r.Coverage[0].Use = "background"; r.Coverage[0].Keys = nil }, false},
		{"fabricated quote", func(r *abeeDailyAuditReceipt) { r.Claims[1].Quote = "已确认采购交期" }, false},
		{"format-only empty quote", func(r *abeeDailyAuditReceipt) { r.Claims[1].Quote = "**`**" }, false},
		{"false correction", func(r *abeeDailyAuditReceipt) { r.Claims[1].Verdict = "corrected" }, false},
		{"false removal", func(r *abeeDailyAuditReceipt) { r.Claims[1].Verdict = "removed" }, false},
		{"missing resource", func(r *abeeDailyAuditReceipt) { zero := 0; r.Claims[1].ResourceIndex = &zero }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var receipt abeeDailyAuditReceipt
			if err := json.Unmarshal([]byte(valid), &receipt); err != nil {
				t.Fatal(err)
			}
			tc.change(&receipt)
			err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil)
			if (err == nil) != tc.ok {
				t.Fatalf("accepted=%v want=%v err=%v", err == nil, tc.ok, err)
			}
		})
	}
}

func TestDailyAuditKeepsLinkedContextButRejectsFutureAndForeignEvidence(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"同意周五交付。"}`
	in.Messages[0].ParentID = "parent"
	parent := in.Messages[0]
	parent.MessageID = "parent"
	parent.ParentID = ""
	parent.CreateTime = fmt.Sprint(in.WindowStart.Add(-time.Hour).UnixMilli())
	parent.Body.Content = `{"text":"接口需要先联调。"}`
	in.ContextMessages = append(in.ContextMessages, parent)
	future := in.Messages[0]
	future.MessageID = "future"
	future.CreateTime = fmt.Sprint(in.WindowEnd.UnixMilli())
	future.Body.Content = `{"text":"未来消息不得入卡。"}`
	in.Messages = append(in.Messages, future)
	recalled := in.Messages[0]
	recalled.MessageID = "recalled"
	in.Messages = append(in.Messages, recalled)
	in.RecalledMessageIDs = []string{"recalled"}
	units, _, texts := abeeDailyAuditIndex(in, nil, abeeDailyEditorSourceIDs(in))
	if len(units) != 1 || len(texts["om_sync"]) != 2 || len(texts["future"]) != 0 || len(texts["recalled"]) != 0 {
		t.Fatalf("evidence scope lost: units=%+v texts=%v", units, texts)
	}
	in.ContextMessages[0].ChatID = "foreign"
	_, _, texts = abeeDailyAuditIndex(in, nil, abeeDailyEditorSourceIDs(in))
	if len(texts["om_sync"]) != 1 {
		t.Fatal("foreign parent quote became trusted evidence")
	}
}

func TestDailyAuditResourceObservationRequiresReadTrace(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"请核对附件。"}`
	in.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "scope.png", Data: []byte("image fixture")}}}
	f := dailyFact("a", "todo", "图中Android待验。")
	facts := []abeeDailyFact{f}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	var receipt abeeDailyAuditReceipt
	if err := json.Unmarshal([]byte(`{"coverage":[{"unit_id":0,"use":"background","fact_keys":[]},{"unit_id":1,"use":"kept","fact_keys":["a"]}],"claims":[{"claim_id":"a:0","verdict":"supported","purpose":"active_action","quote":"图中范围","resource_index":0},{"claim_id":"a:1","verdict":"supported","purpose":"active_action","quote":"图中Android待验","resource_index":0}]}`), &receipt); err != nil {
		t.Fatal(err)
	}
	trace := []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "read", "name": "view_media"}}}, {"type": "tool", "tool_call_id": "read", "content": "observed image"}}
	if validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil) == nil {
		t.Fatal("resource observation accepted without reading")
	}
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, trace); err != nil {
		t.Fatal(err)
	}
	trace[1]["status"] = "error"
	if validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, trace) == nil {
		t.Fatal("failed read accepted as observation")
	}
}

func TestDailyAuditQuoteNormalizationPreservesMeaning(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"- **未来窗口 App 下单**：已修复", "- 未来窗口 App 下单：已修复"},
		{"按 `accepting_orders` 拦截", "按 accepting_orders 拦截"},
		{"2**3", "2**3"},
		{"`2**3**4`", "2**3**4"},
		{"**不再**拦截", "不再拦截"},
		{"确认**「后台我看没问题」**后复查", "确认「后台我看没问题」后复查"},
		{"确认**按 `accepting_orders` 拦截**后复查", "确认按 accepting_orders 拦截后复查"},
		{"先看`2**3**4`再看**结论**是否成立", "先看2**3**4再看结论是否成立"},
		{"2**3**4", "2**3**4"},
	} {
		if got := abeeDailyQuotePlain(tc.source); got != tc.want {
			t.Fatalf("normalization changed meaning: %q -> %q want %q", tc.source, got, tc.want)
		}
	}
}

func TestDailyFinalAuditRequiresPerClauseEvidenceReceipt(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"已请采购确认交期，尚未回复。"}`
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "已请采购确认交期，尚未回复。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyUncheckedAuditFake{}
	got, err := ReviewAbeeDailySummary(context.Background(), fake, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "unavailable" || fake.calls != 3 || got.CardBody != draft.CardBody {
		t.Fatalf("unchecked global approval passed: calls=%d report=%+v err=%v", fake.calls, got.Review, err)
	}
}

func TestDailyAuditIndexExposesExactSourceJoins(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"请采购确认，仍待回复。"}`
	other := in.Messages[0]
	other.MessageID = "om_other"
	other.Body.Content = `{"text":"缓存仍待验证。"}`
	in.Messages = append(in.Messages, other)
	a := dailyFact("procurement", "todo", "采购待回复。")
	b := dailyFact("cache", "todo", "缓存待验证。")
	b.SourceMessageIDs = []string{"om_other"}
	units, claims, _ := abeeDailyAuditIndex(in, []abeeDailyFact{a, b}, abeeDailyEditorSourceIDs(in))
	raw, _ := json.Marshal(units)
	var rows []struct {
		Source string   `json:"source_message_id"`
		Keys   []string `json:"candidate_fact_keys"`
	}
	_ = json.Unmarshal(raw, &rows)
	for _, r := range rows {
		want := "procurement"
		if r.Source == "om_other" {
			want = "cache"
		}
		if len(r.Keys) != 1 || r.Keys[0] != want {
			t.Fatalf("exact source join missing for %s: %s", r.Source, raw)
		}
	}
	raw, _ = json.Marshal(claims)
	var cs []struct {
		Key   string `json:"fact_key"`
		Units []int  `json:"source_unit_ids"`
	}
	_ = json.Unmarshal(raw, &cs)
	for _, c := range cs {
		if len(c.Units) == 0 {
			t.Fatalf("claim lacks same-source quote locations: %s", raw)
		}
		for _, i := range c.Units {
			if i < 0 || i >= len(rows) || rows[i].Keys[0] != c.Key {
				t.Fatal("foreign source hint")
			}
		}
	}
}

func TestDailyAuditRepairIdentifiesRejectedSourceAndClaim(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"请采购确认，尚未回复。"}`
	facts := []abeeDailyFact{dailyFact("a", "todo", "尚未回复。")}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	var receipt abeeDailyAuditReceipt
	raw := `{"coverage":[{"unit_id":0,"use":"kept","fact_keys":["foreign"]}],"claims":[]}`
	_ = json.Unmarshal([]byte(raw), &receipt)
	e := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil)
	if e == nil || !strings.Contains(e.Error(), "unit_id=0") || !strings.Contains(e.Error(), "foreign") {
		t.Fatalf("repair cannot locate rejected join: %v", e)
	}
	receipt.Coverage[0].Keys = []string{"a"}
	for _, c := range claims {
		receipt.Claims = append(receipt.Claims, struct {
			ID              string `json:"claim_id"`
			Verdict         string `json:"verdict"`
			Purpose         string `json:"purpose"`
			Quote           string `json:"quote"`
			SourceUnitID    *int   `json:"source_unit_id,omitempty"`
			SourceTextIndex *int   `json:"source_text_index,omitempty"`
			ResourceIndex   *int   `json:"resource_index,omitempty"`
		}{ID: c.ID, Verdict: "supported", Purpose: "active_action", Quote: "不存在的引文"})
	}
	e = validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil)
	if e == nil || !strings.Contains(e.Error(), claims[0].ID) || !strings.Contains(e.Error(), "不存在的引文") {
		t.Fatalf("repair cannot locate rejected quotation: %v", e)
	}
}

func TestDailyAuditClaimCanSelectExactBackendSourceUnit(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"此前待核对改成已核对，接收群仍待验证。"}`
	fact := dailyFact("a", "todo", "此前待核对改成已核对，接收群仍待验证。")
	facts := []abeeDailyFact{fact}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	rows := []map[string]any{}
	for _, c := range claims {
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": "supported", "purpose": "active_action", "source_unit_id": 0})
	}
	raw, _ := json.Marshal(map[string]any{"coverage": []map[string]any{{"unit_id": 0, "use": "kept", "fact_keys": []string{"a"}}}, "claims": rows})
	var receipt abeeDailyAuditReceipt
	json.Unmarshal(raw, &receipt)
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []int{-1, len(units)} {
		copyReceipt := receipt
		copyReceipt.Claims = append(copyReceipt.Claims[:0:0], receipt.Claims...)
		copyReceipt.Claims[0].SourceUnitID = &invalid
		if err := validateAbeeDailyAuditReceipt(&copyReceipt, units, claims, texts, facts, facts, "approve", in, nil); err == nil {
			t.Fatal("invalid source unit accepted")
		}
	}
	mixed := receipt
	mixed.Claims = append(mixed.Claims[:0:0], receipt.Claims...)
	mixed.Claims[0].Quote = "已完成验收"
	if err := validateAbeeDailyAuditReceipt(&mixed, units, claims, texts, facts, facts, "approve", in, nil); err == nil {
		t.Fatal("conflicting quote and unit accepted")
	}
	// The model cannot cite another source or an attachment manifest as evidence.
	foreign := append([]abeeDailyAuditUnit(nil), units...)
	foreign[0].SourceMessageID = "om_foreign"
	if err := validateAbeeDailyAuditReceipt(&receipt, foreign, claims, texts, facts, facts, "approve", in, nil); err == nil {
		t.Fatal("foreign source unit accepted")
	}
	resource := append([]abeeDailyAuditUnit(nil), units...)
	zero := 0
	resource[0].ResourceIndex = &zero
	if err := validateAbeeDailyAuditReceipt(&receipt, resource, claims, texts, facts, facts, "approve", in, nil); err == nil {
		t.Fatal("unread resource manifest accepted")
	}
}

func TestDailyAuditSourceUnitExposesOnlyLinkedBackgroundTexts(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"同意按原话题范围执行。"}`
	in.Messages[0].ParentID = "parent"
	parent := in.Messages[0]
	parent.MessageID, parent.ParentID = "parent", ""
	parent.CreateTime = fmt.Sprint(in.WindowStart.Add(-time.Hour).UnixMilli())
	parent.Body.Content = `{"text":"仅Android，Web不纳入。"}`
	in.ContextMessages = append(in.ContextMessages, parent)
	facts := []abeeDailyFact{dailyFact("a", "plan", "仅Android，Web不纳入。")}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	encoded, _ := json.Marshal(units)
	if !strings.Contains(string(encoded), `"source_texts"`) || !strings.Contains(string(encoded), "仅Android") {
		t.Fatal("linked background has no selectable exact source text")
	}
	rows := []map[string]any{}
	for _, c := range claims {
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": "supported", "purpose": "active_action", "source_unit_id": 0, "source_text_index": 1})
	}
	raw, _ := json.Marshal(map[string]any{"coverage": []map[string]any{{"unit_id": 0, "use": "kept", "fact_keys": []string{"a"}}}, "claims": rows})
	var receipt abeeDailyAuditReceipt
	json.Unmarshal(raw, &receipt)
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		row["source_text_index"] = 99
	}
	raw, _ = json.Marshal(map[string]any{"coverage": []map[string]any{{"unit_id": 0, "use": "kept", "fact_keys": []string{"a"}}}, "claims": rows})
	json.Unmarshal(raw, &receipt)
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, facts, facts, "approve", in, nil); err == nil {
		t.Fatal("out of range linked text accepted")
	}
}

func TestDailyAuditForwardMetadataCannotProveItsContents(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].MsgType = "merge_forward"
	in.Messages[0].Body.Content = "Merged and Forwarded Message"
	child := in.Messages[0]
	child.MessageID = "om_child"
	child.ChatID = "oc_origin"
	child.UpperMessageID = "om_sync"
	child.MsgType = "text"
	child.Body.Content = `{"text":"原群已核对来源，接收群仍待验证。"}`
	in.ContextMessages = []larkopenapi.ChatMessage{child}
	facts := []abeeDailyFact{dailyFact("a", "todo", "原群已核对来源，接收群仍待验证。")}
	units, claims, texts := abeeDailyAuditIndex(in, facts, abeeDailyEditorSourceIDs(in))
	rows := []map[string]any{}
	for _, c := range claims {
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": "supported", "purpose": "active_action", "source_unit_id": 0})
	}
	build := func() abeeDailyAuditReceipt {
		raw, _ := json.Marshal(map[string]any{"coverage": []map[string]any{{"unit_id": 0, "use": "kept", "fact_keys": []string{"a"}}}, "claims": rows})
		var r abeeDailyAuditReceipt
		json.Unmarshal(raw, &r)
		return r
	}
	r := build()
	if validateAbeeDailyAuditReceipt(&r, units, claims, texts, facts, facts, "approve", in, nil) == nil {
		t.Fatal("forward placeholder accepted as content evidence")
	}
	for _, row := range rows {
		row["source_text_index"] = 0
	}
	r = build()
	if err := validateAbeeDailyAuditReceipt(&r, units, claims, texts, facts, facts, "approve", in, nil); err != nil {
		t.Fatal(err)
	}
	if len(texts["om_sync"]) != 1 || !strings.Contains(texts["om_sync"][0], "原群已核对来源") {
		t.Fatal("actual forwarded child text unavailable")
	}
}

func TestDailyAuditCanCorrectSourceWithoutRewritingAccurateProse(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"请核对附件。"}`
	actual := in.Messages[0]
	actual.MessageID = "om_actual"
	actual.Body.Content = `{"text":"仅Android，Web不纳入。"}`
	in.Messages = append(in.Messages, actual)
	before := []abeeDailyFact{dailyFact("a", "todo", "仅Android，Web不纳入。")}
	after := append([]abeeDailyFact(nil), before...)
	after[0].SourceMessageIDs = []string{"om_actual"}
	after[0].SyncedMessageID = "om_actual"
	units, claims, texts := abeeDailyAuditIndex(in, before, abeeDailyEditorSourceIDs(in))
	rows := []map[string]any{}
	for _, c := range claims {
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": "corrected", "purpose": "active_action", "source_unit_id": 1})
	}
	raw, _ := json.Marshal(map[string]any{"coverage": []map[string]any{{"unit_id": 0, "use": "background", "fact_keys": []string{}}, {"unit_id": 1, "use": "kept", "fact_keys": []string{"a"}}}, "claims": rows})
	var receipt abeeDailyAuditReceipt
	json.Unmarshal(raw, &receipt)
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, before, after, "revise", in, nil); err != nil {
		t.Fatal(err)
	}
	after[0].SourceMessageIDs = []string{"om_foreign"}
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, before, after, "revise", in, nil); err == nil {
		t.Fatal("source correction escaped the revised fact's evidence")
	}
	before[0].SourceMessageIDs = []string{"om_sync", "om_actual"}
	after[0] = before[0]
	after[0].SourceMessageIDs = []string{"om_actual", "om_sync"}
	units, claims, texts = abeeDailyAuditIndex(in, before, abeeDailyEditorSourceIDs(in))
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, before, after, "revise", in, nil); err == nil {
		t.Fatal("mere source reordering accepted as a correction")
	}
}

func TestDailyAuditClaimHintsOnlyOfferUsableEvidenceKinds(t *testing.T) {
	for _, kind := range []string{"image", "file"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyFactsInput()
			in.Messages[0].MsgType = kind
			in.Messages[0].Body.Content = `{"file_name":"scope.png","image_key":"img_scope"}`
			in.Attachments = []AbeeDailyAttachment{{SourceMessageID: in.Messages[0].MessageID}}
			units, claims, _ := abeeDailyAuditIndex(in, []abeeDailyFact{dailyFact("scope", "todo", "核对截图中的验收范围。")}, abeeDailyEditorSourceIDs(in))
			for _, c := range claims {
				if len(c.ResourceIndexes) != 1 || c.ResourceIndexes[0] != 0 {
					t.Fatalf("resource observation hint lost: %+v", c)
				}
				for _, id := range c.SourceUnitIDs {
					if units[id].ResourceIndex != nil || units[id].MetadataOnly && len(units[id].SourceTexts) == 0 {
						t.Fatalf("unusable direct source offered to reviewer: %+v", units[id])
					}
				}
			}
		})
	}
}

func TestDailyAuditClosedClauseCannotBeKeptAsSupportedFact(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"权限调整为仅财务；错字已改好，无后续工作。"}`
	fact := dailyFact("a", "important_change", "权限调整为仅财务；错字已改好。")
	units, claims, texts := abeeDailyAuditIndex(in, []abeeDailyFact{fact}, abeeDailyEditorSourceIDs(in))
	rows := []map[string]any{}
	coverage := []map[string]any{}
	for _, u := range units {
		coverage = append(coverage, map[string]any{"unit_id": u.ID, "use": "kept", "fact_keys": []string{"a"}})
	}
	for _, c := range claims {
		purpose := "decision"
		id := 0
		if strings.Contains(c.Text, "错字") {
			purpose = "closed"
			id = len(units) - 1
		}
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": "supported", "purpose": purpose, "source_unit_id": id})
	}
	raw, _ := json.Marshal(map[string]any{"coverage": coverage, "claims": rows})
	var receipt abeeDailyAuditReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, []abeeDailyFact{fact}, []abeeDailyFact{fact}, "approve", in, nil); err == nil {
		t.Fatal("truth alone admitted a closed clause into important changes")
	}
}

func TestDailyAuditRemovalMustActuallyRemoveItsClause(t *testing.T) {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"权限调整为仅财务；错字已改好，无后续工作。"}`
	original := dailyFact("a", "important_change", "权限调整为仅财务；错字已改好。")
	after := original
	after.Title = "权限规则" // Merely changing the title does not remove the closed clause.
	units, claims, texts := abeeDailyAuditIndex(in, []abeeDailyFact{original}, abeeDailyEditorSourceIDs(in))
	rows := []map[string]any{}
	coverage := []map[string]any{}
	for _, u := range units {
		coverage = append(coverage, map[string]any{"unit_id": u.ID, "use": "kept", "fact_keys": []string{"a"}})
	}
	for _, c := range claims {
		purpose := "decision"
		verdict := "supported"
		id := 0
		if strings.Contains(c.Text, "错字") {
			purpose = "closed"
			verdict = "removed"
			id = len(units) - 1
		}
		rows = append(rows, map[string]any{"claim_id": c.ID, "verdict": verdict, "purpose": purpose, "source_unit_id": id})
	}
	raw, _ := json.Marshal(map[string]any{"coverage": coverage, "claims": rows})
	var receipt abeeDailyAuditReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	if err := validateAbeeDailyAuditReceipt(&receipt, units, claims, texts, []abeeDailyFact{original}, []abeeDailyFact{after}, "revise", in, nil); err == nil {
		t.Fatal("closed clause retained despite a removed receipt")
	}
}

func TestDailyFinalAuditIdentifiesExactOutputIDsWithoutClaims(t *testing.T) {
	units := []abeeDailyAuditUnit{{ID: 0}, {ID: 1}}
	instruction := abeeDailyAuditInstruction(units, nil)
	if !strings.Contains(instruction, "COVERAGE_UNIT_IDS=[0,1]") || !strings.Contains(instruction, "CLAIM_IDS=[]") {
		t.Fatal("final audit does not give the exact output IDs, including explicit empty claims")
	}
}
