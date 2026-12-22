package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoSameWindowDeadlineUsesReviewedCorrection(t *testing.T) {
	start, end := todoEvidenceWindow()
	main := todoEvidenceMessage("om_original", "我负责核对支付字段，11月10日前完成")
	change := todoEvidenceMessage("om_change", "支付字段核对改为11月12日前完成，不要另建")
	change.CreateTime = "1792378813000"
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{main, change}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	correction := map[string]string{"source_handle": "om_change", "quote": "支付字段核对改为11月12日前完成，不要另建"}
	deadline := map[string]string{"status": "resolved", "quote": correction["quote"], "date": "2026-11-12", "timezone": "Asia/Taipei"}
	c := map[string]any{"candidate_handle": "c1", "source_handle": "om_original", "evidence_quote": "我负责核对支付字段，11月10日前完成", "action": "核对支付字段", "decision": "create", "assignee_kind": "absent", "due_text": "11月12日前", "deadline": deadline, "deadline_source": correction, "supplements": []any{correction}}
	proposal := map[string]any{"schema_version": "2", "coverage": []any{map[string]string{"source_handle": "om_original", "status": "candidate"}, map[string]string{"source_handle": "om_change", "status": "none"}}, "candidates": []any{c}}
	raw, _ := json.Marshal(proposal)
	ex, err := ValidateAbeeTodoExtraction(e, raw)
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]any{"candidate_handle": "c1", "decision": "accept", "evidence_quote": c["evidence_quote"], "reason": "同一作者同窗明确改期", "deadline": deadline, "deadline_source": correction, "supplements": []any{correction}}
	audit := map[string]any{"schema_version": "2", "coverage": []any{map[string]string{"source_handle": "om_original", "status": "checked"}, map[string]string{"source_handle": "om_change", "status": "checked"}}, "verdicts": []any{v}}
	raw, _ = json.Marshal(audit)
	r, err := ValidateAbeeTodoReview(e, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.ResultDigest = strings.Repeat("a", 64)
	r.RecognizedAt = end.Add(time.Minute)
	plan, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if plan[0].Item.DueDate != "2026-11-12" || plan[0].Item.SourceMessageID != "om_original" || len(plan[0].SupplementSourceIDs) != 1 || plan[0].SupplementSourceIDs[0] != "om_change" {
		t.Fatalf("correction lost: %+v", plan[0])
	}
	t.Run("Postgres keeps one original identity with final deadline and correction receipt", func(t *testing.T) {
		db := tasklistPipelineDB(t)
		runs, items := repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db)
		digest, _ := e.Digest()
		id, err := runs.Freeze(t.Context(), repo.AbeeTodoRun{Environment: "test", AppID: "deadline-correction", ChatID: e.ChatID, MembershipGeneration: 3, RunKind: "daily", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: strings.Repeat("b", 64), ResourcePartition: abeeTodoResourcePartitionJSON(e)})
		if err != nil {
			t.Fatal(err)
		}
		for i := range plan {
			plan[i].Item.AppID = "deadline-correction"
		}
		made, err := items.SubmitReviewedRun(t.Context(), id, "test", "deadline-correction", digest, r.ResultDigest, plan)
		if err != nil || len(made) != 1 {
			t.Fatalf("submit: %v %v", made, err)
		}
		stored, found, err := items.Load(t.Context(), made[0].ID, "test", "deadline-correction")
		if err != nil || !found || stored.DueDate != "2026-11-12" || stored.SourceMessageID != "om_original" || !strings.Contains(stored.Description, "11月12日") {
			t.Fatalf("stored corrected item: %+v %v", stored, err)
		}
		frozen, err := runs.Load(t.Context(), id, "test", "deadline-correction")
		if err != nil || !strings.Contains(frozen.ResourcePartition, "om_change") {
			t.Fatalf("correction receipt missing: %v", err)
		}
		replay, err := items.SubmitReviewedRun(t.Context(), id, "test", "deadline-correction", digest, r.ResultDigest, plan)
		if err != nil || len(replay) != 1 || replay[0].ID != made[0].ID {
			t.Fatalf("replay changed original identity: %v %v", replay, err)
		}
	})
	t.Run("independent reviewer must confirm correction source", func(t *testing.T) {
		delete(v, "deadline_source")
		raw, _ := json.Marshal(audit)
		if _, err := ValidateAbeeTodoReview(e, ex, raw); err == nil {
			t.Fatal("unreviewed correction accepted")
		}
	})
}

func TestTodoOrdinaryLinkKeepsIndependentTextForDualReview(t *testing.T) {
	start, end := todoEvidenceWindow()
	for _, kind := range []string{"text", "post"} {
		t.Run(kind, func(t *testing.T) {
			body := `{"text":"我来整理登录复现记录，参考 https://example.com/"}`
			if kind == "post" {
				body = `{"content":[[{"tag":"text","text":"我来整理登录复现记录，参考"},{"tag":"a","href":"https://example.com/","text":"资料"}]]}`
			}
			m := todoResourceMessage("om_link", kind, body)
			resources, err := ReadAbeeTodoResources(t.Context(), nil, []larkopenapi.ChatMessage{m})
			if err != nil {
				t.Fatal(err)
			}
			e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}, Resources: resources})
			if err != nil || len(e.Sources) != 1 || len(e.Resources) != 0 {
				t.Fatalf("evidence=%+v err=%v", e, err)
			}
			if err := validateAbeeTodoContextIndependence(e, "om_link", "", "create"); err == nil {
				t.Fatal("unread reference accepted without independent text evidence")
			}
			if err := validateAbeeTodoContextIndependence(e, "om_link", "我来整理登录复现记录", "create"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTodoDeadlineCorrectionRejectsUnboundOrUnauthorizedEvidence(t *testing.T) {
	start, end := todoEvidenceWindow()
	makeEvidence := func() AbeeTodoEvidence {
		main := todoEvidenceMessage("om_original", "我负责核对支付字段，11月10日前完成")
		next := todoEvidenceMessage("om_change", "支付字段核对改为11月12日前完成，不要另建")
		next.CreateTime = "1792378813000"
		e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{main, next}})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	makeCandidate := func() AbeeTodoExtractCandidate {
		s := AbeeTodoSupplement{SourceHandle: "om_change", Quote: "支付字段核对改为11月12日前完成，不要另建"}
		return AbeeTodoExtractCandidate{SourceHandle: "om_original", SourceSenderOpenID: "ou_sender", Decision: "create", AssigneeKind: "absent", Deadline: &AbeeTodoDeadlineParameters{Status: "resolved"}, DeadlineSource: &s, Supplements: []AbeeTodoSupplement{s}}
	}
	for _, name := range []string{"foreign_author", "earlier", "outside_window", "missing_source", "different_quote", "submitted", "scope_conflict"} {
		t.Run(name, func(t *testing.T) {
			e, c := makeEvidence(), makeCandidate()
			for i := range e.Sources {
				if e.Sources[i].Handle == "om_change" {
					switch name {
					case "foreign_author":
						e.Sources[i].SenderOpenID = "ou_other"
					case "earlier":
						e.Sources[i].CreatedAt = start.Format(time.RFC3339)
					case "outside_window":
						e.Sources[i].CreatedAt = end.Format(time.RFC3339)
					case "missing_source":
						e.Sources[i].Handle = "om_else"
					}
				}
			}
			switch name {
			case "different_quote":
				c.DeadlineSource.Quote = "虚构改期"
			case "scope_conflict":
				c.DeadlineScopeQuote = "11月10日前"
			case "submitted":
				e.priorSubmittedActions = []repo.AbeeTodoSubmittedAction{{SourceMessageID: "om_original", LocalStatus: "PENDING"}}
			}
			if err := validateAbeeTodoDeadlineSource(e, c); err == nil {
				t.Fatal("invalid correction accepted")
			}
		})
	}
}
