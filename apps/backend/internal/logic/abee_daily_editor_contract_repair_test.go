package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"strings"
	"testing"
)

type dailyMissingVerdictRepair struct {
	calls    int
	repaired bool
}

func (f *dailyMissingVerdictRepair) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if f.calls == 1 || !strings.Contains(in.Prompt, "verdict is required") {
		reply = strings.Replace(reply, `"verdict":"revise"`, `"verdict":""`, 1)
	} else {
		f.repaired = true
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorMissingVerdictHasActionableBoundedRepair(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyMissingVerdictRepair{}
	got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
	if err != nil || got.Review == nil || got.Review.Status != "revise" || fake.calls != 2 || !fake.repaired {
		t.Fatalf("missing verdict was not repaired with an explicit reason: review=%+v calls=%d err=%v", got.Review, fake.calls, err)
	}
}

type dailyExtraFieldRepair struct {
	calls    int
	repaired bool
}

func (f *dailyExtraFieldRepair) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if f.calls == 1 || !strings.Contains(in.Prompt, "unknown field") || !strings.Contains(in.Prompt, "review_mode") {
		reply = strings.Replace(reply, "{", `{"review_mode":"edit",`, 1)
	} else {
		f.repaired = true
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorUnknownFieldHasActionableBoundedRepair(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyExtraFieldRepair{}
	got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
	if err != nil || got.Review == nil || got.Review.Status != "revise" || fake.calls != 2 || !fake.repaired {
		t.Fatalf("extra field not repaired: review=%+v calls=%d err=%v", got.Review, fake.calls, err)
	}
}

type dailyEditAuditReceiptRepair struct{ calls int }

func (f *dailyEditAuditReceiptRepair) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if !strings.Contains(in.Prompt, "edit禁止返回audit_receipt") {
		reply = strings.Replace(reply, "{", `{"audit_receipt":{"note":"编辑阶段误带终审回执"},`, 1)
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorSeparatesEditFromAuditReceipt(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyEditAuditReceiptRepair{}
	got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
	if err != nil || got.Review == nil || got.Review.Status != "revise" {
		t.Fatalf("edit/audit contract mixed: review=%+v calls=%d err=%v", got.Review, fake.calls, err)
	}
}

type dailyUnverifiedReferenceRepair struct {
	calls    int
	repaired bool
}

func (f *dailyUnverifiedReferenceRepair) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if f.calls == 1 || !strings.Contains(in.Prompt, "daily fact object reference unverified") {
		reply = strings.Replace(reply, `"key":"a"`, `"key":"a","reference":"invented_object"`, 1)
	} else {
		f.repaired = true
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorUnverifiedReferenceHasActionableBoundedRepair(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyUnverifiedReferenceRepair{}
	got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
	if err != nil || got.Review == nil || got.Review.Status != "revise" || fake.calls != 2 || !fake.repaired {
		t.Fatalf("unverified reference not repaired: review=%+v calls=%d err=%v", got.Review, fake.calls, err)
	}
}
