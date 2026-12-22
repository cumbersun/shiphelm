package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoMutableResourceLookup struct {
	data []byte
}

func (f *abeeTodoMutableResourceLookup) GetMessageResource(_ context.Context, _ string, _ larkabee.LarkAttachment) (larkabee.UploadFile, error) {
	return larkabee.UploadFile{Name: "image.png", Data: append([]byte(nil), f.data...)}, nil
}

type abeeTodoUploadingExpert struct {
	abeeTodoAgentFake
	uploaded int
	files    int
	short    bool
	fail     bool
}

type abeeTodoMutatingReviewer struct {
	*abeeTodoUploadingExpert
	lookup *abeeTodoMutableResourceLookup
}

func (f *abeeTodoMutatingReviewer) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	reply, snapshot, err := f.abeeTodoUploadingExpert.AskWithSnapshot(ctx, input)
	f.lookup.data = []byte("changed while reviewing")
	return reply, snapshot, err
}

func (f *abeeTodoUploadingExpert) UploadFiles(_ context.Context, _ larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	f.uploaded++
	f.files = len(files)
	if f.fail {
		return nil, errors.New("upload unavailable")
	}
	if f.short {
		return nil, nil
	}
	return []map[string]any{{"file_id": "fid-1"}}, nil
}

func todoImageEvidence(t *testing.T, lookup *abeeTodoMutableResourceLookup) AbeeTodoEvidence {
	t.Helper()
	message := todoResourceMessage("om_image", "post", `{"content":[[{"tag":"text","text":"图片仅供参考"},{"tag":"img","image_key":"img_1"}]]}`)
	resources, err := ReadAbeeTodoResources(context.Background(), lookup, []larkopenapi.ChatMessage{message})
	if err != nil {
		t.Fatal(err)
	}
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}, Resources: resources, ResourceLookup: lookup})
	if err != nil {
		t.Fatal(err)
	}
	return evidence
}

func TestAbeeTodoResourceEvidenceRequiresExactFrozenBytes(t *testing.T) {
	lookup := &abeeTodoMutableResourceLookup{data: []byte("first image")}
	evidence := todoImageEvidence(t, lookup)
	if len(evidence.Resources) != 1 || evidence.Resources[0].SourceMessageID != "om_image" || len(evidence.Resources[0].SHA256) != 64 {
		t.Fatalf("resource is missing from evidence: %+v", evidence.Resources)
	}
	before, err := evidence.Digest()
	if err != nil {
		t.Fatal(err)
	}
	lookup.data = []byte("second image")
	if err := RequireAbeeTodoResourceFreshness(context.Background(), evidence); err == nil {
		t.Fatal("changed resource bytes passed post-review freshness")
	}
	after := todoImageEvidence(t, lookup)
	afterDigest, err := after.Digest()
	if err != nil || before == afterDigest {
		t.Fatalf("resource byte change did not change evidence digest: %s %s %v", before, afterDigest, err)
	}
	message := todoResourceMessage("om_image", "post", `{"content":[[{"tag":"text","text":"图片仅供参考"},{"tag":"img","image_key":"img_1"}]]}`)
	resources, _ := ReadAbeeTodoResources(context.Background(), lookup, []larkopenapi.ChatMessage{message})
	resources[0].File.Data[0] = 'X'
	start, end := todoEvidenceWindow()
	if _, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}, Resources: resources, ResourceLookup: lookup}); err == nil {
		t.Fatal("bytes that differ from recorded hash passed freeze")
	}
}

func TestAbeeTodoResourceManifestIgnoresPageOrder(t *testing.T) {
	lookup := &abeeTodoMutableResourceLookup{data: []byte("same image")}
	first := todoResourceMessage("om_first", "image", `{"image_key":"img_1"}`)
	second := todoResourceMessage("om_second", "image", `{"image_key":"img_2"}`)
	start, end := todoEvidenceWindow()
	freeze := func(messages []larkopenapi.ChatMessage) string {
		t.Helper()
		resources, err := ReadAbeeTodoResources(context.Background(), lookup, messages)
		if err != nil {
			t.Fatal(err)
		}
		evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
			Messages: messages, Resources: resources, ResourceLookup: lookup})
		if err != nil {
			t.Fatal(err)
		}
		digest, err := evidence.Digest()
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	if freeze([]larkopenapi.ChatMessage{first, second}) != freeze([]larkopenapi.ChatMessage{second, first}) {
		t.Fatal("Lark page order changed the resource run identity")
	}
}

func TestAbeeTodoResourceExpertsRequireIndependentUploadsAndCoverage(t *testing.T) {
	evidence := todoImageEvidence(t, &abeeTodoMutableResourceLookup{data: []byte("image bytes")})
	extraction := `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"none"}],"resource_coverage":[{"resource_handle":"om_image/0","status":"read"}],"candidates":[]}`
	review := `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"checked"}],"resource_coverage":[{"resource_handle":"om_image/0","status":"checked"}],"verdicts":[]}`
	extractor := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: extraction}}
	reviewer := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: review}}
	result, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, evidence)
	if err != nil || !result.Ready || extractor.uploaded != 1 || reviewer.uploaded != 1 || extractor.files != 1 || reviewer.files != 1 {
		t.Fatalf("resources not independently delivered: %+v %v; uploads=%d,%d", result, err, extractor.uploaded, reviewer.uploaded)
	}
	if !strings.Contains(extractor.prompt, `"resource_handle":"om_image/0"`) || !strings.Contains(reviewer.prompt, `"resource_handle":"om_image/0"`) {
		t.Fatal("frozen resource manifest was omitted from expert prompts")
	}
	for name, mutate := range map[string]func(*abeeTodoUploadingExpert, *abeeTodoUploadingExpert){
		"extract_upload_partial": func(a, _ *abeeTodoUploadingExpert) { a.short = true },
		"review_upload_partial":  func(_, b *abeeTodoUploadingExpert) { b.short = true },
		"extract_no_coverage": func(a, _ *abeeTodoUploadingExpert) {
			a.reply = strings.Replace(extraction, `,"resource_coverage":[{"resource_handle":"om_image/0","status":"read"}]`, "", 1)
		},
		"review_no_coverage": func(_, b *abeeTodoUploadingExpert) {
			b.reply = strings.Replace(review, `,"resource_coverage":[{"resource_handle":"om_image/0","status":"checked"}]`, "", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: extraction}}
			b := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: review}}
			mutate(a, b)
			if got, err := RunAbeeTodoAgents(context.Background(), a, b, evidence); err == nil || got.Ready {
				t.Fatalf("incomplete expert resource evidence accepted: %+v %v", got, err)
			}
		})
	}
	evidence.resourceFiles[0].Data[0] = 'X'
	if got, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, evidence); err == nil || got.Ready {
		t.Fatalf("mutated bytes after freeze reached experts: %+v %v", got, err)
	}
}

func TestAbeeTodoUnreadImageRequiresStrictDeferReceipts(t *testing.T) {
	evidence := todoImageEvidence(t, &abeeTodoMutableResourceLookup{data: []byte("unread image")})
	// A dev Limen run correctly deferred an unread PNG but added explanatory
	// fields. Reject that response rather than mistaking it for a valid receipt.
	withExtras := `{"schema_version":"1","mode":"extract_group_todo","coverage":[{"source_handle":"om_image","status":"defer","reason":"cannot read image"}],"candidates":[],"resource_coverage":[{"resource_handle":"om_image/0","status":"defer","reason":"binary"}]}`
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(withExtras)); err == nil {
		t.Fatal("extra model fields passed the extraction contract")
	}
	extractionJSON := `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"defer"}],"candidates":[],"resource_coverage":[{"resource_handle":"om_image/0","status":"defer"}]}`
	extraction, err := ValidateAbeeTodoExtraction(evidence, []byte(extractionJSON))
	if err != nil {
		t.Fatalf("strict unread-image defer receipt was rejected: %v", err)
	}
	reviewJSON := `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"needs_recheck"}],"verdicts":[],"resource_coverage":[{"resource_handle":"om_image/0","status":"needs_recheck"}]}`
	review, err := ValidateAbeeTodoReview(evidence, extraction, []byte(reviewJSON))
	if err != nil || review.Ready {
		t.Fatalf("unread-image review became executable: %+v %v", review, err)
	}
}

func TestAbeeTodoUnreadContextResourceCannotAdvanceCurrentSources(t *testing.T) {
	lookup := &abeeTodoMutableResourceLookup{data: []byte("old image")}
	current := todoEvidenceMessage("om_current", "这个我来处理")
	old := todoResourceMessage("om_old", "image", `{"image_key":"img_old"}`)
	old.CreateTime = "1792292400000"
	resources, err := ReadAbeeTodoResources(context.Background(), lookup, []larkopenapi.ChatMessage{current, old})
	if err != nil {
		t.Fatal(err)
	}
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{current}, ContextMessages: []larkopenapi.ChatMessage{old}, Resources: resources, ResourceLookup: lookup})
	if err != nil {
		t.Fatal(err)
	}
	badExtract := `{"schema_version":"1","coverage":[{"source_handle":"om_current","status":"none"}],"resource_coverage":[{"resource_handle":"om_old/0","status":"defer"}],"candidates":[]}`
	if _, err := ValidateAbeeTodoExtraction(evidence, []byte(badExtract)); err == nil {
		t.Fatal("unread context was silently treated as unrelated to current source")
	}
	goodExtract := strings.Replace(badExtract, `"status":"none"`, `"status":"defer"`, 1)
	extraction, err := ValidateAbeeTodoExtraction(evidence, []byte(goodExtract))
	if err != nil {
		t.Fatal(err)
	}
	badReview := `{"schema_version":"1","coverage":[{"source_handle":"om_current","status":"checked"}],"resource_coverage":[{"resource_handle":"om_old/0","status":"needs_recheck"}],"verdicts":[]}`
	if _, err := ValidateAbeeTodoReview(evidence, extraction, []byte(badReview)); err == nil {
		t.Fatal("review hid unchecked context material")
	}
	goodReview := strings.Replace(badReview, `"status":"checked"`, `"status":"needs_recheck"`, 1)
	review, err := ValidateAbeeTodoReview(evidence, extraction, []byte(goodReview))
	if err != nil || review.Ready {
		t.Fatalf("unchecked context became ready: %+v %v", review, err)
	}
}

func TestAbeeTodoChangedAttachmentCannotRecordNoTodoReceipt(t *testing.T) {
	lookup := &abeeTodoMutableResourceLookup{data: []byte("original image")}
	message := todoResourceMessage("om_image", "post", `{"content":[[{"tag":"text","text":"图片仅供参考"},{"tag":"img","image_key":"img_1"}]]}`)
	resources, err := ReadAbeeTodoResources(context.Background(), lookup, []larkopenapi.ChatMessage{message})
	if err != nil {
		t.Fatal(err)
	}
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message}, Resources: resources, ResourceLookup: lookup},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	extractor := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"none"}],"resource_coverage":[{"resource_handle":"om_image/0","status":"read"}],"candidates":[]}`}}
	reviewer := &abeeTodoMutatingReviewer{abeeTodoUploadingExpert: &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"checked"}],"resource_coverage":[{"resource_handle":"om_image/0","status":"checked"}],"verdicts":[]}`}}, lookup: lookup}
	store := &abeeTodoRunStoreFake{}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_image": {message}}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "resource-change",
		ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
	result, runID, err := RunAbeeTodoReviewedWindow(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}},
		reader, store, extractor, reviewer, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err == nil || runID != "run-1" || result.Ready || store.recorded {
		t.Fatalf("changed attachment recorded a no-TODO receipt: %+v %q %+v %v", result, runID, store, err)
	}
}
