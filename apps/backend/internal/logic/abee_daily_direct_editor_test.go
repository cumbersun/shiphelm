package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type dailyDiscardedDraftDependency struct{ calls, uploads int }

func (f *dailyDiscardedDraftDependency) AskWithSnapshot(context.Context, larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	return "", nil, errors.New("discarded draft generator unavailable")
}

func (f *dailyDiscardedDraftDependency) UploadFiles(context.Context, larkabee.AskInput, []larkabee.UploadFile) ([]map[string]any, error) {
	f.uploads++
	return nil, errors.New("attachment coverage unavailable")
}

func TestDailyTextSourceEditorDoesNotDependOnDiscardedDraft(t *testing.T) {
	for _, scope := range []string{"unbound", "auto_requirement"} {
		t.Run(scope, func(t *testing.T) {
			in := dailyEditorInput()
			in.Environment, in.LocalDate = "test", "2026-10-21"
			in.GroupScope = scope
			if scope == "auto_requirement" {
				in.GroupRequirement = &AbeeDailyGroupRequirement{ID: "req-one", Title: "行情验收"}
			}
			editor := &dailySourceAuditCapture{}
			in.reviewer = editor
			unused := &dailyDiscardedDraftDependency{}
			got, err := GenerateAbeeDailyDraft(context.Background(), nil, unused, nil, nil, in)
			if err != nil || unused.calls != 0 || len(editor.inputs) != 2 || got.Outcome != "changes" || got.Review == nil || got.Review.AuditStatus != "approve" || got.Review.AuditedUnits == 0 || got.Review.AuditedClaims == 0 {
				t.Fatalf("source-first publication still depends on discarded draft: err=%v summary=%d editor=%d outcome=%s review=%+v", err, unused.calls, len(editor.inputs), got.Outcome, got.Review)
			}
			if !strings.Contains(editor.inputs[0].Prompt, "review_mode=edit") || !strings.Contains(editor.inputs[1].Prompt, "review_mode=factual_final_audit") || strings.Contains(editor.inputs[0].Prompt, `"candidate_facts":`) {
				t.Fatal("fresh source selection and independent factual audit not separated")
			}
		})
	}
}

func TestDailyDirectEditorRetainsAuthorVerificationAndTrustedObjectLink(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	in.Messages[0].Sender.ID = "ou_a"
	in.Messages[0].Body.Content = `{"text":"REQ-5237 行情范围：仅iOS仍需验收，修复已结束。"}`
	in.trustedObjectOrigin = "https://codrive.example.com"
	const link = "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=56f97377-7f3e-4cdd-a746-38f28ec86927"
	in.verifiedObjectURL = func(context.Context, AbeeDailyVerification) string { return link }
	v := &dailyDraftVerifier{reply: `{"schema_version":"1","results":[{"source_message_id":"om_sync","reference":"REQ-5237","object_type":"requirement","object_id":"56f97377-7f3e-4cdd-a746-38f28ec86927","status":"verified"}]}`}
	var edited map[string]any
	_ = json.Unmarshal([]byte(dailySourceRewriteFixture("仅iOS仍需验收。")), &edited)
	edited["facts"].([]any)[0].(map[string]any)["reference"] = "REQ-5237"
	reply, _ := json.Marshal(edited)
	editor := &dailyEditorFake{reply: string(reply)}
	in.reviewer = editor
	unused := &dailyDiscardedDraftDependency{}
	got, err := GenerateAbeeDailyDraft(context.Background(), v, unused,
		dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
			return larkabee.UserIdentity{UserID: "user-a", UserKey: "ou_a"}, nil
		}), larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "private-author-session", nil }), in)
	if err != nil || len(v.calls) != 1 || unused.calls != 0 || len(got.objectReferences) != 1 || !strings.Contains(got.CardBody, link) || !strings.Contains(editor.input.Prompt, `"status":"verified"`) || strings.Contains(editor.input.Prompt, "private-author-session") || editor.input.SessionToken != "" {
		t.Fatalf("direct source edit lost verified provenance or borrowed identity: err=%v author_calls=%d unused=%d references=%d", err, len(v.calls), unused.calls, len(got.objectReferences))
	}
}

func TestDailyDirectEditorUnreadEvidenceSkipRemainsIncomplete(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	in.InputWarnings = []string{"material unavailable"}
	in.reviewer = &dailyEditorFake{reply: `{"verdict":"skip","decision":"skip","markdown":"","issues":[{"code":"no_supported_change","keys":[],"source_message_ids":["om_sync"],"reason":"unavailable material does not prove no change"}]}`}
	got, err := GenerateAbeeDailyDraft(context.Background(), nil, &dailyDiscardedDraftDependency{}, nil, nil, in)
	if err != nil || got.Outcome != "incomplete" || got.Review == nil || got.Review.AuditStatus != "approve" || len(got.InputWarnings) == 0 || got.CardBody != "" {
		t.Fatalf("unread evidence silently treated as no change: err=%v outcome=%s review=%+v", err, got.Outcome, got.Review)
	}
}

func TestDailyDirectEditorDoesNotBypassAttachmentCoverageOrLegacyGenerator(t *testing.T) {
	for _, attachments := range []bool{false, true} {
		in := dailyEditorInput()
		in.Environment, in.LocalDate = "test", "2026-10-21"
		generator := &dailyDiscardedDraftDependency{}
		editor := &dailySourceAuditCapture{}
		if attachments {
			in.reviewer = editor
			in.GroupScope = "unbound"
			in.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "evidence.txt", Data: []byte("material")}}}
		}
		_, err := GenerateAbeeDailyDraft(context.Background(), nil, generator, nil, nil, in)
		if err == nil || len(editor.inputs) != 0 || (attachments && generator.uploads != 1) || (!attachments && generator.calls != 1) {
			t.Fatalf("existing required dependency bypassed: attachments=%v err=%v uploads=%d generation=%d editor=%d", attachments, err, generator.uploads, generator.calls, len(editor.inputs))
		}
	}
}

func TestDailyDirectEditorFailureIsNotAPublishableFallback(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	in.reviewer = &dailyEditorFake{reply: `{"verdict":"approve","issues":[]}`}
	unused := &dailyDiscardedDraftDependency{}
	got, err := GenerateAbeeDailyDraft(context.Background(), nil, unused, nil, nil, in)
	// 审稿失败后改由撰稿专家直接生成一次；它也失败时没有可发内容，空种子绝不发布，本窗口重试。
	if err == nil || unused.calls != 1 || got.CardBody != "" {
		t.Fatalf("unreviewed seed was accepted: err=%v summary=%d outcome=%s review=%+v", err, unused.calls, got.Outcome, got.Review)
	}
}

type dailyRejectEditorUpload struct {
	dailySourceAuditCapture
	uploads int
}

func (f *dailyRejectEditorUpload) UploadFiles(context.Context, larkabee.AskInput, []larkabee.UploadFile) ([]map[string]any, error) {
	f.uploads++
	return nil, errors.New("fixture upload failure")
}

func TestDailyFinalEditorUploadFailureRebuildsAndAuditsFromText(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate, in.GroupScope = "prod", "2026-10-21", "auto_requirement"
	in.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "file.csv", Data: []byte("fixture")}}}
	prior, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "stage_result", "附件旧稿独有的结论。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	editor := &dailyRejectEditorUpload{}
	for _, last := range []bool{false, true} {
		in.lastProcessingAttempt = last
		got, err := ReviewAbeeDailySummary(context.Background(), editor, in, prior)
		if err != nil || got.Review == nil {
			t.Fatalf("review: %v", err)
		}
		if !last {
			if got.Review.Status != "unavailable" || len(editor.inputs) != 0 {
				t.Fatal("early failure must retry with all files")
			}
			continue
		}
		if got.Review.AuditStatus != "approve" || len(editor.inputs) != 2 || editor.uploads != 2 || len(got.InputWarnings) == 0 || strings.Contains(got.CardBody, "附件旧稿") {
			t.Fatalf("review did not rebuild text-only result: %+v", got.Review)
		}
		for _, r := range editor.inputs {
			if len(r.Files) != 0 || strings.Contains(r.Prompt, "附件旧稿") || !strings.Contains(r.Prompt, "本轮附件未能读取") {
				t.Fatal("stale/unmarked evidence reached review")
			}
		}
	}
}

type dailyFormatRejectEditorUpload struct {
	dailySourceAuditCapture
	uploads int
}

func (f *dailyFormatRejectEditorUpload) UploadFiles(context.Context, larkabee.AskInput, []larkabee.UploadFile) ([]map[string]any, error) {
	f.uploads++
	return nil, fmt.Errorf("upload to limen: %w", &larkabee.LimenHTTPError{Status: http.StatusUnprocessableEntity, Code: "ATTACHMENT_FORMAT_UNSUPPORTED"})
}

func TestDailyEditorRejectedUploadRebuildsFromTextBeforeLastAttempt(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate, in.GroupScope = "prod", "2026-10-21", "auto_requirement"
	in.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "bundle.zip", Data: []byte("fixture")}}}
	prior, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "stage_result", "附件旧稿独有的结论。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	editor := &dailyFormatRejectEditorUpload{}
	in.lastProcessingAttempt = false
	got, err := ReviewAbeeDailySummary(context.Background(), editor, in, prior)
	if err != nil || got.Review == nil || got.Review.AuditStatus != "approve" || editor.uploads != 1 || len(editor.inputs) != 2 || len(got.InputWarnings) == 0 || strings.Contains(got.CardBody, "附件旧稿") {
		t.Fatalf("rejected editor upload did not rebuild a text-only review: uploads=%d edits=%d review=%+v err=%v", editor.uploads, len(editor.inputs), got.Review, err)
	}
	for _, r := range editor.inputs {
		if len(r.Files) != 0 || !strings.Contains(r.Prompt, "本轮附件未能读取") {
			t.Fatal("unmarked or file-bearing evidence reached review")
		}
	}
}
