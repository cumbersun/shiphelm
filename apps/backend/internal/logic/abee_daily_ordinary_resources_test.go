package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryResourceAskerFake struct {
	ordinaryDailyAskerFake
	files   []larkabee.UploadFile
	partial bool
}

func TestAbeeOrdinaryUploadUsesOnlyFrozenJobNamespace(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/limen/api/v1/uploads" || !strings.HasPrefix(r.Header.Get("X-Gate-User-Id"), "codrive-abee-ordinary-daily-") || r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("X-Limen-Token") != "platform-token" {
			t.Error("upload has wrong endpoint or identity")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil || len(r.MultipartForm.File["files"]) != 1 {
			t.Error("upload omitted bytes")
		}
		fmt.Fprint(w, `{"file_ids":[{"file_id":"uploaded"}]}`)
	}))
	defer server.Close()
	client, err := NewAbeeDailyOrdinarySummaryLimenClient(config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform-token", DailySummaryOrdinaryExpertKey: "codrive_abee_daily_ordinary_summary"}})
	if err != nil {
		t.Fatal(err)
	}
	files := []larkabee.UploadFile{{Name: "scope.csv", Data: []byte("a,b")}}
	if _, err = client.UploadFiles(context.Background(), larkabee.AskInput{}, files); err == nil || requests != 0 {
		t.Fatal("unscoped upload accepted")
	}
	joined := time.Now().Add(-time.Hour)
	job, err := client.ForJob(repo.AbeeDailySummaryJob{ID: "job1", Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined})
	if err != nil {
		t.Fatal(err)
	}
	uploader := job.(abeeDailySummaryFileUploader)
	for _, input := range []larkabee.AskInput{{UserID: "human"}, {SessionToken: "user-session"}} {
		if _, err = uploader.UploadFiles(context.Background(), input, files); err == nil || requests != 0 {
			t.Fatal("borrowed upload identity accepted")
		}
	}
	got, err := uploader.UploadFiles(context.Background(), larkabee.AskInput{}, files)
	if err != nil || requests != 1 || len(got) != 1 {
		t.Fatalf("scoped upload failed: %v %v", got, err)
	}
}

func (f *ordinaryResourceAskerFake) UploadFiles(_ context.Context, input larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	if input.UserID != "" || input.SessionToken != "" {
		return nil, fmt.Errorf("borrowed identity")
	}
	f.files = files
	out := []map[string]any{}
	for i := range files {
		if f.partial && i == len(files)-1 {
			break
		}
		out = append(out, map[string]any{"file_id": fmt.Sprint(i)})
	}
	return out, nil
}

func TestDailyOrdinaryDeferredAttachmentPreservesKnownFactsAndNeverClaimsQuiet(t *testing.T) {
	input := dailyFactsInput()
	input.Environment, input.LocalDate, input.GroupScope = "test", "2026-10-21", "unbound"
	file := larkabee.UploadFile{Name: "damaged.xlsx", Data: []byte("not a spreadsheet")}
	input.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: file}}
	coverage := []abeeOrdinaryResourceReceipt{{SourceMessageID: "om_sync", Name: file.Name, SHA256: fmt.Sprintf("%x", sha256.Sum256(file.Data)), Status: "defer"}}
	for _, decision := range []string{"publish", "skip"} {
		t.Run(decision, func(t *testing.T) {
			payload := map[string]any{"decision": decision, "markdown": "", "resource_coverage": coverage}
			if decision == "publish" {
				payload["facts"] = []abeeDailyFact{dailyFact("scope", "important_change", "正文明确本轮只做 Android，Web 不纳入。")}
			}
			encoded, _ := json.Marshal(payload)
			asker := &ordinaryResourceAskerFake{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(encoded), snapshot: []map[string]any{{"type": "ai", "content": string(encoded)}}}}
			got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input)
			if err != nil || len(got.InputWarnings) == 0 {
				t.Fatalf("deferred evidence lost explicit coverage: outcome=%s err=%v", got.Outcome, err)
			}
			if decision == "skip" {
				if got.Outcome != "incomplete" {
					t.Fatalf("unread attachment was treated as a quiet window: %s", got.Outcome)
				}
				return
			}
			publication, err := PrepareAbeeDailyPublication(input.LocalDate, input.ChatID, []byte("[]"), got, nil)
			if err != nil || got.Outcome != "changes" || !strings.Contains(string(publication.CardContent), "Android") || !strings.Contains(string(publication.CardContent), "信息范围") {
				t.Fatalf("known fact or visible incomplete-evidence notice lost: outcome=%s err=%v", got.Outcome, err)
			}
		})
	}
}

func TestAbeeOrdinaryAttachmentsRequireEveryFrozenFileReceipt(t *testing.T) {
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_plain", GroupScope: "unbound", LocalDate: "2026-10-24", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	for i, name := range []string{"scope.csv", "scope.png"} {
		id := fmt.Sprintf("om_file_%d", i)
		m := todoEvidenceMessage(id, "附件仅供参考")
		m.ChatID = "oc_plain"
		m.CreateTime = fmt.Sprint(start.Add(time.Minute).UnixMilli())
		m.UpdateTime = m.CreateTime
		input.Messages = append(input.Messages, m)
		input.Attachments = append(input.Attachments, AbeeDailyAttachment{SourceMessageID: id, File: larkabee.UploadFile{Name: name, Data: []byte(name)}})
	}
	rows := []map[string]string{}
	for _, a := range input.Attachments {
		rows = append(rows, map[string]string{"source_message_id": a.SourceMessageID, "name": a.File.Name, "sha256": fmt.Sprintf("%x", sha256.Sum256(a.File.Data)), "status": "read"})
	}
	run := func(t *testing.T, coverage any, partial bool, tool string, wantOK bool) {
		reply, _ := json.Marshal(map[string]any{"decision": "skip", "markdown": "", "resource_coverage": coverage})
		f := &ordinaryResourceAskerFake{ordinaryDailyAskerFake: ordinaryDailyAskerFake{reply: string(reply), snapshot: []map[string]any{{"type": "ai", "content": string(reply), "tool_calls": []any{map[string]any{"id": "read-one", "name": tool}}}, {"type": "tool", "tool_call_id": "read-one", "content": "read"}}}, partial: partial}
		got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), f, input)
		if wantOK {
			if err != nil || got.Outcome != "no_change" || len(f.files) != 2 || len(f.input.Files) != 2 || !strings.Contains(f.input.Prompt, rows[0]["sha256"]) || !strings.Contains(f.input.Prompt, "resource_coverage") {
				t.Fatalf("attachment delivery failed: result=%+v files=%d err=%v", got, len(f.files), err)
			}
		} else if err == nil {
			t.Fatalf("incomplete evidence published: %+v", got)
		}
		if strings.HasPrefix(tool, "mcp__") && f.calls != 1 {
			t.Fatal("unauthorized tool received a retry")
		}
		if partial && f.calls != 0 {
			t.Fatal("partial upload reached inference")
		}
	}
	t.Run("all_read", func(t *testing.T) { run(t, rows, false, "bash", true) })
	t.Run("missing", func(t *testing.T) { run(t, rows[:1], false, "read_file", false) })
	t.Run("duplicate", func(t *testing.T) { run(t, []any{rows[0], rows[0]}, false, "read_file", false) })
	for _, key := range []string{"source_message_id", "name", "sha256", "status"} {
		t.Run("wrong_"+key, func(t *testing.T) {
			bad := []map[string]string{}
			for _, r := range rows {
				c := map[string]string{}
				for k, v := range r {
					c[k] = v
				}
				bad = append(bad, c)
			}
			bad[1][key] = "unverified"
			run(t, bad, false, "read_file", false)
		})
	}
	t.Run("partial_upload", func(t *testing.T) { run(t, rows, true, "read_file", false) })
	t.Run("business_tool", func(t *testing.T) { run(t, rows, false, "mcp__codriver_agent_mcp__codrive_requirement_context", false) })
	t.Run("duplicate_input_identity", func(t *testing.T) {
		original := input.Attachments
		input.Attachments = []AbeeDailyAttachment{original[0], original[0]}
		defer func() { input.Attachments = original }()
		run(t, rows, false, "read_file", false)
	})
	t.Run("no_files_cannot_forge_receipts_or_run_parser", func(t *testing.T) {
		original := input.Attachments
		input.Attachments = nil
		defer func() { input.Attachments = original }()
		run(t, rows, false, "read_file", false)
		run(t, nil, false, "bash", false)
	})
}

type ordinaryWorkerFilesAsker struct {
	ordinaryResourceAskerFake
	discoveries int
	incomplete  bool
	noKnownText bool
}

func (f *ordinaryWorkerFilesAsker) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(input.Prompt, "discover_codrive_references") {
		f.discoveries++
		return `{"schema_version":"1","references":[]}`, []map[string]any{{"type": "ai"}}, nil
	}
	status := "read"
	if f.incomplete {
		status = "defer"
	}
	rows := []map[string]string{{"source_message_id": "om_attachment", "name": "om_attachment_scope.csv", "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte("bytes:file_1"))), "status": status}}
	if len(input.Files) == 0 {
		rows = nil
	}
	reply, _ := json.Marshal(map[string]any{"decision": "publish", "markdown": "", "facts": []map[string]any{{"key": "scope", "category": "important_change", "title": "回归范围", "conclusion": "回归只做 Android，Web 不纳入。", "source_message_ids": []string{"om_attachment"}, "synced_message_id": "om_attachment"}}, "resource_coverage": rows})
	if f.noKnownText {
		reply, _ = json.Marshal(map[string]any{"decision": "skip", "markdown": ""})
	}
	f.reply = string(reply)
	f.snapshot = []map[string]any{{"type": "ai"}}
	return f.ordinaryDailyAskerFake.AskWithSnapshot(ctx, input)
}
func TestAbeeOrdinaryAttachmentWorkerKeepsKnownFactsAndDisclosesDeferredCoverage(t *testing.T) {
	for _, scenario := range []string{"read", "defer", "download-denied", "download-denied-only", "upload-short", "upload-short-only", "upload-interrupted-attempt"} {
		t.Run(scenario, func(t *testing.T) {
			incomplete := scenario != "read"
			denied := strings.HasPrefix(scenario, "download-denied")
			uploadShort := strings.HasPrefix(scenario, "upload-")
			onlyUnread := strings.HasSuffix(scenario, "-only")
			start := time.Date(2026, 10, 24, 0, 0, 0, 0, abeeDailyZone)
			joined := start.Add(-time.Hour)
			job := repo.AbeeDailySummaryJob{ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
			message := todoEvidenceMessage("om_attachment", "")
			message.ChatID = job.ChatID
			message.CreateTime = fmt.Sprint(start.Add(time.Hour).UnixMilli())
			message.UpdateTime = message.CreateTime
			message.MsgType = "post"
			message.Body.Content = `{"content":[[{"tag":"text","text":"回归只做Android，Web不纳入，附件为范围资料。"},{"tag":"media","file_key":"file_1","file_name":"scope.csv"}]]}`
			store := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
			deliveries := &dailyTwoPhaseDeliveryFake{}
			sender := &dailyProcessorSenderFake{messageID: "om_final"}
			if onlyUnread {
				message.Body.Content = `{"content":[[{"tag":"media","file_key":"file_1","file_name":"scope.csv"}]]}`
			}
			asker := &ordinaryWorkerFilesAsker{incomplete: incomplete, noKnownText: onlyUnread}
			if uploadShort {
				asker.partial = true
				job.AttemptCount = 4
				if scenario == "upload-interrupted-attempt" {
					job.InterruptionCount = 1
				}
			}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: store, ordinary: store, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return asker, nil }, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: job.ChatID}}, chatItems: []larkopenapi.ChatMessage{message}}, resources: abeeTodoResourceLookupFake{}, deliveries: deliveries, deliveryClock: "08:30", sender: sender, todoStatus: &abeeDailyTodoStatusSupport{ordinaryCandidates: func(int) abeeTodoStatusCandidatesReader { return &abeeTodoStatusCandidatesFake{} }, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
			if denied {
				p.resources = dailyAttachmentLookupFake{err: errors.New("permission denied private-resource-details")}
			}
			expectedFiles := 1
			if denied {
				expectedFiles = 0
			}
			err := p.processOne(context.Background(), job)
			if scenario == "upload-interrupted-attempt" {
				if err == nil || len(deliveries.draft.BaseCard) != 0 || asker.calls != 0 {
					t.Fatalf("interrupted attempt consumed the retry budget: err=%v", err)
				}
				return
			}
			if onlyUnread {
				if err != nil || store.finishStatus != "INCOMPLETE" || len(deliveries.draft.BaseCard) != 0 || sender.calls != 0 || len(store.noChange) > 0 {
					t.Fatalf("unread-only window misclassified: err=%v status=%s sends=%d", err, store.finishStatus, sender.calls)
				}
				return
			}
			expectedInferenceFiles := expectedFiles
			if uploadShort {
				expectedInferenceFiles = 0
			}
			if err != nil || !strings.Contains(string(deliveries.draft.BaseCard), "Android") || asker.discoveries != 1 || len(asker.files) != expectedFiles || len(asker.input.Files) != expectedInferenceFiles || sender.calls != 0 {
				t.Fatalf("attachment worker failed before draft: err=%v discoveries=%d files=%d draft=%s", err, asker.discoveries, len(asker.files), deliveries.draft.BaseCard)
			}
			if strings.Contains(string(deliveries.draft.BaseCard), "private-resource-details") {
				t.Fatal("resource error details leaked")
			}
			if strings.Contains(string(deliveries.draft.BaseCard), "信息范围") != incomplete {
				t.Fatal("attachment coverage notice does not match the actual receipt")
			}
			p.ordinaryAskerForJob = nil
			if _, err = p.deliverNext(context.Background()); err != nil || sender.calls != 1 {
				t.Fatalf("attachment draft not delivered: err=%v sends=%d", err, sender.calls)
			}
		})
	}
}

func TestOrdinaryDailyRejectedUploadUsesAuditedTextWithoutWaitingForLastAttempt(t *testing.T) {
	uploads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/limen/api/v1/uploads" {
			t.Errorf("unexpected expert request: %s %s", r.Method, r.URL.Path)
		}
		uploads++
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"error":"ATTACHMENT_FORMAT_UNSUPPORTED","detail":"private-upstream-description"}`)
	}))
	defer server.Close()
	client, err := NewAbeeDailyOrdinarySummaryLimenClient(config.Config{Limen: config.LimenConf{
		BaseURL: server.URL, AssistantID: "assistant", Token: "fixture", DailySummaryOrdinaryExpertKey: "ordinary",
	}})
	if err != nil {
		t.Fatal(err)
	}
	input := dailyEditorInput()
	input.Environment, input.LocalDate, input.GroupScope = "test", "2026-10-21", "unbound"
	joined := input.WindowStart.Add(-time.Hour)
	asker, err := client.ForJob(repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app",
		ChatID: input.ChatID, GroupScope: input.GroupScope, RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined})
	if err != nil {
		t.Fatal(err)
	}
	editor := &dailySourceAuditCapture{}
	input.reviewer = editor
	input.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "scope.png", Data: []byte("fixture")}}}
	// A format rejection is deterministic: retrying the same files cannot
	// succeed, so even an early attempt continues from verifiable text.
	result, err := GenerateAbeeDailyDraft(context.Background(), nil, asker, nil, nil, input)
	if err != nil || uploads != 1 || len(editor.inputs) != 2 || result.Review == nil || result.Review.AuditStatus != "approve" || result.Outcome != "changes" {
		t.Fatalf("early rejected upload did not complete factual audit from text: uploads=%d edits=%d review=%+v err=%v", uploads, len(editor.inputs), result.Review, err)
	}
	for _, request := range editor.inputs {
		if len(request.Files) != 0 || !strings.Contains(request.Prompt, "本轮附件未能读取") || strings.Contains(request.Prompt, "private-upstream-description") {
			t.Fatal("editor/auditor received inconsistent or private evidence")
		}
	}
	card, err := PrepareAbeeDailyPublication(input.LocalDate, input.ChatID, []byte("[]"), result, nil)
	if err != nil || !strings.Contains(string(card.CardContent), "iOS") || !strings.Contains(string(card.CardContent), "信息范围") {
		t.Fatalf("missing audited fact or disclosure: %v", err)
	}
}

func TestOrdinaryDailyTransientUploadFailureRetriesWithFilesBeforeLastAttempt(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests, http.StatusUnauthorized} {
		uploads := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uploads++
			w.WriteHeader(status)
			fmt.Fprint(w, `{"error":"TEMPORARY"}`)
		}))
		client, err := NewAbeeDailyOrdinarySummaryLimenClient(config.Config{Limen: config.LimenConf{
			BaseURL: server.URL, AssistantID: "assistant", Token: "fixture", DailySummaryOrdinaryExpertKey: "ordinary",
		}})
		if err != nil {
			t.Fatal(err)
		}
		input := dailyEditorInput()
		input.Environment, input.LocalDate, input.GroupScope = "test", "2026-10-21", "unbound"
		joined := input.WindowStart.Add(-time.Hour)
		asker, err := client.ForJob(repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app",
			ChatID: input.ChatID, GroupScope: input.GroupScope, RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined})
		if err != nil {
			t.Fatal(err)
		}
		editor := &dailySourceAuditCapture{}
		input.reviewer = editor
		input.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "scope.png", Data: []byte("fixture")}}}
		_, err = GenerateAbeeDailyDraft(context.Background(), nil, asker, nil, nil, input)
		server.Close()
		if !errors.Is(err, errOrdinaryEvidenceUpload) || uploads != 1 || len(editor.inputs) != 0 {
			t.Fatalf("status %d: transient failure must retry with all files: uploads=%d edits=%d err=%v", status, uploads, len(editor.inputs), err)
		}
	}
}
