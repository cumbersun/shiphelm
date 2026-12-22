package logic

import (
	"context"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	larkDocInboxPending    = "pending"
	larkDocInboxProcessing = "processing"
	larkDocInboxDone       = "done"
	larkDocInboxFailed     = "failed"
	larkDocInboxMaxAttempt = 5
	larkDocInboxRetryBase  = 2 * time.Second
)

type larkDocInboxStore interface {
	accept(ctx context.Context, job LarkDocEditJob) error
	claimDue(ctx context.Context, limit int) ([]LarkDocEditJob, error)
	markDone(ctx context.Context, fileToken string) error
	markRetry(ctx context.Context, fileToken string, err error) error
}

type memLarkDocInbox struct {
	mu   sync.Mutex
	rows map[string]*memInboxRow
}

type memInboxRow struct {
	job         LarkDocEditJob
	status      string
	attempts    int
	availableAt time.Time
}

func newMemLarkDocInbox() *memLarkDocInbox {
	return &memLarkDocInbox{rows: map[string]*memInboxRow{}}
}

func (m *memLarkDocInbox) Accept(fileToken, fileType, eventID string) error {
	return m.accept(context.Background(), LarkDocEditJob{FileToken: fileToken, FileType: fileType, EventID: eventID})
}

func (m *memLarkDocInbox) accept(_ context.Context, job LarkDocEditJob) error {
	job.EventID = strings.TrimSpace(job.EventID)
	job.FileToken = strings.TrimSpace(job.FileToken)
	if job.EventID == "" || job.FileToken == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[job.EventID]; ok {
		return nil
	}
	m.rows[job.EventID] = &memInboxRow{job: job, status: larkDocInboxPending, availableAt: time.Now()}
	return nil
}

func (m *memLarkDocInbox) claimDue(_ context.Context, limit int) ([]LarkDocEditJob, error) {
	if limit <= 0 {
		limit = 20
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]LarkDocEditJob, 0, limit)
	for _, row := range m.rows {
		if row.status != larkDocInboxPending || row.availableAt.After(now) {
			continue
		}
		row.status = larkDocInboxProcessing
		out = append(out, row.job)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memLarkDocInbox) markDone(_ context.Context, fileToken string) error {
	fileToken = strings.TrimSpace(fileToken)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.job.FileToken == fileToken && (row.status == larkDocInboxPending || row.status == larkDocInboxProcessing) {
			row.status = larkDocInboxDone
		}
	}
	return nil
}

func (m *memLarkDocInbox) markRetry(_ context.Context, fileToken string, err error) error {
	fileToken = strings.TrimSpace(fileToken)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.job.FileToken != fileToken || (row.status != larkDocInboxPending && row.status != larkDocInboxProcessing) {
			continue
		}
		row.attempts++
		if row.attempts >= larkDocInboxMaxAttempt {
			row.status = larkDocInboxFailed
			continue
		}
		row.status = larkDocInboxPending
		row.availableAt = time.Now().Add(inboxBackoff(row.attempts))
		_ = msg
	}
	return nil
}

type larkDocDBInbox struct {
	db *gorm.DB
}

func (s larkDocDBInbox) Accept(fileToken, fileType, eventID string) error {
	return s.accept(context.Background(), LarkDocEditJob{FileToken: fileToken, FileType: fileType, EventID: eventID})
}

func (s larkDocDBInbox) accept(ctx context.Context, job LarkDocEditJob) error {
	if s.db == nil {
		return nil
	}
	job.EventID = strings.TrimSpace(job.EventID)
	job.FileToken = strings.TrimSpace(job.FileToken)
	job.FileType = strings.TrimSpace(job.FileType)
	if job.EventID == "" || job.FileToken == "" {
		return nil
	}
	if job.FileType == "" {
		job.FileType = "docx"
	}
	return s.db.WithContext(ctx).Exec(`
INSERT INTO lark_doc_event_inbox
    (event_id, file_token, file_type, status, attempts, last_error, available_at, created_at, updated_at)
VALUES (?, ?, ?, ?, 0, '', now(), now(), now())
ON CONFLICT (event_id) DO NOTHING`,
		job.EventID, job.FileToken, job.FileType, larkDocInboxPending,
	).Error
}

func (s larkDocDBInbox) claimDue(ctx context.Context, limit int) ([]LarkDocEditJob, error) {
	if s.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	var rows []struct {
		EventID   string
		FileToken string
		FileType  string
	}
	err := s.db.WithContext(ctx).Raw(`
UPDATE lark_doc_event_inbox
SET status = ?, updated_at = now()
WHERE event_id IN (
    SELECT event_id FROM lark_doc_event_inbox
    WHERE status = ? AND available_at <= now()
    ORDER BY available_at
    LIMIT ?
    FOR UPDATE SKIP LOCKED
)
RETURNING event_id, file_token, file_type`,
		larkDocInboxProcessing, larkDocInboxPending, limit,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]LarkDocEditJob, 0, len(rows))
	for _, row := range rows {
		out = append(out, LarkDocEditJob{EventID: row.EventID, FileToken: row.FileToken, FileType: row.FileType})
	}
	return out, nil
}

func (s larkDocDBInbox) markDone(ctx context.Context, fileToken string) error {
	if s.db == nil {
		return nil
	}
	fileToken = strings.TrimSpace(fileToken)
	if fileToken == "" {
		return nil
	}
	return s.db.WithContext(ctx).Exec(`
UPDATE lark_doc_event_inbox
SET status = ?, last_error = '', updated_at = now()
WHERE file_token = ? AND status IN (?, ?)`,
		larkDocInboxDone, fileToken, larkDocInboxPending, larkDocInboxProcessing,
	).Error
}

func (s larkDocDBInbox) markRetry(ctx context.Context, fileToken string, err error) error {
	if s.db == nil {
		return nil
	}
	fileToken = strings.TrimSpace(fileToken)
	if fileToken == "" {
		return nil
	}
	msg := ""
	if err != nil {
		msg = err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
	}
	return s.db.WithContext(ctx).Exec(`
UPDATE lark_doc_event_inbox
SET attempts = attempts + 1,
    last_error = ?,
    status = CASE WHEN attempts + 1 >= ? THEN ? ELSE ? END,
    available_at = CASE WHEN attempts + 1 >= ? THEN available_at ELSE now() + make_interval(secs => LEAST(300, POWER(2, attempts + 1))) END,
    updated_at = now()
WHERE file_token = ? AND status IN (?, ?)`,
		msg, larkDocInboxMaxAttempt, larkDocInboxFailed, larkDocInboxPending,
		larkDocInboxMaxAttempt, fileToken, larkDocInboxPending, larkDocInboxProcessing,
	).Error
}

func inboxBackoff(attempts int) time.Duration {
	if attempts <= 0 {
		attempts = 1
	}
	d := larkDocInboxRetryBase
	for i := 1; i < attempts; i++ {
		d *= 2
		if d > 5*time.Minute {
			return 5 * time.Minute
		}
	}
	return d
}
