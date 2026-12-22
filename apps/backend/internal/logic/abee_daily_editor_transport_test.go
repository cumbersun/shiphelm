package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

type dailyCheckpointOrdinaryJobs struct {
	ordinaryDailyJobStore
	*dailyCheckpointMemory
}

func TestDailyCheckpointOrdinaryRuntimeRetainsValidatedEditAcrossRetry(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	job := repo.AbeeDailySummaryJob{ID: "job", Environment: in.Environment, AppID: "app", ChatID: in.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
	store := &dailyCheckpointMemory{}
	expert := &dailyCheckpointExpert{failAudit: true}
	p := &abeeDailySummaryProcessor{jobs: ordinaryDailyDBStore{ordinaryDailyJobStore: &dailyCheckpointOrdinaryJobs{dailyCheckpointMemory: store}}, reviewer: expert}
	p.bindEditorCheckpoint(&in, job)
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = ReviewAbeeDailySummary(context.Background(), expert, in, draft)
	got, err := ReviewAbeeDailySummary(context.Background(), expert, in, draft)
	if err != nil || got.Review == nil || got.Review.AuditStatus != "approve" || !got.Review.EditorReused || expert.edits != 1 || expert.audits != 2 || len(store.rows) != 1 {
		t.Fatalf("ordinary wrapper lost checkpoint capability: edits=%d audits=%d rows=%d review=%+v err=%v", expert.edits, expert.audits, len(store.rows), got.Review, err)
	}
}

type dailyCheckpointUploadExpert struct {
	dailyCheckpointExpert
	uploads int
	files   []larkabee.UploadFile
	ask     larkabee.AskInput
}

func (f *dailyCheckpointUploadExpert) UploadFiles(ctx context.Context, ask larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.uploads++
	f.files, f.ask = files, ask
	return []map[string]any{{"file_id": "original-delegated-file"}}, nil
}

func TestDailyCheckpointPreservesDelegatedAttachmentTransport(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.editorCheckpoint = &abeeDailyEditorCheckpointBinding{Store: &dailyCheckpointMemory{}, Job: repo.AbeeDailySummaryJob{ID: "job", Environment: in.Environment, ChatID: in.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}}
	expert := &dailyCheckpointUploadExpert{}
	wrapper := newAbeeDailyCheckpointReviewer(in, expert)
	uploader, ok := any(wrapper).(abeeDailySummaryFileUploader)
	if !ok {
		t.Fatal("checkpoint wrapper removed attachment upload capability")
	}
	ask := larkabee.AskInput{UserID: "same-user", SessionToken: "same-session", Prompt: "same-evidence"}
	files := []larkabee.UploadFile{{Name: "source.png", Data: []byte("same-image")}}
	got, err := uploader.UploadFiles(context.Background(), ask, files)
	if err != nil || len(got) != 1 || got[0]["file_id"] != "original-delegated-file" || expert.uploads != 1 || expert.ask.UserID != ask.UserID || expert.ask.SessionToken != ask.SessionToken || string(expert.files[0].Data) != "same-image" {
		t.Fatalf("upload lost original bytes or caller namespace: uploads=%d err=%v", expert.uploads, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = uploader.UploadFiles(cancelled, ask, files); err == nil || expert.uploads != 1 {
		t.Fatal("cancelled attachment transport continued")
	}
}

func TestDailyCheckpointChangedAttachmentCannotReusePreviousEdit(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_sync", File: larkabee.UploadFile{Name: "source.png", Data: []byte("first-version")}}}
	store := &dailyCheckpointMemory{}
	in.editorCheckpoint = &abeeDailyEditorCheckpointBinding{Store: store, Job: repo.AbeeDailySummaryJob{ID: "job", Environment: in.Environment, ChatID: in.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}}
	expert := &dailyCheckpointExpert{}
	ask := larkabee.AskInput{Prompt: "same source ID and evidence text", OutputExample: "same contract"}
	first := newAbeeDailyCheckpointReviewer(in, expert)
	if _, _, err := first.AskWithSnapshot(context.Background(), ask); err != nil || !first.save(context.Background(), &AbeeDailyReviewReport{Status: "revise", Attempts: 1}) {
		t.Fatal("initial validated fixture was not stored")
	}
	in.Attachments[0].File.Data = []byte("changed-version")
	next := newAbeeDailyCheckpointReviewer(in, expert)
	if _, _, err := next.AskWithSnapshot(context.Background(), ask); err != nil || expert.edits != 2 || next.cached != nil {
		t.Fatalf("changed attachment reused previous edit: edits=%d cached=%v err=%v", expert.edits, next.cached != nil, err)
	}
}
