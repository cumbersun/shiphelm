package logic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

// runtimeEvidenceExpert models the ISH runtime: one run may reference up to
// twenty original uploads, and container formats such as ZIP are refused.
type runtimeEvidenceExpert struct {
	ordinaryDailyAskerFake
	expected []larkabee.UploadFile
	received int
}

func (f *runtimeEvidenceExpert) UploadFiles(_ context.Context, _ larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	if len(files) > maxAbeeEvidenceFilesPerRun {
		return nil, fmt.Errorf("runtime permits at most %d attachments per run", maxAbeeEvidenceFilesPerRun)
	}
	if len(files) != len(f.expected) {
		return nil, fmt.Errorf("upload omitted evidence")
	}
	out := make([]map[string]any, 0, len(files))
	for i, file := range files {
		if strings.HasSuffix(strings.ToLower(file.Name), ".zip") {
			return nil, fmt.Errorf("upload to limen: %w", &larkabee.LimenHTTPError{Status: 422, Code: "ATTACHMENT_FORMAT_UNSUPPORTED"})
		}
		if file.Name != f.expected[i].Name || !bytes.Equal(file.Data, f.expected[i].Data) {
			return nil, fmt.Errorf("upload changed original file %d", i)
		}
		out = append(out, map[string]any{"file_id": fmt.Sprintf("file-%d", i)})
	}
	f.received = len(files)
	return out, nil
}
func TestAbeeOrdinarySixFileWindowUploadsEveryOriginalWithoutBundle(t *testing.T) {
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_plain", GroupScope: "unbound", LocalDate: "2026-10-24", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	rows := []map[string]string{}
	expected := []larkabee.UploadFile{}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("om_%d", i)
		m := todoEvidenceMessage(id, "仅作范围资料")
		m.ChatID = input.ChatID
		m.CreateTime = fmt.Sprint(start.Add(time.Minute).UnixMilli())
		m.UpdateTime = m.CreateTime
		input.Messages = append(input.Messages, m)
		f := larkabee.UploadFile{Name: "../scope.csv", Data: []byte(fmt.Sprint("original-", i))}
		expected = append(expected, f)
		input.Attachments = append(input.Attachments, AbeeDailyAttachment{SourceMessageID: id, File: f})
		rows = append(rows, map[string]string{"source_message_id": id, "name": f.Name, "sha256": fmt.Sprintf("%x", sha256.Sum256(f.Data)), "status": "read"})
	}
	reply, _ := json.Marshal(map[string]any{"decision": "skip", "markdown": "", "resource_coverage": rows})
	f := &runtimeEvidenceExpert{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(reply), snapshot: []map[string]any{{"type": "ai"}}}, expected: expected}
	result, err := GenerateAbeeDailyOrdinarySummary(context.Background(), f, input)
	if err != nil || result.Outcome != "no_change" || f.received != 6 || len(f.input.Files) != 6 || strings.Contains(f.input.Prompt, "evidence_bundle") {
		t.Fatalf("six sources lost at runtime boundary: received=%d files=%d result=%+v err=%v", f.received, len(f.input.Files), result, err)
	}
}
func TestAbeeTodoBothExpertsIndependentlyReadSixOriginalResources(t *testing.T) {
	start, end := todoEvidenceWindow()
	messages := []larkopenapi.ChatMessage{}
	for i := 0; i < 6; i++ {
		messages = append(messages, todoResourceMessage(fmt.Sprintf("om_%d", i), "file", fmt.Sprintf(`{"file_key":"key-%d","file_name":"scope.csv"}`, i)))
	}
	resources, err := ReadAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{}, messages)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: messages, Resources: resources, ResourceLookup: abeeTodoResourceLookupFake{}})
	if err != nil {
		t.Fatal(err)
	}
	coverage := []map[string]string{}
	checked := []map[string]string{}
	read := []map[string]string{}
	verified := []map[string]string{}
	for _, s := range evidence.Sources {
		coverage = append(coverage, map[string]string{"source_handle": s.Handle, "status": "none"})
		checked = append(checked, map[string]string{"source_handle": s.Handle, "status": "checked"})
	}
	for _, r := range evidence.Resources {
		read = append(read, map[string]string{"resource_handle": r.Handle, "status": "read"})
		verified = append(verified, map[string]string{"resource_handle": r.Handle, "status": "checked"})
	}
	a, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": coverage, "candidates": []any{}, "resource_coverage": read})
	b, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": checked, "verdicts": []any{}, "resource_coverage": verified})
	extract := &runtimeEvidenceExpert{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(a)}, expected: evidence.resourceFiles}
	review := &runtimeEvidenceExpert{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(b)}, expected: evidence.resourceFiles}
	result, err := RunAbeeTodoAgents(context.Background(), extract, review, evidence)
	if err != nil || !result.Ready || len(result.Accepted) != 0 || extract.received != 6 || review.received != 6 || strings.Contains(extract.input.Prompt, "evidence_bundle") || strings.Contains(review.input.Prompt, "evidence_bundle") {
		t.Fatalf("independent resource coverage failed: extract=%d review=%d result=%+v err=%v", extract.received, review.received, result, err)
	}
}

type formalRuntimeEvidenceExpert struct {
	dailySummaryAskerFake
	runtime runtimeEvidenceExpert
}

func (f *formalRuntimeEvidenceExpert) UploadFiles(ctx context.Context, input larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	return f.runtime.UploadFiles(ctx, input, files)
}
func TestAbeeRequirementSummaryUploadsAllSixOriginalResources(t *testing.T) {
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", GroupScope: "auto_requirement", LocalDate: "2026-10-24", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	files := []larkabee.UploadFile{}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("om_%d", i)
		m := todoEvidenceMessage(id, "仅作范围资料")
		m.ChatID = input.ChatID
		m.CreateTime = fmt.Sprint(start.Add(time.Minute).UnixMilli())
		m.UpdateTime = m.CreateTime
		input.Messages = append(input.Messages, m)
		file := larkabee.UploadFile{Name: fmt.Sprintf("scope-%d.csv", i), Data: []byte(fmt.Sprint("original-", i))}
		files = append(files, file)
		input.Attachments = append(input.Attachments, AbeeDailyAttachment{SourceMessageID: id, File: file})
	}
	fake := &formalRuntimeEvidenceExpert{dailySummaryAskerFake: dailySummaryAskerFake{reply: dailySkipReply}, runtime: runtimeEvidenceExpert{expected: files}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "no_change" || fake.runtime.received != 6 || len(fake.input.Files) != 6 || strings.Contains(fake.input.Prompt, "evidence_bundle") {
		t.Fatalf("formal summary lost evidence: received=%d files=%d result=%+v err=%v", fake.runtime.received, len(fake.input.Files), result, err)
	}
}

func TestAbeeEvidenceUploadsNeverPackAndRefuseMoreThanRunLimit(t *testing.T) {
	files := make([]larkabee.UploadFile, maxAbeeEvidenceFilesPerRun)
	for i := range files {
		files[i] = larkabee.UploadFile{Name: fmt.Sprintf("scope-%d.csv", i), Data: []byte{byte(i)}}
	}
	got, err := prepareAbeeEvidenceUploads(files)
	if err != nil || len(got) != maxAbeeEvidenceFilesPerRun || got[0].Name != "scope-0.csv" {
		t.Fatalf("files within the run limit must be uploaded as originals: n=%d err=%v", len(got), err)
	}
	if _, err := prepareAbeeEvidenceUploads(append(files, larkabee.UploadFile{Name: "extra.csv", Data: []byte("x")})); err == nil {
		t.Fatal("an over-limit pack must fail explicitly instead of producing a container the runtime refuses")
	}
}
