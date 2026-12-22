package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/config"

	"github.com/zeromicro/go-zero/core/logx"
)

type recordingDocEditQueue struct {
	mu   sync.Mutex
	jobs []LarkDocEditJob
}

func (q *recordingDocEditQueue) EnqueueDocEdit(job LarkDocEditJob) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, job)
}

func (q *recordingDocEditQueue) snapshot() []LarkDocEditJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]LarkDocEditJob, len(q.jobs))
	copy(out, q.jobs)
	return out
}

func newEventLogic() (*LarkEventLogic, *recordingDocEditQueue) {
	q := &recordingDocEditQueue{}
	l := &LarkEventLogic{
		Logger: logx.WithContext(context.Background()),
		ctx:    context.Background(),
		callback: config.LarkCallbackConf{
			Enabled:           true,
			VerificationToken: "tok",
		},
		cfg:   config.LarkDocUnfurlConf{Enabled: true},
		queue: q,
	}
	return l, q
}

func TestLarkEvent_Disabled(t *testing.T) {
	t.Parallel()
	l, _ := newEventLogic()
	l.cfg.Enabled = false
	out := l.Handle([]byte(`{}`), "", "", "")
	if out.Status != http.StatusNotFound {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkEvent_Challenge(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	out := l.Handle([]byte(`{"challenge":"abc","token":"tok","type":"url_verification"}`), "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d body=%v", out.Status, out.Body)
	}
	if out.Body.(map[string]string)["challenge"] != "abc" {
		t.Fatalf("body %+v", out.Body)
	}
	if jobs := q.snapshot(); len(jobs) != 0 {
		t.Fatalf("queued %+v", jobs)
	}
}

func TestLarkEvent_SignatureMismatch(t *testing.T) {
	t.Parallel()
	l, _ := newEventLogic()
	l.callback.EncryptKey = "enc-key"
	inner := `{"header":{"event_type":"drive.file.edit_v1","token":"tok"},"event":{"file_token":"docx_watched","file_type":"docx"}}`
	payload, _ := json.Marshal(map[string]string{"encrypt": encryptAES(t, "enc-key", []byte(inner))})
	out := l.Handle(payload, "1", "n", "deadbeef")
	if out.Status != http.StatusUnauthorized {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkEvent_TokenMismatch(t *testing.T) {
	t.Parallel()
	l, _ := newEventLogic()
	out := l.Handle([]byte(`{"challenge":"abc","token":"nope","type":"url_verification"}`), "", "", "")
	if out.Status != http.StatusUnauthorized {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkEvent_EncryptKeyRejectsPlaintext(t *testing.T) {
	t.Parallel()
	l, _ := newEventLogic()
	l.callback.EncryptKey = "enc-key"
	out := l.Handle([]byte(`{"challenge":"abc","token":"tok","type":"url_verification"}`), "", "", "")
	if out.Status != http.StatusBadRequest {
		t.Fatalf("status %d", out.Status)
	}
}

func TestLarkEvent_ChallengeEncrypted(t *testing.T) {
	t.Parallel()
	l, _ := newEventLogic()
	l.callback.EncryptKey = "enc-key"
	inner := `{"challenge":"c-enc","token":"tok","type":"url_verification"}`
	payload, _ := json.Marshal(map[string]string{"encrypt": encryptAES(t, "enc-key", []byte(inner))})
	out := l.Handle(payload, "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d body=%v", out.Status, out.Body)
	}
	if out.Body.(map[string]string)["challenge"] != "c-enc" {
		t.Fatalf("body %+v", out.Body)
	}
}

func TestLarkEvent_AcceptsDocxEditWithoutWatchTable(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	out := l.Handle([]byte(`{
		"schema":"2.0",
		"header":{"event_type":"drive.file.edit_v1","token":"tok","event_id":"evt-1"},
		"event":{"file_token":"docx_any","file_type":"docx"}
	}`), "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d body=%v", out.Status, out.Body)
	}
	jobs := q.snapshot()
	if len(jobs) != 1 || jobs[0].FileToken != "docx_any" || jobs[0].FileType != "docx" || jobs[0].EventID != "evt-1" {
		t.Fatalf("jobs %+v", jobs)
	}
}

func TestLarkEvent_SkipsNonDocx(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	out := l.Handle([]byte(`{
		"header":{"event_type":"drive.file.edit_v1","token":"tok"},
		"event":{"file_token":"docx_watched","file_type":"sheet"}
	}`), "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d", out.Status)
	}
	if jobs := q.snapshot(); len(jobs) != 0 {
		t.Fatalf("queued %+v", jobs)
	}
}

func TestLarkEvent_SkipsPreviewCallbackAndUnknown(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	preview := l.Handle([]byte(`{
		"header":{"event_type":"url.preview.get","token":"tok"},
		"event":{"context":{"url":"https://gate-codrive.example/project-space/requirements/x"}}
	}`), "", "", "")
	if preview.Status != http.StatusOK {
		t.Fatalf("preview status %d", preview.Status)
	}
	unknown := l.Handle([]byte(`{"header":{"event_type":"im.message.receive_v1","token":"tok"}}`), "", "", "")
	if unknown.Status != http.StatusOK {
		t.Fatalf("unknown status %d", unknown.Status)
	}
	if jobs := q.snapshot(); len(jobs) != 0 {
		t.Fatalf("queued %+v", jobs)
	}
}

type recordingInbox struct {
	mu      sync.Mutex
	jobs    []LarkDocEditJob
	accepts int
	err     error
}

func (q *recordingInbox) Accept(fileToken, fileType, eventID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.accepts++
	q.jobs = append(q.jobs, LarkDocEditJob{FileToken: fileToken, FileType: fileType, EventID: eventID})
	return q.err
}

func TestLarkEvent_PersistsInboxThenAcks(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	box := &recordingInbox{}
	l.inbox = box
	out := l.Handle([]byte(`{
		"schema":"2.0",
		"header":{"event_type":"drive.file.edit_v1","token":"tok","event_id":"evt-1"},
		"event":{"file_token":"docx_any","file_type":"docx"}
	}`), "", "", "")
	if out.Status != http.StatusOK {
		t.Fatalf("status %d", out.Status)
	}
	if box.accepts != 1 || box.jobs[0].EventID != "evt-1" {
		t.Fatalf("inbox %+v", box.jobs)
	}
	if jobs := q.snapshot(); len(jobs) != 1 {
		t.Fatalf("queue %+v", jobs)
	}
}

func TestLarkEvent_InboxErrorDoesNotEnqueue(t *testing.T) {
	t.Parallel()
	l, q := newEventLogic()
	l.inbox = &recordingInbox{err: errors.New("db down")}
	out := l.Handle([]byte(`{
		"header":{"event_type":"drive.file.edit_v1","token":"tok","event_id":"evt-1"},
		"event":{"file_token":"docx_any","file_type":"docx"}
	}`), "", "", "")
	if out.Status != http.StatusInternalServerError {
		t.Fatalf("status %d", out.Status)
	}
	if jobs := q.snapshot(); len(jobs) != 0 {
		t.Fatalf("queued %+v", jobs)
	}
}

func TestNewLarkEventLogic_DisabledConfig(t *testing.T) {
	t.Parallel()
	l := NewLarkEventLogic(context.Background(), nil)
	out := l.Handle([]byte(`{}`), "", "", "")
	if out.Status != http.StatusNotFound {
		t.Fatalf("status %d", out.Status)
	}
}
