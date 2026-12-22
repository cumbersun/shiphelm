package localconversation

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrHistoryCursor = errors.New("invalid history cursor")

type historyCursor struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"at"`
}

func encodeHistoryCursor(run Run) string {
	raw, _ := json.Marshal(historyCursor{run.ID, run.CreatedAt})
	return base64.RawURLEncoding.EncodeToString(raw)
}
func decodeHistoryCursor(value string) (historyCursor, error) {
	var c historyCursor
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(value) > 256 || json.Unmarshal(raw, &c) != nil || uuid.Validate(c.ID) != nil || c.CreatedAt.IsZero() {
		return c, ErrHistoryCursor
	}
	return c, nil
}

type RunRevision struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Seq     int64  `json:"seq"`
}
type HistoryPage struct {
	Messages     []Message `json:"messages"`
	Runs         []Run     `json:"runs"`
	OlderCursor  string    `json:"older_cursor"`
	LatestCursor string    `json:"latest_cursor"`
	HasMore      bool      `json:"has_more"`
	QueuePaused  bool      `json:"queue_paused"`
}

// Explicit projection keeps large prompt/agent/resource snapshots out of polling.
const historyRunColumns = "id, conversation_id, user_message_id, assistant_message_id, status, status_reason_code, status_reason_message, state_version, persisted_through_seq, provider, workspace_ref, created_at, started_at, finished_at"

func historyMessages(tx *gorm.DB, runs []Run) ([]Message, error) {
	rows := make([]Message, 0)
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.UserMessageID)
		if r.AssistantMessageID != nil {
			ids = append(ids, *r.AssistantMessageID)
		}
	}
	if len(ids) == 0 {
		return rows, nil
	}
	err := tx.Where("id IN ?", ids).Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}
func (r *sqlRepository) History(ctx context.Context, userID, conversationID, before string, limit int) (HistoryPage, error) {
	page := HistoryPage{Runs: []Run{}, Messages: []Message{}}
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	var cursor historyCursor
	var err error
	if before != "" {
		cursor, err = decodeHistoryCursor(before)
		if err != nil {
			return page, err
		}
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conv Conversation
		if err := tx.Where("id=? AND user_id=?", conversationID, userID).Take(&conv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrConversationNotFound
			}
			return err
		}
		page.QueuePaused = conv.QueuePaused
		query := tx.Model(&Run{}).Select(historyRunColumns).Where("conversation_id=?", conversationID)
		if before != "" {
			query = query.Where("(created_at,id) < (?,?)", cursor.CreatedAt, cursor.ID)
		}
		if err := query.Order("created_at DESC, id DESC").Limit(limit + 1).Find(&page.Runs).Error; err != nil {
			return err
		}
		page.HasMore = len(page.Runs) > limit
		if page.HasMore {
			page.Runs = page.Runs[:limit]
		}
		if len(page.Runs) > 0 {
			page.OlderCursor = encodeHistoryCursor(page.Runs[len(page.Runs)-1])
			page.LatestCursor = encodeHistoryCursor(page.Runs[0])
		}
		// Include active work even if a long queue pushes it outside the recent page.
		if before == "" {
			var active []Run
			if err := tx.Model(&Run{}).Select(historyRunColumns).Where("conversation_id=? AND status IN ?", conversationID, []RunStatus{RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Find(&active).Error; err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, run := range page.Runs {
				seen[run.ID] = true
			}
			for _, run := range active {
				if !seen[run.ID] {
					page.Runs = append(page.Runs, run)
				}
			}
		}
		var err error
		page.Messages, err = historyMessages(tx, page.Runs)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

// Sync uses creation cursors for new turns, and explicit revisions for mutable
// turns. It does not use wall-clock updated_at as a changefeed (late commits can
// otherwise be skipped). Conversation row locking serializes run creation.
func (r *sqlRepository) SyncHistory(ctx context.Context, userID, conversationID, after string, known []RunRevision) (HistoryPage, error) {
	page := HistoryPage{Runs: []Run{}, Messages: []Message{}, LatestCursor: after}
	var cursor historyCursor
	var err error
	if after != "" {
		cursor, err = decodeHistoryCursor(after)
		if err != nil {
			return page, err
		}
	}
	if len(known) > 1000 {
		return page, ErrHistoryCursor
	}
	versions := map[string]RunRevision{}
	ids := []string{}
	for _, v := range known {
		if uuid.Validate(v.ID) != nil {
			return page, ErrHistoryCursor
		}
		versions[v.ID] = v
		ids = append(ids, v.ID)
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conv Conversation
		if err := tx.Where("id=? AND user_id=?", conversationID, userID).Take(&conv).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrConversationNotFound
			}
			return err
		}
		page.QueuePaused = conv.QueuePaused
		q := tx.Model(&Run{}).Select(historyRunColumns).Where("conversation_id=?", conversationID)
		if after != "" {
			q = q.Where("(created_at,id) > (?,?)", cursor.CreatedAt, cursor.ID)
		}
		if err := q.Order("created_at ASC, id ASC").Limit(51).Find(&page.Runs).Error; err != nil {
			return err
		}
		page.HasMore = len(page.Runs) > 50
		if page.HasMore {
			page.Runs = page.Runs[:50]
		}
		if len(page.Runs) > 0 {
			page.LatestCursor = encodeHistoryCursor(page.Runs[len(page.Runs)-1])
		}
		seen := map[string]bool{}
		for _, run := range page.Runs {
			seen[run.ID] = true
		}
		{
			var tracked []Run
			if err := tx.Model(&Run{}).Select(historyRunColumns).Where("conversation_id=? AND (id IN ? OR status IN ?)", conversationID, ids, []RunStatus{RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping}).Find(&tracked).Error; err != nil {
				return err
			}
			for _, run := range tracked {
				v := versions[run.ID]
				if !seen[run.ID] && (run.StateVersion != v.Version || run.PersistedThroughSeq != v.Seq) {
					page.Runs = append(page.Runs, run)
				}
			}
		}
		var err error
		page.Messages, err = historyMessages(tx, page.Runs)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

// The per-run reconciliation endpoint also excludes frozen request context.
func (r *sqlRepository) GetRunSummary(ctx context.Context, userID, runID string) (Run, error) {
	var row Run
	columns := strings.Split(historyRunColumns+", final_text", ",")
	for i, c := range columns {
		columns[i] = "r." + strings.TrimSpace(c)
	}
	err := r.db.WithContext(ctx).Table("local_conversation_runs r").Select(strings.Join(columns, ",")).Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND c.user_id=?", runID, userID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Run{}, ErrConversationNotFound
	}
	return row, err
}
