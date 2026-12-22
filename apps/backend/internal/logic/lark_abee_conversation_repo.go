package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"

	"gorm.io/gorm"
)

// larkAbeeConversationRepo 把 Lark 会话状态（limen 线程 + 写前确认票）放到库里。
//
// 只在内存里时，四件事都会把一段对话整段抹掉：换实例接管、发版重启、30 分钟空闲 TTL、
// 1024 条 LRU。用户看到的就是「聊着聊着失忆」和「确认了却没写进去」。
//
// 键拆成三列存：内存里的键是 chatID + "\x00" + LarkUserID，而 Postgres 的 text/varchar
// **存不了 0x00 字节**。
type larkAbeeConversationRepo struct {
	db      *gorm.DB
	topicID string
}

func (r larkAbeeConversationRepo) ForTopic(topicID string) larkabee.ConversationRepository {
	return larkAbeeConversationRepo{db: r.db, topicID: strings.TrimSpace(topicID)}
}

// The original table remains untouched for old Pods and ordinary/private chats.
// Topics retain the real chat/author/platform IDs in distinct columns.
func (r larkAbeeConversationRepo) scope(chatID, larkUserID, userID string) (string, string, []any) {
	table, where := "lark_abee_conversations", "chat_id = ? AND lark_user_id = ? AND user_id = ?"
	args := []any{chatID, larkUserID, userID}
	if r.topicID != "" {
		table = "lark_abee_topic_conversations"
		where += " AND topic_id = ?"
		args = append(args, r.topicID)
	}
	return table, where, args
}

func (r larkAbeeConversationRepo) Load(ctx context.Context, chatID, larkUserID, userID string) (string, *larkabee.PendingInterrupt, error) {
	thread, pending, _, err := r.LoadVersion(ctx, chatID, larkUserID, userID)
	return thread, pending, err
}
func (r larkAbeeConversationRepo) LoadVersion(ctx context.Context, chatID, larkUserID, userID string) (string, *larkabee.PendingInterrupt, string, error) {
	if r.db == nil {
		return "", nil, "", fmt.Errorf("lark abee conversation: database is not configured")
	}
	var row struct {
		ThreadID  string
		Pending   []byte
		UpdatedAt time.Time
	}
	table, where, args := r.scope(chatID, larkUserID, userID)
	err := r.db.WithContext(ctx).
		Raw("SELECT thread_id, pending,updated_at FROM "+table+" WHERE "+where, args...).
		Scan(&row).Error
	if err != nil {
		return "", nil, "", err
	}
	if len(row.Pending) == 0 {
		return row.ThreadID, nil, conversationRowVersion(row.UpdatedAt), nil
	}
	var pending larkabee.PendingInterrupt
	if err := json.Unmarshal(row.Pending, &pending); err != nil {
		// 票解析不了就当没有：宁可让用户重说一遍，也不要拿半条票去执行写操作。
		return row.ThreadID, nil, conversationRowVersion(row.UpdatedAt), nil
	}
	return row.ThreadID, &pending, conversationRowVersion(row.UpdatedAt), nil
}

func (r larkAbeeConversationRepo) Save(ctx context.Context, chatID, larkUserID, userID, threadID string, pending *larkabee.PendingInterrupt) error {
	_, err := r.SaveVersion(ctx, chatID, larkUserID, userID, threadID, pending)
	return err
}
func (r larkAbeeConversationRepo) SaveVersion(ctx context.Context, chatID, larkUserID, userID, threadID string, pending *larkabee.PendingInterrupt) (string, error) {
	if r.db == nil {
		return "", fmt.Errorf("lark abee conversation: database is not configured")
	}
	var payload any
	if pending != nil {
		raw, err := json.Marshal(pending)
		if err != nil {
			return "", err
		}
		payload = string(raw)
	}
	// Keep the database timestamp as an opaque fence for later interrupted cleanup.
	var row struct{ UpdatedAt time.Time }
	table, _, args := r.scope(chatID, larkUserID, userID)
	columns, placeholders := "chat_id, lark_user_id, user_id", "?, ?, ?"
	if r.topicID != "" {
		columns += ", topic_id"
		placeholders += ", ?"
	}
	args = append(args, threadID, payload)
	result := r.db.WithContext(ctx).Raw(`
INSERT INTO `+table+` (`+columns+`, thread_id, pending, last_used_at, updated_at)
VALUES (`+placeholders+`, ?, ?, now(), clock_timestamp())
ON CONFLICT (`+columns+`) DO UPDATE
SET thread_id = excluded.thread_id, pending = excluded.pending,
    last_used_at = now(), updated_at = clock_timestamp()
RETURNING updated_at`, args...).Scan(&row)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected != 1 {
		return "", fmt.Errorf("conversation save produced no version")
	}
	return conversationRowVersion(row.UpdatedAt), nil
}

func conversationRowVersion(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}
func (r larkAbeeConversationRepo) ClearInterruptedThread(ctx context.Context, chatID, larkUserID, userID, expectedThread, version string) (bool, error) {
	if r.db == nil || strings.TrimSpace(chatID) == "" || strings.TrimSpace(userID) == "" || strings.TrimSpace(expectedThread) == "" {
		return false, fmt.Errorf("conversation cleanup requires exact original scope")
	}
	if version == "" {
		return false, nil
	} // An unpersisted new thread cannot poison the database mapping.
	at, err := time.Parse(time.RFC3339Nano, version)
	if err != nil || at.IsZero() {
		return false, fmt.Errorf("conversation cleanup requires observed row version")
	}
	table, where, args := r.scope(chatID, larkUserID, userID)
	args = append(args, expectedThread, at)
	q := r.db.WithContext(ctx).Exec(`UPDATE `+table+` SET thread_id='',pending=NULL,last_used_at=now(),updated_at=clock_timestamp() WHERE `+where+` AND thread_id=? AND updated_at=?`, args...)
	return q.RowsAffected == 1, q.Error
}
