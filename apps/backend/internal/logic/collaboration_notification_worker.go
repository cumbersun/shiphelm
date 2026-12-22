package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// CollaborationNotificationSender sends the stored notification payload to a configured target.
type CollaborationNotificationSender interface {
	Send(context.Context, string, []byte) error
}

type larkOpenAPIMessageSender interface {
	SendMessage(context.Context, string, string, string, string) error
}

type larkInteractiveCardText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type larkInteractiveCardElement struct {
	Tag  string                  `json:"tag"`
	Text larkInteractiveCardText `json:"text"`
}

type collaborationNotificationCard struct {
	Config struct {
		WideScreenMode bool `json:"wide_screen_mode"`
	} `json:"config"`
	Header struct {
		Title larkInteractiveCardText `json:"title"`
	} `json:"header"`
	Elements []larkInteractiveCardElement `json:"elements"`
}

type larkCollaborationSender struct{ client larkOpenAPIMessageSender }

func (s larkCollaborationSender) Send(ctx context.Context, chatID string, payload []byte) error {
	var p review.CompletionNotificationPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("invalid notification payload: %w", err)
	}
	card := collaborationNotificationCard{
		Elements: []larkInteractiveCardElement{
			{Tag: "div", Text: larkInteractiveCardText{Tag: "lark_md", Content: fmt.Sprintf("%s · %s · #%s\n🔗 [需求 %s](%s)  已完成", p.Requirement.SpaceName, p.Requirement.LeadBusiness, p.Requirement.RequirementNo, p.Requirement.Title, p.Requirement.BoardURL)}},
		},
	}
	card.Config.WideScreenMode = true
	card.Header.Title = larkInteractiveCardText{Tag: "plain_text", Content: "业务上线通知，请及时查看"}
	content, err := json.Marshal(card)
	if err != nil {
		return fmt.Errorf("marshal notification card: %w", err)
	}
	return s.client.SendMessage(ctx, chatID, "chat_id", "interactive", string(content))
}

type collaborationNotificationTaskRow struct {
	ID                   string
	TargetConfigKey      string
	MessagePayload       []byte
	AttemptCount         int
	RuleCode             string
	CompletionOccurredAt time.Time `gorm:"column:completion_occurred_at"`
}

func StartCollaborationNotificationWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || !svcCtx.Conf().LarkNotify.Enabled || svcCtx.LarkOpenAPIClient == nil || !svcCtx.LarkOpenAPIClient.Ready() {
		return
	}
	sender := larkCollaborationSender{client: svcCtx.LarkOpenAPIClient}
	maxAttempts, intervals := collaborationRetryPolicy(svcCtx.Conf().LarkNotify.CollaborationRetryMaxAttempts, svcCtx.Conf().LarkNotify.CollaborationRetryIntervals)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			processCollaborationNotificationTasksWithPolicy(ctx, svcCtx.DefaultDB, sender, 20, maxAttempts, intervals)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func processCollaborationNotificationTasks(ctx context.Context, db *gorm.DB, sender CollaborationNotificationSender, limit int) {
	maxAttempts, intervals := collaborationRetryPolicy(0, nil)
	processCollaborationNotificationTasksWithPolicy(ctx, db, sender, limit, maxAttempts, intervals)
}

func processCollaborationNotificationTasksWithPolicy(ctx context.Context, db *gorm.DB, sender CollaborationNotificationSender, limit, maxAttempts int, intervals []time.Duration) {
	if db == nil || sender == nil {
		return
	}
	if limit <= 0 {
		limit = 20
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	var rows []collaborationNotificationTaskRow
	err := db.WithContext(ctx).Raw(`WITH candidates AS (
		SELECT t.id, e.occurred_at
		FROM collaboration_notification_tasks t
		JOIN collaboration_completion_events e ON e.id = t.completion_event_id
		WHERE ((t.status IN ('pending','retry_wait') AND t.next_attempt_at <= NOW())
			OR (t.status = 'sending' AND t.locked_at <= NOW() - INTERVAL '3 minutes'))
		ORDER BY t.next_attempt_at, t.id LIMIT ? FOR UPDATE OF t SKIP LOCKED
	) UPDATE collaboration_notification_tasks t
	SET status = 'sending', locked_at = NOW(), attempt_count = t.attempt_count + 1, updated_at = NOW()
	FROM candidates c WHERE t.id = c.id
	RETURNING t.id, t.target_config_key, t.message_payload, t.attempt_count, t.rule_code,
	          c.occurred_at AS completion_occurred_at
	`, limit).Scan(&rows).Error
	if err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-notify] claim: %v", err)
		return
	}
	for _, row := range rows {
		deliverCollaborationTask(ctx, db, sender, row, maxAttempts, intervals)
	}
}

func deliverCollaborationTask(ctx context.Context, db *gorm.DB, sender CollaborationNotificationSender, row collaborationNotificationTaskRow, maxAttempts int, intervals []time.Duration) {
	started := time.Now().UTC()
	// Always forward the immutable payload stored on the task; never reconstruct it from collaboration state.
	err := sender.Send(ctx, row.TargetConfigKey, review.CompletionNotificationPayloadCopy(row.MessagePayload))
	status := review.CollaborationNotificationSucceeded
	next := started
	lastError := ""
	responseStatus := collaborationNotificationResponseStatus(err)
	if err != nil {
		lastError = err.Error()
		if retryableCollaborationNotifyError(err) && row.AttemptCount < maxAttempts {
			status = review.CollaborationNotificationRetryWait
			next = started.Add(collaborationBackoffForAttempt(row.AttemptCount, intervals))
		} else {
			status = review.CollaborationNotificationFailedFinal
		}
	}
	finished := time.Now().UTC()
	if result := db.WithContext(ctx).Exec(`INSERT INTO collaboration_notification_attempts
		(notification_task_id, attempt_no, response_status, error_message, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (notification_task_id, attempt_no) DO UPDATE SET response_status = EXCLUDED.response_status,
		error_message = EXCLUDED.error_message, finished_at = EXCLUDED.finished_at`,
		row.ID, row.AttemptCount, responseStatus, lastError, started, finished); result.Error != nil {
		logx.WithContext(ctx).Errorf("[collaboration-notify] record attempt id=%s: %v", row.ID, result.Error)
	}
	if result := db.WithContext(ctx).Exec(`UPDATE collaboration_notification_tasks
		SET status = ?, next_attempt_at = ?, last_error = ?, response_status = ?, locked_at = NULL, updated_at = NOW()
		WHERE id = ?`, status, next, lastError, responseStatus, row.ID); result.Error != nil {
		logx.WithContext(ctx).Errorf("[collaboration-notify] update task id=%s: %v", row.ID, result.Error)
		return
	}
	metrics.IncCollaborationNotificationTask(row.RuleCode, status)
	switch status {
	case review.CollaborationNotificationRetryWait:
		metrics.IncCollaborationNotificationRetry(row.RuleCode)
	case review.CollaborationNotificationFailedFinal:
		metrics.IncCollaborationNotificationFailedFinal(row.RuleCode)
	case review.CollaborationNotificationSucceeded:
		if !row.CompletionOccurredAt.IsZero() && finished.After(row.CompletionOccurredAt) {
			metrics.ObserveCollaborationNotificationDeliveryLatency(row.RuleCode, finished.Sub(row.CompletionOccurredAt))
		}
	}
}

func collaborationRetryPolicy(maxAttempts int, rawIntervals []string) (int, []time.Duration) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	var intervals []time.Duration
	for _, raw := range rawIntervals {
		if d, err := time.ParseDuration(strings.TrimSpace(raw)); err == nil && d >= 0 {
			intervals = append(intervals, d)
		}
	}
	if len(intervals) == 0 {
		intervals = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute}
	}
	return maxAttempts, intervals
}

func collaborationBackoffForAttempt(attempt int, intervals []time.Duration) time.Duration {
	if len(intervals) == 0 {
		_, intervals = collaborationRetryPolicy(0, nil)
	}
	index := attempt - 1
	if index < 0 {
		index = 0
	}
	if index >= len(intervals) {
		index = len(intervals) - 1
	}
	return intervals[index]
}

func collaborationBackoff(attempt int) time.Duration {
	return collaborationBackoffForAttempt(attempt, nil)
}

// HTTPStatusError is a stable status-bearing error for notification senders and tests.
type HTTPStatusError struct {
	Status int
	Err    error
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("http status %d", e.Status)
}
func (e *HTTPStatusError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
func (e *HTTPStatusError) StatusCode() int {
	if e == nil {
		return 0
	}
	return e.Status
}

var collaborationHTTPStatusPattern = regexp.MustCompile(`(?:status|Status)[=: ]+(\d{3})`)

func collaborationNotificationResponseStatus(err error) int {
	if err == nil {
		return 200
	}
	var statusErr interface{ StatusCode() int }
	if errors.As(err, &statusErr) {
		return statusErr.StatusCode()
	}
	match := collaborationHTTPStatusPattern.FindStringSubmatch(err.Error())
	if len(match) == 2 {
		n, _ := strconv.Atoi(match[1])
		return n
	}
	return 0
}

func retryableCollaborationNotifyError(err error) bool {
	if err == nil {
		return false
	}
	status := collaborationNotificationResponseStatus(err)
	if status != 0 {
		return status == 408 || status == 429 || status >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") || strings.Contains(strings.ToLower(err.Error()), "connection")
}
